"""T07 black-box checks. Only run by the isolated acceptance entry point."""

from dataclasses import dataclass
from datetime import datetime, timedelta, timezone
import hashlib
import http.client
import json
import re
import secrets
import struct
from urllib.parse import urlencode
import uuid
import zlib


class CheckFailed(Exception):
    pass


class Checks:
    """Persist only fixed case labels, status codes, counts and booleans."""

    def __init__(self, directory):
        self.path = directory / "checks.jsonl"
        self.path.touch(exist_ok=False)
        self.results = []
        self.assets = []

    def equal(self, group, label, expected, observed, *, fatal=True):
        passed = expected == observed
        item = dict(group=group, check=label, expected=expected,
                    observed=observed, result="PASS" if passed else "FAIL")
        self.results.append(item)
        with self.path.open("a", encoding="utf-8") as stream:
            stream.write(json.dumps(item, ensure_ascii=False) + "\n")
        if fatal and not passed:
            raise CheckFailed(label)

    def ok(self, group, label, condition, *, fatal=True):
        self.equal(group, label, True, bool(condition), fatal=fatal)


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def synthetic_png(seed):
    def chunk(kind, body):
        return (struct.pack(">I", len(body)) + kind + body
                + struct.pack(">I", zlib.crc32(kind + body)))

    pixels = bytes([0, seed, 255 - seed, seed ^ 0x55])
    return (b"\x89PNG\r\n\x1a\n"
            + chunk(b"IHDR", struct.pack(">IIBBBBB", 1, 1, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(pixels)) + chunk(b"IEND", b""))


@dataclass
class Reply:
    headers: dict
    body: bytes
    obj: dict


@dataclass
class Asset:
    id: str
    name: str
    content: bytes
    digest: str


@dataclass
class Ticket:
    label: str
    path: str
    token: str
    asset: Asset
    session: str = ""


class API:
    def __init__(self, port, checks, workspace, server):
        self.port = port
        self.checks = checks
        self.workspace = "/workspaces/" + workspace
        self.server = server

    def ok(self, label, condition):
        self.checks.ok("api", label, condition)

    def call(self, label, method, path, token="", body=None, *, status=200,
             tag=None, key=None, nonce=None, binary=False):
        if self.server.poll() is not None:
            self.ok("own API process exited", False)
        headers = {"Connection": "close"}
        if token:
            headers["Authorization"] = "Bearer " + token
        if method != "GET":
            headers["Idempotency-Key"] = key or str(uuid.uuid4())
        if tag is not None:
            headers["If-Match"] = tag
        if nonce is not None:
            headers.update({"Upload-Token": nonce, "Content-Type": "application/octet-stream"})
        if isinstance(body, dict):
            headers["Content-Type"] = "application/json"
            body = json.dumps(body).encode()
        conn = http.client.HTTPConnection("127.0.0.1", self.port, timeout=25)
        try:
            conn.request(method, "/api/v1" + path, body=body, headers=headers)
            response = conn.getresponse()
            raw = response.read()
            received = {k.lower(): v for k, v in response.getheaders()}
            self.checks.equal("api", label + " HTTP", status, response.status)
        finally:
            conn.close()
        self.ok(label + " Cache-Control", received.get("cache-control") == "no-store")
        self.ok(label + " no redirect", "location" not in received)
        if binary and status == 200:
            return Reply(received, raw, {})
        self.ok(label + " JSON content type",
                received.get("content-type", "").startswith("application/json"))
        obj = json.loads(raw)
        self.ok(label + " JSON object", isinstance(obj, dict))
        if status >= 400:
            self.ok(label + " error code", obj.get("code") == str(status))
        return Reply(received, raw, obj)

    def get(self, label, path, token, status=200):
        return self.call(label, "GET", path, token, status=status)

    def tag(self, label, path, token):
        tag = self.get(label + " read", path, token).headers.get("etag", "")
        self.ok(label + " strong ETag", bool(re.fullmatch(r'"[^"\s]+"', tag)))
        return tag

    def write(self, label, method, ticket, suffix, token, body=None, *,
              status=200, tag=None, key=None):
        if tag is None:
            tag = self.tag(label + " version", ticket.path, token)
        return self.call(label, method, ticket.path + suffix, token, body,
                         status=status, tag=tag, key=key).obj

    def items(self, label, path, token):
        page = self.get(label, path, token).obj
        self.ok(label + " complete small page", page.get("nextCursor") is None)
        return page["items"]

    def upload(self, label, token, seed, *, text=False, negatives=False):
        content = f"synthetic T07 evidence {seed}\n".encode() if text else synthetic_png(seed)
        name = f"synthetic-{seed}." + ("txt" if text else "png")
        digest = sha256(content)
        start = self.call(label + " reserve", "POST", self.workspace + "/attachments", token,
                          {"name": name, "size": len(content), "digest": digest,
                           "mediaType": "text/plain" if text else "image/png"})
        asset = Asset(start.obj["attachmentId"], name, content, digest)
        nonce = start.obj["uploadToken"]
        path = self.workspace + "/attachments/" + asset.id
        tag = start.headers.get("etag")
        pending = self.get(label + " pending", path, token)
        self.ok(label + " pending state and ETag",
                pending.obj["state"] == "pending" and bool(tag)
                and pending.headers.get("etag") == tag)
        if negatives:
            for suffix, data, version, upload_token, expected in (
                ("missing version", content, None, nonce, 428),
                ("wrong upload token", content, tag, secrets.token_hex(32), 403),
                ("wrong bytes", b"x" * len(content), tag, nonce, 422),
            ):
                self.call(label + " " + suffix, "PUT", path + "/content", token, data,
                          status=expected, tag=version, nonce=upload_token)
        put = self.call(label + " PUT", "PUT", path + "/content", token, content,
                        tag=tag, nonce=nonce)
        new_tag = put.headers.get("etag")
        self.ok(label + " PUT advances ETag", bool(new_tag) and tag != new_tag)
        if negatives:
            self.call(label + " stale completion version", "POST", path + "/complete", token,
                      {"digest": digest}, status=412, tag=tag)
            self.call(label + " wrong completion digest", "POST", path + "/complete", token,
                      {"digest": sha256(b"incorrect")}, status=422, tag=new_tag)
        complete = self.call(label + " complete", "POST", path + "/complete", token,
                             {"digest": digest}, tag=new_tag)
        self.ok(label + " available and ETag advanced", complete.obj["state"] == "available"
                and bool(complete.headers.get("etag")) and complete.headers["etag"] != new_tag)
        self.checks.assets.append({"case": label, "bytes": len(content), "sha256": digest})
        return asset

    def download(self, label, ticket, asset, token, status=200):
        reply = self.call(label, "GET", ticket.path + "/attachments/" + asset.id,
                          token, status=status, binary=True)
        if status == 200:
            self.ok(label + " bytes and digest",
                    reply.body == asset.content and sha256(reply.body) == asset.digest)
            self.ok(label + " safe download headers",
                    reply.headers.get("etag") == '"' + asset.digest + '"'
                    and reply.headers.get("content-type") == "application/octet-stream"
                    and reply.headers.get("content-disposition") == "attachment"
                    and reply.headers.get("x-content-type-options") == "nosniff")

    def setup_actors(self, accounts, member_ids):
        tokens = []
        for label, account in zip(("team", "customer A", "customer B"), accounts):
            tokens.append(self.call("login " + label, "POST", "/auth/local",
                                    body={"login": account["login"],
                                          "password": account["password"]}).obj["accessToken"])
        self.admin, customer_a, customer_b = tokens
        member = self.workspace + "/members/" + member_ids[-1]
        grant = self.call("source role", "PUT", member, self.admin,
                          {"roles": ["viewer"], "state": "active"},
                          tag=self.tag("source candidate", member, self.admin)).obj
        expires = (datetime.now(timezone.utc) + timedelta(hours=1)).strftime("%Y-%m-%dT%H:%M:%SZ")
        self.source = self.call("local source read-only token", "POST", self.workspace + "/tokens",
                                self.admin, {"kind": "service", "memberId": grant["memberId"],
                                             "scopes": ["tickets:read", "changes:read"],
                                             "expiresAt": expires}).obj["accessToken"]
        return customer_a, customer_b

    def report(self, label, seed, token=""):
        session = ""
        if not token:
            session = self.call(label + " public session", "POST",
                                self.workspace + "/public/sessions").obj["accessToken"]
        asset = self.upload(label + " initial upload", token or session, seed, negatives=(seed == 1))
        receipt = self.call(label + " report", "POST",
                            self.workspace + ("/public/tickets" if session else "/tickets"),
                            token or session, {"summary": "Synthetic " + label,
                                               "description": "Generated T07 case",
                                               "attachmentIds": [asset.id]},
                            status=200 if session else 202).obj
        ticket_id = receipt["ticketId" if session else "resourceId"]
        ticket = Ticket(label, self.workspace + "/tickets/" + ticket_id,
                        receipt["ticketToken"] if session else token, asset, session)
        detail = self.detail(label + " own ticket", ticket, ticket.token)
        files = self.items(label + " initial files", ticket.path + "/attachments", ticket.token)
        self.ok(label + " initial attachment relation",
                detail["attachmentIds"] == [asset.id] and detail["attachmentCount"] == 1
                and [f["attachmentId"] for f in files] == [asset.id])
        self.download(label + " own download", ticket, asset, ticket.token)
        return ticket

    def detail(self, label, ticket, token):
        return self.get(label, ticket.path, token).obj

    def changes(self, label, cursor=None):
        suffix = "" if cursor is None else "?" + urlencode({"cursor": cursor})
        return self.get(label, self.workspace + "/changes" + suffix, self.source).obj

    def visible(self, label, ticket, token, asset, comment, body):
        messages = self.items(label + " messages", ticket.path + "/messages", token)
        files = self.items(label + " attachments", ticket.path + "/attachments", token)
        self.ok(label + " visible message and attachment relation",
                sum(m["commentId"] == comment and m["body"] == body
                    and asset.id in m["attachmentIds"] for m in messages) == 1
                and sum(f["attachmentId"] == asset.id and f.get("commentId") == comment
                        and f["visibility"] == "public" and "draftId" not in f for f in files) == 1)
        self.download(label + " download", ticket, asset, token)

    def hidden(self, label, ticket, token, asset, *markers):
        detail = self.detail(label + " detail", ticket, token)
        messages = self.items(label + " messages", ticket.path + "/messages", token)
        files = self.items(label + " attachments", ticket.path + "/attachments", token)
        projection = json.dumps([detail, messages, files])
        self.ok(label + " hidden content and references",
                all(marker not in projection for marker in (asset.id, asset.name, *markers)))
        self.download(label + " download denied", ticket, asset, token, 404)
        return detail

    def cross_access(self, a, b, c, d):
        self.download("anonymous download", a, a.asset, "", 401)
        self.get("public token cannot list", self.workspace + "/tickets", a.token, 401)
        self.get("public staging token cannot read ticket", a.path, a.session, 401)
        self.call("public session consumed", "POST", self.workspace + "/public/tickets", a.session,
                  {"summary": "Synthetic duplicate", "description": "Generated"}, status=409)
        self.get("public cross-ticket detail", b.path, a.token, 401)
        self.download("public cross-ticket download", b, b.asset, a.token, 401)
        self.download("public cross-ticket attachment ID", a, b.asset, a.token, 404)
        self.download("team cross-ticket attachment ID", b, a.asset, self.admin, 404)
        self.write("public cross-ticket post", "POST", b, "/messages", a.token,
                   {"body": "Synthetic denied", "visibility": "public"}, status=401,
                   tag=self.tag("other ticket team version", b.path, self.admin))
        self.get("customer cross-ticket detail", c.path, d.token, 404)
        self.download("customer cross-ticket download", c, c.asset, d.token, 404)
        self.download("customer cross-ticket attachment ID", c, d.asset, c.token, 404)
        self.write("read-only source cannot post", "POST", a, "/messages", self.source,
                   {"body": "Synthetic denied", "visibility": "public"}, status=403)
        rows = self.items("customer list", self.workspace + "/tickets", c.token)
        ids = [row["ticketId"] for row in rows]
        self.ok("customer list ownership", c.path.rsplit("/", 1)[1] in ids
                and d.path.rsplit("/", 1)[1] not in ids)
        self.write("initial attachment cannot be claimed again", "POST", a, "/messages", a.token,
                   {"body": "Synthetic reuse", "visibility": "public",
                    "attachmentIds": [a.asset.id]}, status=404)

    def check_revision(self, label, before, after, *, removed=False):
        self.ok(label + " revision and activity", int(after["version"]) == int(before["version"]) + 1
                and after["status"] == before["status"]
                and after["latestActivityAt"] == before["latestActivityAt"]
                and after["messageCount"] == before["messageCount"] - int(removed)
                and after["attachmentCount"] == before["attachmentCount"] - int(removed))

    def unchanged_projection(self, label, before, after):
        keys = ("version", "status", "latestActivityAt", "unread", "messageCount", "attachmentCount")
        self.ok(label + " projection unchanged", all(before[k] == after[k] for k in keys))

    def withdraw(self, label, ticket, actor, asset, comment, body, before):
        path = "/messages/" + comment
        tag = self.tag(label + " withdraw version", ticket.path, actor)
        key = str(uuid.uuid4())
        receipt = self.write(label + " withdraw", "DELETE", ticket, path, actor, tag=tag, key=key)
        replay = self.write(label + " withdraw replay", "DELETE", ticket, path, actor, tag=tag, key=key)
        self.ok(label + " same withdrawal receipt", receipt == replay)
        for viewer, token in (("reporter", ticket.token), ("team", self.admin), ("source", self.source)):
            after = self.hidden(label + " withdrawn " + viewer, ticket, token, asset, comment, body)
            if viewer == "reporter":
                self.check_revision(label + " withdrawn reporter", before, after, removed=True)
                self.ok(label + " withdraw leaves read marker", after["unread"] == before["unread"])
        if not ticket.session:
            rows = self.items(label + " customer list after withdrawal", self.workspace + "/tickets", ticket.token)
            self.ok(label + " withdrawn file absent in list", asset.id not in json.dumps(rows))

    def reporter_comment(self, ticket, other, seed):
        label = ticket.label + " reporter comment"
        actor = ticket.token
        asset = self.upload(label, actor, seed, text=(seed == 11))
        self.get(label + " foreign upload read", self.workspace + "/attachments/" + asset.id,
                 other.token, 404)
        body = "Synthetic reporter message " + str(seed)
        post = {"body": body, "visibility": "public", "attachmentIds": [asset.id]}
        self.write(label + " foreign claim", "POST", other, "/messages", other.token, post, status=404)
        receipt = self.write(label + " create", "POST", ticket, "/messages", actor, post, status=202)
        comment = receipt["resourceId"]
        self.visible(label + " own message", ticket, actor, asset, comment, body)
        self.visible(label + " source message", ticket, self.source, asset, comment, body)
        self.download(label + " team download", ticket, asset, self.admin)
        self.write(label + " repeat attachment claim", "POST", ticket, "/messages", actor, post, status=404)
        path = "/messages/" + comment
        self.write(label + " team edit denied", "PATCH", ticket, path, self.admin,
                   {"body": "Synthetic denied"}, status=403)
        self.write(label + " team withdrawal denied", "DELETE", ticket, path, self.admin, status=403)
        before = self.detail(label + " before edit", ticket, actor)
        corrected = "Synthetic corrected reporter message " + str(seed)
        self.write(label + " edit", "PATCH", ticket, path, actor, {"body": corrected})
        self.visible(label + " edited", ticket, actor, asset, comment, corrected)
        edited = self.detail(label + " after edit", ticket, actor)
        self.check_revision(label + " edit", before, edited)
        self.withdraw(label, ticket, actor, asset, comment, corrected, edited)

    def draft_cycle(self, ticket, seed):
        label = ticket.label + " team draft"
        reporter = ticket.token
        before = self.detail(label + " before", ticket, reporter)
        cursor = self.changes(label + " initial source cursor")["nextCursor"]
        self.ok(label + " source cursor present", bool(cursor))
        asset = self.upload(label, self.admin, seed)
        body = "Synthetic private draft " + str(seed)
        draft = self.write(label + " create", "POST", ticket, "/drafts", self.admin,
                           {"body": body, "attachmentIds": [asset.id]})["resourceId"]
        path = "/drafts/" + draft
        body += " edited"
        self.write(label + " edit", "PUT", ticket, path, self.admin,
                   {"body": body, "attachmentIds": [asset.id]})
        rows = self.items(label + " team drafts", ticket.path + "/drafts", self.admin)
        self.ok(label + " team draft content",
                len(rows) == 1 and rows[0]["draftId"] == draft and rows[0]["body"] == body
                and rows[0]["attachmentIds"] == [asset.id])
        self.download(label + " team draft file", ticket, asset, self.admin)
        for viewer, token in (("reporter", reporter), ("source", self.source)):
            after = self.hidden(label + " private " + viewer, ticket, token, asset, draft, body)
            if viewer == "reporter":
                self.unchanged_projection(label + " private reporter", before, after)
            denied = 401 if viewer == "reporter" and ticket.session else 403
            self.get(label + " draft list denied " + viewer, ticket.path + "/drafts", token, denied)
        if not ticket.session:
            rows = self.items(label + " customer list", self.workspace + "/tickets", reporter)
            self.ok(label + " customer list hides draft",
                    all(marker not in json.dumps(rows) for marker in (draft, asset.id, asset.name, body)))
        self.write(label + " reporter draft create denied", "POST", ticket, "/drafts", reporter,
                   {"body": "Synthetic denied", "attachmentIds": []}, status=401 if ticket.session else 403)
        self.write(label + " bypass publication denied", "POST", ticket, "/messages", self.admin,
                   {"body": "Synthetic denied", "visibility": "public", "attachmentIds": [asset.id]},
                   status=404)
        self.ok(label + " no private source events", self.changes(label + " private delta", cursor)["changes"] == [])

        tag = self.tag(label + " publish version", ticket.path, self.admin)
        key = str(uuid.uuid4())
        receipt = self.write(label + " publish", "POST", ticket, path + "/actions", self.admin,
                             {"action": "publish"}, tag=tag, key=key)
        replay = self.write(label + " publish replay", "POST", ticket, path + "/actions", self.admin,
                            {"action": "publish"}, tag=tag, key=key)
        self.ok(label + " same publication receipt", receipt == replay)
        comment = receipt["resourceId"]
        for viewer, token in (("reporter", reporter), ("source", self.source), ("team", self.admin)):
            self.visible(label + " published " + viewer, ticket, token, asset, comment, body)
        self.ok(label + " draft no longer listed",
                self.items(label + " team drafts after publication", ticket.path + "/drafts", self.admin) == [])
        published = self.detail(label + " after publication", ticket, reporter)
        self.ok(label + " publication projection", published["unread"] is True
                and int(published["version"]) == int(before["version"]) + 1
                and published["messageCount"] == before["messageCount"] + 1
                and published["attachmentCount"] == before["attachmentCount"] + 1)
        self.write(label + " mark read", "PUT", ticket, "/read-position", reporter,
                   {"through": published["latestActivityAt"]})
        self.ok(label + " read marker", self.detail(label + " after read", ticket, reporter)["unread"] is False)
        path = "/messages/" + comment
        self.write(label + " reporter edit denied", "PATCH", ticket, path, reporter,
                   {"body": "Synthetic denied"}, status=403)
        self.write(label + " reporter withdrawal denied", "DELETE", ticket, path, reporter, status=403)
        corrected = "Synthetic corrected team message " + str(seed)
        self.write(label + " edit published", "PATCH", ticket, path, self.admin, {"body": corrected})
        self.visible(label + " edited public message", ticket, reporter, asset, comment, corrected)
        edited = self.detail(label + " after edit", ticket, reporter)
        self.check_revision(label + " edit", published, edited)
        self.ok(label + " edit leaves read marker", edited["unread"] is False)
        self.withdraw(label, ticket, self.admin, asset, comment, corrected, edited)
        events = self.changes(label + " public delta", cursor)["changes"]
        self.ok(label + " only public message events",
                [e["kind"] for e in events] == ["comment.created", "comment.updated", "comment.deleted"]
                and all(e["commentId"] == comment for e in events))

    def discard(self, ticket):
        label = ticket.label + " discard draft"
        before = self.detail(label + " before", ticket, ticket.token)
        cursor = self.changes(label + " cursor")["nextCursor"]
        asset = self.upload(label, self.admin, 31)
        body = "Synthetic discarded draft"
        draft = self.write(label + " create", "POST", ticket, "/drafts", self.admin,
                           {"body": body, "attachmentIds": [asset.id]})["resourceId"]
        self.download(label + " team before discard", ticket, asset, self.admin)
        self.write(label + " discard", "POST", ticket, "/drafts/" + draft + "/actions",
                   self.admin, {"action": "discard"})
        for viewer, token in (("team", self.admin), ("reporter", ticket.token), ("source", self.source)):
            after = self.hidden(label + " discarded " + viewer, ticket, token, asset, draft, body)
            if viewer == "reporter":
                self.unchanged_projection(label + " reporter", before, after)
        self.ok(label + " empty draft list",
                self.items(label + " team drafts", ticket.path + "/drafts", self.admin) == [])
        self.ok(label + " no discard source events", self.changes(label + " delta", cursor)["changes"] == [])


def run_api(port, checks, initialized, accounts, server):
    api = API(port, checks, initialized["workspaceId"], server)
    customer_a, customer_b = api.setup_actors(accounts, initialized["memberIds"])
    public_a = api.report("public A", 1)
    public_b = api.report("public B", 2)
    client_a = api.report("customer A", 3, customer_a)
    client_b = api.report("customer B", 4, customer_b)
    api.cross_access(public_a, public_b, client_a, client_b)
    api.reporter_comment(public_a, public_b, 11)
    api.reporter_comment(client_a, client_b, 12)
    api.draft_cycle(public_a, 21)
    api.draft_cycle(client_a, 22)
    api.discard(client_a)
