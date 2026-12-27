"""Check the Airedale delivery ledger, dependency order and acceptance references."""
from pathlib import Path
import re

root = Path(__file__).resolve().parents[1]


def read(name):
    return (root / name).read_text(encoding="utf-8")


def check(ok, reason):
    if not ok:
        raise SystemExit(reason)


decisions = read("docs/requirements/unified-airedale.md")
numbers = re.findall(r"^(?:### |\| )Q(\d+)(?:～Q(\d+))? ", decisions, re.M)
expanded = [n for a, b in numbers for n in range(int(a), int(b or a) + 1)]
check(expanded == list(range(1, 36)), "Q1–Q35 missing, duplicate or out of order")

matrix = read("docs/tracking/acceptance-u.md")
cases = [f"E{i:02}" for i in range(1, 13)]
check(re.findall(r"^\| (E\d+) ", matrix, re.M) == cases, "Expected E01–E12")
roadmap = read("docs/tracking/roadmap.md")
tasks = read("docs/tracking/tasks/U.md")
seen = set()
for wave in range(10):
    name = f"U{wave}"
    title = re.findall(rf"^## {name} (.+)$", tasks, re.M)
    check(len(title) == 1 and f"(tasks/U.md#{name.lower()}-{title[0]})" in roadmap,
          f"{name} roadmap link or heading mismatch")
    section = tasks.split(f"## {name} ", 1)[1].split("\n## ", 1)[0]
    rows = re.findall(r"^\| (U\d+-(?:\d+|QA)) \| (.+)$", section, re.M)
    expected = [f"{name}-{n:02}" for n in range(1, len(rows))] + [name + "-QA"]
    check(len(rows) > 1 and [r[0] for r in rows] == expected, f"{name} invalid cards")
    for key, row in rows:
        fields = row.removesuffix(" |").split(" | ")
        check(len(fields) == 4 and all(fields), f"{key} missing owner, dependency, scope or exit")
        deps = fields[1].split("、")
        check(deps == ["無"] if key == "U0-01" else all(d in seen for d in deps),
              f"{key} unknown dependency or cycle")
        if key.endswith("-QA"):
            check(deps == expected[:-1], f"{key} incomplete gate")
        seen.add(key)
for case in cases:
    check(case in tasks and case in roadmap, f"{case} not mapped")
check(len(re.findall(r"^\| \d\d ", read("DESIGN.md"), re.M)) == 10, "Expected ten screens")
print(f"U0 OK: 35 decisions, 10 waves, {len(seen)} cards, 12 cases, 10 screens")
