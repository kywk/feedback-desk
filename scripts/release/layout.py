"""Airedale V1 離線交付的共用檢查。只讀檔案，不呼叫 Docker 或啟動服務。"""

import hashlib
import json
import os
from pathlib import Path
import re
import zlib


# 固定可信任的版面，避免以待建置版本自行宣告的映像、目標與路徑作為白名單。
# 變更版面須一併審查下列 _check_layout 計算的排序 JSON 摘要。
_LAYOUT_SHA256 = "0512ff288bad883bd487ef560bae2f4fda9c8c03e7173bb3fbf4cf646d8cfe8c"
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
    for db in layout["databases"].values():
        required.update(db["releaseDir"] + "/" + name for name in
                        ("manifest.json", layout["ops"]["dbJobs"]["flyway"]["migration"]))
    _require(isinstance(files, dict) and required <= files.keys(), "發行包缺少必要檔案")
    actual = set()
    for path in _inventory(root):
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


def _check_database(path, name):
    snapshot = _read(path / "manifest.json")
    # Flyway V1 以不含換行的 UTF-8 行計算 signed CRC32。目錄指紋由 dbcheck 連庫核對。
    sql = (path / "migrations/V1__init.sql").read_bytes()
    crc = zlib.crc32(b"".join(sql.splitlines()))
    checksum = crc if crc < 2**31 else crc - 2**32
    _require(sql and list(snapshot) == ["database", "flywayV1Checksum", "sha256"]
             and snapshot["database"] == name and type(snapshot["flywayV1Checksum"]) is int
             and snapshot["flywayV1Checksum"] == checksum and isinstance(snapshot["sha256"], str)
             and _SHA256.fullmatch(snapshot["sha256"]), f"{name} V1 清單或校驗碼不符")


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
        for name, db in layout["databases"].items():
            _check_database(root / db["releaseDir"], name)
        return manifest
    except (OSError, RecursionError) as error:
        raise ValueError("無法核對發行目錄") from error
