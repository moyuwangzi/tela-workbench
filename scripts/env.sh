# Shared settings for the scripts in this folder: source it, don't run it.
# 1. local.env (next to README.md, not in git) fills any variable that is not already set,
#    so a variable given on the command line always wins.
# 2. Everything still unset gets a default that works on an ordinary Linux machine.
WB_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if [[ -f "$WB_ROOT/local.env" ]]; then
  while IFS= read -r _line || [[ -n "$_line" ]]; do
    [[ "$_line" =~ ^[[:space:]]*(export[[:space:]]+)?([A-Za-z_][A-Za-z0-9_]*)=(.*)$ ]] || continue
    _k="${BASH_REMATCH[2]}"
    [[ -n "${!_k+x}" ]] && continue
    eval "export $_k=${BASH_REMATCH[3]}"   # the user's own file: quotes, ~ and $HOME work as in a shell
  done < "$WB_ROOT/local.env"
  unset _line _k
fi

# tela: the binary on PATH, else ~/.local/bin/tela
export TELA_BIN="${TELA_BIN:-$(command -v tela || echo "$HOME/.local/bin/tela")}"
# model root: ~/ComfyUI/models if it exists, else tela's own default
if [[ -z "${TELA_MODELS:-}" ]]; then
  if [[ -d "$HOME/ComfyUI/models" ]]; then TELA_MODELS="$HOME/ComfyUI/models"; else TELA_MODELS="$HOME/.tela/models"; fi
fi
export TELA_MODELS
# Apptainer image, for hosts whose system libraries are too old for tela.
# auto = use it when apptainer and the image are both there; on / off to force.
export TELA_SIF="${TELA_SIF:-$HOME/.local/share/tela/tela-ffmpeg.sif}"
TELA_CONTAINER="${TELA_CONTAINER:-auto}"
if [[ "$TELA_CONTAINER" == auto ]]; then
  if command -v apptainer >/dev/null && [[ -f "$TELA_SIF" ]]; then TELA_CONTAINER=on; else TELA_CONTAINER=off; fi
fi
export TELA_CONTAINER

# CPU pinning (empty = use every core). wb_pin "$CPUS" fills the PIN array and sets OMP_NUM_THREADS.
wb_pin() {
  PIN=()
  [[ -z "${1:-}" ]] && return 0
  local n=0 part
  IFS=, read -r -a _parts <<< "$1"
  for part in "${_parts[@]}"; do
    if [[ "$part" == *-* ]]; then n=$((n + ${part#*-} - ${part%-*} + 1)); else n=$((n + 1)); fi
  done
  PIN=(taskset -c "$1")
  export OMP_NUM_THREADS="$n"
}
