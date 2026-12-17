"""Bounded loopback-only HTTP API. A trusted TLS reverse proxy is required before any remote use."""

import collections
import ipaddress
import json
import math
import os
import signal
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
from validation import ACCOUNT_ID, object_keys

MAX_BODY = 16 * 1024
# Each HTTP handler has one deadline timer thread, and the private relay has at most 16 child processes.
# Keep held polls below the total cap so health/mutations retain four slots within the 96-task deployment budget.
MAX_HTTP_HANDLERS = 12
MAX_REALTIME_SYNCS = 8


class RateLimiter:
    def __init__(self, clock=time.monotonic):
        self.clock = clock
        self._entries = {}
        self._checks = 0
        self._lock = threading.Lock()

    def _sweep(self, now: float):
        for old in list(self._entries):
            old_window, events = self._entries[old]
            while events and events[0] <= now - old_window:
                events.popleft()
            if not events:
                del self._entries[old]

    def check(self, key: str, limit: int, window: int = 60):
        with self._lock:
            now = self.clock()
            self._checks += 1
            entry = self._entries.get(key)
            if entry is not None:
                old_window, events = entry
                cutoff = now - old_window
                while events and events[0] <= cutoff:
                    events.popleft()
                if not events:
                    del self._entries[key]
                    entry = None
            if self._checks >= 64 or (entry is None and len(self._entries) >= 4096):
                self._checks = 0
                self._sweep(now)
                entry = self._entries.get(key)
            if entry is None and len(self._entries) >= 4096:
                earliest = min(events[0] + old_window for old_window, events in self._entries.values())
                raise GatewayError(429, "rate_limited", retry_after=max(1, math.ceil(earliest - now)))
            if entry is None:
                events = collections.deque()
                self._entries[key] = (window, events)
            else:
                old_window, events = entry
                if old_window != window:
                    cutoff = now - window
                    while events and events[0] <= cutoff:
                        events.popleft()
                    self._entries[key] = (window, events)
            if len(events) >= limit:
                raise GatewayError(429, "rate_limited", retry_after=max(1, math.ceil(events[0] + window - now)))
            events.append(now)


class Api:
    def __init__(self, registry: Registry, *, configuration_waiter=None, clock=time.monotonic):
        self.registry = registry
        self.enrollment = DeviceEnrollment(registry)
        self.rates = RateLimiter(clock=clock)
        self.peer_rates = RateLimiter(clock=clock)
        self.configuration_waiter = configuration_waiter or registry.wait_for_configuration
        self.clock = clock
        self._realtime_lock = threading.Lock()
        self._realtime_active = set()
        self._realtime_slots = threading.BoundedSemaphore(MAX_REALTIME_SYNCS)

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

    def dispatch(self, method: str, path: str, bearer: str, body: dict, peer="local", *, legacy_realtime=False, gateway_ready=None, direct_recovery=False, handoff=False, provider_status=False):
        started = self.clock()
        self.peer_rates.check("peer:" + peer, 1024)
        if path == "/healthz" and method == "GET":
            return 200, {"status": "source-foundation"}
        if path == "/v1/enrollment/begin" and method == "POST":
            return 201, self.enrollment.begin(body, peer=peer)
        if path == "/v1/enrollment/complete" and method == "POST":
            return 201, self.enrollment.complete(body, peer=peer)
        if path == "/v1/enroll" and method == "POST":
            self.peer_rates.check("enroll:" + peer, 10)
            self.peer_rates.check("enroll:global", 60)
            object_keys(body, {"invite", "installation_name", "installation_bearer"}, {"invite"})
            require("installation_bearer" not in body or isinstance(body["installation_bearer"], str), "invalid_bearer")
            return 201, self.registry.enroll(body["invite"], body.get("installation_name", "Android"),
                                            installation_bearer=body.get("installation_bearer"))
        if path == "/v1/installation" and method == "DELETE":
            self.registry.revoke_bearer(bearer)
            self._wait_for_cleanup(started)
            return 204, None
        principal = self.registry.authenticate(bearer)
        if path.startswith("/v1/handoff/"):
            # Handoff traffic (including 404s) has its own bucket and never consumes the realtime sync budget.
            self.rates.check("handoff-all:" + principal.installation_id, 60)
        else:
            self.rates.check("installation:" + principal.installation_id, 120)
        if path == "/v1/presence/accounts" and method == "POST":
            self.rates.check("presence-claims:" + principal.installation_id, 20)
            return 200, self.registry.associate_presence(principal, body)
        if path == "/v1/presence/route" and method == "POST":
            self.rates.check("presence-route:" + principal.installation_id, 30)
            account = self.registry.attach_presence_route(principal, body)
            return 200, self._account_response(principal, account, started)
        if path == "/v1/pairing-invites" and method == "POST":
            object_keys(body, set(), set())
            self.rates.check("pairing:" + principal.installation_id, 3)
            return 201, self.registry.pairing_invite(principal)
        if path == "/v1/realtime/sync" and method == "POST":
            with self._realtime_lock:
                require(principal.installation_id not in self._realtime_active, "realtime_busy", 429)
                require(self._realtime_slots.acquire(blocking=False), "realtime_busy", 429)
                self._realtime_active.add(principal.installation_id)
            try:
                snapshot = self.registry.realtime_sync(principal, body, gateway_ready=None if legacy_realtime else gateway_ready,
                                                       direct_recovery=direct_recovery, handoff=handoff, provider_status=provider_status)
                return 200, dict(snapshot, lease_seconds=15) if legacy_realtime else snapshot
            finally:
                with self._realtime_lock:
                    self._realtime_active.remove(principal.installation_id)
                    self._realtime_slots.release()
        if path.startswith("/v1/handoff/") and method == "POST":
            action = path[len("/v1/handoff/"):]
            if action == "list":
                return 200, self.registry.handoff_list(principal, body)
            if action == "peers":
                return 200, self.registry.handoff_peers(principal, body)
            if action == "offer":
                self.rates.check("handoff-offer:" + principal.installation_id, 10)
                return 201, self.registry.handoff_offer(principal, body)
            if action in ("claim", "complete", "release", "decline", "cancel"):
                self.rates.check("handoff-action:" + principal.installation_id, 30)
                return 200, getattr(self.registry, "handoff_" + action)(principal, body)
        if path == "/v1/realtime/master" and method == "POST":
            self.rates.check("master-selection:" + principal.installation_id, 20)
            snapshot = self.registry.select_master(principal, body, direct_recovery=direct_recovery, provider_status=provider_status)
            return 200, dict(snapshot, lease_seconds=15) if legacy_realtime else snapshot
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

    def handle(self):
        self.close_connection = True
        self.handle_one_request()

    def handle_one_request(self):
        self.close_connection = True
        try:
            self.raw_requestline = self.rfile.readline(65537)
            if len(self.raw_requestline) > 65536:
                self.send_error(414)
                return
            if not self.raw_requestline:
                return
            if not self.parse_request():
                return
            self._handle()
        except (OSError, socket.timeout, TimeoutError):
            self.close_connection = True

    def send_error(self, code, message=None, explain=None):
        self.close_connection = True
        encoded = json.dumps({"error": "bad_request"}, separators=(",", ":")).encode()
        try:
            self.send_response(code)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(encoded)))
            self.send_header("Cache-Control", "no-store")
            self.send_header("X-Content-Type-Options", "nosniff")
            self.send_header("Connection", "close")
            self.end_headers()
            self.wfile.write(encoded)
        except (OSError, socket.timeout):
            pass

    @staticmethod
    def _normalize_peer(raw: str) -> str:
        addr = ipaddress.ip_address(raw)
        return str(ipaddress.ip_network((addr, 64), strict=False)) if addr.version == 6 else str(addr)

    def _handle(self):
        self.close_connection = True
        retry_after = None
        try:
            require(self.command in ("GET", "POST", "PATCH", "DELETE"), "method_not_allowed", 405)
            parts = urlsplit(self.path)
            require(not parts.scheme and not parts.netloc and not parts.query and not parts.fragment and len(parts.path) <= 256)
            authorization = self.headers.get_all("Authorization", [])
            require(len(authorization) <= 1, "unauthorized", 401)
            header = authorization[0] if authorization else ""
            bearer = header[len("Bearer "):] if header.startswith("Bearer ") else ""
            lease_headers = self.headers.get_all("X-Dringg-Realtime-Lease", [])
            require(len(lease_headers) <= 1 and (not lease_headers or lease_headers[0] == "3"), "invalid_realtime_lease")
            recovery_headers = self.headers.get_all("X-Dringg-Realtime-Direct-Recovery", [])
            require(len(recovery_headers) <= 1 and (not recovery_headers or recovery_headers[0] == "1"), "invalid_direct_recovery")
            handoff_headers = self.headers.get_all("X-Dringg-Realtime-Handoff", [])
            require(len(handoff_headers) <= 1 and (not handoff_headers or handoff_headers[0] == "1"), "invalid_handoff_header")
            provider_status_headers = self.headers.get_all("X-Dringg-Realtime-Provider-Status", [])
            require(len(provider_status_headers) <= 1 and (not provider_status_headers or provider_status_headers[0] == "1"), "invalid_provider_status")
            gateway_headers = self.headers.get_all("X-Dringg-Realtime-Gateway-Ready", [])
            require(len(gateway_headers) <= 1, "invalid_gateway_ready")
            gateway_header = gateway_headers[0] if gateway_headers else ""
            require(len(gateway_header) <= 110, "invalid_gateway_ready")
            gateway_accounts = gateway_header.split(",") if gateway_header else []
            require(len(gateway_accounts) <= 3 and len(gateway_accounts) == len(set(gateway_accounts)) and
                    all(ACCOUNT_ID.fullmatch(account) for account in gateway_accounts), "invalid_gateway_ready")
            peer = self.client_address[0]
            try:
                peer = self._normalize_peer(peer)
            except ValueError:
                pass
            if self.server.trust_proxy:
                real_ips = self.headers.get_all("X-Real-IP", [])
                require(len(real_ips) <= 1, "invalid_proxy_header")
                if real_ips and real_ips[0]:
                    try:
                        peer = self._normalize_peer(real_ips[0])
                    except ValueError:
                        raise GatewayError(400, "invalid_proxy_header") from None
            status, result = self.server.api.dispatch(self.command, parts.path, bearer, self._body(), peer,
                                                     legacy_realtime=not lease_headers, gateway_ready=set(gateway_accounts),
                                                     direct_recovery=bool(recovery_headers), handoff=bool(handoff_headers),
                                                     provider_status=bool(provider_status_headers))
        except GatewayError as error:
            status, result = error.status, {"error": error.code}
            retry_after = error.retry_after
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
            if status == 429:
                self.send_header("Retry-After", str(max(1, min(86400, retry_after or 1))))
            if isinstance(result, dict) and "lease_seconds" in result:
                self.send_header("X-Dringg-Realtime-Lease", "3")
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
        self._slots = threading.BoundedSemaphore(MAX_HTTP_HANDLERS)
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
    registry.reset_realtime()
    server = GatewayServer((os.environ.get("DG_GATEWAY_API_BIND", "127.0.0.1"), int(os.environ.get("DG_GATEWAY_API_PORT", "8080"))), registry,
                           trust_proxy=os.environ.get("DG_GATEWAY_TRUST_PROXY", "0") == "1")
    stop = threading.Event()
    def housekeeping():
        # Purges finished handoffs (and truncates the WAL) promptly even when no request arrives.
        while not stop.wait(2):
            try:
                registry.maintenance()
            except Exception:
                pass
    threading.Thread(target=housekeeping, daemon=True).start()
    def _shutdown(*_):
        threading.Thread(target=server.shutdown, daemon=True).start()
    signal.signal(signal.SIGTERM, _shutdown)
    signal.signal(signal.SIGINT, _shutdown)
    try:
        server.serve_forever(poll_interval=0.5)
    finally:
        stop.set()
        server.server_close()
        registry.close()


if __name__ == "__main__":
    main()
