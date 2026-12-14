#!/bin/bash
# Desktop shortcut for Linux desktops (GNOME, KDE, XFCE …): an app-menu entry, optionally a desktop icon.
# Clicking it runs scripts/open.sh (start the web UI if needed, open the default browser);
# right-click → 「停止」 stops the web UI and the engine.
# Usage: scripts/shortcut.sh install [--desktop]    scripts/shortcut.sh remove
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
APPS="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
NAME="tela-workbench.desktop"
DESK="$(command -v xdg-user-dir >/dev/null && xdg-user-dir DESKTOP || echo "$HOME/Desktop")"

entry() {
  local q="\"$ROOT/scripts/open.sh\""   # quoted: the path may contain spaces
  cat <<DESKTOP
[Desktop Entry]
Type=Application
Version=1.0
Name=Tela 片场
Name[en]=Tela Studio
Comment=打开 Tela 片场（需要时先启动）
Comment[en]=Open Tela Studio (starts it if needed)
Exec=$q
Icon=$ROOT/frontend/icon.svg
Terminal=false
Categories=AudioVideo;Video;
Actions=stop;

[Desktop Action stop]
Name=停止
Name[en]=Stop
Exec=$q stop
DESKTOP
}

case "${1:-}" in
  install)
    chmod +x "$ROOT/scripts/open.sh"
    mkdir -p "$APPS"; entry > "$APPS/$NAME"; chmod +x "$APPS/$NAME"
    echo "app menu: $APPS/$NAME"
    if [[ "${2:-}" == --desktop ]]; then
      mkdir -p "$DESK"; entry > "$DESK/$NAME"; chmod +x "$DESK/$NAME"
      # GNOME only launches desktop files it has been told to trust
      command -v gio >/dev/null && gio set "$DESK/$NAME" metadata::trusted true 2>/dev/null || true
      echo "desktop:  $DESK/$NAME"
    fi
    command -v update-desktop-database >/dev/null && update-desktop-database "$APPS" 2>/dev/null || true ;;
  remove)
    rm -fv "$APPS/$NAME" "$DESK/$NAME" ;;
  *) echo "usage: $0 install [--desktop] | remove"; exit 2 ;;
esac
