#!/bin/bash
# Sourced by both entrypoints. A 503 from the loopback startup handler means
# that Faro is initializing and must be allowed to finish its database work.
wait_for_api_or_saved_dns() {
  local pid=$1 timeout=$2 start=$SECONDS last_starting=$SECONDS code status
  local runtime="${FARO_DOH_RUNTIME_PATH:-$(dirname "$db_path")/faro-doh.json}"
  # Without a runtime snapshot, keep the original fallback deadline before
  # asking the DNS gateway to read the database.
  local fallback=$timeout
  if [[ -s "$runtime" ]]; then fallback=5; fi
  while true; do
    if ! kill -0 "$pid" 2>/dev/null; then
      status=0
      wait "$pid" || status=$?
      echo "Faro API process exited with status $status" >&2
      show_upgrade_state
      if [[ -s "$config_dir/Corefile" ]]; then
        echo "Starting DNS with the saved configuration" >&2
        return 0
      fi
      if (( status == 0 )); then return 1; fi
      return "$status"
    fi
    code=$(curl -s --max-time 2 -o /dev/null -w '%{http_code}' http://127.0.0.1:8080/healthz) || code=000
    if [[ "$code" == 200 && -s "$config_dir/Corefile" ]]; then
      return 0
    fi
    if [[ "$code" == 503 ]]; then
      if (( SECONDS - start >= fallback )) && [[ -s "$config_dir/Corefile" ]]; then
        echo "Faro API is starting. Using saved DNS while initialization continues." >&2
        return 0
      fi
      # There may be no saved DNS files on a restored installation.
      last_starting=$SECONDS
    elif (( SECONDS - last_starting >= timeout )); then
      if [[ -s "$config_dir/Corefile" ]]; then
        echo "Faro API is unavailable. Starting DNS with the saved configuration." >&2
        return 0
      fi
      echo "Faro startup failed with no Corefile (API HTTP $code)" >&2
      show_upgrade_state
      return 1
    fi
    sleep 0.25
  done
}
