"""Check real bucket contents with an independent S3 SigV4 GET signer."""

from collections import Counter
from datetime import datetime, timezone
import hashlib
import hmac
import http.client
import re
import secrets
from urllib.parse import quote
from xml.etree import ElementTree

from qa_api import sha256


def signed_headers(port, path, access, secret, region):
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    day = stamp[:8]
    scope = f"{day}/{region}/s3/aws4_request"
    host = f"127.0.0.1:{port}"
    payload = sha256(b"")
    signed = "host;x-amz-content-sha256;x-amz-date"
    canonical = f"host:{host}\nx-amz-content-sha256:{payload}\nx-amz-date:{stamp}\n"
    request = "\n".join(("GET", path, "", canonical, signed, payload))
    message = "\n".join(("AWS4-HMAC-SHA256", stamp, scope, sha256(request.encode())))
    key = ("AWS4" + secret).encode()
    for value in (day, region, "s3", "aws4_request"):
        key = hmac.digest(key, value.encode(), "sha256")
    signature = hmac.new(key, message.encode(), hashlib.sha256).hexdigest()
    authorization = (f"AWS4-HMAC-SHA256 Credential={access}/{scope}, "
                     f"SignedHeaders={signed}, Signature={signature}")
    return {"Host": host, "X-Amz-Date": stamp, "X-Amz-Content-Sha256": payload,
            "Authorization": authorization}


def get(port, path, headers=None):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=15)
    try:
        conn.request("GET", path, headers=headers or {})
        response = conn.getresponse()
        return response.status, response.read()
    finally:
        conn.close()


def denied(checks, label, response, expected):
    status, body = response
    checks.equal("s3", label + " HTTP", 403, status)
    try:
        code = ElementTree.fromstring(body).findtext("Code")
    except ElementTree.ParseError:
        code = None
    checks.ok("s3", label + " " + expected, code == expected)


def run_s3(port, checks, bucket, access, secret, region, objects):
    expected = Counter((a["sha256"], a["bytes"]) for a in checks.assets)
    checks.equal("s3", "real object count", len(checks.assets), len(objects))
    checks.ok("s3", "nonempty synthetic object inventory", bool(objects))
    uuid = r"[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}"
    checks.ok("s3", "inventory key and size format",
              all(o.get("status") == "success" and o.get("type") == "file"
                  and re.fullmatch(uuid + "/" + uuid, o.get("key", ""))
                  and isinstance(o.get("size"), int) for o in objects))
    matched = Counter()
    for index, obj in enumerate(objects, 1):
        path = "/" + bucket + "/" + quote(obj["key"], safe="/-_.~")
        if index == 1:
            denied(checks, "anonymous existing object", get(port, path), "AccessDenied")
            wrong = signed_headers(port, path, access, secrets.token_hex(32), region)
            denied(checks, "invalid SigV4", get(port, path, wrong), "SignatureDoesNotMatch")
            list_path = "/" + bucket
            listing = signed_headers(port, list_path, access, secret, region)
            denied(checks, "app identity ListBucket", get(port, list_path, listing), "AccessDenied")
        status, data = get(port, path, signed_headers(port, path, access, secret, region))
        checks.equal("s3", f"signed object {index} GET", 200, status)
        checks.equal("s3", f"signed object {index} size", obj["size"], len(data))
        matched[(sha256(data), len(data))] += 1
    checks.ok("s3", "actual object digests and lengths match all API uploads", matched == expected)
