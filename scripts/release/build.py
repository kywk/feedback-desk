#!/usr/bin/env python3
"""Assemble the complete V1 release from a single committed source tree."""

import contextlib
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import sqlite3
import stat
import subprocess
import sys
import tarfile
import tempfile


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
    require(result.returncode == 0, f"{label} 失敗（{result.returncode}），詳見 {log}")


def relative(value):
    path = Path(value)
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


def seed_pnpm(work):
    # pnpm 12 uses a SQLite store index, CAS files and two metadata caches.
    # Seed only the cache data, so each build performs its own policy checks.
    home = Path.home()
    if sys.platform == "darwin":
        default_data = home / "Library/pnpm"
        default_cache = home / "Library/Caches/pnpm"
    else:
        default_data = Path(os.environ.get("XDG_DATA_HOME", home / ".local/share")) / "pnpm"
        default_cache = home / ".cache/pnpm"
    if os.environ.get("XDG_CACHE_HOME"):
        default_cache = Path(os.environ["XDG_CACHE_HOME"]) / "pnpm"
    store_seed = Path(os.environ.get("AIREDALE_V1_PNPM_STORE",
                                     Path(os.environ.get("PNPM_HOME", default_data)) / "store"))
    cache_seed = Path(os.environ.get("AIREDALE_V1_PNPM_CACHE", default_cache))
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
    endpoint = output(["docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}"], work, env)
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
    paths = regular_files(stage / "contracts")
    specs = [p for p in paths if p.name == "openapi.yaml" or p.name.endswith(".openapi.yaml")]
    require(specs, "缺少 OpenAPI 契約")
    # Parse YAML with the committed workspace dependency, including inline info.
    versions = json.loads(output(["node", "-e", """
const fs = require('node:fs');
const yaml = require('yaml');
const versions = {};
for (const file of process.argv.slice(1)) {
    const version = yaml.parse(fs.readFileSync(file, 'utf8')).info?.version;
    if (typeof version !== 'string' || !version) throw Error('Missing info.version: ' + file);
    versions[file] = version;
}
process.stdout.write(JSON.stringify(versions));
""", *map(str, specs)], source, env))
    for path in paths:
        if path.name.endswith(".schema.json"):
            version = json.loads(path.read_text())["properties"].get("schema_version", {}).get("const")
            if version is not None:
                versions[str(path)] = version
        elif path.name == "operations.json":
            versions[str(path)] = json.loads(path.read_text())["version"]
    return {Path(path).relative_to(stage).as_posix(): version for path, version in versions.items()}


def build_inputs(release, source, go, env):
    sdk = relative(release["sdkSource"])
    workspace = json.loads(output([go, "work", "edit", "-json"], source, env))
    modules = {relative(item["DiskPath"]) for item in workspace["Use"]}
    require({sdk, Path("contracts/agents/routing"), Path("runtimes/agent-runtime"),
             Path("services/collie")} <= modules, "Go workspace 缺少 AI 模組")
    check = output([sys.executable, "-I", "-B", "contracts/agents/check-sdk.py"], source, env)
    match = re.fullmatch(r"Corgi SDK ([0-9a-f]{40}) ([0-9a-f]{40})", check)
    require(match, "SDK 版本驗證失敗")
    version = re.search(r"(?m)^\s*github.com/whippet/corgi/sdks/go (v0\.0\.0-\d{14}-[a-f0-9]{12})$",
                        (source / "services/collie/go.mod").read_text())
    require(version and version[1].endswith(match[1][:12]), "SDK 模組與來源版本不符")
    inputs = [Path("go.work"), Path("go.work.sum"), Path("pnpm-lock.yaml")]
    inputs.extend(module / "go.mod" for module in modules)
    inputs.extend(module / "go.sum" for module in modules if (source / module / "go.sum").is_file())
    return {"corgi": {"commit": match[1], "tree": match[2], "version": version[1]},
            "sha256": {str(path): sha256(source / path) for path in inputs},
            "workers": {name: release["artifacts"][name]["path"] for name in release["aiWorkers"]}}


def copy_contracts(release, source, stage):
    # The upstream SDK is a build input only. Do not redistribute its source.
    sdk = relative(release["sdkSource"])
    for path in regular_files(source / relative(release["contracts"])):
        rel = path.relative_to(source)
        if sdk not in rel.parents:
            copy_file(path, stage / rel)


def assemble(layout, sha, source, stage, go, env, images, inputs):
    release = layout["release"]
    for name, artifact in release["artifacts"].items():
        origin = source / relative(artifact["source"])
        path = relative(artifact["path"])
        destination = stage / path
        if path.parts[0] == "web":
            require((origin / "index.html").is_file(), f"缺少網站入口：{name}")
            copy_tree(origin, destination)
        elif path.parts[0] == "cli":
            require(regular_files(origin) == [origin / "index.js"], f"CLI 產物不符白名單：{name}")
            copy_file(origin / "index.js", destination / "index.js", 0o755)
        else:
            require(origin.is_file() and not origin.is_symlink(), f"缺少 Go 產物：{name}")
            details = output([go, "version", "-m", str(origin)], source, env).splitlines()
            for setting in ("GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0"):
                require(f"\tbuild\t{setting}" in details, f"Go 產物平台不符：{name}")
            copy_file(origin, destination, 0o755)

    for name, database in layout["databases"].items():
        origin = source / relative(database["sourceDir"])
        destination = stage / relative(database["releaseDir"])
        migration = origin / "migrations/V1__init.sql"
        sql = [p for p in regular_files(migration.parent) if p.suffix.lower() == ".sql"]
        require(sql == [migration], f"{name} 必須只有 V1__init.sql")
        fingerprint = json.loads((origin / "manifest.json").read_text())
        require(fingerprint["database"] == name and re.fullmatch(r"[0-9a-f]{64}", fingerprint["sha256"]),
                f"{name} 資料庫 manifest 無效")
        copy_file(migration, destination / "migrations/V1__init.sql")
        copy_file(origin / "manifest.json", destination / "manifest.json")

    copy_contracts(release, source, stage)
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


def build(sha):
    repo = Path.cwd().resolve()
    env = {"PATH": os.environ.get("PATH", os.defpath), "HOME": str(Path.home()),
           "LANG": "C", "LC_ALL": "C", "TZ": "UTC", "CI": "true",
           "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
           "GIT_TERMINAL_PROMPT": "0"}
    require(Path(output(["git", "rev-parse", "--show-toplevel"], repo, env)).resolve() == repo,
            "請從儲存庫根目錄執行")
    require(output(["git", "cat-file", "-t", sha], repo, env) == "commit", "SHA 必須指向 commit")

    final = repo / "dist/v1" / sha / "linux-arm64"
    require(not os.path.lexists(final), f"發行目錄已存在：{final}")
    work = Path(tempfile.mkdtemp(prefix="airedale-v1-build-"))
    print(f"私人建置現場：{work}", file=sys.stderr, flush=True)
    archive = work / "source.tar"
    source = work / "source"
    source.mkdir()
    with archive.open("xb") as stream:
        subprocess.run(["git", "archive", "--format=tar", sha], cwd=repo, env=env,
                       stdout=stream, check=True)
    with tarfile.open(archive) as snapshot:
        snapshot.extractall(source, filter="data")

    layout = json.loads((source / "deploy/v1/layout.json").read_text())
    release = layout["release"]
    require(layout["layoutVersion"] == 1 and release["platform"] == "linux/arm64"
            and repo / relative(release["root"].format(sha=sha, arch="arm64")) == final,
            "不支援此發行 layout")
    for name, artifact in release["artifacts"].items():
        require(not os.path.lexists(source / relative(artifact["source"])), f"SHA 已含舊產物：{name}")
        require(artifact["target"] not in release["exclude"], f"退役建置目標：{name}")
    for module, command in (("airedale", "airedale-admin"), ("collie", "collie-health"), ("collie", "collie-attest")):
        require((source / "services" / module / "cmd" / command / "main.go").is_file(),
                f"SHA 缺少必要入口 {command}，待整合後重建")

    # Private pnpm configuration, store, metadata and npm fallback cache.
    for directory in ("config", "state", "data", "pnpm-home", "tmp", "go-cache", "go-mod"):
        (work / directory).mkdir()
    npmrc = work / "npmrc"
    npmrc.touch()
    env.update(
        XDG_CONFIG_HOME=str(work / "config"), XDG_STATE_HOME=str(work / "state"),
        XDG_DATA_HOME=str(work / "data"), XDG_CACHE_HOME=str(work / "cache"),
        PNPM_HOME=str(work / "pnpm-home"), TMPDIR=str(work / "tmp"),
        pnpm_config_npmrc_auth_file=str(npmrc), pnpm_config_offline="true",
        pnpm_config_frozen_lockfile="true", npm_config_userconfig=str(npmrc),
        npm_config_cache=str(work / "npm-cache"), npm_config_offline="true",
        GOENV="off", GOTOOLCHAIN="local", GOTELEMETRY="off", GOPROXY="off", GOVCS="*:off",
        GOSUMDB="off", GOFLAGS="-mod=readonly -trimpath -buildvcs=false",
    )
    pinned_go = Path.home() / ".local/share/mise/installs/go/1.27/bin/go"
    go = shutil.which(os.environ.get("GO", str(pinned_go) if pinned_go.is_file() else "go"))
    require(go, "缺少 Go 建置工具")
    toolchain = release["toolchain"]
    require(re.fullmatch(r"v" + re.escape(toolchain["node"].removesuffix("x")) + r"\d+",
                         output(["node", "--version"], work, env)), "Node 版本不符")
    require(output(["pnpm", "--version"], work, env) == toolchain["pnpm"], "pnpm 版本不符")
    require(output([go, "version"], work, env).split()[2] == "go" + toolchain["go"], "Go 版本不符")
    images = image_ids(layout, work, env)

    store, cache = seed_pnpm(work)
    mod_seed = Path(os.environ.get("AIREDALE_V1_GO_MODCACHE") or output([go, "env", "GOMODCACHE"], work, env))
    # Use cached module zips as a local file proxy; Go writes only to this build.
    proxy = mod_seed / "cache/download"
    require(proxy.is_dir(), f"缺少 Go 離線模組快取：{proxy}")
    env.update(pnpm_config_store_dir=str(store), pnpm_config_cache_dir=str(cache),
               GOOS="linux", GOARCH="arm64", CGO_ENABLED="0", GOCACHE=str(work / "go-cache"),
               GOTMPDIR=str(work / "tmp"), GOMODCACHE=str(work / "go-mod"), GOPROXY=proxy.resolve().as_uri())
    inputs = build_inputs(release, source, go, env)
    log = work / "build.log"
    logged(["pnpm", "install", "--offline", "--frozen-lockfile"], source, env, log, "離線安裝 workspace")
    targets = [artifact["target"] for artifact in release["artifacts"].values()]
    fragment = Path(__file__).resolve().with_name("build.mk")
    logged(["make", "-f", "Makefile", "-f", str(fragment), f"GO={go}", *targets], source, env, log,
           "執行發行白名單 Make targets")

    # Publish atomically in the destination filesystem after every artifact is ready.
    for directory in (repo / "dist", repo / "dist/v1", final.parent):
        require(not directory.is_symlink(), f"拒絕發行目錄的符號連結：{directory}")
        directory.mkdir(exist_ok=True)
    stage = Path(tempfile.mkdtemp(prefix=".pending-", dir=final.parent))
    require(inputs == build_inputs(release, source, go, env), "建置期間依賴已變更")
    assemble(layout, sha, source, stage, go, env, images, inputs)
    require(not os.path.lexists(final), f"發行目錄已存在：{final}")
    stage.rename(final)
    print(final)


def main():
    if len(sys.argv) != 2 or not re.fullmatch(r"[0-9a-f]{40}", sys.argv[1]):
        print("用法：scripts/release/build.sh <40 位 commit SHA>", file=sys.stderr)
        return 2
    os.umask(0o077)
    try:
        build(sys.argv[1])
    except (BuildError, OSError, ValueError, KeyError, sqlite3.Error, subprocess.CalledProcessError) as error:
        print(f"建置停止：{error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
