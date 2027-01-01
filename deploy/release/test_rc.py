#!/usr/bin/env python3
"""Offline RC smoke test with committed metadata and synthetic programs."""

import contextlib
import hashlib
import json
import os
import pwd
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def write(file, data):
    file.parent.mkdir(parents=True, exist_ok=True)
    file.write_bytes(data)


def smoke(sha, work):
    assert re.fullmatch(r"[0-9a-f]{40}", sha)
    os.umask(0o077)
    source = work / "source"
    release = work / "release"
    release.mkdir()
    script = Path(__file__).with_name("rc.mjs").resolve()
    go = shutil.which(os.environ.get("GO", "go"))
    assert go
    env = {
        "PATH": os.environ["PATH"], "HOME": str(work), "TMPDIR": str(work / "tmp"), "LANG": "C", "LC_ALL": "C",
        "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1", "GIT_OPTIONAL_LOCKS": "0",
        "GIT_ALLOW_PROTOCOL": "", "GIT_NO_LAZY_FETCH": "1", "GIT_TERMINAL_PROMPT": "0",
        "GO": go, "GOENV": "off", "GOTOOLCHAIN": "local", "GOTELEMETRY": "off",
        "GOPROXY": "off", "GOSUMDB": "off", "GOVCS": "*:off",
        "GOOS": "linux", "GOARCH": "arm64", "CGO_ENABLED": "0",
        "GOFLAGS": "-mod=readonly -trimpath -buildvcs=false",
        "NODE_PATH": os.environ.get("NODE_PATH", str(script.parents[2] / "node_modules")),
        "GOCACHE": str(work / "go-cache"), "GOMODCACHE": str(work / "go-mod"),
        "GOTMPDIR": str(work / "tmp"), "GOWORK": str(source / "go.work"),
    }
    for name in ("go-cache", "go-mod", "tmp"):
        (work / name).mkdir()

    def git(*args):
        return subprocess.check_output(["git", "--no-replace-objects", *args], env=env)

    def blob(name):
        return git("cat-file", "blob", f"{sha}:{name}")

    layout = json.loads(blob("deploy/v1/layout.json"))
    if layout["layoutVersion"] != 2:
        result = subprocess.run(["node", script, "freeze", sha, release, work / "rc.json"],
                                env=env, capture_output=True, text=True)
        assert result.returncode == 1 and not result.stdout and not (work / "rc.json").exists()
        assert json.loads(result.stderr)["reason"] == "unsupported-release-layout"
        raise SystemExit("PASS legacy layout rejected. Unified smoke requires a layout v2 commit.")
    spec = layout["release"]
    for artifact in spec["artifacts"].values():
        assert re.fullmatch(r"(apps|services|runtimes)/[a-z-]+/dist/[a-z-]*", artifact["source"])
        assert re.fullmatch(r"(web|cli|bin|ops|runtime)/[a-z-]+/?", artifact["path"])
    for database in layout["databases"].values():
        assert database["releaseDir"] in ("db/airedale", "db/receiver")
    # Assemble an independent synthetic fixture. Never run candidate scripts or services.
    evidence = {"sha": sha, "aiModules": spec["aiModules"],
                "workers": {key: spec["artifacts"][key]["path"] for key in spec["aiWorkers"]},
                "sha256": {name: sha256(blob(name)) for name in ("go.work", "go.work.sum", "pnpm-lock.yaml")}}
    write(source / "go.work", blob("go.work"))
    for directory in re.findall(r"^\s*\./(\S+)", blob("go.work").decode(), re.M):
        assert re.fullmatch(r"(services|runtimes)/[a-z-]+", directory)
        name = f"{directory}/go.mod"
        evidence["sha256"][name] = sha256(blob(name))
        if name.startswith("services/"):
            sums = name.replace("go.mod", "go.sum")
            evidence["sha256"][sums] = sha256(blob(sums))
        module = re.search(rb"^module (\S+)", blob(name), re.M)[1]
        content = b"module " + module + b"\n\ngo 1.25.0\n"
        if module == b"airedale":
            content += b"\nrequire dbcheck v0.0.0\nreplace dbcheck => ../dbcheck\n"
        write(source / name, content)
    write(source / "services/dbcheck/stub.go", b"package dbcheck\nfunc Check() {}\n")
    for artifact in layout["release"]["artifacts"].values():
        target = source / artifact["source"]
        if artifact["path"].startswith("web/"):
            write(target / "index.html", b"<html>Synthetic RC</html>\n")
            write(target / "theme.js", blob("apps/airedale-web/public/theme.js"))
            write(target / "assets/synthetic-12345678.js", b"console.log('synthetic');\n")
        elif artifact["path"].startswith("cli/"):
            write(target / "index.js", b"#!/usr/bin/env node\nconsole.log('synthetic');\n")
        else:
            module = target.parent.parent
            command = target.name
            package = "." if artifact["path"].startswith("runtime/") else f"./cmd/{command}"
            program = b"package main\nfunc main() {}\n"
            if command == "airedale-worker":
                program = b'package main\nimport "dbcheck"\nfunc main() { dbcheck.Check() }\n'
            write(module / package / "main.go", program)
            target.parent.mkdir(parents=True, exist_ok=True)
            subprocess.run([go, "build", "-o", str(target), package], cwd=module, env=env, check=True)
        destination = release / artifact["path"]
        if target.is_dir():
            shutil.copytree(target, destination)
        else:
            write(destination, target.read_bytes())
    for database in layout["databases"].values():
        leaves = ["migrations/V1__init.sql", "manifest.json"]
        if "flywayV2Checksum" in json.loads(blob(f"{database['sourceDir']}/manifest.json")):
            leaves.extend(["migrations/V2__duke.sql", "manifest-v1.json"])
        for leaf in leaves:
            write(release / database["releaseDir"] / leaf, blob(f"{database['sourceDir']}/{leaf}"))
    contract = "contracts/unified/openapi.yaml"
    write(release / contract, blob(contract))
    inputs = release / "ops/build-inputs.json"
    write(inputs, json.dumps(evidence).encode())
    files = {}
    for file in release.rglob("*"):
        if file.is_file():
            name = file.relative_to(release).as_posix()
            file.chmod(0o644 if name.startswith(("web/", "db/", "contracts/")) or file == inputs else 0o755)
            files[name] = sha256(file.read_bytes())
    manifest = release / "manifest.json"
    write(manifest, json.dumps({
        "layoutVersion": 2, "sha": sha, "platform": "linux/arm64", "files": files,
        "images": {key: image["id"] for key, image in spec["images"].items()},
        "contractVersions": {contract: "2.0.0"},
    }).encode())
    manifest.chmod(0o644)
    original_manifest = manifest.read_bytes()
    record = work / "rc.json"
    second = work / "rc-second.json"
    web_asset = release / "web/airedale/assets/synthetic-12345678.js"
    db_file = release / "db/airedale/migrations/V1__init.sql"
    binary = release / "bin/airedale"

    def invoke(label, *args, reason=None):
        result = subprocess.run(["node", str(script), *map(str, args)], env=env,
                                capture_output=True, text=True)
        expected_exit = 1 if reason else 0
        assert result.returncode == expected_exit, (label, result.returncode, result.stderr)
        outcome = json.loads(result.stderr if reason else result.stdout)
        if reason:
            assert outcome == {"result": "rejected", "reason": reason}, (label, outcome)
            assert not result.stdout
        else:
            assert not result.stderr
        print(f"PASS {label}", flush=True)
        return outcome

    @contextlib.contextmanager
    def manifest_edit(edit):
        data = json.loads(original_manifest)
        edit(data)
        manifest.write_text(json.dumps(data))
        try:
            yield
        finally:
            manifest.write_bytes(original_manifest)

    @contextlib.contextmanager
    def changed(file, data, rehash=True):
        old = file.read_bytes()
        file.write_bytes(data)
        try:
            if rehash:
                with manifest_edit(lambda m: m["files"].update({file.relative_to(release).as_posix(): sha256(data)})):
                    yield
            else:
                yield
        finally:
            file.write_bytes(old)

    first = invoke("freeze synthetic unified manifest", "freeze", sha, release, record)
    rc_id = first["rcId"]
    assert rc_id == "sha256:" + sha256(record.read_bytes())
    assert first["manifestSha256"] == sha256(original_manifest)
    dossier = json.loads(record.read_bytes())
    assert dossier["sha"] == sha
    assert dossier["dependencies"]["inputs"]["pnpm-lock.yaml"] == sha256(blob("pnpm-lock.yaml"))
    assert dossier["dependencies"]["pnpm"]["packages"]
    assert dossier["dependencies"]["goBinaries"]["bin/airedale-worker"]["modules"]["dbcheck"]["workspace"] == "services/dbcheck"
    invoke("independent verify", "verify", sha, release, record, rc_id)
    invoke("deterministic freeze", "freeze", sha, release, second)
    assert record.read_bytes() == second.read_bytes()
    invoke("RC record sensitivity scan", "scan", record)
    invoke("no overwrite", "freeze", sha, release, record, reason="invalid-or-unreadable-input")
    assert "sha256:" + sha256(record.read_bytes()) == rc_id

    for field, value, reason in (
        ("sha", sha256(original_manifest)[:40], "manifest-identity-mismatch"),
        ("platform", "linux/amd64", "manifest-identity-mismatch"),
        ("images", {}, "manifest-images-mismatch"),
        ("contractVersions", {}, "contract-versions-mismatch"),
        ("contractVersions", {contract: "1.0.0"}, "contract-versions-mismatch"),
        ("contractVersions", {contract: "2.0.0", "extra": "2.0.0"}, "contract-versions-mismatch"),
    ):
        with manifest_edit(lambda m: m.update({field: value})):
            invoke(f"wrong {field}", "freeze", sha, release, work / "rejected.json", reason=reason)
    with changed(manifest, original_manifest.replace(b'{', b'{"sha":"duplicate",', 1), rehash=False):
        invoke("duplicate manifest key", "verify", sha, release, record, rc_id, reason="duplicate-or-invalid-json")
    with changed(web_asset, b"changed\n", rehash=False):
        invoke("changed artifact", "verify", sha, release, record, rc_id, reason="artifact-digest-mismatch")
    with changed(web_asset, b"changed\n"):
        invoke("rehashed artifact", "verify", sha, release, record, rc_id, reason="candidate-rc-mismatch")
    with changed(db_file, db_file.read_bytes() + b"\n-- synthetic change\n"):
        invoke("rehashed database file", "freeze", sha, release, work / "rejected.json", reason="artifact-source-mismatch")
    theme = release / "web/airedale/theme.js"
    with changed(theme, theme.read_bytes() + b"\n// synthetic change\n"):
        invoke("rehashed theme script", "freeze", sha, release, work / "rejected.json", reason="artifact-source-mismatch")
    contract = release / contract
    with changed(contract, contract.read_bytes() + b"\nsynthetic change\n"):
        invoke("rehashed contract file", "freeze", sha, release, work / "rejected.json", reason="artifact-source-mismatch")
    for field, key in (("workers", "airedale-worker"), ("aiModules", "github.com/kywk/rudy"),
                       ("sha256", "services/airedale/go.sum"), ("sha256", "pnpm-lock.yaml")):
        incomplete = json.loads(inputs.read_bytes())
        del incomplete[field][key]
        with changed(inputs, json.dumps(incomplete).encode()):
            invoke(f"missing {key}", "freeze", sha, release, work / "rejected.json", reason="build-inputs-mismatch")
    for name in ("ops/build-inputs.json", "bin/airedale-worker", "db/receiver/manifest.json", "web/airedale/theme.js"):
        original = release / name
        saved = work / "saved"
        original.rename(saved)
        try:
            with manifest_edit(lambda m: m["files"].pop(name)):
                invoke(f"omitted {name}", "freeze", sha, release, work / "rejected.json",
                       reason="artifact-inventory-mismatch")
        finally:
            saved.rename(original)
    alias = release / "bin/collie-worker"
    write(alias, binary.read_bytes())
    alias.chmod(0o755)
    with manifest_edit(lambda m: m["files"].update({"bin/collie-worker": sha256(alias.read_bytes())})):
        invoke("retired alias", "freeze", sha, release, work / "rejected.json", reason="unexpected-artifact")
    alias.unlink()
    wrong_arch = bytearray(binary.read_bytes())
    wrong_arch[18:20] = (62).to_bytes(2, "little")
    with changed(binary, bytes(wrong_arch)):
        invoke("rehashed wrong ELF", "freeze", sha, release, work / "rejected.json", reason="go-elf-platform-mismatch")
    with changed(binary, (release / "bin/airedale-worker").read_bytes()):
        invoke("renamed Go command", "freeze", sha, release, work / "rejected.json", reason="go-command-mismatch")

    extra = release / "web/airedale/assets/unexpected.txt"
    write(extra, b"synthetic\n")
    extra.chmod(0o644)
    try:
        with manifest_edit(lambda m: m["files"].update({extra.relative_to(release).as_posix(): sha256(extra.read_bytes())})):
            invoke("extra rehashed file", "freeze", sha, release, work / "rejected.json", reason="unexpected-artifact")
    finally:
        extra.unlink()
    extra.symlink_to(web_asset)
    try:
        invoke("symlink rejected", "verify", sha, release, record, rc_id, reason="regular-single-link-file-required")
    finally:
        extra.unlink()
    os.link(web_asset, extra)
    try:
        invoke("hardlink rejected", "verify", sha, release, record, rc_id, reason="regular-single-link-file-required")
    finally:
        extra.unlink()
    synthetic_token = ("gh" + "p_" + "a" * 36).encode()
    with changed(web_asset, synthetic_token):
        invoke("release credential pattern", "freeze", sha, release, work / "rejected.json", reason="sensitive-access-token")
    evidence = work / "summary.json"
    write(evidence, b'{"result":"synthetic","count":1}\n')
    invoke("redacted evidence", "scan", evidence)
    write(evidence, b"  \n")
    invoke("empty evidence", "scan", evidence, reason="empty-evidence")
    write(evidence, synthetic_token)
    invoke("evidence credential pattern", "scan", evidence, reason="sensitive-access-token")
    write(evidence, b'{"endpoint":"https://example.invalid/path"}')
    invoke("evidence endpoint", "scan", evidence, reason="sensitive-evidence-url")
    write(evidence, b'{"password":"small"}')
    invoke("evidence credential field", "scan", evidence, reason="sensitive-evidence-assignment")
    write(evidence, b'{"password":"[redacted]"}')
    invoke("evidence redaction marker", "scan", evidence)
    invoke("wrong pinned RC", "verify", sha, release, record, "sha256:" + sha256(original_manifest),
           reason="frozen-rc-id-mismatch")
    assert not (work / "rejected.json").exists()
    invoke("original candidate still matches", "verify", sha, release, record, rc_id)
    print("PASS synthetic RC smoke", flush=True)


if __name__ == "__main__":
    if not __debug__ or len(sys.argv) != 2:
        raise SystemExit("usage: python3 -I -B deploy/release/test_rc.py <full-sha>")
    root = Path.cwd().resolve()
    local = root / "local"
    if not root.is_relative_to(Path(pwd.getpwuid(os.getuid()).pw_dir) / "workspace") or local.is_symlink():
        raise SystemExit("run in a workspace checkout with a private local/ directory")
    local.mkdir(mode=0o700, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="rc-smoke-", dir=local) as tmp:
        smoke(sys.argv[1], Path(tmp))
