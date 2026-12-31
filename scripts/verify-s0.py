"""Check the AI SDLC design baseline without starting any services."""
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[1]
DOCS = ROOT / "docs"
TASKS = (DOCS / "tracking/tasks/ai-sdlc.md").read_text()


def check(ok, label):
    if not ok:
        raise SystemExit(f"FAIL: {label}")


def rows(pattern):
    return [[c.strip() for c in line.strip("|").split("|")]
            for line in TASKS.splitlines() if re.match(pattern, line)]


waves = rows(r"^\| S\d+ ")
check([w[0].split()[0] for w in waves] == [f"S{i}" for i in range(1, 10)], "S1–S9")
check([w[1] for w in waves] == [f"S{i}" for i in range(9)], "wave order")
for key, count, filename, col in (("Q", 77, "ai-sdlc", 2), ("V", 29, "ai-sdlc-visual", 3)):
    source = (DOCS / f"requirements/{filename}.md").read_text()
    expected = list(range(1, count + 1))
    ids = re.findall(r"^(?:\| |- )" + key + r"(\d+) ", source, re.M)
    check(list(map(int, ids)) == expected, f"{key} decisions")
    assigned = []
    for wave in waves:
        for token in wave[col].split("、"):
            match = re.fullmatch(fr"{key}(\d+)(?:～{key}(\d+))?", token)
            check(match, token)
            first, last = match.groups()
            assigned.extend(range(int(first), int(last or first) + 1))
    check(sorted(assigned) == expected, f"{key} wave coverage")

seen = {"S0"}
for name, role, deps, result in rows(r"^\| S\d+-"):
    wave = int(name[1:name.index("-")])
    parents = set(deps.split("、"))
    check(name not in seen and parents <= seen and role and result, name)
    if name.endswith("-01"):
        check(parents == ({"S0"} if wave == 1 else {f"S{wave-1}-QA"}), name)
    if name.endswith("-QA"):
        check(parents == {n for n in seen if n.startswith(f"S{wave}-")}, name)
    seen.add(name)
expected_cards = {f"S{i}-{suffix}" for i in range(1, 10)
                  for suffix in ("01", "02", "03", "QA")}
check(seen == expected_cards | {"S0", "S1-04"}, "37 cards")
check([r[0] for r in rows(r"^\| D\d+ ")] == [f"D{i:02}" for i in range(1, 14)], "D01–D13")

files = [ROOT / "SPECS.md", ROOT / "GLOSSARY.md", DOCS / "README.md",
         DOCS / "tracking/roadmap.md", DOCS / "tracking/handoff/current.md"]
files.extend(DOCS.rglob("ai-sdlc*.md"))
files.extend((DOCS / "adr").glob("002[4-8]-*.md"))
for path in files:
    text = path.read_text()
    check(text.count("```") % 2 == 0, path)
    for url in re.findall(r"\]\(([^)]+)\)", text):
        target = url.split("#", 1)[0]
        if target and "://" not in target and not target.startswith("mailto:"):
            check((path.parent / target).exists(), f"{path}: {target}")
print("S0 OK: 77 requirements, 29 visual decisions, 9 waves, 37 cards, 13 cases, local links")
