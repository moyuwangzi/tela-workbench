"""Build frontend/i18n/en.json and es.json from the dictionaries next to this file, and check them.

    python scripts/i18n/build.py          # write the files, report problems
    python scripts/i18n/build.py --check  # report only; exit 1 if anything is missing or broken

Checks: every t("…") in frontend/js has an entry; every placeholder in a translation exists in its key;
the {0}… holes of server messages all survive; recipe skeleton prompts are translated hole by hole.
"""
import ast
import json
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
sys.path.insert(0, str(HERE))
import be  # noqa: E402
import fe1  # noqa: E402
import fe2  # noqa: E402

CJK = re.compile(r"[一-鿿]")
LANGS = ("en", "es")


def frontend_keys() -> set[str]:
    keys = set()
    for f in sorted((ROOT / "frontend/js").glob("*.js")):
        if f.name == "i18n.js":
            continue
        for m in re.finditer(r'(?<![\w$.])t\(\s*("(?:[^"\\]|\\.)*")', f.read_text()):
            keys.add(json.loads(m.group(1)))
    html = (ROOT / "frontend/index.html").read_text()
    keys.update(re.findall(r"<span data-t>([^<]+)</span>", html))
    keys.update(["主导航"])
    return keys


def server_strings() -> set[str]:
    """Plain Chinese string constants in recipes.py (descriptions, labels, skeletons)."""
    out = set()
    tree = ast.parse((ROOT / "backend/recipes.py").read_text())
    skip = set()
    for node in ast.walk(tree):
        if isinstance(node, ast.JoinedStr):        # f-string pieces: matched as {0} patterns instead
            skip.update(id(v) for v in node.values)
        elif isinstance(node, ast.Expr):            # docstrings
            skip.add(id(node.value))
    for node in ast.walk(tree):
        if (isinstance(node, ast.Constant) and isinstance(node.value, str) and CJK.search(node.value)
                and id(node) not in skip):
            out.add(node.value)
    return out


def holes(s: str) -> set[str]:
    # {name}, {n|a|b} -> name, n
    return set(re.findall(r"\{(\w+)(?:\|[^{}]*)?\}", s))


def main() -> int:
    check_only = "--check" in sys.argv
    problems: list[str] = []
    merged: dict[str, tuple[str, str]] = {}
    for src in (fe1.T, fe2.T, be.T):
        for k, v in src.items():
            if k in merged and merged[k] != v:
                problems.append(f"two different translations for {k!r}: {merged[k]} / {v}")
            merged[k] = v

    # recipe skeletons: English with [中文] holes
    for s in server_strings():
        if s in merged:
            continue
        outside = re.sub(r"\[[^\]]*\]", "", s)
        for lit in be.LITERALS:
            outside = outside.replace(lit, "")
        if CJK.search(outside):
            continue   # an ordinary Chinese sentence: must be in the dictionary (checked below)
        pair = []
        for i in range(2):
            def fill(m, i=i):
                inner = m.group(1)
                if not CJK.search(inner):
                    return m.group(0)
                if inner not in be.HOLES:
                    problems.append(f"skeleton hole without translation: {inner!r}")
                    return m.group(0)
                return "[" + be.HOLES[inner][i] + "]"
            t = re.sub(r"\[([^\]]*)\]", fill, s)
            for lit, tr in be.LITERALS.items():
                t = t.replace(lit, tr[i])
            pair.append(t)
        merged[s] = tuple(pair)

    for k in sorted(frontend_keys()):
        if k not in merged:
            problems.append(f"missing (frontend): {k!r}")
    for s in sorted(server_strings()):
        if s not in merged and CJK.search(s):
            problems.append(f"missing (recipes.py): {s[:70]!r}")

    for k, v in merged.items():
        for lang, text in zip(LANGS, v):
            if not text and k.strip():
                problems.append(f"[{lang}] empty translation for {k!r}")
            if CJK.search(text) and not re.search(r"<用户名>|<usuario>", text):
                problems.append(f"[{lang}] Chinese left in translation of {k!r}: {text!r}")
            extra = holes(text) - holes(k)
            if extra:
                problems.append(f"[{lang}] placeholders {extra} not in key {k!r}")
            numbered = set(re.findall(r"\{\d+\}", k))
            if numbered and not numbered <= set(re.findall(r"\{\d+\}", text)):
                problems.append(f"[{lang}] server value dropped in {k!r}: {text!r}")

    for p in problems:
        print(p)
    print(f"{len(merged)} entries, {len(problems)} problems")
    if not check_only:
        out = ROOT / "frontend/i18n"
        out.mkdir(exist_ok=True)
        for i, lang in enumerate(LANGS):
            data = {k: v[i] for k, v in sorted(merged.items())}
            (out / f"{lang}.json").write_text(json.dumps(data, ensure_ascii=False, indent=0) + "\n", encoding="utf-8")
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
