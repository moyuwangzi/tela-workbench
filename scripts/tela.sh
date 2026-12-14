#!/bin/bash
# Run tela with this workbench's settings (scripts/env.sh): directly, or inside the Apptainer image
# when TELA_CONTAINER is on. Usage: scripts/tela.sh <any tela arguments>
set -euo pipefail
source "$(dirname "$0")/env.sh"
if [[ "$TELA_CONTAINER" == on ]]; then
  exec apptainer exec --nv -B "$TELA_MODELS" --env TELA_MODELS="$TELA_MODELS" "$TELA_SIF" "$TELA_BIN" "$@"
fi
if [[ ! -x "$TELA_BIN" ]]; then
  echo "tela not found ($TELA_BIN): put it on PATH or set TELA_BIN in local.env" >&2; exit 127
fi
exec "$TELA_BIN" "$@"
