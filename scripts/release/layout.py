"""Airedale V1 離線交付的共用檢查。只讀檔案，不呼叫 Docker 或啟動服務。"""

import hashlib
import json
import os
from pathlib import Path
import re
import zlib


# 固定可信任的版面，避免以待建置版本自行宣告的映像、目標與路徑作為白名單。
# 變更版面須一併審查下列 _check_layout 計算的排序 JSON 摘要。
_LAYOUT_SHA256 = "e58d96bd28f9c163f6c6cdb648673c2e17bb020c4be0f4725df95fe062d579e0"
_SHA256 = re.compile(r"[0-9a-f]{64}")
_MODULES = ("services/airedale", "services/dbcheck", "services/webhook-receiver",
            "runtimes/agent-bridge", "runtimes/agent-runtime", "runtimes/repair-runner")


def _require(ok, message):
    if not ok:
        raise ValueError(message)


def _unique(pairs):
    result = dict(pairs)
    _require(len(result) == len(pairs), "JSON 欄位重複")
    return result


def _read(path):
    try:
        _require(path.is_file() and not path.is_symlink(), f"缺少一般檔案 {path.name}")
        data = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=_unique)
        _require(isinstance(data, dict), f"需要 JSON 物件 {path.name}")
        return data
    except (OSError, RecursionError) as error:
        raise ValueError(f"無法讀取 {path.name}") from error


def _check_layout(layout):
    canonical = json.dumps(layout, sort_keys=True, separators=(",", ":")).encode()
    _require(hashlib.sha256(canonical).hexdigest() == _LAYOUT_SHA256, "發行版面不符")


def load_layout(root):
    """由指定的儲存庫根目錄載入同版交付契約。"""
    layout = _read(Path(root) / "deploy/v1/layout.json")
    _check_layout(layout)
    return layout


def docker_path(run_id, volume):
    """回傳專用 bind 路徑。建立與復工時的 inode 驗證由 local 管理。"""
    _require(re.fullmatch(r"[0-9a-f]{24}", run_id), "無效 run ID")
    _require(volume in ("airedale-pgdata", "receiver-pgdata", "airedale-objects"), "未知掛載")
    root = Path(os.environ.get("AIREDALE_DOCKER_ROOT", ""))
    base = Path.home() / "workspace/tests/airedale"
    _require(root.parent.parent == base and root.name == "docker"
             and re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]*", root.parent.name),
             "AIREDALE_DOCKER_ROOT 必須指向任務專用 docker 目錄")
    target = root / run_id / volume
    for path in (target, *target.parents):
        _require(not path.is_symlink() and (not path.exists() or path.is_dir()), "掛載路徑不安全")
    return target


def _inventory(directory):
    # 僅遍歷實體目錄，絕不將 manifest 內未驗證的鍵拼接為讀取路徑。
    for entry in directory.iterdir():
        _require(not entry.is_symlink(), "發行目錄不可包含連結")
        if entry.is_dir():
            yield from _inventory(entry)
        else:
            _require(entry.is_file() and entry.stat().st_nlink == 1, "發行檔案必須獨立且為一般檔案")
            yield entry


def _check_files(root, layout, files):
    release = layout["release"]
    required = {release["buildInputs"], *release["contractFiles"]}
    for artifact in release["artifacts"].values():
        path = artifact["path"]
        if path.startswith("web/"):
            required.add(path + "theme.js")
            path += "index.html"
        elif path.startswith("cli/"):
            path += "index.js"
        required.add(path)
    inventory = list(_inventory(root))
    for name, db in layout["databases"].items():
        directory = db["releaseDir"]
        required.update(directory + "/" + leaf for leaf in database_files(root / directory, name))
    _require(isinstance(files, dict) and required <= files.keys(), "發行包缺少必要檔案")
    actual = set()
    for path in inventory:
        name = path.relative_to(root).as_posix()
        if name == release["manifest"]:
            continue
        _require(name in required or re.fullmatch(
            r"web/airedale/assets/[A-Za-z0-9_-][A-Za-z0-9_.-]*\.(js|css|svg|png|webp|woff2?)", name),
            "發行包含非白名單檔案")
        with path.open("rb") as stream:
            digest = hashlib.file_digest(stream, "sha256").hexdigest()
        _require(files.get(name) == digest, f"發行檔案摘要不符 {name}")
        actual.add(name)
    _require(actual == files.keys(), "發行清單與實際檔案不符")


def _check_inputs(root, release, sha):
    inputs = _read(root / release["buildInputs"])
    workers = {key: release["artifacts"][key]["path"] for key in release["aiWorkers"]}
    _require(inputs.keys() == {"sha", "workers", "aiModules", "sha256"}
             and inputs["sha"] == sha and inputs["workers"] == workers
             and inputs["aiModules"] == release["aiModules"], "AI 建置來源不符")
    required = {"go.work", "go.work.sum", "pnpm-lock.yaml"}
    required.update(module + "/go.mod" for module in _MODULES)
    required.update(module + "/go.sum" for module in _MODULES if module.startswith("services/"))
    hashes = inputs["sha256"]
    _require(isinstance(hashes, dict) and hashes.keys() == required
             and all(isinstance(v, str) and _SHA256.fullmatch(v) for v in hashes.values()),
             "建置依賴摘要清單不符")


_V1 = {
    "airedale": ("e10e75149beb564c75da0abb0e4315f90e257c5c5617675496c94925286dfb7d",
                 "810396a264b8d639e5d726095127f1ab94ded343d7b42d5d3a4b04d9547028c2"),
    "receiver": ("bd97d4e2689139d717e7b64e028fd6a4f79cba85cab11dafed695bcafd6cd980",
                 "7443c21d576a1f5f4d0468dbc71aae8d1315cffdcecb98971569021463966cd8"),
}


def database_files(path, name):
    """建置與離線驗包共用。只接受已定版 V1 或完整的主庫 Duke 版本。"""
    migrations = path / "migrations"
    _require(not path.is_symlink() and not migrations.is_symlink() and migrations.is_dir(), "遷移目錄不符")
    snapshot = _read(path / "manifest.json")
    scripts = ["V1__init.sql"]
    if name == "airedale" and "flywayV2Checksum" in snapshot:
        scripts.append("V2__duke.sql")
    _require(sorted(p.name for p in migrations.iterdir()) == scripts, f"{name} 遷移集合不符")
    expected = {"database": name}
    for version, script in enumerate(scripts, 1):
        file = migrations / script
        _require(file.is_file() and not file.is_symlink(), "遷移必須是一般檔案")
        raw = file.read_bytes()
        if version == 1:
            _require(hashlib.sha256(raw).hexdigest() == _V1[name][0], f"{name} V1 已定版")
        sql = raw.decode("utf-8-sig").replace("\r", "").replace("\n", "")
        key = f"flywayV{version}Checksum"
        _require(sql.strip() and type(snapshot.get(key)) is int, f"{name} {key} 不符")
        crc = zlib.crc32(sql.encode())
        expected[key] = crc if crc < 2**31 else crc - 2**32
    fingerprint = snapshot.get("sha256")
    _require(isinstance(fingerprint, str) and _SHA256.fullmatch(fingerprint), "指紋格式不符")
    expected["sha256"] = fingerprint if len(scripts) == 2 else _V1[name][1]
    _require(list(snapshot.items()) == list(expected.items()), f"{name} 清單或校驗碼不符")
    files = ["manifest.json", *("migrations/" + script for script in scripts)]
    if len(scripts) == 2:
        prefix = path / "manifest-v1.json"
        _require(not prefix.is_symlink() and prefix.is_file() and
                 hashlib.sha256(prefix.read_bytes()).hexdigest() ==
                 "787c7923b8c4e0d8fd01b0346e9336d720f9ca62e40316f218107075bce4d481",
                 "主庫 V1 升版指紋不符")
        files.append("manifest-v1.json")
    return files


def verify_release(directory, layout):
    """驗證發行包本身的一致性。呼叫端另核對可信 SHA、manifest 摘要及本機映像。"""
    _check_layout(layout)
    root = Path(directory)
    release = layout["release"]
    try:
        _require(root.is_dir() and not root.is_symlink(), "無效發行目錄")
        manifest = _read(root / release["manifest"])
        _require(manifest.keys() == set(release["manifestFields"])
                 and type(manifest["layoutVersion"]) is int
                 and manifest["layoutVersion"] == layout["layoutVersion"]
                 and manifest["platform"] == release["platform"]
                 and isinstance(manifest["sha"], str)
                 and re.fullmatch(r"[0-9a-f]{40}", manifest["sha"]), "發行清單格式或平台不符")
        images = {key: spec["id"] for key, spec in release["images"].items()}
        _require(manifest["images"] == images, "發行映像不符")
        _require(manifest["contractVersions"] == {"contracts/unified/openapi.yaml": "2.0.0"},
                 "發行契約版本不符")
        _check_files(root, layout, manifest["files"])
        _check_inputs(root, release, manifest["sha"])
        return manifest
    except (OSError, RecursionError) as error:
        raise ValueError("無法核對發行目錄") from error
