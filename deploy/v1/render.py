#!/usr/bin/env python3
"""Render one V1.0 deployment from its private, locally allocated run."""

import argparse
import base64
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import secrets
import stat
import subprocess
import sys
import tempfile
from urllib.parse import quote, urlsplit


HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent
LAYOUT = json.loads((HERE / "layout.json").read_text())
OWNER_LABEL = LAYOUT["local"]["ownerLabel"]
CA = "/run/v1/tls/ca.crt"
PROXY_ENV = {
    name: ""
    for name in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy")
}
PROXY_ENV.update(NO_PROXY="*", no_proxy="*")
BASE_ENV = {**PROXY_ENV, "TZ": "UTC"}
TLS_ENV = {"SSL_CERT_FILE": CA, "SSL_CERT_DIR": "/run/v1/tls/ca-only"}
TMP = "/tmp:rw,nosuid,nodev,noexec,mode=1777"
ROOT_CAPS = ["CHOWN", "DAC_OVERRIDE", "FOWNER", "SETGID", "SETUID"]
METRICS_SERVICES = ("airedale-api", "collie-management", "receiver")
METRICS_ADDR = "127.0.0.1:9464"
PROMETHEUS_ADDR = "127.0.0.1:9090"
OBSERVABILITY_ENV = "AIREDALE_V1_OBSERVABILITY"
WORKSPACE_FIELDS = {"COLLIE_ORG_ID", "COLLIE_WORKSPACE_ID", "COLLIE_WORKER_USER"}
REVIEW_FIELDS = WORKSPACE_FIELDS | {
    "COLLIE_NATIVE_CONFIG", "COLLIE_REPOSITORY_ROOT", "COLLIE_CORGI_DISPATCH",
    "COLLIE_RESOLUTION_DIR", "COLLIE_RESOLUTION_VERIFY_KEY",
}
SCOPE_FIELDS = {
    "airedale-api": {"AIREDALE_RETENTION_WORKSPACE_ID", "AIREDALE_RETENTION_SESSION_FILE"},
    "collie-management": REVIEW_FIELDS | {
        "COLLIE_AGENT_SERVICES", "COLLIE_TRIAL_PULL", "COLLIE_AI_PROBE_CIDRS",
        "COLLIE_CONNECTION_ENDPOINTS", "COLLIE_EXTERNAL_VERIFIER_KEY", "COLLIE_NATIVE_GRANTS",
        "COLLIE_OIDC_PROVIDER_ID", "COLLIE_OIDC_ISSUER", "COLLIE_OIDC_CLIENT_ID",
        "COLLIE_OIDC_CLIENT_SECRET", "COLLIE_OIDC_REDIRECT_URL",
        "COLLIE_REVIEW_PROOFS", "COLLIE_DEPLOYMENT_SOURCES", "COLLIE_WHIPPET_ORIGIN",
        "COLLIE_SOURCE_VERIFY_KEY", "COLLIE_AIREDALE_LOOKUPS",
        "COLLIE_RETENTION_INTERVAL", "COLLIE_RETENTION_USER",
    },
    "collie-worker": REVIEW_FIELDS | {"COLLIE_BINDING_ID", "COLLIE_ANALYSIS_CONFIG"},
    "collie-native": WORKSPACE_FIELDS,
    "collie-repair": WORKSPACE_FIELDS | {
        "COLLIE_CORGI_DISPATCH", "COLLIE_REPOSITORY_ROOT", "COLLIE_REPOSITORY_MIRRORS", "COLLIE_REPAIR_MODE", "COLLIE_REPAIR_CONFIG",
    },
    "receiver": {
        "RECEIVER_RETENTION_ADDR", "RECEIVER_RETENTION_CA",
        "RECEIVER_RETENTION_GRANTS", "RECEIVER_RETENTION_SCHEDULE",
    },
}
RETENTION_FILES = {
    "AIREDALE_RETENTION_SESSION_FILE": "airedale-retention.session",
    "RECEIVER_RETENTION_CA": "receiver-retention-ca.crt",
    "RECEIVER_RETENTION_GRANTS": "receiver-retention-grants.json",
}


def bucket_policy(bucket):
    arn = f"arn:aws:s3:::{bucket}"
    statements = [{
        "Effect": "Allow", "Action": ["s3:GetObject", "s3:PutObject"],
        "Resource": [f"{arn}/*"],
    }]
    if bucket == "airedale-attachments":
        # HEAD of an absent key needs ListBucket to distinguish 404 from 403.
        uuid = "????????-????-????-????-????????????"
        statements.extend([
            {"Effect": "Allow", "Action": ["s3:GetBucketVersioning", "s3:ListBucket"],
             "Resource": [arn]},
            {"Effect": "Allow", "Action": ["s3:DeleteObject"],
             "Resource": [f"{arn}/{uuid}/{uuid}"]},
        ])
    return {"Version": "2012-10-17", "Statement": statements}


class RenderError(Exception):
    pass


def require(condition, reason):
    if not condition:
        raise RenderError(reason)


def command(args, reason, timeout=60):
    # Subprocess output can include credentials or URLs. Keep it off the
    # terminal, including stderr from Docker, mc and OpenSSL.
    try:
        return subprocess.run(
            args, check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
            stdin=subprocess.DEVNULL, timeout=timeout
        ).stdout
    except (OSError, subprocess.SubprocessError):
        raise RenderError(reason) from None


def docker(*args, timeout=60):
    return command(["docker", *args], f"Docker {args[0]} failed", timeout)


def digest(path):
    value = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            value.update(chunk)
    return value.hexdigest()


def private_dir(path, vault=False):
    require(path.resolve() == path, f"linked private directory: {path.name}")
    path.mkdir(parents=True, exist_ok=True, mode=0o700)
    info = path.lstat()
    forbidden = 0o067 if vault else 0o077
    require(stat.S_ISDIR(info.st_mode) and not info.st_mode & forbidden
            and (vault or info.st_uid == os.getuid()),
            f"unsafe private directory: {path.name}")
    return path


def private_file(path):
    info = path.lstat()
    require(stat.S_ISREG(info.st_mode) and info.st_uid == os.getuid()
            and not info.st_mode & 0o077 and info.st_nlink == 1,
            f"unsafe private file: {path.name}")
    return path


def write_private(path, data, *, preserve=False):
    if path.exists() or path.is_symlink():
        private_file(path)
        if preserve or path.read_bytes() == data:
            return path
    # Publish complete files. Unchanged bind-mounted files keep their inode.
    fd, temp = tempfile.mkstemp(dir=path.parent, prefix=".render-")
    try:
        with os.fdopen(fd, "wb") as output:
            output.write(data)
            output.flush()
            os.fsync(output.fileno())
        os.replace(temp, path)
    finally:
        if os.path.exists(temp):
            os.unlink(temp)
    return path


def write_json(path, value, *, preserve=False):
    return write_private(path, (json.dumps(value, indent=2) + "\n").encode(), preserve=preserve)


def prometheus_config(service):
    require(service in METRICS_SERVICES, "invalid metrics service")
    return {
        "global": {"scrape_interval": "5s", "scrape_timeout": "3s"},
        "scrape_configs": [{
            "job_name": service,
            "metrics_path": "/metrics",
            "follow_redirects": False,
            "static_configs": [{"targets": [METRICS_ADDR]}],
            "metric_relabel_configs": [{
                "source_labels": ["__name__", "status_class"],
                "regex": "http_requests_total;[1-5]xx", "action": "keep",
            }, {
                "regex": "__name__|job|instance|status_class", "action": "labelkeep",
            }],
            "sample_limit": 5,
        }],
    }


def password(path):
    value = private_file(path).read_text().removesuffix("\n")
    require(12 <= len(value.encode()) <= 4096 and not any(c in value for c in "\r\n\0"),
            f"invalid password file: {path.name}")
    return value


def write_env(path, values):
    for value in values.values():
        require(not any(c in value for c in "\r\n\0"), "invalid environment value")
    return write_private(path, "".join(f"{key}={value}\n" for key, value in values.items()).encode())


def scoped_env(path, name):
    allowed = SCOPE_FIELDS.get(name, ())
    if not path.exists() and not path.is_symlink():
        return {}
    values = {}
    for line in private_file(path).read_text().split("\n"):
        key, sep, value = line.partition("=")
        if sep and key in allowed:
            values[key] = value
    return values


def bind(source, target, read_only=True):
    return {
        "type": "bind", "source": str(source), "target": target, "read_only": read_only,
        "bind": {"create_host_path": False},
    }


def volume(source, target):
    return {"type": "volume", "source": source, "target": target, "volume": {"nocopy": True}}


def env_file(path):
    return {"path": str(path), "format": "raw"}


def openssl(*args):
    return command(["openssl", *map(str, args)], "TLS generation or verification failed")


def cert_pair(directory, ca_dir, name, aliases=(), minio=False):
    private_dir(directory)
    cert = directory / ("public.crt" if minio else "server.crt")
    key = directory / ("private.key" if minio else "server.key")
    if not any(path.exists() or path.is_symlink() for path in (cert, key)):
        with tempfile.TemporaryDirectory(dir=directory) as tmp:
            tmp = Path(tmp)
            extensions = tmp / "extensions"
            names = [name, *aliases, "localhost"]
            extensions.write_text(
                "authorityKeyIdentifier=keyid:always,issuer\n"
                "basicConstraints=critical,CA:FALSE\n"
                "keyUsage=critical,digitalSignature,keyEncipherment\n"
                "extendedKeyUsage=serverAuth\nsubjectAltName="
                + ",".join(f"DNS:{n}" for n in names) + ",IP:127.0.0.1\n"
            )
            openssl("req", "-new", "-newkey", "rsa:2048", "-nodes", "-subj", f"/CN={name}",
                    "-keyout", tmp / "key", "-out", tmp / "request")
            openssl("x509", "-req", "-in", tmp / "request", "-CA", ca_dir / "ca.crt",
                    "-CAkey", ca_dir / "ca.key", "-set_serial", "0x" + secrets.token_hex(16),
                    "-days", "3650", "-sha256", "-extfile", extensions, "-out", tmp / "cert")
            write_private(key, (tmp / "key").read_bytes())
            write_private(cert, (tmp / "cert").read_bytes())
    private_file(cert)
    private_file(key)
    for hostname in (name, *aliases, "localhost"):
        openssl("verify", "-CAfile", ca_dir / "ca.crt", "-verify_hostname", hostname, cert)
    openssl("verify", "-x509_strict", "-CAfile", ca_dir / "ca.crt", "-verify_ip", "127.0.0.1", cert)
    require(openssl("x509", "-in", cert, "-pubkey", "-noout") ==
            openssl("pkey", "-in", key, "-pubout"), "TLS certificate/key mismatch")
    if minio:
        write_private(private_dir(directory / "CAs") / "ca.crt", (ca_dir / "ca.crt").read_bytes())


def ca_pair(directory, run_id):
    cert, key = directory / "ca.crt", directory / "ca.key"
    if not any(path.exists() or path.is_symlink() for path in (cert, key)):
        with tempfile.TemporaryDirectory(dir=directory) as tmp:
            tmp = Path(tmp)
            openssl("req", "-x509", "-newkey", "rsa:3072", "-nodes", "-sha256", "-days", "3650",
                    "-subj", f"/CN=airedale-v1-{run_id}", "-set_serial", "0x" + secrets.token_hex(16),
                    "-addext", "subjectKeyIdentifier=hash",
                    "-addext", "basicConstraints=critical,CA:TRUE",
                    "-addext", "keyUsage=critical,keyCertSign,cRLSign",
                    "-keyout", tmp / "key", "-out", tmp / "cert")
            write_private(key, (tmp / "key").read_bytes())
            write_private(cert, (tmp / "cert").read_bytes())
    private_file(cert)
    private_file(key)
    openssl("verify", "-CAfile", cert, cert)
    require(openssl("x509", "-in", cert, "-pubkey", "-noout") ==
            openssl("pkey", "-in", key, "-pubout"), "CA certificate/key mismatch")


NGINX_MAIN = """worker_processes 1;
pid /tmp/nginx.pid;
error_log stderr crit;
events { worker_connections 1024; }
"""
NGINX_HTTP = """    include /etc/nginx/mime.types;
    default_type application/octet-stream;
    access_log off;
    server_tokens off;
    client_body_temp_path /tmp/client_body;
    proxy_temp_path /tmp/proxy;
    fastcgi_temp_path /tmp/fastcgi;
    uwsgi_temp_path /tmp/uwsgi;
    scgi_temp_path /tmp/scgi;
    client_max_body_size 32m;
    resolver 127.0.0.11 ipv6=off valid=5s;
    resolver_timeout 5s;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header Connection "";
    proxy_set_header X-Forwarded-Proto https;
    proxy_set_header X-Forwarded-For $remote_addr;
    proxy_set_header X-Request-ID $request_id;
    proxy_buffering off;
    proxy_request_buffering off;
    proxy_connect_timeout 5s;
    proxy_read_timeout 120s;
    proxy_send_timeout 120s;
"""


def proxy_location(path, upstream, *, prefix=False, tls_name=None):
    modifier = "^~" if prefix else "="
    lines = [
        f"        location {modifier} {path} {{",
        f"            set $backend {upstream};",
        "            proxy_pass $backend;",
    ]
    if tls_name:
        lines.extend([
            "            proxy_ssl_server_name on;",
            f"            proxy_ssl_name {tls_name};",
            "            proxy_ssl_verify on;",
            f"            proxy_ssl_trusted_certificate {CA};",
        ])
    return "\n".join([*lines, "        }"]) + "\n"


def gateway_config(sites, direct_webhook, trial_pull=False):
    config = NGINX_MAIN + "http {\n" + NGINX_HTTP
    for site in sites:
        route = LAYOUT["routes"][site]
        port = LAYOUT["services"]["gateway"]["ports"][site]["port"]
        config += f"""    server {{
        listen {port} ssl;
        ssl_certificate /run/v1/tls/server.crt;
        ssl_certificate_key /run/v1/tls/server.key;
        ssl_protocols TLSv1.2 TLSv1.3;
        root /opt/v1/web/{site};
        index index.html;
        location = /healthz {{ default_type text/plain; return 200 "ok\\n"; }}
"""
        for path in route["paths"]:
            config += proxy_location(path, route["upstream"], prefix=path.endswith("/"))
        if site == "collie":
            agent = LAYOUT["routes"]["agent"]
            for path in agent["paths"]:
                config += proxy_location(path, agent["upstream"])
            if trial_pull:
                trial = LAYOUT["routes"]["trial"]
                for path in agent["paths"]:
                    config += proxy_location(trial["prefix"] + path, trial["upstream"] + path + "$is_args$args")
            config += "        location /trial/ { return 404; }\n"
            if direct_webhook:
                webhook = LAYOUT["routes"]["directWebhook"]
                for path in webhook["paths"]:
                    config += proxy_location(path, webhook["upstream"], prefix=True, tls_name="collie-native")
        config += """        location /api/ { return 404; }
        location /mcp { return 404; }
        location /bridge { return 404; }
        location /webhooks/ { return 404; }
        location / { try_files $uri $uri/ /index.html; }
    }
"""
    return config + "}\n"


def runtime_config():
    config = NGINX_MAIN + "http {\n" + NGINX_HTTP + "    server {\n        listen 8088;\n"
    for path in LAYOUT["routes"]["agent"]["paths"]:
        config += proxy_location(path, "http://127.0.0.1:8087")
    return config + "        location / { return 404; }\n    }\n}\n"


def dmz_config(address):
    config = NGINX_MAIN + "stream {\n    resolver 127.0.0.11 ipv6=off valid=5s;\n"
    for port in LAYOUT["services"]["dmz-egress"]["ports"].values():
        config += f"""    server {{
        listen {address}:{port['port']};
        set $backend {port['target']};
        proxy_pass $backend;
        proxy_connect_timeout 5s;
        proxy_timeout 120s;
    }}
"""
    return config + "}\n"


class Run:
    def __init__(self, run_id):
        require(Path.cwd().resolve() == ROOT, "run render.py from the repository root")
        require(re.fullmatch(LAYOUT["local"]["runIdPattern"], run_id), "invalid run ID")
        self.run_id = run_id
        self.project = LAYOUT["local"]["project"].format(runId=run_id)
        self.private = ROOT / ".feedback-desk/v1" / run_id / "private"
        require(self.private.is_dir() and self.private.resolve() == self.private, "missing private run")
        private_dir(self.private)
        self.state = json.loads(private_file(self.private / "state.json").read_text())
        self.uid = os.getuid()
        self.gid = os.getgid()
        self.vault_uid = 65532 if self.uid != 65532 else 65533
        require(self.uid > 0 and self.state["ownerUid"] == self.uid
                and self.state["runId"] == run_id and self.state["project"] == self.project,
                "run owner or identity mismatch")
        self.user = f"{self.uid}:{self.gid}"
        self.scenario = LAYOUT["scenarios"][self.state["scenario"]]
        self.sites = [site for site in ("airedale", "collie") if site in self.scenario["profiles"]]
        release = Path(self.state["releaseDir"])
        require(release.is_absolute() and release.is_dir(), "absolute releaseDir required")
        self.release = release.resolve()
        manifest_path = self.release / "manifest.json"
        require(digest(manifest_path) == self.state["manifestSha256"].removeprefix("sha256:"),
                "release manifest digest mismatch")
        self.manifest = json.loads(manifest_path.read_text())
        require(self.manifest["layoutVersion"] == LAYOUT["layoutVersion"]
                and re.fullmatch("[0-9a-f]{40}", self.state["sha"])
                and self.manifest["sha"] == self.state["sha"]
                and self.manifest["platform"] == self.state["platform"] == LAYOUT["release"]["platform"],
                "release version or platform mismatch")
        if "collie" in self.sites:
            self.verify_ai_inputs()
        self.profiles = ["infra", *self.scenario["profiles"]]
        if "collie" in self.sites:
            self.profiles += ["runtime", "runner"]
        # Infra is a staging profile of the selected scenarios, not a way to
        # provision databases that were not allocated by local.sh.
        # The observability entry manages a collector in each enabled HTTP
        # service's namespace. The main Compose project owns the business
        # services and their existing networks only.
        selected = list(self.scenario["profiles"])
        if "collie" in self.sites:
            selected += ["runtime", "runner"]
        self.services = {
            name: spec for name, spec in LAYOUT["services"].items()
            if any(name in LAYOUT["profiles"][profile] for profile in selected)
        }
        self.buckets = {
            name: spec for name, spec in LAYOUT["storage"]["buckets"].items()
            if spec["service"] in self.services
        }
        self.volumes = [LAYOUT["databases"][db]["volume"] for db in self.scenario["databases"]]
        self.volumes += [spec["volume"] for spec in self.services.values() if "volume" in spec]
        self.env = self.private / "env"
        self.config = self.private / "config"
        observability = os.environ.get(OBSERVABILITY_ENV, "")
        require(observability in ("", "1"), "invalid observability setting")
        self.metrics_enabled = observability == "1"
        self.tls = self.private / "tls"
        self.secrets = self.private / "secrets"
        # local.sh supplies the already verified Unix-socket Docker endpoint.
        # A direct invocation must also stay on that local daemon.
        endpoint = self.state.get("dockerHost") or os.environ.get("DOCKER_HOST")
        if not endpoint:
            context = docker("context", "show").decode().strip()
            endpoint = docker("context", "inspect", context, "--format", "{{.Endpoints.docker.Host}}").decode().strip()
        require(endpoint.startswith("unix://") and Path(endpoint.removeprefix("unix://")).is_socket(),
                "local Docker Unix socket required")
        os.environ["DOCKER_HOST"] = endpoint
        os.environ.pop("DOCKER_CONTEXT", None)
        self.networks = self.check_resources()
        self.check_images()

    def name(self, resource):
        return f"{self.project}_{resource}"

    def check_resources(self):
        resources = self.state["resources"]
        require(resources["labels"] == {OWNER_LABEL: self.run_id}, "run resource labels mismatch")
        for name in self.volumes:
            record = resources["volumes"][name]
            info = json.loads(docker("volume", "inspect", self.name(name)))[0]
            require(info["Name"] == self.name(name) and info["Driver"] == "local"
                    and not info.get("Options") and info["Labels"] == record["labels"] == resources["labels"]
                    and info["Name"] == record["name"] and info["CreatedAt"] == record["createdAt"],
                    f"volume owner or driver mismatch: {name}")
        infos = {}
        active = {network for spec in self.services.values() for network in spec.get("networks", [])}
        if "airedale" not in self.sites:
            active.discard("airedale-edge")
        if "collie" not in self.sites:
            active.discard("collie-edge")
        active.add("gateway-publish")
        if "receiver" in self.services:
            active.add("receiver-publish")
        require(active <= resources["networks"].keys(), "missing run network")
        for name, record in resources["networks"].items():
            require(name in active, "unexpected run network")
            info = json.loads(docker("network", "inspect", record["id"]))[0]
            # An internal-only bridge cannot publish ports. The two separate
            # publish bridges have a Docker gateway, without masquerade.
            internal = name not in ("gateway-publish", "receiver-publish")
            require(info["Name"] == record["name"] == self.name(name) and info["Id"] == record["id"]
                    and info["Labels"] == record["labels"] == resources["labels"]
                    and info["Driver"] == "bridge" and not info.get("EnableIPv6")
                    and info["Internal"] == record["internal"] == internal
                    and [item["Subnet"] for item in info["IPAM"]["Config"]] == [record["subnet"]]
                    and info["Options"].get("com.docker.network.bridge.enable_ip_masquerade") == "false"
                    and (internal or info["Options"].get("com.docker.network.bridge.host_binding_ipv4") == "127.0.0.1"),
                    f"network identity or isolation mismatch: {name}")
            infos[name] = info
        return infos

    def check_images(self):
        images = {spec.get("image", "go-service") for spec in self.services.values()
                  if spec["stage"] not in ("opt-in", "job")}
        if self.metrics_enabled:
            images.add("prometheus")
        for name in sorted(images):
            spec = LAYOUT["release"]["images"][name]
            info = json.loads(docker("image", "inspect", spec["ref"]))[0]
            require(info["Id"] == spec["id"] == self.manifest["images"][name]
                    and f"{info['Os']}/{info['Architecture']}" == self.state["platform"],
                    f"image ID or platform mismatch: {name}")

    def verify_ai_inputs(self):
        release = LAYOUT["release"]
        inputs = json.loads(self.release_path(release["buildInputs"]).read_text())
        workers = {name: release["artifacts"][name]["path"] for name in release["aiWorkers"]}
        require(inputs["sha"] == self.manifest["sha"] and inputs["workers"] == workers
                and inputs.get("aiModules") == release["aiModules"]
                and set(workers.values()) <= self.manifest["files"].keys()
                and {"go.work", "go.work.sum", "services/collie/go.mod", "services/collie/go.sum",
                     "contracts/agents/routing/go.mod"} <= inputs["sha256"].keys()
                and not any(path.startswith("contracts/agents/corgi/sdks/go/") for path in self.manifest["files"]),
                "AI worker or dependency inventory mismatch")

    def release_path(self, relative):
        path = self.release / relative
        require(path.exists() and path.resolve() == path, "missing or linked release artifact")
        files = self.manifest["files"]
        if path.is_dir():
            prefix = relative.rstrip("/") + "/"
            expected = {name for name in files if name.startswith(prefix)}
            actual = {p.relative_to(self.release).as_posix() for p in path.rglob("*") if p.is_file()}
            require(expected and actual == expected, "release web artifact contents mismatch")
        else:
            actual = {relative}
        for name in actual:
            file = self.release / name
            require(file.resolve() == file and digest(file) == files.get(name),
                    "release artifact digest mismatch")
        return path

    def secret(self, name, length=32):
        path = self.secrets / name
        if not path.exists() and not path.is_symlink():
            write_private(path, (secrets.token_hex(length) + "\n").encode())
        return password(path)

    def public_origin(self):
        endpoints = self.state["endpoints"]
        gateway = endpoints.get("gateway", {})
        value = endpoints.get("gateway/collie") or (gateway.get("collie") if isinstance(gateway, dict) else None)
        if isinstance(value, dict):
            value = value.get("origin") or value.get("url")
        if not value:
            return ""
        if not value.startswith("https://"):
            value = "https://" + value
        parsed = urlsplit(value)
        require(parsed.hostname == "127.0.0.1" and parsed.port
                and value == f"https://127.0.0.1:{parsed.port}", "invalid Collie public origin")
        return value

    def prepare(self):
        for directory in (self.env, self.config, self.tls, self.secrets):
            private_dir(directory)
        private_dir(self.private / "journal")
        private_dir(self.private / "runner")
        ca_pair(self.tls, self.run_id)
        names = {"gateway": ()}
        if "collie" in self.sites:
            names["source-fixture"] = ("dmz-egress",) if "receiver" in self.services else ()
        for service in ("airedale-s3", "collie-s3", "collie-native", "receiver"):
            if service in self.services:
                names[service] = ("dmz-egress",) if service == "receiver" else ()
        for name, aliases in names.items():
            cert_pair(self.tls / name, self.tls, name, aliases, minio=name.endswith("-s3"))
        for name in ("start.sh", "storage.sh"):
            write_private(self.config / name, (HERE / name).read_bytes())
        write_private(self.config / "passwd", (
            f"root:x:0:0:root:/root:/bin/sh\n"
            f"v1service:x:{self.uid}:{self.gid}:service:/tmp:/bin/sh\n"
            f"v1vault:x:{self.vault_uid}:{self.gid}:vault:/tmp:/bin/sh\n"
        ).encode())
        group = f"root:x:0:\nv1shared:x:{self.gid}:v1service,v1vault\n"
        if self.gid == 0:
            group = "v1shared:x:0:v1service,v1vault\n"
        write_private(self.config / "group", group.encode())
        if "collie" in self.sites:
            private_dir(self.private / "runtime/vault", vault=True)
            private_dir(self.private / "data/collie/uploads")
            for name in ("native", "airedale-tokens", "vault-external"):
                private_dir(self.config / name)
            write_json(self.config / "collie-native.json", [], preserve=True)
            write_json(self.config / "collie-analysis.json", {}, preserve=True)
            write_json(self.config / "collie-repair.json", {}, preserve=True)
            write_json(self.config / "collie-vault.json", {
                "MAC": base64.b64encode(secrets.token_bytes(32)).decode(),
                "Keys": {"v1": base64.b64encode(secrets.token_bytes(32)).decode()},
                "External": {},
            }, preserve=True)
            write_private(self.config / "runtime-edge.conf", runtime_config().encode())
        if "receiver" in self.services:
            write_json(self.config / "receiver.json", [], preserve=True)
            write_private(self.config / "dmz-egress.conf", dmz_config(self.dmz_address()).encode())
        direct = self.scenario["nativeIngress"] == "direct"
        if direct:
            routes = json.loads(private_file(self.config / "collie-native.json").read_text())
            direct = any(route.get("Ingress") == "direct" for route in routes)
        trial = "collie" in self.sites and scoped_env(
            self.env / "collie-management.env", "collie-management").get("COLLIE_TRIAL_PULL")
        write_private(self.config / "gateway.conf", gateway_config(self.sites, direct, bool(trial)).encode())
        if self.metrics_enabled:
            for name in METRICS_SERVICES:
                if name in self.services:
                    write_json(self.config / f"prometheus-{name}.yml", prometheus_config(name))
        for bucket, spec in self.buckets.items():
            require(spec["principal"] == bucket, "unexpected storage principal")
            self.secret(f"{bucket}.txt")
            write_json(self.config / f"{bucket}-policy.json", bucket_policy(bucket))

    def dmz_address(self):
        network = self.networks["collie-edge"]
        configs = [c for c in network["IPAM"]["Config"] if ":" not in c["Subnet"]]
        require(len(configs) == 1, "one collie-edge IPv4 subnet required")
        ipam = configs[0]
        subnet = ipaddress.ip_network(ipam["Subnet"])
        reserved = {ipam.get("Gateway"), *(ipam.get("AuxiliaryAddresses") or {}).values()}
        for number in range(int(subnet.broadcast_address) - 1, int(subnet.network_address), -1):
            address = str(ipaddress.ip_address(number))
            if address not in reserved:
                return address
        raise RenderError("collie-edge subnet has no static address")

    def postgres(self, name, spec, service):
        db = spec["database"]
        service.update(
            user="0:0", cap_add=ROOT_CAPS,
            env_file=[env_file(private_file(self.env / f"{name}.env"))],
            tmpfs=[TMP, "/var/run/postgresql:rw,nosuid,nodev,mode=3775"],
        )
        service["environment"].update(
            POSTGRES_USER="postgres", POSTGRES_DB=db, POSTGRES_HOST_AUTH_METHOD="scram-sha-256",
            POSTGRES_INITDB_ARGS="--encoding=UTF8 --locale=C --auth-host=scram-sha-256",
        )
        service["volumes"].append(volume(LAYOUT["databases"][db]["volume"], LAYOUT["storage"]["postgresMount"]))
        service["healthcheck"] = {"test": ["CMD", *spec["health"]["exec"]],
                                  "interval": "2s", "timeout": "3s", "retries": 30}

    def minio(self, name, spec, service):
        env = {
            "MINIO_ROOT_USER": self.secret(f"{name}-root-user.txt", length=10),
            "MINIO_ROOT_PASSWORD": self.secret(f"{name}-root-password.txt"),
            "MINIO_REGION_NAME": LAYOUT["storage"]["s3Region"],
            "MINIO_BROWSER": "off", "MINIO_UPDATE": "off", "MC_CONFIG_DIR": "/tmp/mc",
        }
        env["MC_HOST_v1"] = f"https://{env['MINIO_ROOT_USER']}:{env['MINIO_ROOT_PASSWORD']}@{name}:9000"
        env.update(TLS_ENV)
        service.update(
            user="0:0", cap_add=[*ROOT_CAPS, "SYS_CHROOT"],
            entrypoint=["/bin/sh", "/run/v1/storage.sh", "serve", str(self.uid), str(self.gid)],
            env_file=[env_file(write_env(self.env / f"{name}.env", env))],
            healthcheck={"test": ["CMD-SHELL", "mc ready v1 >/dev/null 2>&1"]},
        )
        service["volumes"] += [
            volume(spec["volume"], LAYOUT["storage"]["s3Mount"]),
            bind(self.config / "storage.sh", "/run/v1/storage.sh"),
            bind(self.tls / name, "/run/v1/minio-certs"),
            bind(self.tls / "ca.crt", CA),
        ]

    def bootstrap_entrypoint(self, service, mode):
        service["user"] = "0:0"
        service["cap_add"] = ["DAC_OVERRIDE", "SETUID", "SETGID", "NET_ADMIN"] if mode == "isolated" else ROOT_CAPS
        service["entrypoint"] = ["/bin/sh", "/run/v1/start.sh", mode]
        service["volumes"] += [
            bind(self.config / "start.sh", "/run/v1/start.sh"),
            bind(self.config / "passwd", "/etc/passwd"),
            bind(self.config / "group", "/etc/group"),
        ]

    def service_tls(self, name, service):
        service["volumes"] += [
            bind(self.tls / name / "server.crt", "/run/v1/tls/server.crt"),
            bind(self.tls / name / "server.key", "/run/v1/tls/server.key"),
        ]

    def application(self, name, spec, service):
        # The nginx base image defaults to SIGQUIT. Go services and the
        # Vault supervisor need SIGTERM, while nginx keeps its own default.
        service["stop_signal"] = "SIGTERM"
        db, role = spec["database"], spec["role"]
        login = LAYOUT["databases"][db]["roles"][role]
        secret = quote(password(self.secrets / f"{db}-{role}.txt"), safe="")
        database_url = f"postgresql://{login}:{secret}@{db}-db:5432/{db}?sslmode=disable"
        path = self.env / f"{name}.env"
        scope = scoped_env(path, name)
        require(scope.get("COLLIE_CORGI_DISPATCH", "rudy") in ("rudy", "legacy"),
                "invalid Corgi dispatch mode")
        require(not scope.get("COLLIE_TRIAL_PULL") or scope.get("COLLIE_AGENT_SERVICES"),
                "trial pull requires agent services")
        ai_files = {
            "COLLIE_AGENT_SERVICES": "collie-agent-services.json",
            "COLLIE_TRIAL_PULL": "collie-trial-pull.json",
            "COLLIE_ANALYSIS_CONFIG": "collie-analysis.json",
            "COLLIE_REPAIR_CONFIG": "collie-repair.json",
        }
        for key, filename in {**RETENTION_FILES, **ai_files}.items():
            if scope.get(key):
                target = "/run/v1/config/" + filename
                require(scope[key] == target, "invalid scoped file path")
                service["volumes"].append(bind(private_file(self.config / filename), target))
        if scope.get("COLLIE_AGENT_SERVICES"):
            keys = private_dir(self.config / "agent-keys")
            for entry in keys.iterdir():
                private_file(entry)
            service["volumes"].append(bind(keys, "/run/v1/agent-keys"))
        if any(scope.get(key) for key in ai_files):
            journal = private_dir(self.private / "journal" / name)
            service["volumes"].append(bind(journal, "/run/v1/journal", False))
        env = {**scope, **spec.get("env", {})}
        if self.metrics_enabled and name in METRICS_SERVICES:
            env["METRICS_ADDR"] = METRICS_ADDR
        artifact = LAYOUT["release"]["artifacts"][spec["artifact"]]["path"]
        binary = self.release_path(artifact)
        manifest = LAYOUT["databases"][db]["releaseDir"] + "/manifest.json"
        if role == "vault":
            env["COLLIE_VAULT_URL"] = database_url
            self.bootstrap_entrypoint(service, "vault")
            require(binary.stat().st_mode & 0o005 == 0o005, "vault release binary requires read/execute access")
            # Docker's init process forwards SIGTERM across the Vault UID
            # boundary. The unprivileged Vault process has no effective caps.
            service["cap_add"] = [*ROOT_CAPS, "KILL"]
            service["init"] = True
            service["tmpfs"].append("/run/v1/config:mode=0700")
            service["volumes"] += [
                bind(binary, "/opt/v1/bin/collie-vault"),
                bind(self.config / "collie-vault.json", "/run/v1/bootstrap/vault.json"),
                bind(self.config / "vault-external", "/run/v1/vault-external"),
                bind(self.private / "runtime/vault", "/run/v1/vault", False),
            ]
        else:
            env.update(TLS_ENV)
            env["DATABASE_URL"] = database_url
            env["DB_MANIFEST"] = "/opt/v1/" + manifest
            service["volumes"] += [bind(binary, "/opt/v1/" + artifact), bind(self.tls / "ca.crt", CA),
                                   bind(self.release_path(manifest), env["DB_MANIFEST"])]
        if name == "airedale-api":
            env.update(AIREDALE_S3_ACCESS_KEY="airedale-attachments",
                       AIREDALE_S3_SECRET_KEY=password(self.secrets / "airedale-attachments.txt"),
                       AIREDALE_S3_REGION=LAYOUT["storage"]["s3Region"])
        if name in ("collie-management", "collie-worker"):
            if "airedale" in self.sites:
                env.update(COLLIE_AIREDALE_ORIGIN="https://gateway:8443",
                           COLLIE_AIREDALE_TOKEN_DIR="/run/v1/airedale-tokens")
                service["volumes"].append(bind(self.config / "airedale-tokens", env["COLLIE_AIREDALE_TOKEN_DIR"]))
        if name in ("collie-management", "collie-worker", "collie-native"):
            service["volumes"] += [
                bind(self.config / "collie-native.json", "/run/v1/config/collie-native.json"),
                bind(self.config / "native", "/run/v1/native"),
            ]
        if name == "collie-management":
            env["COLLIE_PUBLIC_ORIGIN"] = self.public_origin()
            if "receiver" in self.services:
                env["COLLIE_RECEIVER_ORIGIN"] = "https://receiver:8443"
            service["volumes"] += [
                bind(self.private / "runtime/vault", "/run/v1/vault"),
                bind(self.private / "data/collie/uploads", LAYOUT["storage"]["collieUploadMount"], False),
            ]
        if name in ("collie-management", "collie-repair"):
            bucket = "collie-evidence" if name == "collie-management" else "collie-artifacts"
            key = "COLLIE_EVIDENCE_SECRET_FILE" if name == "collie-management" else "COLLIE_ARTIFACTS_SECRET_FILE"
            env.update(COLLIE_S3_ENDPOINT="https://collie-s3:9000",
                       COLLIE_S3_CA_FILE="/run/secrets/collie-s3-ca.pem")
            env[key] = "/run/secrets/" + bucket
            service["volumes"] += [bind(self.tls / "ca.crt", env["COLLIE_S3_CA_FILE"]),
                                   bind(self.secrets / f"{bucket}.txt", env[key])]
        if name == "collie-native" and self.scenario["nativeIngress"] == "direct":
            env.update(COLLIE_NATIVE_ADDR="0.0.0.0:8443",
                       TLS_CERT="/run/v1/tls/server.crt", TLS_KEY="/run/v1/tls/server.key")
            self.service_tls(name, service)
        if name == "receiver":
            self.bootstrap_entrypoint(service, "isolated")
            service["volumes"].append(bind(self.config / "receiver.json", env["RECEIVER_ROUTES"]))
            self.service_tls(name, service)
        if name == "collie-repair":
            env["COLLIE_REPAIR_ROOT"] = "/run/v1/runner"
            service["volumes"] += [
                bind(self.private / "runner", env["COLLIE_REPAIR_ROOT"], False),
            ]
        service["env_file"] = [env_file(write_env(path, env))]

    def proxy(self, name, service):
        service["volumes"].append(bind(self.config / f"{name}.conf", f"/run/v1/config/{name}.conf"))
        if name == "gateway":
            self.bootstrap_entrypoint(service, "isolated")
        if name == "gateway":
            self.service_tls(name, service)
            service["volumes"].append(bind(self.tls / "ca.crt", CA))
            for site in self.sites:
                path = LAYOUT["routes"][site]["webRoot"].rstrip("/")
                service["volumes"].append(bind(self.release_path(path), "/opt/v1/" + path))
            probes = [
                f"curl -fsS --max-time 5 --cacert {CA} https://localhost:{LAYOUT['services'][name]['ports'][site]['port']}/healthz >/dev/null"
                for site in self.sites
            ]
            service["healthcheck"] = {"test": ["CMD-SHELL", " && ".join(probes)]}

    def render(self):
        self.prepare()
        template = json.loads((HERE / "compose.yaml").read_text())["services"]
        services = {}
        network_names = set()
        for name, spec in self.services.items():
            service = template[name]
            image = LAYOUT["release"]["images"][spec.get("image", "go-service")]
            service.update(
                image=image["id"], platform=self.state["platform"], pull_policy="never",
                profiles=[p for p in self.profiles if name in LAYOUT["profiles"][p]],
                labels={OWNER_LABEL: self.run_id}, user=self.user, read_only=True,
                cap_drop=["ALL"], security_opt=["no-new-privileges:true"],
                tmpfs=[TMP], dns=["127.0.0.1"], environment=dict(BASE_ENV), volumes=[],
            )
            if "networkMode" not in spec:
                service["sysctls"] = {"net.ipv4.ip_forward": "0", "net.ipv6.conf.all.disable_ipv6": "1"}
                networks = [n for n in spec["networks"] if n != "airedale-edge" or "airedale" in self.sites]
                networks = [n for n in networks if n != "collie-edge" or "collie" in self.sites]
                if name in ("gateway", "receiver") and f"{name}-publish" not in networks:
                    networks.append(f"{name}-publish")
                service["networks"] = {n: {} for n in networks}
                if name == "dmz-egress":
                    service["networks"]["collie-edge"]["ipv4_address"] = self.dmz_address()
                network_names.update(networks)
            else:
                service.pop("dns")
            if spec.get("image") == "postgres":
                self.postgres(name, spec, service)
            elif spec.get("image") == "s3":
                self.minio(name, spec, service)
            elif "artifact" in spec:
                self.application(name, spec, service)
            elif spec.get("image") == "proxy":
                self.proxy(name, service)
            ports = [
                {"target": value["port"], "published": "0", "host_ip": "127.0.0.1", "protocol": "tcp"}
                for value in spec["ports"].values()
                if value["publish"] and ("profile" not in value or value["profile"] in self.sites)
            ]
            if ports:
                service["ports"] = ports
            if "healthcheck" in service:
                health = {"interval": "5s", "timeout": "15s", "retries": 12, "start_period": "10s"}
                health.update(service["healthcheck"])
                service["healthcheck"] = health
            services[name] = service
        networks = {
            name: {"external": True, "name": self.networks.get(name, {}).get("Name", self.name(name))}
            for name in sorted(network_names)
        }
        model = {
            "name": self.project, "services": services, "networks": networks,
            "volumes": {name: {"external": True, "name": self.name(name)} for name in self.volumes},
        }
        # Compose interpolates YAML values, including shell healthchecks.
        # JSON is a YAML subset and lets the isolated Python use its stdlib.
        write_private(self.private / "compose.yaml", (json.dumps(model, indent=2).replace("$", "$$") + "\n").encode())

    def storage_job(self, service, entrypoint, mounts, arguments, *, root=False, timeout=120):
        image = LAYOUT["release"]["images"]["s3" if root else "proxy"]["id"]
        network = service.removesuffix("-s3") + "-data"
        name = f"{self.project}-storage-{secrets.token_hex(6)}"
        args = [
            "run", "--rm", "--name", name, "--pull", "never", "--platform", self.state["platform"],
            "--label", f"{OWNER_LABEL}={self.run_id}", "--network", self.networks[network]["Id"],
            "--dns", "127.0.0.1", "--user", self.user, "--read-only", "--tmpfs", TMP,
            "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--entrypoint", entrypoint,
        ]
        for key, value in BASE_ENV.items():
            args += ["--env", f"{key}={value}"]
        if root:
            args += ["--env-file", str(private_file(self.env / f"{service}.env"))]
        for path, target in mounts:
            args += ["--mount", f"type=bind,src={private_file(path)},dst={target},readonly"]
        try:
            command(["docker", *args, image, *arguments], f"storage job failed: {service}", timeout)
        except RenderError:
            # The CLI can time out while the one-shot container is still
            # running. Only reclaim this newly named, run-labelled job.
            probe = subprocess.run(["docker", "ps", "-aq", "--filter", f"name=^{name}$",
                                    "--filter", f"label={OWNER_LABEL}={self.run_id}"],
                                   capture_output=True, text=True)
            if probe.returncode == 0 and probe.stdout.strip():
                subprocess.run(["docker", "rm", "-f", probe.stdout.strip()], capture_output=True)
            raise

    def storage(self):
        private_file(self.private / "compose.yaml")
        for service in ("airedale-s3", "collie-s3"):
            buckets = [name for name, spec in self.buckets.items() if spec["service"] == service]
            if not buckets:
                continue
            containers = docker("ps", "-q", "--filter", f"label={OWNER_LABEL}={self.run_id}",
                                "--filter", f"label=com.docker.compose.project={self.project}",
                                "--filter", f"label=com.docker.compose.service={service}").decode().split()
            require(len(containers) == 1, f"start the run's {service} before storage")
            info = json.loads(docker("inspect", containers[0]))[0]
            require(info["Image"] == LAYOUT["release"]["images"]["s3"]["id"], "storage image mismatch")
            ca = [(self.tls / "ca.crt", CA)]
            self.storage_job(service, "/usr/bin/curl", ca, [
                "-fsS", "--retry", "10", "--retry-connrefused", "--retry-delay", "1",
                "--max-time", "5", "--cacert", CA, f"https://{service}:9000/minio/health/ready",
            ])
            mounts = [*ca, (self.config / "storage.sh", "/run/v1/storage.sh")]
            for bucket in buckets:
                mounts.extend([
                    (self.config / f"{bucket}-policy.json", f"/run/v1/storage/{bucket}.json"),
                    (self.secrets / f"{bucket}.txt", f"/run/v1/storage/{bucket}.txt"),
                ])
            self.storage_job(service, "/bin/sh", mounts, ["/run/v1/storage.sh", "init", *buckets],
                             root=True, timeout=240)


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("run_id")
    parser.add_argument("action", choices=("storage",), nargs="?")
    args = parser.parse_args()
    try:
        run = Run(args.run_id)
        if args.action == "storage":
            run.storage()
        else:
            run.render()
    except RenderError as error:
        print(f"render: {error}", file=sys.stderr)
        return 1
    except (OSError, ValueError, KeyError, TypeError):
        print("render: invalid or unavailable private deployment input", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
