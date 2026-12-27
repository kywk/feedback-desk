"""獨立報案站的唯讀預檢。不得執行發行包、載入 shell 設定或連線。"""
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import sys
from urllib.parse import parse_qsl, unquote, urlsplit


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def setting(name):
    value = os.environ.get(name, "")
    require(value and value == value.strip() and "\n" not in value, name + " 缺漏或格式錯誤")
    return value


def location(name):
    path = Path(setting(name))
    require(path.is_absolute() and ":" not in str(path) and not path.is_symlink(),
            name + " 須為絕對路徑且不可為符號連結")
    return path


def private(name, allowed):
    path = location(name)
    require(path.is_file() and stat.S_IMODE(path.stat().st_mode) == 0o600,
            name + " 須為 0600 一般檔案")
    values = {}
    for line in path.read_text(encoding="utf-8").split("\n"):
        if not line or line.startswith("#"):
            continue
        key, sep, value = line.partition("=")
        require(sep and key in allowed and key not in values and value == value.strip(),
                name + " 有未知、重複或格式錯誤的欄位")
        values[key] = value
    return values


def configuration():
    config = location("DB_CONFIG")
    require(config.is_file(), "缺少 DB_CONFIG")
    pairs = json.loads(config.read_text(encoding="utf-8"), object_pairs_hook=tuple)
    require(isinstance(pairs, tuple) and len(pairs) == 1 and pairs[0][0] == "database",
            "DB_CONFIG 僅接受 database")
    db = pairs[0][1]
    require(isinstance(db, str) and db.strip() == db and 0 < len(db.encode()) <= 63
            and "\x00" not in db, "庫名錯誤")
    fields = {"AIREDALE_S3_" + key for key in
              ("ENDPOINT", "REGION", "BUCKET", "ACCESS_KEY", "SECRET_KEY")}
    runtime = private("RUNTIME_ENV", fields | {"DATABASE_URL"})
    flyway = private("FLYWAY_ENV", {"FLYWAY_URL", "FLYWAY_PASSWORD"})
    app = urlsplit(runtime.get("DATABASE_URL", ""))
    jdbc = flyway.get("FLYWAY_URL", "")
    migration = urlsplit(jdbc.removeprefix("jdbc:"))
    for uri in (app, migration):
        keys = {key.lower() for key, _ in parse_qsl(uri.query, keep_blank_values=True)}
        require(not keys.intersection({"user", "dbname", "database", "host", "port", "service"})
                and not uri.fragment and uri.port != 0, "連線 URI 含覆寫或格式錯誤")
    require(app.scheme in ("postgres", "postgresql") and app.username == "airedale_app"
            and app.hostname and jdbc.startswith("jdbc:postgresql://") and migration.hostname
            and migration.username is None and flyway.get("FLYWAY_PASSWORD")
            and unquote(app.path) == unquote(migration.path) == "/" + db,
            "請核對應用角色、連線 URI、Flyway 密碼與三處庫名")
    if any(runtime.get(k) for k in fields):
        endpoint = urlsplit(runtime.get("AIREDALE_S3_ENDPOINT", ""))
        require(all(runtime.get(k) for k in fields) and endpoint.scheme == "https"
                and endpoint.hostname and endpoint.username is None, "S3 設定不完整或非 HTTPS")


def package(root):
    required = {"REVISION", "bin/airedale", "bin/dbcheck", "bin/airedale-admin",
                "db/manifest.json", "db/migrations/V1__init.sql", "web/index.html"}
    require(root.is_dir(), "找不到發行目錄")
    files = set()
    for path in root.rglob("*"):
        require(not path.is_symlink(), "發行包不可含符號連結")
        if path.is_dir():
            continue
        name = path.relative_to(root).as_posix()
        require(path.is_file() and (name in required or name == "SHA256SUMS"
                or re.fullmatch(r"web/assets/[^/]+", name)), "非預期的發行檔")
        if name.startswith("bin/"):
            require(os.access(path, os.X_OK), "缺少執行權限")
        files.add(name)
    require(required <= files and "SHA256SUMS" in files and any(n.endswith(".js") for n in files),
            "發行包不完整")
    revision = (root / "REVISION").read_text().strip()
    require(re.fullmatch("[0-9a-f]{40}", revision)
            and revision == os.environ.get("AIREDALE_EXPECTED_SHA", revision), "版本不符")
    files.remove("SHA256SUMS")
    for line in (root / "SHA256SUMS").read_text().splitlines():
        digest, _, name = line.partition("  ")
        require(name in files, "清單含重複或非預期路徑")
        files.remove(name)
        with (root / name).open("rb") as stream:
            actual = hashlib.sha256()
            for block in iter(lambda: stream.read(1048576), b""):
                actual.update(block)
        require(actual.hexdigest() == digest, "發行檔摘要不符")
    require(not files, "清單漏列發行檔")
    print("離線預檢通過", revision)


if __name__ == "__main__":
    if len(sys.argv) != 1:
        raise SystemExit(2)
    try:
        require(re.fullmatch("[a-z0-9][a-z0-9_-]*", setting("AIREDALE_PROJECT")), "專案名稱錯誤")
        require(re.fullmatch("[1-9][0-9]*:[1-9][0-9]*", setting("AIREDALE_USER")), "須為非 root UID:GID")
        setting("AIREDALE_IMAGE")
        require(setting("DB_NETWORK") != setting("EDGE_NETWORK"), "資料庫與入口網路須分離")
        configuration()
        package(location("AIREDALE_RELEASE"))
    except (OSError, ValueError, RecursionError):
        raise SystemExit("設定或發行檔無法讀取或解析") from None
