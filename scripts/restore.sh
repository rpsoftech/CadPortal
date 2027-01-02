#!/usr/bin/env bash
# Restore a dump made by scripts/backup.sh, REPLACING the contents of the database.
#
#   scripts/restore.sh backups/cad_portal-20260101-020000.dump          # asks first
#   scripts/restore.sh backups/cad_portal-20260101-020000.dump --yes    # no prompt
#
# The API is stopped during the restore (so nothing writes while tables are rebuilt) and
# started again afterwards if it was running. The dump goes into a spare, empty database that takes the
# place of the old one only once it is complete: if it fails, the database is left exactly as it was. So a
# dump from before a migration works too. There must be disk space for both for a moment.
#
# Environment (all optional): COMPOSE_FILE, DB_NAME, as for backup.sh.
set -euo pipefail
cd "$(dirname "$0")/.."

file=${1:-}
yes=${2:-}
COMPOSE_FILE=${COMPOSE_FILE:-docker-compose.prod.yml}

if [ -z "$file" ] || [ ! -f "$file" ]; then
  echo "usage: scripts/restore.sh <dump file> [--yes]" >&2
  exit 2
fi

dc() { docker compose -f "$COMPOSE_FILE" "$@"; }
in_db() { dc exec -T -e "DB_NAME=${DB_NAME:-}" db sh -c 'TARGET_DB=${DB_NAME:-$POSTGRES_DB}; '"$1"; }

if ! in_db 'pg_restore --list >/dev/null' <"$file"; then
  echo "$file is not a readable pg_dump custom-format file" >&2
  exit 1
fi

target=$(in_db 'echo "$TARGET_DB"')
if [ "$yes" != "--yes" ]; then
  printf 'This replaces everything in database "%s" with %s.\nType the database name to continue: ' "$target" "$file"
  read -r answer
  [ "$answer" = "$target" ] || { echo "aborted"; exit 1; }
fi

api_was_running=
if dc ps --status running --services | grep -qx api; then
  api_was_running=1
  dc stop api
fi

status=0
# The spare database: <name>_restore_new, and for a moment the old one as <name>_restore_old.
drop_spares() { in_db 'dropdb --if-exists --force -U "$POSTGRES_USER" "${TARGET_DB}_restore_'"$1"'" 2>/dev/null' </dev/null; }
{
  drop_spares new && drop_spares old &&
    in_db 'createdb -T template0 -U "$POSTGRES_USER" "${TARGET_DB}_restore_new"' </dev/null &&
    in_db 'pg_restore --no-owner --single-transaction -U "$POSTGRES_USER" -d "${TARGET_DB}_restore_new"' <"$file" &&
    in_db 'psql -q -v ON_ERROR_STOP=1 -v db="$TARGET_DB" -U "$POSTGRES_USER" -d template1 -o /dev/null' <<'SQL'
SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = :'db';
\set new :db _restore_new
\set old :db _restore_old
BEGIN;
ALTER DATABASE :"db" RENAME TO :"old";
ALTER DATABASE :"new" RENAME TO :"db";
COMMIT;
SQL
} || status=$?
if [ "$status" -eq 0 ]; then
  drop_spares old || echo "restored, but could not delete the old copy, ${target}_restore_old" >&2
else
  drop_spares new || true
fi

if [ -n "$api_was_running" ]; then
  dc start api
fi
if [ "$status" -ne 0 ]; then
  echo "restore failed (exit $status); the database was not changed" >&2
  exit "$status"
fi
echo "restored $file into $target"
