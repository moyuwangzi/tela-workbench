#!/bin/bash
# Open the workbench in the default browser, starting the web UI first if it isn't running.
# Desktop shortcuts call this. Usage: scripts/open.sh            open (start if needed)
#                                     scripts/open.sh stop       stop the web UI and the engine
# The engine (tela serve) is not started here: the first job starts it.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
source "$ROOT/scripts/env.sh"
PY="${WORKBENCH_PYTHON:-python3}"
URL="http://127.0.0.1:${WORKBENCH_PORT:-7860}/"

notify() {   # a desktop notification when there is a desktop, otherwise just the terminal
  echo "$1"
  if command -v notify-send >/dev/null && [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]]; then notify-send "Tela 片场" "$1" || true; fi
}

open_url() {
  if grep -qi microsoft /proc/version 2>/dev/null; then          # WSL: the Windows default browser
    if command -v wslview >/dev/null; then wslview "$1"; else cmd.exe /c start "" "$1" 2>/dev/null; fi
  elif [[ "$(uname)" == Darwin ]]; then open "$1"
  elif command -v xdg-open >/dev/null && [[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]]; then
    setsid xdg-open "$1" >/dev/null 2>&1 < /dev/null &
  else
    echo "no desktop here: open $1 in a browser"; return 0
  fi
}

case "${1:-open}" in
  open)
    out=$("$ROOT/scripts/run_ui.sh" start 2>&1) || { notify "网页没有启动：$out"; exit 1; }
    for _ in $(seq 1 60); do        # wait until it answers (≈ 1–3 s, at most 30 s)
      if "$PY" -c "import urllib.request,sys; urllib.request.urlopen(sys.argv[1] + 'api/status', timeout=2)" "$URL" 2>/dev/null; then
        open_url "$URL"; exit 0
      fi
      sleep 0.5
    done
    notify "网页 30 秒内没有响应，看日志：scripts/run_ui.sh log"; exit 1 ;;
  stop)
    "$ROOT/scripts/run_ui.sh" stop; "$ROOT/scripts/tela_serve.sh" stop
    notify "Tela 片场已停止" ;;
  *) echo "usage: $0 [open|stop]"; exit 2 ;;
esac
