"""Bounded loopback-only HTTP API. A trusted TLS reverse proxy is required before any remote use."""

import collections
import ipaddress
import json
import os
import socket
import sqlite3
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from socketserver import TCPServer
from urllib.parse import urlsplit

from crypto import load_key
from enrollment import DeviceEnrollment, MAX_BODY as ENROLLMENT_MAX_BODY
from errors import GatewayError, require
from registry import Registry
from validation import object_keys

MAX_BODY = 16 * 1024


class RateLimiter:
    def __init__(self, clock=time.monotonic):
        self.clock = clock
        self._entries = {}
        self._lock = threading.Lock()

    def check(self, key: str, limit: int, window: int = 60):
        with self._lock:
            now = self.clock()
            for old in list(self._entries):
                events = self._entries[old]
                while events and events[0] <= now - window:
                    events.popleft()
                if not events:
                    del self._entries[old]
            require(key in self._entries or len(self._entries) < 4096, "rate_limited", 429)
            events = self._entries.setdefault(key, collections.deque())
            require(len(events) < limit, "rate_limited", 429)
            events.append(now)


class Api:
    def __init__(self, registry: Registry, *, configuration_waiter=None, clock=time.monotonic):
        self.registry = registry
        self.enrollment = DeviceEnrollment(registry)
        self.rates = RateLimiter()
        self.configuration_waiter = configuration_waiter or registry.wait_for_configuration
        self.clock = clock

    def _account_response(self, principal, account, started):
        # Keep the whole operation below the Android client's five-second response timeout, including provider DNS.
        deadline = min(started + 4.5, self.clock() + 3.5)
        while True:
            generation, result, ready = self.registry.account_configuration_view(principal, account)
            if ready:
                return result
            remaining = deadline - self.clock()
            require(remaining > 0 and self.configuration_waiter(generation, remaining), "configuration_pending", 503)
            # Re-read ownership, credentials and generation after waiting. Concurrent mutation/revocation must not
            # return an old credential response, and unrelated unapplied changes conservatively share the deadline.

    def dispatch(self, method: str, path: str, bearer: str, body: dict, peer="local"):
        started = self.clock()
        self.rates.check("peer:" + peer, 120)
        if path == "/healthz" and method == "GET":
            return 200, {"status": "source-foundation"}
        if path == "/v1/enrollment/begin" and method == "POST":
            return 201, self.enrollment.begin(body, peer=peer)
        if path == "/v1/enrollment/complete" and method == "POST":
            return 201, self.enrollment.complete(body, peer=peer)
        if path == "/v1/enroll" and method == "POST":
            self.rates.check("enroll:" + peer, 10)
            self.rates.check("enroll:global", 60)
            object_keys(body, {"invite", "installation_name"}, {"invite"})
            return 201, self.registry.enroll(body["invite"], body.get("installation_name", "Android"))
        if path == "/v1/installation" and method == "DELETE":
            self.registry.revoke_bearer(bearer)
            self._wait_for_cleanup(started)
            return 204, None
        principal = self.registry.authenticate(bearer)
        self.rates.check("installation:" + principal.installation_id, 120)
        if path == "/v1/accounts":
            if method == "GET":
                return 200, {"accounts": self._account_response(principal, None, started)}
            if method == "POST":
                self.rates.check("provision:" + principal.installation_id, 5)
                account, created = self.registry.create_account(principal, body, with_created=True)
                return (201 if created else 200), self._account_response(principal, account["id"], started)
        if path.startswith("/v1/accounts/"):
            account = path[len("/v1/accounts/"):]
            if account.endswith("/status") and method == "GET":
                return 200, self.registry.account_status(principal, account[:-len("/status")])
            if method == "GET":
                return 200, self._account_response(principal, account, started)
            if method == "PATCH":
                self.rates.check("provision:" + principal.installation_id, 5)
                if "desired_enabled" in body:
                    object_keys(body, {"desired_enabled"}, {"desired_enabled"})
                    return 200, self.registry.set_account_enabled(principal, account, body["desired_enabled"])
                self.registry.update_account(principal, account, body)
                return 200, self._account_response(principal, account, started)
            if method == "DELETE":
                try:
                    self.registry.delete_account(principal, account)
                except GatewayError as error:
                    if error.status != 404:
                        raise
                    # An earlier DELETE may have committed before its response was lost. Even an idempotent
                    # not-found retry must not let the client erase its cleanup state before native reload.
                    self._wait_for_cleanup(started)
                    raise
                self._wait_for_cleanup(started)
                return 204, None
        if path == "/v1/push/token":
            if method == "POST":
                object_keys(body, {"token"}, {"token"})
                self.registry.register_token(principal, body["token"])
                return 204, None
            if method == "DELETE":
                self.registry.delete_token(principal)
                return 204, None
        if path.startswith("/v1/calls/") and method == "GET":
            require(len(path) <= 100, "not_found", 404)
            return 200, self.registry.owned_call(principal, path[len("/v1/calls/"):])
        raise GatewayError(404, "not_found")

    def _wait_for_cleanup(self, started):
        generation = self.registry.configuration_generation()
        remaining = min(3.5, started + 4.5 - self.clock())
        require(remaining > 0 and self.configuration_waiter(generation, remaining), "configuration_pending", 503)


def _json_object(pairs):
    result = {}
    for key, value in pairs:
        require(key not in result, "invalid_json")
        result[key] = value
    return result


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    server_version = "DringgGateway"
    sys_version = ""

    def log_message(self, *args):
        # BaseHTTPRequestHandler logs paths and may echo untrusted request text. Deliberately disabled.
        pass

    def _body(self):
        lengths = self.headers.get_all("Content-Length", [])
        require(len(lengths) <= 1 and not self.headers.get_all("Transfer-Encoding"), "invalid_body")
        raw_length = lengths[0] if lengths else "0"
        require(raw_length.isascii() and raw_length.isdigit() and len(raw_length) <= 6, "invalid_body")
        length = int(raw_length)
        require(length <= MAX_BODY, "body_too_large", 413)
        if self.path in ("/v1/enrollment/begin", "/v1/enrollment/complete"):
            require(length <= ENROLLMENT_MAX_BODY, "body_too_large", 413)
        if self.command not in ("POST", "PATCH"):
            require(length == 0, "unexpected_body")
            return {}
        require(length > 0 and self.headers.get_content_type() == "application/json", "json_body_required")
        raw = self.rfile.read(length)
        require(len(raw) == length, "invalid_body")
        try:
            def invalid_constant(_):
                raise GatewayError(400, "invalid_json")
            value = json.loads(raw.decode("utf-8"), object_pairs_hook=_json_object, parse_constant=invalid_constant)
        except (UnicodeError, ValueError, RecursionError):
            raise GatewayError(400, "invalid_json") from None
        require(isinstance(value, dict), "json_object_required")
        return value

    def _handle(self):
        self.close_connection = True
        try:
            require(self.command in ("GET", "POST", "PATCH", "DELETE"), "method_not_allowed", 405)
            parts = urlsplit(self.path)
            require(not parts.scheme and not parts.netloc and not parts.query and not parts.fragment and len(parts.path) <= 256)
            authorization = self.headers.get_all("Authorization", [])
            require(len(authorization) <= 1, "unauthorized", 401)
            header = authorization[0] if authorization else ""
            bearer = header[len("Bearer "):] if header.startswith("Bearer ") else ""
            peer = self.client_address[0]
            if self.server.trust_proxy and self.headers.get("X-Real-IP"):
                try:
                    peer = str(ipaddress.ip_address(self.headers["X-Real-IP"]))
                except ValueError:
                    raise GatewayError(400, "invalid_proxy_header") from None
            status, result = self.server.api.dispatch(self.command, parts.path, bearer, self._body(), peer)
        except GatewayError as error:
            status, result = error.status, {"error": error.code}
        except (socket.timeout, TimeoutError):
            status, result = 408, {"error": "request_timeout"}
        except sqlite3.OperationalError:
            status, result = 503, {"error": "temporarily_unavailable"}
        except Exception:
            # Never echo a request value, SQL exception, cryptographic exception or traceback to clients/logs.
            status, result = 500, {"error": "internal_error"}
        encoded = b"" if result is None else json.dumps(result, ensure_ascii=False, separators=(",", ":")).encode()
        try:
            self.send_response(status)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(encoded)))
            self.send_header("Cache-Control", "no-store")
            self.send_header("X-Content-Type-Options", "nosniff")
            self.send_header("Connection", "close")
            self.end_headers()
            self.wfile.write(encoded)
        except (OSError, socket.timeout):
            pass

    do_GET = do_POST = do_PATCH = do_DELETE = do_PUT = do_OPTIONS = _handle


class GatewayServer(ThreadingHTTPServer):
    daemon_threads = True
    request_queue_size = 32

    def __init__(self, address, registry: Registry, *, trust_proxy=False, request_deadline=10, configuration_waiter=None):
        require(ipaddress.ip_address(address[0]).is_loopback, "http_must_bind_loopback")
        require(0 < request_deadline <= 15, "invalid_request_deadline")
        self.api = Api(registry, configuration_waiter=configuration_waiter)
        self.trust_proxy = trust_proxy
        self._slots = threading.BoundedSemaphore(16)
        self._deadlines = {}
        self._deadline_lock = threading.Lock()
        self.request_deadline = request_deadline
        if ":" in address[0]:
            self.address_family = socket.AF_INET6
        super().__init__(address, Handler)

    def server_bind(self):
        # HTTPServer otherwise performs an unbounded reverse-DNS lookup during startup.
        TCPServer.server_bind(self)
        self.server_name = "localhost"
        self.server_port = self.server_address[1]

    def get_request(self):
        request, peer = super().get_request()
        request.settimeout(5)
        return request, peer

    def process_request(self, request, client_address):
        if not self._slots.acquire(blocking=False):
            self.shutdown_request(request)
            return
        timer = threading.Timer(self.request_deadline, self._expire_request, args=(request,))
        timer.daemon = True
        with self._deadline_lock:
            self._deadlines[request] = timer
        timer.start()
        try:
            super().process_request(request, client_address)
        except Exception:
            self._cancel_deadline(request)
            self._slots.release()
            raise

    @staticmethod
    def _expire_request(request):
        try:
            request.shutdown(socket.SHUT_RDWR)
        except OSError:
            pass

    def _cancel_deadline(self, request):
        with self._deadline_lock:
            timer = self._deadlines.pop(request, None)
        if timer is not None:
            timer.cancel()

    def process_request_thread(self, request, client_address):
        try:
            super().process_request_thread(request, client_address)
        finally:
            self._cancel_deadline(request)
            self._slots.release()

    def handle_error(self, request, client_address):
        pass


def main():
    registry = Registry(os.environ["DG_GATEWAY_DATABASE"], load_key(os.environ["DG_GATEWAY_KEY_FILE"]),
                        sip_host=os.environ["DG_GATEWAY_SIP_HOST"], sip_port=int(os.environ.get("DG_GATEWAY_SIP_PORT", "5061")))
    server = GatewayServer((os.environ.get("DG_GATEWAY_API_BIND", "127.0.0.1"), int(os.environ.get("DG_GATEWAY_API_PORT", "8080"))), registry,
                           trust_proxy=os.environ.get("DG_GATEWAY_TRUST_PROXY", "0") == "1")
    try:
        server.serve_forever(poll_interval=0.5)
    finally:
        server.server_close()
        registry.close()


if __name__ == "__main__":
    main()
