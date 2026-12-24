"""Check selected modules and pinned checksums in workspace and standalone builds."""
import json
import os
from pathlib import Path
from subprocess import check_output
import sys

root = Path(__file__).resolve().parents[2]
collie = root / "services/collie"
go = sys.argv[1] if len(sys.argv) > 1 else "go"
pins = json.loads((root / "deploy/v1/layout.json").read_text())["release"]["aiModules"]
if set(pins) != {"github.com/kywk/rudy", "github.com/kywk/corgi/sdks/go"}:
    raise SystemExit("unexpected AI dependencies")
sums = (collie / "go.sum").read_text().splitlines()
for work in ("off", str(root / "go.work")):
    env = dict(os.environ, GOWORK=work)
    for name, pin in pins.items():
        selected = json.loads(check_output([go, "list", "-mod=readonly", "-m", "-json", name],
                                           cwd=collie, env=env))
        if ("Replace" in selected or selected.get("Version") != pin["version"]
                or selected.get("Sum") != pin["sum"]
                or f'{name} {pin["version"]} {pin["sum"]}' not in sums):
            raise SystemExit(f"AI module mismatch: {name}")
print("AI modules verified")
