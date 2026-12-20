#!/usr/bin/env python3
"""Offline V1 evidence inventory. Never execute commands from a report."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[3]
IDS = [f"V{i:02}" for i in range(1, 25)]
UI = [f"local-{browser}-{width}" for browser in ("chromium", "webkit")
      for width in (375, 768, 1280)]
SOURCES = "jira-cloud jira-dc gitlab-com gitlab-self".split()
AI = "chat_completions responses mcp bridge".split()
GROUPS = {
    "ui": UI,
    "sites": ["authorized-" + s for s in SOURCES],
    "ai": ["authorized-" + s for s in AI],
    "profiles": ["local-" + s for s in ("airedale", "collie", "dmz", "all")],
}
FIELDS = "owner setup operation positive negative regression reason authorization evidence_sha256".split()


def require(ok, message):
    if not ok:
        raise ValueError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def unique(pairs):
    obj = dict(pairs)
    require(len(obj) == len(pairs), "JSON 重複鍵")
    return obj


def catalog():
    specs = {}
    for path in ("docs/tracking/acceptance-matrix.md", "docs/testing/README.md"):
        rows = {}
        for line in (ROOT / path).read_text().splitlines():
            if re.match(r"^\| V\d\d ", line):
                key, a, b, c = map(str.strip, line.strip("|").split("|"))
                require(key not in rows and a and b and c, key)
                rows[key] = (a, b, c)
        require(list(rows) == IDS, path)
        if not specs:
            specs = rows
            continue
        for key, (groups, command, regression) in rows.items():
            lanes = [lane for g in groups.split() for lane in GROUPS.get(g, [g])]
            require(len(set(lanes)) == len(lanes) and all(
                re.fullmatch(r"(local|synthetic|authorized|contract)(-[a-z0-9_]+)*", lane)
                for lane in lanes), key)
            task, expected, proof = specs[key]
            specs[key] = dict(task=task, expected=expected, proof=proof,
                              command=command, regression=regression, lanes=lanes)
    return specs


def identity(sha):
    def git(*args):
        return subprocess.check_output(["git", "--no-optional-locks", *args],
                                       cwd=ROOT, text=True).strip()
    require(re.fullmatch("[0-9a-f]{40}", sha) and sha == git("rev-parse", "HEAD"),
            "指定完整 SHA 必須等於 HEAD")
    require(not git("status", "--porcelain", "--untracked-files=all"), "需乾淨工作樹")
    release = ROOT / "dist/v1" / sha / "linux-arm64"
    require(not (release / "manifest.json").is_symlink(), "清單不可為連結")
    raw = (release / "manifest.json").read_bytes()
    m = json.loads(raw, object_pairs_hook=unique)
    require(m["sha"] == sha and m["platform"] == "linux/arm64" and
            all(m[k] for k in ("contractVersions", "images", "files")), "發行版本或清單不符")
    observed = {}
    for path in release.rglob("*"):
        require(not path.is_symlink(), "發行包不可含連結")
        if path.is_dir() or path == release / "manifest.json":
            continue
        require(path.is_file(), "非一般發行檔")
        h = hashlib.sha256()
        with path.open("rb") as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                h.update(chunk)
        observed[path.relative_to(release).as_posix()] = h.hexdigest()
    require(observed == m["files"], "發行檔案集合或摘要不符")
    return dict(sha=sha, manifest=digest(raw), contracts=m["contractVersions"])


def template(rc):
    cases = {}
    plan = catalog()
    for key, spec in plan.items():
        for lane in spec["lanes"]:
            name = key + "." + lane
            cases[name] = dict(sha=rc["sha"], manifest=rc["manifest"], case=name,
                               status="BLOCKED", **dict.fromkeys(FIELDS, ""))
            cases[name]["reason"] = "尚缺同版證據"
    return dict(rc=rc, plan=plan, cases=cases)


def inspect(folder, name, row, blank):
    require(row.keys() == blank.keys() and all(isinstance(v, str) for v in row.values())
            and all(row[k] == blank[k] for k in ("case", "sha", "manifest")), name)
    state = row["status"]
    require(state in ("PASS", "FAIL", "SKIP", "BLOCKED"), name)
    if state in ("SKIP", "BLOCKED"):
        require(row["reason"].strip(), name + " 缺原因")
        return state
    required = FIELDS[:6] + (["authorization"] if ".authorized-" in name else [])
    require(all(row[k].strip() for k in required), name + " 缺觀察或授權編號")
    require(bool(row["reason"].strip()) == (state == "FAIL"), name + " 原因與狀態不符")
    file = folder / (name + ".md")
    require(not file.is_symlink() and file.is_file(), name + " 缺證據")
    data = file.read_bytes()
    header = f'{name} {row["sha"]} {row["manifest"]}'
    first, _, body = data.partition(b"\n")
    require(first == header.encode() and body.strip() and digest(data) == row["evidence_sha256"],
            name + " 證據識別或摘要不符")
    return state


def check(folder, report, expected):
    require(report.keys() == expected.keys() and report["rc"] == expected["rc"]
            and report["plan"] == expected["plan"]
            and report["cases"].keys() == expected["cases"].keys(), "版本、矩陣或項目不符")
    summary = {}
    for key in IDS:
        states = {}
        for lane in expected["plan"][key]["lanes"]:
            name = key + "." + lane
            try:
                states[lane] = inspect(folder, name, report["cases"][name], expected["cases"][name])
            except (ValueError, OSError, AttributeError) as error:
                print(name, "BLOCKED", error, file=sys.stderr)
                states[lane] = "BLOCKED"
        if key in ("V23", "V24") and set(summary.values()) != {"PASS"}:
            states["前置"] = "BLOCKED"
        summary[key] = next(s for s in ("FAIL", "BLOCKED", "SKIP", "PASS") if s in states.values())
        print(key, summary[key], *(f"{k}={v}" for k, v in states.items()))
    if "FAIL" in summary.values():
        return 1
    return 0 if set(summary.values()) == {"PASS"} else 2


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["plan", "init", "check"])
    parser.add_argument("sha", nargs="?")
    parser.add_argument("folder", nargs="?", type=Path)
    args = parser.parse_args()
    if args.action == "plan":
        print(json.dumps(catalog(), ensure_ascii=False, indent=2))
        return 0
    if not args.sha or not args.folder:
        parser.error("需提供 SHA 與私人目錄")
    expected = template(identity(args.sha))
    index = args.folder / "index.json"
    if args.action == "init":
        args.folder.mkdir(mode=0o700)
        with index.open("x") as out:
            json.dump(expected, out, ensure_ascii=False, indent=2)
        return 0
    report = json.loads(index.read_text(), object_pairs_hook=unique)
    print("僅核對證據索引，須另由獨立 QA 複驗及 PM 決議")
    return check(args.folder, report, expected)


if __name__ == "__main__":
    os.umask(0o077)
    try:
        sys.exit(main())
    except (ValueError, OSError, KeyError, TypeError, AttributeError, subprocess.CalledProcessError) as error:
        print("BLOCKED", error, file=sys.stderr)
        sys.exit(2)
