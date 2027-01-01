#!/usr/bin/env bash
# Proves a backup can be restored: take a dump, damage the database, restore, and check the
# damage is gone. Needs a running stack with a db service.
#
#   COMPOSE_FILE=docker-compose.prod.yml scripts/backup_restore_test.sh
#
# It adds and drops two small tables (backup_probe, backup_probe_newer) in the target database and
# leaves everything else alone. It never touches a backups/ directory: dumps go to a temp dir.
set -euo pipefail
cd "$(dirname "$0")/.."

export COMPOSE_FILE=${COMPOSE_FILE:-docker-compose.prod.yml}
export BACKUP_DIR
BACKUP_DIR=$(mktemp -d)
trap 'rm -rf "$BACKUP_DIR"' EXIT

sql() { docker compose -f "$COMPOSE_FILE" exec -T -e "DB_NAME=${DB_NAME:-}" db sh -c 'psql -v ON_ERROR_STOP=1 -At -U "$POSTGRES_USER" -d "${DB_NAME:-$POSTGRES_DB}" -c "$1"' sh "$1"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

sql "DROP TABLE IF EXISTS backup_probe_newer, backup_probe; CREATE TABLE backup_probe (id int PRIMARY KEY DEFAULT 1, v text); INSERT INTO backup_probe (v) VALUES ('before')" >/dev/null

KEEP=2 scripts/backup.sh
dump=$(ls "$BACKUP_DIR"/cad_portal-*.dump)

sql "DROP TABLE backup_probe" >/dev/null
[ "$(sql "SELECT to_regclass('backup_probe') IS NULL")" = "t" ] || fail "setup: the probe table should be gone"

scripts/restore.sh "$dump" --yes
[ "$(sql "SELECT v FROM backup_probe")" = "before" ] || fail "restore did not bring the probe table back"

# A migration after the backup can add a table that points at an old one. Going back must still work, and
# what the backup does not know must be gone.
sql "CREATE TABLE backup_probe_newer (probe_id int REFERENCES backup_probe (id)); UPDATE backup_probe SET v = 'upgraded'" >/dev/null
scripts/restore.sh "$dump" --yes || fail "a backup from before a migration did not restore over the newer database"
[ "$(sql "SELECT v FROM backup_probe")" = "before" ] || fail "restore over a newer database did not bring the old data back"
[ "$(sql "SELECT to_regclass('backup_probe_newer') IS NULL")" = "t" ] || fail "restore kept a table the backup does not have"

# A wrong confirmation must abort without changing anything.
sql "UPDATE backup_probe SET v = 'after'" >/dev/null
if echo nope | scripts/restore.sh "$dump" >/dev/null 2>&1; then fail "restore ran without confirmation"; fi
[ "$(sql "SELECT v FROM backup_probe")" = "after" ] || fail "an aborted restore changed the database"

# An unreadable file must be refused before anything is touched.
echo not-a-dump >"$BACKUP_DIR/bad.dump"
if scripts/restore.sh "$BACKUP_DIR/bad.dump" --yes >/dev/null 2>&1; then fail "restore accepted a bad file"; fi
[ "$(sql "SELECT v FROM backup_probe")" = "after" ] || fail "a refused restore changed the database"

# A dump with its end cut off still lists, but must fail and leave the database as it was.
head -c "$(($(wc -c <"$dump") - 200))" "$dump" >"$BACKUP_DIR/cut.dump"
docker compose -f "$COMPOSE_FILE" exec -T db pg_restore --list <"$BACKUP_DIR/cut.dump" >/dev/null || fail "setup: the cut-off dump should still list"
if scripts/restore.sh "$BACKUP_DIR/cut.dump" --yes >/dev/null 2>&1; then fail "restore accepted a cut-off dump"; fi
[ "$(sql "SELECT v FROM backup_probe")" = "after" ] || fail "a failed restore changed the database"
[ "$(sql "SELECT count(*) FROM pg_database WHERE datname LIKE '%\_restore\_%'")" = "0" ] || fail "a restore left a spare database behind"

# Retention keeps only the newest KEEP dumps.
for _ in 1 2 3; do sleep 1; KEEP=2 scripts/backup.sh >/dev/null; done
[ "$(ls "$BACKUP_DIR"/cad_portal-*.dump | wc -l | tr -d ' ')" = "2" ] || fail "retention did not prune to 2"

sql "DROP TABLE backup_probe" >/dev/null
echo "backup/restore round trip OK"
