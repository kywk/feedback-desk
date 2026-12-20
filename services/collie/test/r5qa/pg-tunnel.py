#!/usr/bin/env python3
"""Loopback-only PG connection through docker exec in a fresh QA container.

Docker's internal network has no published ports. Forward bytes to that
container's own loopback with BusyBox nc, without giving it an egress network.
"""
import os
import re
import select
import socketserver
import subprocess
import sys


class Tunnel(socketserver.BaseRequestHandler):
    def handle(self):
        command = ["docker", "exec", "-i", self.server.container, "nc", "127.0.0.1", "5432"]
        with subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                              stderr=subprocess.DEVNULL) as proc:
            try:
                while True:
                    ready, _, _ = select.select([self.request, proc.stdout], [], [])
                    if self.request in ready:
                        data = self.request.recv(65536)
                        if not data:
                            break
                        proc.stdin.write(data)
                        proc.stdin.flush()
                    if proc.stdout in ready:
                        data = os.read(proc.stdout.fileno(), 65536)
                        if not data:
                            break
                        self.request.sendall(data)
            except (BrokenPipeError, ConnectionResetError):
                pass
            finally:
                proc.terminate()
                try:
                    proc.wait(timeout=2)
                except subprocess.TimeoutExpired:
                    proc.kill()


def main():
    container, port_file = sys.argv[1:]
    if not re.fullmatch(r"air-r5qa-[0-9a-f]{16}-[a-z-]+", container):
        raise SystemExit("requires a named QA container")
    with socketserver.ThreadingTCPServer(("127.0.0.1", 0), Tunnel) as server:
        server.container = container
        server.daemon_threads = True
        with open(port_file, "x", encoding="ascii") as stream:
            stream.write(str(server.server_address[1]))
        server.serve_forever()


if __name__ == "__main__":
    main()
