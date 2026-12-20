#!/usr/bin/env python3
"""Offline smoke test using T24's assembler, committed metadata and synthetic programs."""

import contextlib
import hashlib
import importlib.util
import json
import os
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


def main(sha):
    assert re.fullmatch(r"[0-9a-f]{40}", sha)
    os.umask(0o077)
    work = Path(tempfile.mkdtemp(prefix="airedale-rc-smoke-")).resolve()
    print(f"私人合成現場 {work}", flush=True)
    source = work / "source"
    release = work / "release"
    release.mkdir()
    script = Path(__file__).with_name("rc.mjs").resolve()
    pinned = Path.home() / ".local/share/mise/installs/go/1.27/bin/go"
    go = shutil.which(os.environ.get("GO", str(pinned) if pinned.is_file() else "go"))
    assert go
    env = {
        "PATH": os.environ["PATH"], "HOME": str(Path.home()), "LANG": "C", "LC_ALL": "C",
        "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1", "GIT_OPTIONAL_LOCKS": "0",
        "GIT_ALLOW_PROTOCOL": "", "GIT_NO_LAZY_FETCH": "1", "GIT_TERMINAL_PROMPT": "0",
        "GO": go, "GOENV": "off", "GOTOOLCHAIN": "local", "GOTELEMETRY": "off",
        "GOPROXY": "off", "GOSUMDB": "off", "GOVCS": "*:off",
        "GOOS": "linux", "GOARCH": "arm64", "CGO_ENABLED": "0",
        "GOFLAGS": "-mod=readonly -trimpath -buildvcs=false",
        "NODE_PATH": str(script.parents[2] / "node_modules"),
        "GOCACHE": str(work / "go-cache"), "GOMODCACHE": str(work / "go-mod"),
        "GOTMPDIR": str(work / "tmp"), "GOWORK": str(source / "go.work"),
    }
    for name in ("go-cache", "go-mod", "tmp"):
        (work / name).mkdir()

    def git(*args):
        return subprocess.check_output(["git", "--no-replace-objects", *args], env=env)

    def blob(name):
        return git("cat-file", "blob", f"{sha}:{name}")

    # The real assembler's input and manifest shape are exercised without building
    # product code, contacting Docker, or copying source/worktree private files.
    layout = json.loads(blob("deploy/v1/layout.json"))
    builder_file = work / "build.py"
    write(builder_file, blob("scripts/release/build.py"))
    spec = importlib.util.spec_from_file_location("release_builder", builder_file)
    builder = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(builder)
    write(source / "go.work", blob("go.work"))
    for name in git("ls-tree", "-r", "--name-only", "-z", sha, "--", "services", "runtimes").decode().split("\0"):
        if not re.fullmatch(r"(services|runtimes)/[^/]+/go.mod", name):
            continue
        module = re.search(rb"^module (\S+)", blob(name), re.M)[1]
        content = b"module " + module + b"\n\ngo 1.25.0\n"
        if module == b"collie":
            content += b"\nrequire dbcheck v0.0.0\nreplace dbcheck => ../dbcheck\n"
        write(source / name, content)
    write(source / "services/dbcheck/stub.go", b"package dbcheck\nfunc Check() {}\n")
    for artifact in layout["release"]["artifacts"].values():
        target = source / artifact["source"]
        if artifact["path"].startswith("web/"):
            write(target / "index.html", b"<html>Synthetic RC</html>\n")
            write(target / "assets/synthetic-12345678.js", b"console.log('synthetic');\n")
        elif artifact["path"].startswith("cli/"):
            write(target / "index.js", b"#!/usr/bin/env node\nconsole.log('synthetic');\n")
        else:
            module = target.parent.parent
            command = target.name
            package = "." if artifact["path"].startswith("runtime/") else f"./cmd/{command}"
            if command == "vault":
                package = "./internal/secrets/cmd/vault"
            program = b"package main\nfunc main() {}\n"
            if command == "collie-management":
                program = b'package main\nimport "dbcheck"\nfunc main() { dbcheck.Check() }\n'
            write(module / package / "main.go", program)
            target.parent.mkdir(parents=True, exist_ok=True)
            subprocess.run([go, "build", "-o", str(target), package], cwd=module, env=env, check=True)
    for database in layout["databases"].values():
        for leaf in ("migrations/V1__init.sql", "manifest.json"):
            name = f"{database['sourceDir']}/{leaf}"
            write(source / name, blob(name))
    for name in git("ls-tree", "-r", "--name-only", "-z", sha, "--", "contracts").decode().split("\0"):
        if name:
            write(source / name, blob(name))
    images = {name: image["id"] for name, image in layout["release"]["images"].items()}
    builder.assemble(layout, sha, source, release, go, env, images)
    manifest = release / "manifest.json"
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

    first = invoke("freeze from T24 manifest", "freeze", sha, release, record)
    rc_id = first["rcId"]
    assert rc_id == "sha256:" + sha256(record.read_bytes())
    assert first["manifestSha256"] == sha256(original_manifest)
    dossier = json.loads(record.read_bytes())
    assert dossier["sha"] == sha
    assert dossier["dependencies"]["inputs"]["pnpm-lock.yaml"] == sha256(blob("pnpm-lock.yaml"))
    assert dossier["dependencies"]["pnpm"]["packages"]
    assert dossier["dependencies"]["goBinaries"]["bin/collie-management"]["modules"]["dbcheck"]["workspace"] == "services/dbcheck"
    invoke("independent verify", "verify", sha, release, record, rc_id)
    invoke("deterministic freeze", "freeze", sha, release, second)
    assert record.read_bytes() == second.read_bytes()
    invoke("RC record sensitivity scan", "scan", record)
    invoke("no overwrite", "freeze", sha, release, record, reason="invalid-or-unreadable-input")
    assert "sha256:" + sha256(record.read_bytes()) == rc_id

    for field, value, reason in (
        ("sha", "0" * 40, "manifest-identity-mismatch"),
        ("platform", "linux/amd64", "manifest-identity-mismatch"),
        ("images", {}, "manifest-images-mismatch"),
        ("contractVersions", {}, "contract-versions-mismatch"),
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
    contract = release / "contracts/README.md"
    with changed(contract, contract.read_bytes() + b"\nsynthetic change\n"):
        invoke("rehashed contract file", "freeze", sha, release, work / "rejected.json", reason="artifact-source-mismatch")
    wrong_arch = bytearray(binary.read_bytes())
    wrong_arch[18:20] = (62).to_bytes(2, "little")
    with changed(binary, bytes(wrong_arch)):
        invoke("rehashed wrong ELF", "freeze", sha, release, work / "rejected.json", reason="go-elf-platform-mismatch")
    with changed(binary, (release / "bin/collie-management").read_bytes()):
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
    write(evidence, synthetic_token)
    invoke("evidence credential pattern", "scan", evidence, reason="sensitive-access-token")
    write(evidence, b'{"endpoint":"https://example.invalid/path"}')
    invoke("evidence endpoint", "scan", evidence, reason="sensitive-evidence-url")
    write(evidence, b'{"password":"small"}')
    invoke("evidence credential field", "scan", evidence, reason="sensitive-evidence-assignment")
    write(evidence, b'{"password":"[redacted]"}')
    invoke("evidence redaction marker", "scan", evidence)
    invoke("wrong pinned RC", "verify", sha, release, record, "sha256:" + "0" * 64,
           reason="frozen-rc-id-mismatch")
    assert not (work / "rejected.json").exists()
    invoke("original candidate still matches", "verify", sha, release, record, rc_id)
    print("PASS synthetic RC smoke", flush=True)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: python3 -I -B deploy/release/test_rc.py <full-sha>")
    main(sys.argv[1])
