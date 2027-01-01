#!/usr/bin/env python3
"""Assemble the complete V1 release from a single committed source tree."""

import argparse
import contextlib
import hashlib
import json
import os
from pathlib import Path
import re
import runpy
import shutil
import sqlite3
import stat
import subprocess
import sys
import tarfile
import tempfile
import zlib


class BuildError(Exception):
    pass


def require(condition, message):
    if not condition:
        raise BuildError(message)


def output(args, cwd, env):
    return subprocess.check_output(args, cwd=cwd, env=env, text=True,
                                   stderr=subprocess.PIPE).strip()


def logged(args, cwd, env, log, label):
    print(label, file=sys.stderr, flush=True)
    with log.open("ab") as stream:
        stream.write(f"\n{label}\n".encode())
        stream.flush()
        result = subprocess.run(args, cwd=cwd, env=env, stdout=stream,
                                stderr=subprocess.STDOUT)
    require(result.returncode == 0, f"{label} 失敗（{result.returncode}）")


def relative(value):
    path = Path(value)
    require(str(path) in (value, value.removesuffix('/')), f'路徑未正規化：{value}')
    require(not path.is_absolute() and path.parts and ".." not in path.parts,
            f"無效的發行相對路徑：{value}")
    return path


def regular_files(directory):
    require(directory.is_dir() and not directory.is_symlink(), f"缺少目錄：{directory}")
    files = []
    for path in sorted(directory.rglob("*")):
        require(not path.is_symlink() and (path.is_dir() or path.is_file()),
                f"發行檔案必須為一般檔案或目錄：{path}")
        if path.is_file():
            files.append(path)
    return files


def copy_file(source, destination, mode=0o644):
    require(source.is_file() and not source.is_symlink(), f"缺少必要檔案：{source}")
    require(not os.path.lexists(destination), f"發行路徑重複：{destination}")
    destination.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(source, destination)
    destination.chmod(mode)


def copy_tree(source, destination):
    files = regular_files(source)
    require(files, f"缺少發行檔案：{source}")
    for path in files:
        copy_file(path, destination / path.relative_to(source))


def sha256(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def seed(name):
    key = "AIREDALE_V1_" + name
    value = os.environ.get(key)
    require(value and Path(value).is_absolute(), f"需指定離線快取絕對路徑 {key}")
    path = Path(value).resolve(strict=True)
    require(path.is_dir() and path.is_relative_to(Path.home() / "workspace"), f"快取超出工作區：{path}")
    return path


def seed_pnpm(work):
    # pnpm 12 uses a SQLite store index, CAS files and two metadata caches.
    # Seed only the cache data, so each build performs its own policy checks.
    store_seed = seed("PNPM_STORE")
    cache_seed = seed("PNPM_CACHE")
    if store_seed.name != "v11":
        store_seed /= "v11"
    if cache_seed.name != "v12":
        cache_seed /= "v12"

    store = work / "pnpm-store"
    cache = work / "pnpm-cache"
    print("準備私人 pnpm store 與 metadata", file=sys.stderr, flush=True)
    for name in ("metadata", "metadata-full"):
        shutil.copytree(cache_seed / name, cache / "v12" / name)
    shutil.copytree(store_seed / "files", store / "v11/files")
    # The source index is opened immutable/read-only. Never copy store links,
    # project registrations, auth settings or lockfile-verified.jsonl.
    index = store_seed / "index.db"
    require(index.is_file(), f"缺少 pnpm store index：{index}")
    with contextlib.closing(sqlite3.connect(index.resolve().as_uri() + "?mode=ro&immutable=1", uri=True)) as original:
        with contextlib.closing(sqlite3.connect(store / "v11/index.db")) as private:
            original.backup(private)
    return store, cache


def image_ids(layout, work, env):
    # Read only the selected local Docker daemon, with an empty client config.
    endpoint = output(["docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}"],
                      work, dict(env, HOME=str(Path.home())))
    require(endpoint.startswith("unix:///") and stat.S_ISSOCK(Path(endpoint[7:]).stat().st_mode),
            "僅支援本機 Docker Unix socket")
    config = work / "docker-config"
    config.mkdir()
    (config / "config.json").write_text("{}\n")
    result = {}
    for name, image in layout["release"]["images"].items():
        observed = output([
            "docker", "--config", str(config), "--host", endpoint, "image", "inspect",
            "--format", "{{.Id}} {{.Os}}/{{.Architecture}}", image["ref"],
        ], work, env)
        require(re.fullmatch(r"sha256:[0-9a-f]{64}", image["id"])
                and observed == f'{image["id"]} {layout["release"]["platform"]}',
                f"本機映像 ID 或平台不符：{name}")
        result[name] = image["id"]
    return result


def contract_versions(stage, source, env):
    version = output(["node", "-e", """
const spec = require('yaml').parse(require('node:fs').readFileSync(process.argv[1], 'utf8'));
console.log(JSON.stringify(spec.info?.version));
""", str(stage / CONTRACT)], source, env)
    require(version == json.dumps(CONTRACT_VERSION), "OpenAPI 版本不符")
    return {CONTRACT: CONTRACT_VERSION}


def required(path):
    require(path.is_file() and not path.is_symlink() and path.stat().st_size,
            f"缺少必要檔案或內容：{path}")
    return path


def database_inputs(source, databases):
    for name, module in (("airedale", "airedale"), ("receiver", "webhook-receiver")):
        db = databases[name]
        folder = f"services/{module}/db"
        require(relative(db["sourceDir"]) == Path(folder) and relative(db["releaseDir"]) == Path("db", name),
                f"{name} 資料庫路徑不符")
        migration = required(source / folder / "migrations/V1__init.sql")
        require(regular_files(migration.parent) == [migration], f"{name} 僅准單一 Flyway V1")
        manifest = required(source / folder / "manifest.json")
        fingerprint = json.loads(manifest.read_text())
        # Flyway checks the UTF-8 lines without BOM or line separators.
        sql = migration.read_text(encoding="utf-8-sig").replace("\n", "")
        crc = zlib.crc32(sql.encode())
        checksum = crc if crc < 2**31 else crc - 2**32
        require(fingerprint["database"] == name and re.fullmatch(r"[0-9a-f]{64}", fingerprint["sha256"])
                and fingerprint["flywayV1Checksum"] == checksum, f"{name} 指紋或 Flyway 校驗值不符")
        yield migration, Path(db["releaseDir"]) / "migrations/V1__init.sql"
        yield manifest, Path(db["releaseDir"]) / "manifest.json"


def check_binary(go, origin, source, env, package):
    details = output([go, "version", "-m", str(required(origin))], source, env).splitlines()
    require(details and details[0].endswith(" go1.27.5") and f"\tpath\t{package}" in details,
            f"Go 入口或版本不符：{origin.name}")
    for setting in ("GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0"):
        require(f"\tbuild\t{setting}" in details, f"Go 產物平台不符：{origin.name}")


def snapshot(repo, sha, work, env):
    require(re.fullmatch("[0-9a-f]{40}", sha), "請指定完整 40 位 commit SHA")
    require(output(["git", "cat-file", "-t", sha], repo, env) == "commit", "SHA 必須指向 commit")
    archive = work / "source.tar"
    source = work / "source"
    source.mkdir()
    with archive.open("xb") as stream:
        subprocess.run(["git", "archive", "--format=tar", sha], cwd=repo, env=env,
                       stdout=stream, check=True)
    with tarfile.open(archive) as tree:
        require(tree.pax_headers.get("comment") == sha, "Git 快照 SHA 不符")
        require(all(item.isfile() or item.isdir() for item in tree), "原始碼快照禁止連結或特殊檔案")
        tree.extractall(source, filter="data")
    return source


def environment(work):
    return dict(
        PATH=os.environ.get("PATH", os.defpath), HOME=str(work),
        LANG="C", LC_ALL="C", TZ="UTC", CI="true",
        GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1", GIT_NO_REPLACE_OBJECTS="1",
        GIT_NO_LAZY_FETCH="1", GIT_TERMINAL_PROMPT="0", COREPACK_ENABLE_NETWORK="0",
        XDG_CONFIG_HOME=str(work / "config"), XDG_STATE_HOME=str(work / "state"),
        XDG_DATA_HOME=str(work / "data"), XDG_CACHE_HOME=str(work / "cache"),
        PNPM_HOME=str(work / "pnpm-home"), TMPDIR=str(work),
        pnpm_config_offline="true", pnpm_config_frozen_lockfile="true",
        npm_config_cache=str(work / "npm-cache"), npm_config_offline="true",
        GOENV="off", GOTOOLCHAIN="local", GOTELEMETRY="off", GOPROXY="off", GOVCS="*:off",
        GOSUMDB="off", GOFLAGS="-mod=readonly -trimpath -buildvcs=false",
        GOOS="linux", GOARCH="arm64", CGO_ENABLED="0", GOCACHE=str(work / "go-cache"),
        GOTMPDIR=str(work), GOMODCACHE=str(work / "go-mod"),
    )


COMMANDS = {
    "airedale-api": "services/airedale/cmd/airedale",
    "airedale-worker": "services/airedale/cmd/airedale-worker",
    "airedale-admin": "services/airedale/cmd/airedale-admin",
    "dbcheck": "services/dbcheck/cmd/dbcheck",
    "receiver": "services/webhook-receiver/cmd/receiver",
    "agent-bridge": "runtimes/agent-bridge",
    "repair-runner": "runtimes/repair-runner",
}
MODULES = {"services/airedale", "services/dbcheck", "services/webhook-receiver",
           "runtimes/agent-bridge", "runtimes/agent-runtime", "runtimes/repair-runner"}
CONTRACT = "contracts/unified/openapi.yaml"
CONTRACT_VERSION = "2.0.0"


def build_inputs(release, source):
    work = required(source / "go.work").read_text()
    modules = re.findall(r"^\s*\./(\S+)\s*$", work, re.M)
    require(sorted(modules) == sorted(MODULES) and "toolchain go1.27.5" in work.splitlines()
            and not re.search(r"^\s*(use\s+[^\s(]|replace\b)", work, re.M), "Go workspace 不符")
    paths = ["go.work", "go.work.sum", "pnpm-lock.yaml"]
    for module in sorted(MODULES):
        paths.append(module + "/go.mod")
        if (source / module / "go.sum").exists() or module.startswith("services/"):
            paths.append(module + "/go.sum")
    sums = required(source / "services/airedale/go.sum").read_text().splitlines()
    manifest = {line.strip() for line in required(source / "services/airedale/go.mod").read_text().splitlines()}
    for module, pin in release["aiModules"].items():
        require(f'{module} {pin["version"]}' in manifest,
                f"SDK 版本不符：{module}")
        require(f'{module} {pin["version"]} {pin["sum"]}' in sums, f"SDK 摘要不符：{module}")
    return {"aiModules": release["aiModules"],
            "sha256": {path: sha256(required(source / path)) for path in paths},
            "workers": {name: release["artifacts"][name]["path"] for name in release["aiWorkers"]}}


def check_compose(layout, source):
    path = source / relative(layout["entrypoints"]["compose"])
    services = json.loads(required(path).read_text())["services"]
    require(set(services) == set(layout["services"]), "Compose 服務不符")
    release = layout["release"]
    for name in ("airedale-api", "airedale-worker", "receiver"):
        spec = layout["services"][name]
        database = "receiver" if name == "receiver" else "airedale"
        folder = layout["databases"][spec["database"]]["releaseDir"]
        mount = Path(release["runtimeRoot"]) / folder / "manifest.json"
        require(mount == Path("/opt/v1/db", database, "manifest.json"), f"資料庫指紋路徑不符：{name}")
        command = "command" if name == "receiver" else "entrypoint"
        binary = release["artifacts"][spec["artifact"]]["path"]
        require(services[name][command] == [f'{release["runtimeRoot"]}/{binary}'], f"啟動命令不符：{name}")
        if name != "airedale-worker":
            test = services[name]["healthcheck"]["test"]
            port = spec["ports"]["https"]["port"]
            require(len(test) == 2 and test[0] == "CMD-SHELL" and "--cacert /run/v1/tls/ca.crt" in test[1]
                    and f"https://{name}:{port}/readyz" in test[1], f"HTTPS 健康檢查不符：{name}")


def validate_source(layout, source, *, clean=True):
    release = layout["release"]
    require(layout["layoutVersion"] == 2 and release["platform"] == "linux/arm64"
            and set(layout["databases"]) == {"airedale", "receiver"}
            and set(release["artifacts"]) == set(COMMANDS) | {"airedale-web", "airedale-cli"}
            and release["contractFiles"] == [CONTRACT], "非單站 V1 發行清單")
    check_compose(layout, source)
    package = json.loads(required(source / "package.json").read_text())
    require(package["engines"]["node"] == "26.15.x" and package["packageManager"] == "pnpm@12.31.0"
            and release["toolchain"] == {"node": "26.15.x", "pnpm": "12.31.0", "go": "1.27.5"},
            "建置工具鏈不符")
    require(re.search(rf"^info:\n(?:  .*\n)*?  version: {re.escape(CONTRACT_VERSION)}$",
                      required(source / CONTRACT).read_text(), re.M),
            "OpenAPI 版本不符")
    files = [*layout["entrypoints"].values(), "deploy/v1/layout.json", "deploy/v1/render.py",
             "Makefile", "scripts/build/check-sdk.mjs", "pnpm-workspace.yaml", "package.json", CONTRACT]
    for directory in COMMANDS.values():
        main = f"{directory}/main.go"
        text = required(source / main).read_text()
        require("package main" in text.splitlines() and re.search(r"^func main\(\) \{", text, re.M),
                f"缺少 main 命令：{main}")
        files.append(main)
    files.extend(["apps/airedale-web/index.html", "apps/airedale-web/public/theme.js"])
    for app in ("airedale-web", "airedale-cli"):
        files.extend([f"apps/{app}/package.json", f"apps/{app}/src/index.ts"])
    if clean:
        for artifact in release["artifacts"].values():
            require(not os.path.lexists(source / relative(artifact["source"])), "快照含既有產物")
    settings = {path: sha256(required(source / relative(path))) for path in files}
    settings.update({str(p.relative_to(source)): sha256(p) for p, _ in database_inputs(source, layout["databases"])})
    return build_inputs(release, source), settings


def check_commands(release, source, go, env):
    for name, directory in COMMANDS.items():
        binary = source / relative(release["artifacts"][name]["source"])
        check_binary(go, binary, source, env, directory.split("/", 1)[1])


def assemble(layout, sha, source, stage, go, env, images, inputs):
    release = layout["release"]
    check_commands(release, source, go, env)
    for name, artifact in release["artifacts"].items():
        origin = source / relative(artifact["source"])
        destination = stage / relative(artifact["path"])
        if name == "airedale-web":
            required(origin / "index.html")
            require(sha256(required(origin / "theme.js")) == sha256(required(origin.parent / "public/theme.js")),
                    "Web theme.js 與來源不符")
            copy_tree(origin, destination)
        elif name == "airedale-cli":
            require(regular_files(origin) == [origin / "index.js"], "CLI 產物不符白名單")
            copy_file(required(origin / "index.js"), destination / "index.js", 0o755)
        else:
            copy_file(origin, destination, 0o755)
    for path, destination in database_inputs(source, layout["databases"]):
        copy_file(path, stage / destination)
    copy_file(source / CONTRACT, stage / CONTRACT)
    inventory = stage / relative(release["buildInputs"])
    with inventory.open("x") as stream:
        json.dump({"sha": sha, **inputs}, stream, indent=2, sort_keys=True)
        stream.write("\n")
    inventory.chmod(0o644)
    manifest = {
        "layoutVersion": layout["layoutVersion"],
        "sha": sha,
        "platform": release["platform"],
        "files": {path.relative_to(stage).as_posix(): sha256(path) for path in regular_files(stage)},
        "images": images,
        "contractVersions": contract_versions(stage, source, env),
    }
    require(set(manifest) == set(release["manifestFields"]), "manifest 欄位不符合 layout")
    path = stage / relative(release["manifest"])
    with path.open("x") as stream:
        json.dump(manifest, stream, ensure_ascii=False, indent=2, sort_keys=True)
        stream.write("\n")
    path.chmod(0o644)
    # The release has no secrets. Runtime containers need traverse/read access.
    for directory in stage.rglob("*"):
        if directory.is_dir():
            directory.chmod(0o755)
    stage.chmod(0o755)


def compile_targets(source, work, env, layout, cross_only):
    pinned_go = Path.home() / ".local/share/mise/installs/go/1.27/bin/go"
    go = shutil.which(os.environ.get("GO", str(pinned_go) if pinned_go.is_file() else "go"))
    if go:
        go = str(Path(go).resolve())
    require(go and output([go, "version"], work, env).split()[2] == "go1.27.5", "需 Go 1.27.5")
    proxy = seed("GO_MODCACHE") / "cache/download"
    require(proxy.is_dir(), f"缺少 Go 離線模組快取：{proxy}")
    env.update(GO=go, GOPROXY=proxy.resolve().as_uri(), GOWORK=str(source / "go.work"))
    artifacts = layout["release"]["artifacts"]
    log = work / "build.log"
    if not cross_only:
        require(re.fullmatch(r"v26\.15\.\d+", output(["node", "--version"], work, env)), "需 Node 26.15.x")
        require(output(["pnpm", "--version"], work, env) == "12.31.0", "需 pnpm 12.31.0")
        store, cache = seed_pnpm(work)
        env.update(pnpm_config_store_dir=str(store), pnpm_config_cache_dir=str(cache))
        logged(["pnpm", "install", "--offline", "--frozen-lockfile"], source, env, log, "離線安裝 workspace")
        logged(["node", "scripts/build/check-sdk.mjs"], source, env, log, "驗證 SDK")
    targets = [artifacts[name]["target"] for name in (COMMANDS if cross_only else artifacts)]
    logged(["make", f"GO={go}", *targets], source, env, log, "交叉編譯 Linux arm64")
    if not cross_only:
        logged(["node", "scripts/build/check-sdk.mjs"], source, env, log, "複核 SDK")
    return go


def build(repo, sha, work, check_only, cross_only):
    env = environment(work)
    require(Path(output(["git", "rev-parse", "--show-toplevel"], repo, env)).resolve() == repo,
            "請從儲存庫根目錄執行")
    source = snapshot(repo, sha, work, env)
    for name in ("layout.py", "build.py", "build.sh"):
        path = Path("scripts/release") / name
        require(sha256(required(source / path)) == sha256(required(Path(__file__).with_name(name))),
                f"執行腳本與指定提交不符：{name}")
    verifier = runpy.run_path(str(source / "scripts/release/layout.py"))
    layout = verifier["load_layout"](source)
    inputs, settings = validate_source(layout, source)
    targets = [a["target"] for a in layout["release"]["artifacts"].values()]
    output(["make", "-n", *targets], source, env)
    if check_only:
        print(json.dumps(dict(sha=sha, **inputs, settings=settings), sort_keys=True))
        return
    final = repo / "dist/v1" / sha / "linux-arm64"
    if not cross_only:
        require(not os.path.lexists(final), f"拒絕覆寫：{final}")
        images = image_ids(layout, work, env)
    go = compile_targets(source, work, env, layout, cross_only)
    require((inputs, settings) == validate_source(layout, source, clean=False), "建置期間輸入已變更")
    if cross_only:
        check_commands(layout["release"], source, go, env)
        binaries = {name: sha256(source / layout["release"]["artifacts"][name]["source"])
                    for name in COMMANDS}
        print(json.dumps({"sha": sha, "platform": "linux/arm64", "sha256": binaries}, sort_keys=True))
        return
    stage = work / sha / "linux-arm64"
    stage.mkdir(parents=True)
    assemble(layout, sha, source, stage, go, env, images, inputs)
    manifest = verifier["verify_release"](stage, layout)
    require(manifest["sha"] == sha and manifest["images"] == images, "發行包來源或映像不符")
    digest = sha256(stage / "manifest.json")
    for directory in (repo / "dist", repo / "dist/v1", final.parent):
        require(not directory.is_symlink(), f"拒絕發行目錄的符號連結：{directory}")
        directory.mkdir(exist_ok=True)
    require(not os.path.lexists(final), f"拒絕覆寫：{final}")
    stage.rename(final)
    print(f"manifest.json SHA-256 {digest}", file=sys.stderr)
    print(final)


def main():
    parser = argparse.ArgumentParser(allow_abbrev=False)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--check-inputs", action="store_true", help="只驗提交與靜態輸入")
    mode.add_argument("--cross-compile", action="store_true", help="只交叉編譯並核對 Go 入口")
    parser.add_argument("sha")
    args = parser.parse_args()
    os.umask(0o077)
    try:
        repo = Path.cwd().resolve()
        local = repo / "local"
        require(repo.is_relative_to(Path.home() / "workspace") and not local.is_symlink(), "請使用工作區內的 local/")
        local.mkdir(exist_ok=True)
        with tempfile.TemporaryDirectory(dir=local, prefix="v1-build-") as tmp:
            build(repo, args.sha, Path(tmp), args.check_inputs, args.cross_compile)
    except (BuildError, OSError, ValueError, KeyError, TypeError, IndexError, tarfile.TarError,
            sqlite3.Error, subprocess.CalledProcessError) as error:
        print(f"建置停止：{error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
