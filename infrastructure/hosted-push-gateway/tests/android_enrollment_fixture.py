"""Disposable loopback-only backend for the actual Android Keystore enrollment test.

No live gateway, provider credentials, Firebase, native SIP or persistent service is used. Never logs requests.
"""

import argparse
import json
import os
from pathlib import Path
import signal
import sys
import tempfile
from http.server import BaseHTTPRequestHandler, HTTPServer

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from enrollment import DeviceEnrollment, MAX_BODY
from errors import GatewayError, require
from registry import Registry


class FixtureServer(HTTPServer):
    def handle_error(self, request, address):
        self.failures += 1


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def setup(self):
        super().setup()
        self.connection.settimeout(5)

    def dispatch(self):
        self.close_connection = True
        try:
            raw = self.headers.get("Content-Length", "0")
            require(raw.isdigit() and len(raw) < 6 and int(raw) <= MAX_BODY)
            length = int(raw)
            body = json.loads(self.rfile.read(length)) if length else {}
            require(isinstance(body, dict))
            if self.command == "POST" and self.path == "/begin":
                result = self.server.enrollment.begin(body, peer="127.0.0.1")
                self.server.begins += 1
                status = 201
            elif self.command == "POST" and self.path == "/complete":
                result = self.server.enrollment.complete(body, peer="127.0.0.1")
                self.server.completions += 1
                status = 201
            elif self.command == "DELETE" and self.path == "/installation":
                authorization = self.headers.get("Authorization", "")
                require(authorization.startswith("Bearer "), "unauthorized", 401)
                self.server.registry.revoke_bearer(authorization[7:])
                self.server.revocations += 1
                result, status = None, 204
            else:
                raise GatewayError(404, "not_found")
        except GatewayError as error:
            self.server.failures += 1
            result, status = {"error": error.code}, error.status
        except Exception:
            self.server.failures += 1
            result, status = {"error": "fixture_failure"}, 500
        data = b"" if result is None else json.dumps(result).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Connection", "close")
        self.end_headers()
        self.wfile.write(data)

    do_POST = do_DELETE = dispatch


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--ready-file", required=True)
    args = parser.parse_args()
    stopping = False

    def stop(*_):
        nonlocal stopping
        stopping = True

    for name in (signal.SIGTERM, signal.SIGINT):
        signal.signal(name, stop)
    with tempfile.TemporaryDirectory(prefix="dringg-keystore-enrollment-") as directory:
        registry = Registry(str(Path(directory) / "registry.sqlite"), os.urandom(32), sip_host="phone.dringg.com")
        server = FixtureServer(("127.0.0.1", 0), Handler)
        server.registry, server.enrollment = registry, DeviceEnrollment(registry)
        server.begins = server.completions = server.revocations = server.failures = 0
        server.timeout = 0.2
        fd = os.open(args.ready_file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(fd, "w") as handle:
            json.dump({"port": server.server_port, "pid": os.getpid()}, handle)
        try:
            while not stopping:
                server.handle_request()
        finally:
            server.server_close()
            counts = {table: registry._db.execute("SELECT COUNT(*) FROM " + table).fetchone()[0]
                      for table in ("tenants", "installations", "accounts", "devices", "tokens", "enrollment_keys", "enrollment_challenges")}
            print(json.dumps({"begins": server.begins, "verified_completions": server.completions,
                              "revocations": server.revocations, "failures": server.failures,
                              "fixture_rows_removed": all(value == 0 for value in counts.values()),
                              "provider_accounts_created": counts["accounts"]}), flush=True)
            registry.close()
    print(json.dumps({"temporary_database_removed": not Path(directory).exists()}), flush=True)


if __name__ == "__main__":
    main()
