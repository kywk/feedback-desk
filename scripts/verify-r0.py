"""Check the R0 decision ledger, task coverage, local links and examples."""
from pathlib import Path
from urllib.parse import unquote
import os
import re
import subprocess

ROOT = Path(__file__).resolve().parents[1]
os.chdir(ROOT)
errors = []


def check(ok, detail):
    if not ok:
        errors.append(str(detail))


def read(name):
    return Path(name).read_text(encoding="utf-8")


ledger = read("docs/requirements/workspace-refactor.md")
check(re.findall(r"^\| Q(\d+) ", ledger, re.M) == [str(i) for i in range(1, 74)],
      "Expected Q1 through Q73 exactly once in order")
stories = read("docs/requirements/product.md")
check(re.findall(r"^(\d+)\. 身為", stories, re.M) == [str(i) for i in range(1, 48)],
      "Expected 47 numbered user stories")
matrix = read("docs/tracking/acceptance-matrix.md")
check(re.findall(r"^\| (V\d+) ", matrix, re.M) == [f"V{i:02}" for i in range(1, 25)],
      "Expected V01 through V24 exactly once in order")
roadmap = read("docs/tracking/roadmap.md")
tasks = set()
for n in range(12):
    path = f"docs/tracking/tasks/R{n}.md"
    card = read(path)
    check(f"(tasks/R{n}.md)" in roadmap, path)
    for v in [2*n+1, 2*n+2]:
        check(f"| V{v:02} | [R{n}](tasks/R{n}.md)" in matrix and f"**V{v:02}**" in card,
              f"{path} does not match V{v:02}")
    ids = re.findall(r"^\| (R\d+-(?:\d+|QA)) ", card, re.M)
    check(f"R{n}-QA" in ids and f"R{n}-01" in ids and "唯一寫入" in card, path)
    for key in ids:
        check(key.startswith(f"R{n}-") and key not in tasks, key)
        tasks.add(key)
    for commands in re.findall(r"^```sh\n(.*?)^```", card, re.S | re.M):
        subprocess.run(["sh", "-n"], input=commands, text=True, check=True)

roots = ["docs", "contracts", ".agent-rules", "services/collie"]
files = [p for directory in roots for p in Path(directory).rglob("*.md")]
files += [Path(name) for name in ("README.md", "GLOSSARY.md", "AGENTS.md", "SPECS.md", "DESIGN.md")]
links = diagrams = 0
for p in files:
    text = read(p)
    check(len(re.findall(r"^```", text, re.M)) % 2 == 0, f"{p} unbalanced fence")
    if "history" not in p.parts:
        diagrams += text.count("```mermaid")
    prose = re.sub(r"^```.*?^```", "", text, flags=re.M | re.S)
    for target in re.findall(r"\]\(([^()\s]+)\)", prose):
        ref = unquote(target.split("#", 1)[0])
        if not ref or ":" in ref or ref.startswith("/"):
            continue
        links += 1
        check((p.parent / ref).exists(), f"{p} -> {ref}")
if errors:
    raise SystemExit("\n".join(errors))
print(f"R0 OK: 73 decisions, 47 stories, 12 waves, {len(tasks)} task IDs, "
      f"24 acceptance cases, {links} local paths, {diagrams} Mermaid blocks")
