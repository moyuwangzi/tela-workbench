#!/bin/bash
# Manage a persistent `tela serve` (through scripts/tela.sh: directly, or in the Apptainer image).
# Usage: scripts/tela_serve.sh start|stop|restart|status|log
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
source "$ROOT/scripts/env.sh"
VAR="$ROOT/var"; mkdir -p "$VAR"
PIDFILE="$VAR/tela_serve.pid"; LOG="$VAR/tela_serve.log"

MODELS="$TELA_MODELS"
PORT="${TELA_PORT:-8765}"
wb_pin "${TELA_CPUS:-}"   # empty = every core
# Checkpoint and LoRA come from var/engine.json, which holds one pair per slot (fl2va / ref2va / image;
# an older file has a single pair). TELA_SLOT picks the slot; otherwise the last one loaded.
# The workbench passes TELA_CHECKPOINT / TELA_LORA directly for pairs that are not in the file
# (Viggle Remake swap / edit), plus TELA_STYLES = "file:strength|file:strength" for the style LoRAs
# stacked on top (one --lora each). tela only accepts LoRAs at startup; sampling is sent per request.
LOADED="$VAR/engine_loaded.json"
read -r ENGINE_SLOT ENGINE_CKPT ENGINE_LORA ENGINE_STYLES < <(python3 - "$VAR/engine.json" "$LOADED" "${TELA_SLOT:-}" <<'PY'
import json, sys
def read(path):
    try:
        return json.load(open(path))
    except Exception:
        return {}
d, last, want = read(sys.argv[1]), read(sys.argv[2]), sys.argv[3]
slot = want or last.get("slot") or "fl2va"
pair = d if "checkpoint" in d else (d.get(slot) or {})
if not pair.get("checkpoint"):  # a Viggle slot or an image slot that follows the video slots
    slot, pair = "fl2va", d.get("fl2va") or {}
styles = "|".join(f"{st['file']}:{float(st.get('strength', 1.0)):g}" for st in pair.get("styles") or [] if st.get("file"))
print(slot, pair.get("checkpoint") or "10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors", pair.get("lora") or "none",
      styles or "-")
PY
)
CHECKPOINT="${TELA_CHECKPOINT:-$ENGINE_CKPT}"
LORA="${TELA_LORA:-$ENGINE_LORA}"
STYLES="${TELA_STYLES-$ENGINE_STYLES}"; [[ "$STYLES" == "-" ]] && STYLES=""
lora_path() { if [[ "$1" == /* ]]; then echo "$1"; else echo "$MODELS/loras/$1"; fi; }
LORA_ARGS=()
if [[ "$LORA" != "none" ]]; then LORA_ARGS+=(--lora "$(lora_path "$LORA"):1.0"); fi
if [[ -n "$STYLES" ]]; then
  IFS='|' read -r -a STYLE_LIST <<< "$STYLES"
  for st in "${STYLE_LIST[@]}"; do   # file:strength (the strength is after the last colon)
    LORA_ARGS+=(--lora "$(lora_path "${st%:*}"):${st##*:}")
  done
fi
[[ ${#LORA_ARGS[@]} -eq 0 ]] && LORA_ARGS=(--lora none)
# TELA_SERVE_ARGS replaces the LoRA arguments entirely (for experiments by hand)
if [[ -n "${TELA_SERVE_ARGS:-}" ]]; then read -r -a RUN_ARGS <<< "$TELA_SERVE_ARGS"; else RUN_ARGS=("${LORA_ARGS[@]}"); fi
# tela finds bare names only at the top of each model folder: a checkpoint kept in a subfolder
# (diffusion_models/ideogram/…) goes by its full path
CKPT_ARG="$CHECKPOINT"
if [[ "$CHECKPOINT" == */* && "$CHECKPOINT" != /* ]]; then CKPT_ARG="$MODELS/diffusion_models/$CHECKPOINT"; fi
# Ideogram 4.6 needs its own Qwen3-VL-8B text encoder and Flux.2 VAE; when they sit in a subfolder
# tela can't discover them, so name them (INT8 text encoder preferred)
if [[ "${CHECKPOINT,,}" == *ideogram* ]]; then
  TE=$(find -L "$MODELS/text_encoders" -name 'qwen3vl_8b*int8*.safetensors' 2>/dev/null | sort | head -1)
  [[ -z "$TE" ]] && TE=$(find -L "$MODELS/text_encoders" -name 'qwen3vl_8b*.safetensors' 2>/dev/null | sort | head -1)
  IVAE=$(find -L "$MODELS/vae" -name 'flux2-vae*.safetensors' 2>/dev/null | sort | head -1)
  [[ -n "$TE" ]] && RUN_ARGS+=(--text-encoder "$TE")
  [[ -n "$IVAE" ]] && RUN_ARGS+=(--vae "$IVAE")
fi
# The workbench passes uploads/outputs by path (videos can exceed the 64 MiB body limit),
# so local paths are allowed — and every request must carry this key.
KEYFILE="$VAR/tela_api_key"

running() { [[ -f "$PIDFILE" ]] && kill -0 "$(cat "$PIDFILE")" 2>/dev/null; }

case "${1:-status}" in
  start)
    if running; then echo "already running (pid $(cat "$PIDFILE"))"; exit 0; fi
    if [[ ! -s "$KEYFILE" ]]; then (umask 077; head -c 24 /dev/urandom | base64 | tr -d '/+=\n' > "$KEYFILE"); fi
    setsid nohup "${PIN[@]}" "$ROOT/scripts/tela.sh" serve --listen "127.0.0.1:$PORT" --checkpoint "$CKPT_ARG" \
      --allow-local-paths --api-key-file "$KEYFILE" "${RUN_ARGS[@]}" \
      >"$LOG" 2>&1 < /dev/null &
    echo $! > "$PIDFILE"
    python3 - "$LOADED" "$ENGINE_SLOT" "$CHECKPOINT" "$LORA" "$STYLES" <<'PY'
import json, sys
out, slot, ckpt, lora, styles = sys.argv[1:]
st = [{"file": x.rsplit(":", 1)[0], "strength": float(x.rsplit(":", 1)[1])} for x in styles.split("|") if x]
json.dump({"slot": slot, "checkpoint": ckpt, "lora": lora, "styles": st}, open(out, "w"))
PY
    echo "started pid $(cat "$PIDFILE"), port $PORT, log $LOG"
    ;;
  stop)
    if running; then
      pid=$(cat "$PIDFILE"); kill -TERM -- "-$pid" 2>/dev/null || kill -TERM "$pid"
      for _ in $(seq 30); do kill -0 "$pid" 2>/dev/null || break; sleep 1; done
      kill -0 "$pid" 2>/dev/null && kill -KILL -- "-$pid" 2>/dev/null || true
      echo "stopped"
    else echo "not running"; fi
    rm -f "$PIDFILE"
    ;;
  restart) "$0" stop; "$0" start ;;
  status)
    if running; then echo "running (pid $(cat "$PIDFILE"))"; curl -s -m 3 "http://127.0.0.1:$PORT/health" || echo "(no /health answer yet)"; echo
    else echo "not running"; fi
    ;;
  log) tail -n "${2:-50}" "$LOG" ;;
  *) echo "usage: $0 start|stop|restart|status|log [n]"; exit 2 ;;
esac
