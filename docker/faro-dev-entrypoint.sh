#!/bin/bash
set -Eeuo pipefail
source /usr/local/lib/faro/go-cpu-limit.sh

air_pid=""
doh_pid=""
ui_pid=""
dns_pid=""
logtee_pid=""
fifo_path=""

shutdown() {
  trap - EXIT INT TERM
  for pid in "$ui_pid" "$doh_pid" "$dns_pid" "$logtee_pid" "$air_pid"; do
    if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
      kill -TERM "$pid" 2>/dev/null || true
    fi
  done
  for pid in "$ui_pid" "$doh_pid" "$dns_pid" "$logtee_pid" "$air_pid"; do
    if [[ -n "$pid" ]]; then
      wait "$pid" 2>/dev/null || true
    fi
  done
  if [[ -n "$fifo_path" ]]; then
    rm -f "$fifo_path"
  fi
}

trap 'exit 143' INT TERM
trap shutdown EXIT

config_dir="${FARO_COREDNS_CONFIG_DIR:-/coredns}"
log_path="${FARO_COREDNS_LOG_PATH:-/var/log/coredns/query.log}"
db_path="${FARO_DB_PATH:-/data/faro.db}"
favicon_dir="${FARO_FAVICON_DIR:-/data/favicons}"
upgrade_state_path="${FARO_UPGRADE_STATE_PATH:-$(dirname "$db_path")/faro-upgrade.json}"

show_upgrade_state() {
  if [[ -f "$upgrade_state_path" ]]; then
    echo "Faro upgrade state ($upgrade_state_path):" >&2
    sed -n '1,160p' "$upgrade_state_path" >&2 || true
  fi
}

mkdir -p "$config_dir" "$(dirname "$log_path")" "$(dirname "$db_path")" "$favicon_dir"

if [[ "$config_dir" != "/etc/coredns" ]]; then
  rm -rf /etc/coredns
  ln -s "$config_dir" /etc/coredns
fi

start_dns_stack() {
  faro-dohproxy &
  doh_pid=$!
  echo "$doh_pid" > /tmp/faro-doh.pid

  fifo_path="/tmp/faro-dev-coredns-output.$$"
  mkfifo "$fifo_path"
  faro-logtee \
    --path "$log_path" \
    --max-bytes "${FARO_QUERY_LOG_MAX_BYTES:-10485760}" \
    --backups "${FARO_QUERY_LOG_BACKUPS:-2}" <"$fifo_path" &
  logtee_pid=$!

  coredns -conf "$config_dir/Corefile" >"$fifo_path" 2>&1 &
  dns_pid=$!
  echo "$dns_pid" > /tmp/faro-dev-dns.pid
}

wait_for_dns_stack() {
  set +e
  wait -n "$dns_pid" "$doh_pid"
  status=$?
  set -e
  echo "CoreDNS exited; stopping the development container" >&2
  exit "$status"
}

air -c /app/.air.toml &
air_pid=$!
echo "$air_pid" > /tmp/faro-api.pid

(
  cd /app/frontend
  npm ci
  exec npm run dev
) &
ui_pid=$!

source /usr/local/lib/faro/wait-for-api.sh
wait_for_api_or_saved_dns "$air_pid" 120

start_dns_stack

# Keep DNS independent from the development UI/API. CoreDNS is the process
# whose exit should cause the container to restart.
wait_for_dns_stack
