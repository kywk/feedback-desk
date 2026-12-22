"""Verify the complete, unmodified Corgi SDK even without an upstream checkout."""
from hashlib import sha1
from pathlib import Path
from subprocess import check_output
import sys

COMMIT = "872434964e2efabc7c05486f423a22094f1c5d24"
TREE = "51c592dae3144abf7e0edc851831dfa240321d9e"


def git_object(kind, data):
    return sha1(f"{kind} {len(data)}\0".encode() + data).digest()


def tree(directory):
    entries = bytearray()
    for path in sorted(directory.iterdir()):
        if path.is_symlink() or path.stat().st_mode & 0o111 and path.is_file():
            raise SystemExit(f"unexpected SDK mode: {path}")
        if path.is_dir():
            mode, digest = "40000", tree(path)
        else:
            mode, digest = "100644", git_object("blob", path.read_bytes())
        entries.extend(f"{mode} {path.name}\0".encode() + digest)
    return git_object("tree", entries)


if len(sys.argv) == 2:
    upstream = check_output(["git", "-C", sys.argv[1], "rev-parse", COMMIT + ":sdks/go"])
    if upstream.decode().strip() != TREE:
        raise SystemExit("Corgi source tree mismatch")
sdk = Path(__file__).parent / "corgi/sdks/go"
if sdk.is_symlink() or tree(sdk).hex() != TREE:
    raise SystemExit("packaged Corgi SDK mismatch")
print("Corgi SDK", COMMIT, TREE)
