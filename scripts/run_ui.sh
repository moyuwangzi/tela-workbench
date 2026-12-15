#!/bin/bash
# Start/stop the workbench web UI (FastAPI) on 127.0.0.1.
# Usage: scripts/run_ui.sh start|stop|restart|status|log|fg
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
source "$ROOT/scripts/env.sh"
VAR="$ROOT/var"; mkdir -p "$VAR"
PIDFILE="$VAR/ui.pid"; LOG="$VAR/ui.log"
PY="${WORKBENCH_PYTHON:-python3}"
export WORKBENCH_PORT="${WORKBENCH_PORT:-7860}"; PORT="$WORKBENCH_PORT"
wb_pin "${WORKBENCH_CPUS:-}"   # empty = every core
CMD=("${PIN[@]}" "$PY" -m uvicorn backend.main:app --host 127.0.0.1 --port "$PORT"
     --workers 1 --log-level info)

running() { [[ -f "$PIDFILE" ]] && kill -0 "$(cat "$PIDFILE")" 2>/dev/null; }
urls() {
  echo "  local:   http://127.0.0.1:$PORT/"
  if [[ -n "${WORKBENCH_PUBLIC_URL:-}" ]]; then echo "  remote:  $WORKBENCH_PUBLIC_URL"; fi
}

cd "$ROOT"
case "${1:-status}" in
  fg) exec "${CMD[@]}" ;;
  start)
    if running; then echo "already running (pid $(cat "$PIDFILE"))"; urls; exit 0; fi
    if ! "$PY" -c "import fastapi, uvicorn, httpx, multipart, PIL" 2>/dev/null; then
      echo "$PY is missing packages: $PY -m pip install -r requirements.txt (or set WORKBENCH_PYTHON in local.env)" >&2
      exit 1
    fi
    OMP_NUM_THREADS=1 setsid nohup "${CMD[@]}" >"$LOG" 2>&1 < /dev/null &
    echo $! > "$PIDFILE"
    echo "started pid $(cat "$PIDFILE")"
    urls
    ;;
  stop)
    if running; then kill "$(cat "$PIDFILE")"; echo "stopped"; else echo "not running"; fi
    rm -f "$PIDFILE"
    ;;
  restart) "$0" stop; sleep 1; "$0" start ;;
  status) if running; then echo "running (pid $(cat "$PIDFILE")) on 127.0.0.1:$PORT"; else echo "not running"; fi ;;
  log) tail -n "${2:-50}" "$LOG" ;;
  *) echo "usage: $0 start|stop|restart|status|log [n]|fg"; exit 2 ;;
esac
