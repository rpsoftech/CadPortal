#!/usr/bin/env bash
# Looks at the server from the inside and sends a message (Telegram and/or a webhook) when something is wrong:
# the CPU is busy for a long time, the disk or memory is nearly full, a portal container is down or unhealthy, or
# the web address stops answering. Messages about CPU and memory name the containers using the most.
# Run it every few minutes from a systemd timer (deploy/systemd/cadportal-watchdog.*) or from cron.
#
# A problem is reported once, again every WATCHDOG_REPEAT_HOURS (default 6) while it lasts, at once if it gets
# worse (warning -> critical), and a message tells you when it is over. Nothing is sent while all is well.
# CPU (warning and critical) and memory warnings count only when they last WATCHDOG_SUSTAIN_RUNS runs in a row
# (default 3: 15 minutes with the 5-minute timer), so a short spike never wakes anyone. Critical memory is at once.
#
# With WATCHDOG_PUSH_URL (an Uptime Kuma push monitor) every run also reports there: up or down, a short summary,
# and the CPU % as the monitor's graph. Kuma keeps the history and alerts when the watchdog itself stops.
#
# Settings come from .env in COMPOSE_DIR (default: this repository) or from the environment:
#   TELEGRAM_BOT_TOKEN TELEGRAM_CHAT_ID ALERT_WEBHOOK_URL ALERT_SERVER_NAME ALERT_MIN_LEVEL
#   WATCHDOG_DISK_WARN (85) WATCHDOG_DISK_CRIT (95) WATCHDOG_MEM_WARN (90) WATCHDOG_MEM_CRIT (96)
#   WATCHDOG_CPU_WARN (85)  WATCHDOG_CPU_CRIT (95)  WATCHDOG_SUSTAIN_RUNS (3)  WATCHDOG_PUSH_URL
#   WATCHDOG_DISK_PATH (/)  WATCHDOG_STATE_DIR (/var/tmp/cadportal-watchdog)  WATCHDOG_REPEAT_HOURS (6)
#   COMPOSE_PROJECT_NAME (cadportal-prod)  WEB_PORT (8080)
#   scripts/watchdog.sh --test     sends one test message and exits
set -uo pipefail

cd "${COMPOSE_DIR:-$(dirname "$0")/..}" || exit 1

# Read only the names this script uses from .env (it is not sourced: it may hold anything).
read_env() {
  [ -f .env ] || return 0
  local k v
  for k in TELEGRAM_BOT_TOKEN TELEGRAM_CHAT_ID ALERT_WEBHOOK_URL ALERT_SERVER_NAME ALERT_MIN_LEVEL \
    WATCHDOG_DISK_WARN WATCHDOG_DISK_CRIT WATCHDOG_MEM_WARN WATCHDOG_MEM_CRIT WATCHDOG_CPU_WARN WATCHDOG_CPU_CRIT \
    WATCHDOG_SUSTAIN_RUNS WATCHDOG_PUSH_URL COMPOSE_PROJECT_NAME WEB_PORT; do
    [ -n "${!k:-}" ] && continue
    v=$(grep -E "^${k}=" .env | tail -n1 | cut -d= -f2-)
    v=${v%\"}; v=${v#\"}; v=${v%\'}; v=${v#\'}
    [ -n "$v" ] && export "$k=$v"
  done
  return 0
}
read_env

server=${ALERT_SERVER_NAME:-$(hostname)}
min_level=${ALERT_MIN_LEVEL:-info}
state=${WATCHDOG_STATE_DIR:-/var/tmp/cadportal-watchdog}
repeat=$(( ${WATCHDOG_REPEAT_HOURS:-6} * 3600 ))
disk_warn=${WATCHDOG_DISK_WARN:-85}; disk_crit=${WATCHDOG_DISK_CRIT:-95}
mem_warn=${WATCHDOG_MEM_WARN:-90};   mem_crit=${WATCHDOG_MEM_CRIT:-96}
cpu_warn=${WATCHDOG_CPU_WARN:-85};   cpu_crit=${WATCHDOG_CPU_CRIT:-95}
sustain=${WATCHDOG_SUSTAIN_RUNS:-3}
project=${COMPOSE_PROJECT_NAME:-cadportal-prod}
now=${WATCHDOG_NOW:-$(date +%s)}
mkdir -p "$state"

rank() { case $1 in info) echo 0 ;; warning) echo 1 ;; critical) echo 2 ;; *) echo 0 ;; esac; }

json_escape() { printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' -e ':a;N;$!ba;s/\n/\\n/g'; }

# send LEVEL TITLE BODY: to every configured channel. The token and the URL go to curl on its standard input,
# so they are not in the process list, and they never reach the output.
send() {
  local level=$1 title=$2 body=${3:-} icon text
  [ "$(rank "$level")" -ge "$(rank "$min_level")" ] || return 0
  case $level in critical) icon="🚨" ;; warning) icon="⚠️" ;; *) icon="✅" ;; esac
  text="$icon [$server] $title"
  [ -n "$body" ] && text="$text"$'\n'"$body"
  if [ -n "${TELEGRAM_BOT_TOKEN:-}" ] && [ -n "${TELEGRAM_CHAT_ID:-}" ]; then
    printf 'url = "https://api.telegram.org/bot%s/sendMessage"\n' "$TELEGRAM_BOT_TOKEN" | curl -fsS -m 15 -o /dev/null -K - \
      --data-urlencode "chat_id=${TELEGRAM_CHAT_ID}" --data-urlencode "text=${text}" >/dev/null 2>&1 \
      || echo "watchdog: the message to telegram failed" >&2
  fi
  if [ -n "${ALERT_WEBHOOK_URL:-}" ]; then
    printf 'url = "%s"\n' "$ALERT_WEBHOOK_URL" | curl -fsS -m 15 -o /dev/null -K - -X POST -H 'Content-Type: application/json' \
      --data "{\"level\":\"$level\",\"server\":\"$(json_escape "$server")\",\"title\":\"$(json_escape "$title")\",\"message\":\"$(json_escape "$body")\",\"text\":\"$(json_escape "$text")\",\"time\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\"}" >/dev/null 2>&1 \
      || echo "watchdog: the message to the webhook failed" >&2
  fi
}

if [ "${1:-}" = "--test" ]; then
  if [ -z "${TELEGRAM_BOT_TOKEN:-}${ALERT_WEBHOOK_URL:-}" ]; then echo "watchdog: no TELEGRAM_BOT_TOKEN or ALERT_WEBHOOK_URL is set" >&2; exit 1; fi
  send info "Test message" "If you can read this, alerts from this server reach you."
  echo "watchdog: test message sent"
  exit 0
fi

# report KEY LEVEL TITLE BODY: LEVEL ok means the problem is over.
report() {
  local key=$1 level=$2 title=$3 body=${4:-} f="$state/$1" last_level last_at
  if [ "$level" = ok ]; then
    if [ -f "$f" ]; then
      send info "$title" "$body"
      rm -f "$f"
    fi
    return 0
  fi
  if [ -f "$f" ]; then
    read -r last_level last_at < "$f" || true
    if [ "$last_level" = "$level" ] && [ $(( now - ${last_at:-0} )) -lt "$repeat" ]; then return 0; fi
  fi
  send "$level" "$title" "$body"
  echo "$level $now" > "$f"
}

# sustained KEY LEVEL: counts runs in a row at or above warning (in $state/.KEY.runs) and prints the level to
# report: the level itself once it has lasted $sustain runs, "wait" before that, ok when all is well.
sustained() {
  local f="$state/.$1.runs" n=0
  if [ "$2" = ok ]; then rm -f "$f"; echo ok; return; fi
  [ -f "$f" ] && read -r n < "$f"
  n=$(( ${n:-0} + 1 )); echo "$n" > "$f"
  if [ "$n" -ge "$sustain" ]; then echo "$2"; else echo wait; fi
}

# top_containers: the three containers using the most CPU, then the most memory, for a message.
top_containers() {
  command -v docker >/dev/null 2>&1 || return 0
  local rows
  rows=$(docker stats --no-stream --format '{{.Name}}|{{.CPUPerc}}|{{.MemPerc}}|{{.MemUsage}}' 2>/dev/null) || return 0
  [ -n "$rows" ] || return 0
  echo "Top CPU: $(printf '%s\n' "$rows" | sort -t'|' -k2 -rn | head -3 | awk -F'|' '{printf "%s%s %s", (NR>1?", ":""), $1, $2}')"
  echo "Top memory: $(printf '%s\n' "$rows" | sort -t'|' -k3 -rn | head -3 | awk -F'|' '{split($4,m," / "); printf "%s%s %s", (NR>1?", ":""), $1, m[1]}')"
}

# --- CPU --------------------------------------------------------------------------------------------------
# The busy share of all cores since the previous run (from /proc/stat), so a 5-minute timer measures 5 minutes.
cpu_used=""
stat_file=${CPU_STAT_FILE:-/proc/stat}
if read -r _ c_user c_nice c_sys c_idle c_iow c_irq c_soft c_steal _ < <(grep '^cpu ' "$stat_file" 2>/dev/null); then
  total=$(( c_user + c_nice + c_sys + c_idle + c_iow + c_irq + c_soft + ${c_steal:-0} ))
  idle=$(( c_idle + c_iow ))
  if [ -f "$state/.cpu.prev" ]; then
    read -r p_total p_idle < "$state/.cpu.prev"
    dt=$(( total - p_total )); di=$(( idle - p_idle ))
    [ "$dt" -gt 0 ] && cpu_used=$(( (dt - di) * 100 / dt ))
  fi
  echo "$total $idle" > "$state/.cpu.prev"
fi
if [ -n "$cpu_used" ]; then
  lvl=ok
  [ "$cpu_used" -ge "$cpu_warn" ] && lvl=warning
  [ "$cpu_used" -ge "$cpu_crit" ] && lvl=critical
  lvl=$(sustained cpu "$lvl")
  if [ "$lvl" != wait ]; then
    load=$(cut -d' ' -f1-3 "${LOADAVG_FILE:-/proc/loadavg}" 2>/dev/null)
    cores=$(nproc 2>/dev/null || echo "?")
    if [ "$lvl" = ok ]; then
      report cpu ok "CPU is back to normal (${cpu_used}%)" ""
    else
      report cpu "$lvl" "CPU has been ${cpu_used}% busy for $(( sustain * 5 ))+ minutes" "Load average ${load:-?} on ${cores} cores."$'\n'"$(top_containers)"
    fi
  fi
fi

# --- disk -------------------------------------------------------------------------------------------------
disk_path=${WATCHDOG_DISK_PATH:-/}
used=$(df -P "$disk_path" 2>/dev/null | awk 'NR==2 {gsub("%","",$5); print $5}')
if [ -n "$used" ]; then
  lvl=ok
  [ "$used" -ge "$disk_warn" ] && lvl=warning
  [ "$used" -ge "$disk_crit" ] && lvl=critical
  report disk "$lvl" "Disk is ${used}% full" "$disk_path is ${used}% used. Free space (old images: docker image prune -a, logs, backups scratch) before it fills up."
fi

# --- memory -----------------------------------------------------------------------------------------------
meminfo=${MEMINFO_FILE:-/proc/meminfo}
used_mem=$(awk '/^MemTotal:/ {t=$2} /^MemAvailable:/ {a=$2} END {if (t>0) printf "%d", (t-a)*100/t}' "$meminfo" 2>/dev/null)
if [ -n "$used_mem" ]; then
  lvl=ok
  [ "$used_mem" -ge "$mem_warn" ] && lvl=warning
  [ "$used_mem" -ge "$mem_crit" ] && lvl=critical
  if [ "$lvl" = warning ]; then lvl=$(sustained memory warning); else sustained memory "$lvl" >/dev/null; fi
  if [ "$lvl" = ok ]; then
    report memory ok "Memory is back to normal (${used_mem}% used)" ""
  elif [ "$lvl" != wait ]; then
    report memory "$lvl" "Memory is ${used_mem}% used" "Little memory is left on the server."$'\n'"$(top_containers)"
  fi
fi

# --- containers -------------------------------------------------------------------------------------------
if command -v docker >/dev/null 2>&1; then
  bad=""
  while IFS='|' read -r svc st status; do
    [ -z "$svc" ] && continue
    case $svc in api|web|db|backup) ;; *) continue ;; esac
    if [ "$st" != running ] || [[ $status == *"(unhealthy)"* ]] || [[ $status == *Restarting* ]]; then
      bad="$bad"$'\n'"- $svc: $status"
    fi
  done < <(docker ps -a --filter "label=com.docker.compose.project=$project" \
             --format '{{.Label "com.docker.compose.service"}}|{{.State}}|{{.Status}}' 2>/dev/null)
  if [ -n "$bad" ]; then
    report containers critical "A container is down or unhealthy" "${bad#$'\n'}"$'\n'"Look at: docker compose -f docker-compose.prod.yml logs --tail 100"
  else
    report containers ok "All containers are healthy again" ""
  fi
fi

# --- the web address --------------------------------------------------------------------------------------
if curl -fsS -m 8 -o /dev/null "http://127.0.0.1:${WEB_PORT:-8080}/healthz" 2>/dev/null; then
  report web ok "The portal answers again" ""
else
  report web critical "The portal does not answer" "http://127.0.0.1:${WEB_PORT:-8080}/healthz failed on the server itself."
fi

# --- Uptime Kuma push -------------------------------------------------------------------------------------
# Down while any problem is being reported (a file per problem in $state), up otherwise; the CPU % is the graph.
if [ -n "${WATCHDOG_PUSH_URL:-}" ]; then
  active=$(find "$state" -maxdepth 1 -type f ! -name '.*' -printf '%f ' 2>/dev/null)
  if [ -n "$active" ]; then status=down; msg="problem: ${active% }"; else status=up; msg="ok"; fi
  msg="$msg; cpu ${cpu_used:-?}% mem ${used_mem:-?}% disk ${used:-?}%"
  printf 'url = "%s"\n' "${WATCHDOG_PUSH_URL%%\?*}" | curl -fsS -m 15 -o /dev/null -G -K - \
    --data-urlencode "status=$status" --data-urlencode "msg=$msg" --data-urlencode "ping=${cpu_used:-0}" >/dev/null 2>&1 \
    || echo "watchdog: the push to Uptime Kuma failed" >&2
fi
exit 0
