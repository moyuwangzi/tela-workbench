#!/bin/bash
# Download MiniMax's official H3 prompt-writing skill into var/prompt_guides/.
# The files are not redistributed with this project (the upstream repo declares no license).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DEST="$ROOT/var/prompt_guides"; mkdir -p "$DEST"
BASE="https://raw.githubusercontent.com/MiniMax-AI/MiniMax-H3/main/skills/h3-prompt-writing"
for f in SKILL.md references/base-en.txt references/ref-en.txt; do
  curl -fsSL "$BASE/$f" -o "$DEST/$(basename "$f")"
  echo "ok  $DEST/$(basename "$f")"
done

# MiniMax-H3-Image-PE: the official prompt-expansion prompts for MiniMax-H3-Image (出图 / 改图).
# Under the MiniMax-H3-Image Community License; downloaded here, not redistributed with this project.
PE="$DEST/h3_image_pe"; mkdir -p "$PE"
PE_BASE="https://huggingface.co/MiniMaxAI/MiniMax-H3-Image-PE/resolve/main"
curl -fsSL "$PE_BASE/prompt/manifest.json" -o "$PE/manifest.json"
for f in prompt/t2i/system_prompt.txt prompt/t2i/task_prompt.txt prompt/t2i/request_params.json prompt/edit/task_prompt.txt; do
  out="$PE/$(echo "${f#prompt/}" | tr / _)"
  curl -fsSL "$PE_BASE/$f" -o "$out.part"
  want=$(python3 -c "import json,sys;print(json.load(open(sys.argv[1]))[sys.argv[2].split('/')[1]]['files'][sys.argv[2]]['sha256'])" "$PE/manifest.json" "$f")
  got=$(sha256sum "$out.part" | cut -d' ' -f1)
  if [[ "$want" != "$got" ]]; then rm -f "$out.part"; echo "sha256 mismatch: $f" >&2; exit 1; fi
  mv "$out.part" "$out"
  echo "ok  $out"
done
