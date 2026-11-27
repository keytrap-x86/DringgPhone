import contextlib
import base64
import hashlib
import http.client
import io
import json
import os
import socket
import tempfile
import threading
import unittest
from pathlib import Path

from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec

from enrollment import MAX_BODY as ENROLLMENT_MAX_BODY, signing_payload
from errors import GatewayError
from registry import Registry, credential_proof
from server import Api, GatewayServer, MAX_BODY, MAX_HTTP_HANDLERS, MAX_REALTIME_SYNCS, RateLimiter
from validation import ProviderValidator


class ApiTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.key = os.urandom(32)
        self.registry = Registry(str(Path(self.directory.name) / "registry.sqlite"), self.key, sip_host="gateway.example.com",
                                 validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
        def applied(generation, timeout):
            self.registry.mark_configuration_applied(generation)
            return True
        self.server = GatewayServer(("127.0.0.1", 0), self.registry, configuration_waiter=applied)
        self.thread = threading.Thread(target=self.server.serve_forever, kwargs={"poll_interval": 0.01}, daemon=True)
        self.thread.start()
        self.port = self.server.server_address[1]

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=2)
        self.registry.close()
        self.directory.cleanup()

    def request(self, method, path, body=None, bearer=None, raw=None, *, lease_header="3", gateway_ready="auto", direct_recovery=None):
        connection = http.client.HTTPConnection("127.0.0.1", self.port, timeout=5)
        headers = {"Content-Type": "application/json"}
        if lease_header is not None:
            headers["X-Dringg-Realtime-Lease"] = lease_header
        if direct_recovery is not None:
            headers["X-Dringg-Realtime-Direct-Recovery"] = direct_recovery
        if gateway_ready == "auto":
            # Existing unit fixtures model successful native registration in their current route mode.
            # Race tests override this with an explicit cached-direct empty set.
            gateway_ready = []
            if method == "POST" and path == "/v1/realtime/sync" and isinstance(body, dict) and isinstance(body.get("ready_accounts"), list) and isinstance(bearer, str):
                with self.registry._lock:
                    gateway_ready = [account for account in body["ready_accounts"] if isinstance(account, str) and self.registry._db.execute(
                        "SELECT 1 FROM presence_members m JOIN installations i ON i.id=m.installation WHERE i.bearer_hash=? AND m.account=? AND m.mode='gateway'",
                        (hashlib.sha256(bearer.encode()).digest(), account)).fetchone() is not None]
        if gateway_ready is not None:
            headers["X-Dringg-Realtime-Gateway-Ready"] = gateway_ready if isinstance(gateway_ready, str) else ",".join(gateway_ready)
        if bearer is not None:
            headers["Authorization"] = "Bearer " + bearer
        encoded = raw if raw is not None else json.dumps(body).encode() if body is not None else None
        try:
            connection.request(method, path, body=encoded, headers=headers)
            response = connection.getresponse()
            data = response.read()
            self.assertEqual("no-store", response.getheader("Cache-Control"))
            parsed = json.loads(data) if data else None
            if isinstance(parsed, dict) and "lease_seconds" in parsed:
                self.assertEqual("3", response.getheader("X-Dringg-Realtime-Lease"))
            return response.status, parsed
        finally:
            connection.close()

    def enroll(self):
        status, result = self.request("POST", "/v1/enroll", {"invite": self.registry.create_invite()})
        self.assertEqual(201, status)
        return result["bearer"]

    def test_realtime_pairing_and_master_handoff_through_http(self):
        phone = self.enroll()
        _, account = self.request("POST", "/v1/accounts", {"label": "Office", "provider": {
            "host": "sip.example.com", "username": "Synthetic", "password": "SyntheticPassword"}}, phone)
        self.request("POST", "/v1/push/token", {"token": "SyntheticPhoneToken"}, phone)
        mobile = {"kind": "mobile", "name": "Phone", "ready_accounts": [account["id"]]}
        status, first = self.request("POST", "/v1/realtime/sync", mobile, phone)
        self.assertEqual(200, status)
        self.assertEqual(3, first["lease_seconds"])
        status, invite = self.request("POST", "/v1/pairing-invites", {}, phone)
        self.assertEqual(201, status)
        pairing = {"invite": invite["invite"], "installation_name": "Computer", "installation_bearer": "dpi_" + "d" * 43}
        status, pc = self.request("POST", "/v1/enroll", pairing)
        self.assertEqual(201, status)
        self.assertEqual((201, pc), self.request("POST", "/v1/enroll", pairing))
        _, adopted = self.request("GET", "/v1/accounts", bearer=pc["bearer"])
        self.assertEqual(account["id"], adopted["accounts"][0]["id"])
        status, winner = self.request("POST", "/v1/realtime/sync", {
            "kind": "desktop", "name": "Computer", "ready_accounts": [account["id"]]}, pc["bearer"])
        self.assertEqual(200, status)
        self.assertEqual(pc["installation_id"], winner["accounts"][0]["master"]["installation_id"])
        _, on_phone = self.request("POST", "/v1/realtime/sync", mobile, phone)
        self.assertEqual(winner["accounts"], on_phone["accounts"])
        self.assertEqual(401, self.request("POST", "/v1/realtime/sync", mobile)[0])
        self.assertEqual(400, self.request("POST", "/v1/pairing-invites", {"tenant_id": pc["tenant_id"]}, phone)[0])

    def test_realtime_same_installation_concurrency_is_bounded(self):
        bearer = self.enroll()
        principal = self.registry.authenticate(bearer)
        self.server.api._realtime_active.add(principal.installation_id)
        try:
            self.assertEqual(429, self.request("POST", "/v1/realtime/sync", {
                "kind": "mobile", "name": "Phone", "ready_accounts": []}, bearer)[0])
        finally:
            self.server.api._realtime_active.remove(principal.installation_id)

    def test_automatic_presence_association_is_authenticated_account_scoped_http(self):
        first, second = self.enroll(), self.enroll()
        proof = credential_proof("sip.example.com", "Alice", "Alice", "sëcret")
        a = {"accounts": [{"client_account_id": "11111111-1111-4111-8111-111111111111", "label": "Phone account", "proof": proof}]}
        b = {"accounts": [{"client_account_id": "22222222-2222-4222-8222-222222222222", "label": "PC account", "proof": proof}]}
        self.assertEqual(401, self.request("POST", "/v1/presence/accounts", a)[0])
        status, phone = self.request("POST", "/v1/presence/accounts", a, first)
        self.assertEqual(200, status)
        status, pc = self.request("POST", "/v1/presence/accounts", b, second)
        self.assertEqual(200, status)
        group = phone["accounts"][0]["id"]
        self.assertEqual(group, pc["accounts"][0]["id"])
        self.assertEqual("direct", pc["accounts"][0]["mode"])
        self.assertEqual((200, {"accounts": []}), self.request("GET", "/v1/accounts", bearer=second))
        self.assertEqual(200, self.request("POST", "/v1/realtime/sync", {"kind": "desktop", "name": "PC", "ready_accounts": [group], "enabled_accounts": [group]}, second)[0])

    def test_master_selection_http_self_only_and_reset_return_compatible_observation(self):
        phone, pc = self.enroll(), self.enroll()
        local = "11111111-1111-4111-8111-111111111111"
        _, hosted = self.request("POST", "/v1/accounts", {"client_account_id": local, "provider": {
            "host": "sip.example.com", "username": "alice", "password": "master-http-synthetic"}}, phone)
        account = hosted["id"]
        proof = credential_proof("sip.example.com", "alice", "alice", "master-http-synthetic")
        self.assertEqual(200, self.request("POST", "/v1/presence/accounts", {"accounts": [{"client_account_id": local, "label": "PC", "proof": proof}]}, pc)[0])
        self.assertEqual(200, self.request("POST", "/v1/presence/route", {"account_id": account}, pc)[0])
        for bearer, kind in ((phone, "mobile"), (pc, "desktop")):
            self.assertEqual(200, self.request("POST", "/v1/realtime/sync", {"kind": kind, "name": kind, "ready_accounts": [account], "enabled_accounts": [account]}, bearer)[0])
        status, selected = self.request("POST", "/v1/realtime/master", {"account_id": account, "mode": "this_device"}, phone)
        self.assertEqual(200, status)
        self.assertEqual({"revision", "lease_seconds", "accounts", "devices"}, set(selected))
        self.assertEqual(self.registry.authenticate(phone).installation_id, selected["accounts"][0]["master"]["installation_id"])
        self.assertEqual(400, self.request("POST", "/v1/realtime/master", {"account_id": account, "mode": "this_device", "installation_id": self.registry.authenticate(pc).installation_id}, phone)[0])
        status, automatic = self.request("POST", "/v1/realtime/master", {"account_id": account, "mode": "automatic"}, phone)
        self.assertEqual(200, status)
        self.assertEqual(self.registry.authenticate(pc).installation_id, automatic["accounts"][0]["master"]["installation_id"])
        self.assertGreater(automatic["revision"], selected["revision"])
        outsider = self.enroll()
        self.assertEqual((404, {"error": "not_found"}), self.request("POST", "/v1/realtime/master", {"account_id": account, "mode": "this_device"}, outsider))

    def test_master_selection_http_fixed_auth_and_readiness_errors(self):
        self.assertEqual((401, {"error": "unauthorized"}), self.request("POST", "/v1/realtime/master", {}))
        phone, pc = self.enroll(), self.enroll()
        _, hosted = self.request("POST", "/v1/accounts", {"provider": {"host": "sip.example.com", "username": "alice", "password": "master-error-synthetic"}}, phone)
        account = hosted["id"]
        self.assertEqual((409, {"error": "device_not_ready"}), self.request("POST", "/v1/realtime/master", {"account_id": account, "mode": "this_device"}, phone))
        proof = credential_proof("sip.example.com", "alice", "alice", "master-error-synthetic")
        self.request("POST", "/v1/presence/accounts", {"accounts": [{"client_account_id": "22222222-2222-4222-8222-222222222222", "label": "PC", "proof": proof}]}, pc)
        self.assertEqual((409, {"error": "gateway_route_required"}), self.request("POST", "/v1/realtime/master", {"account_id": account, "mode": "this_device"}, pc))

    def test_shared_peer_budget_supports_eight_fast_pollers_but_own_and_route_budgets_remain_bounded(self):
        credentials = [self.registry.enroll(self.registry.create_invite())["bearer"] for _ in range(8)]
        api = self.server.api
        peer = "eight-fast-devices"
        for bearer in credentials:
            for _ in range(119):
                self.assertEqual(200, api.dispatch("GET", "/v1/accounts", bearer, {}, peer=peer)[0])
        self.assertEqual(200, api.dispatch("GET", "/v1/accounts", credentials[0], {}, peer=peer)[0])
        with self.assertRaises(GatewayError) as own:
            api.dispatch("GET", "/v1/accounts", credentials[0], {}, peer=peer)
        self.assertEqual((429, "rate_limited"), (own.exception.status, own.exception.code))
        # 952 allowed device requests + the 120th + rejected 121st consume 954 peer requests.
        for _ in range(70):
            self.assertEqual(200, api.dispatch("GET", "/healthz", "", {}, peer=peer)[0])
        with self.assertRaises(GatewayError) as shared:
            api.dispatch("GET", "/healthz", "", {}, peer=peer)
        self.assertEqual(429, shared.exception.status)
        route_bearer = self.registry.enroll(self.registry.create_invite())["bearer"]
        for _ in range(30):
            with self.assertRaises(GatewayError) as missing:
                api.dispatch("POST", "/v1/presence/route", route_bearer, {"account_id": "acc_" + "0" * 32}, peer="route-budget")
            self.assertEqual(404, missing.exception.status)
        with self.assertRaises(GatewayError) as route:
            api.dispatch("POST", "/v1/presence/route", route_bearer, {"account_id": "acc_" + "0" * 32}, peer="route-budget")
        self.assertEqual((429, "rate_limited"), (route.exception.status, route.exception.code))

    def test_realtime_budget_preserves_four_short_request_slots_within_existing_task_limit(self):
        self.assertEqual((12, 8), (MAX_HTTP_HANDLERS, MAX_REALTIME_SYNCS))
        self.assertGreaterEqual(MAX_HTTP_HANDLERS - MAX_REALTIME_SYNCS, 4)
        acquired = 0
        try:
            for _ in range(MAX_REALTIME_SYNCS):
                self.assertTrue(self.server.api._realtime_slots.acquire(blocking=False))
                acquired += 1
            self.assertFalse(self.server.api._realtime_slots.acquire(blocking=False))
            bearer = self.enroll()
            self.assertEqual(429, self.request("POST", "/v1/realtime/sync", {
                "kind": "mobile", "name": "Phone", "ready_accounts": []}, bearer)[0])
            self.assertEqual(200, self.request("GET", "/healthz")[0])
            self.assertEqual(200, self.request("GET", "/v1/accounts", bearer=bearer)[0])
        finally:
            for _ in range(acquired):
                self.server.api._realtime_slots.release()

    def test_enroll_provision_refresh_token_and_revoke_through_http(self):
        captured = io.StringIO()
        with contextlib.redirect_stderr(captured):
            bearer = self.enroll()
            config = {"provider": {"host": "sip.example.com", "username": "alice", "password": "HTTP-only-private-password"}}
            status, account = self.request("POST", "/v1/accounts", config, bearer)
            self.assertEqual(201, status)
            self.assertNotIn("password", account["provider"])
            self.assertTrue(account["gateway"]["password"])
            self.assertEqual("pending", account["status"])
            self.assertEqual((204, None), self.request("POST", "/v1/push/token", {"token": "HttpTest:CaseSensitive"}, bearer))
            self.assertEqual("HttpTest:CaseSensitive", self.registry.push_targets(account["id"])[0]["token"])
            self.assertEqual(account, self.request("GET", "/v1/accounts", bearer=bearer)[1]["accounts"][0])
            config["provider"]["password"] = "updated-private-password"
            self.assertEqual(2, self.request("PATCH", "/v1/accounts/" + account["id"], config, bearer)[1]["revision"])
            self.assertEqual((204, None), self.request("DELETE", "/v1/installation", bearer=bearer))
            self.assertEqual(401, self.request("GET", "/v1/accounts", bearer=bearer)[0])
            self.assertEqual([], self.registry.push_targets(account["id"]))
        self.assertEqual("", captured.getvalue())

    def test_http_bearer_scope_and_owner_only_call_status(self):
        owner, outsider = self.enroll(), self.enroll()
        _, account = self.request("POST", "/v1/accounts", {"provider": {"host": "sip.example.com", "username": "alice", "password": "secret"}}, owner)
        self.assertEqual(401, self.request("GET", "/v1/accounts")[0])
        self.assertEqual(404, self.request("GET", "/v1/accounts/" + account["id"], bearer=outsider)[0])
        call = self.registry.create_call(account["id"], "Bob", "123")
        self.assertEqual(200, self.request("GET", "/v1/calls/" + call["call_token"], bearer=owner)[0])
        self.assertEqual(404, self.request("GET", "/v1/calls/" + call["call_token"], bearer=outsider)[0])

    def test_http_lost_reply_retry_returns_same_account_and_conflict_is_explicit(self):
        bearer = self.enroll()
        body = {"client_account_id": "3aa3fb4a-e69f-46f4-97df-0848ac24ec14",
                "provider": {"host": "sip.example.com", "username": "alice", "password": "secret"}}
        created, account = self.request("POST", "/v1/accounts", body, bearer)
        retried, again = self.request("POST", "/v1/accounts", body, bearer)
        self.assertEqual(201, created)
        self.assertEqual(200, retried)
        self.assertEqual(account, again)
        body["provider"]["password"] = "changed"
        self.assertEqual((409, {"error": "idempotency_conflict"}), self.request("POST", "/v1/accounts", body, bearer))

    def test_credentials_are_withheld_until_ack_and_timeout_retry_keeps_one_account(self):
        bearer = self.enroll()
        body = {"client_account_id": "3aa3fb4a-e69f-46f4-97df-0848ac24ec14",
                "provider": {"host": "sip.example.com", "username": "alice", "password": "secret"}}
        self.server.api.configuration_waiter = lambda generation, timeout: False
        self.assertEqual((503, {"error": "configuration_pending"}), self.request("POST", "/v1/accounts", body, bearer))
        principal = self.registry.authenticate(bearer)
        saved = self.registry.list_accounts(principal)[0]
        for path in ("/v1/accounts", "/v1/accounts/" + saved["id"]):
            self.assertEqual((503, {"error": "configuration_pending"}), self.request("GET", path, bearer=bearer))
        generation = self.registry.render_snapshot()["generation"]
        self.registry.mark_configuration_applied(generation)
        status, retry = self.request("POST", "/v1/accounts", body, bearer)
        self.assertEqual(200, status)
        self.assertEqual(saved["gateway"], retry["gateway"])
        self.assertEqual(1, len(self.registry.list_accounts(principal)))
        self.assertEqual(200, self.request("GET", "/v1/accounts/" + saved["id"], bearer=bearer)[0])
        body["provider"]["password"] = "updated"
        self.assertEqual((503, {"error": "configuration_pending"}),
                         self.request("PATCH", "/v1/accounts/" + saved["id"], {"provider": body["provider"]}, bearer))
        self.assertEqual(503, self.request("GET", "/v1/accounts/" + saved["id"], bearer=bearer)[0])
        self.registry.mark_configuration_applied(self.registry.render_snapshot()["generation"])
        status, updated = self.request("GET", "/v1/accounts/" + saved["id"], bearer=bearer)
        self.assertEqual((200, 2), (status, updated["revision"]))
        self.assertEqual(saved["gateway"], updated["gateway"])

    def test_wait_returns_latest_owner_revision_after_concurrent_provider_update(self):
        bearer = self.enroll()
        principal = self.registry.authenticate(bearer)
        def updated(generation, timeout):
            account = self.registry.list_accounts(principal)[0]
            self.registry.update_account(principal, account["id"],
                {"provider": {"host": "updated.example.com", "username": "alice", "password": "updated"}})
            self.registry.mark_configuration_applied(self.registry.render_snapshot()["generation"])
            return True
        self.server.api.configuration_waiter = updated
        status, account = self.request("POST", "/v1/accounts",
            {"provider": {"host": "sip.example.com", "username": "alice", "password": "secret"}}, bearer)
        self.assertEqual((201, 2, "updated.example.com"), (status, account["revision"], account["provider"]["host"]))

    def test_wait_refetches_owner_after_revocation_and_never_returns_old_credentials(self):
        bearer = self.enroll()
        def revoked(generation, timeout):
            self.registry.revoke_bearer(bearer)
            self.registry.mark_configuration_applied(self.registry.render_snapshot()["generation"])
            return True
        self.server.api.configuration_waiter = revoked
        self.assertEqual((401, {"error": "unauthorized"}), self.request("POST", "/v1/accounts",
            {"provider": {"host": "sip.example.com", "username": "alice", "password": "secret"}}, bearer))

    def test_native_ack_wait_observes_worker_connection_without_holding_registry_lock(self):
        bearer = self.enroll()
        principal = self.registry.authenticate(bearer)
        account = self.registry.create_account(principal,
            {"provider": {"host": "sip.example.com", "username": "alice", "password": "secret"}})
        self.server.api.configuration_waiter = self.registry.wait_for_configuration
        began, complete = threading.Event(), threading.Event()
        result = []
        def read():
            began.set()
            result.append(self.request("GET", "/v1/accounts/" + account["id"], bearer=bearer))
            complete.set()
        thread = threading.Thread(target=read)
        thread.start()
        self.assertTrue(began.wait(1))
        self.assertFalse(complete.wait(0.05), "Unapplied credentials must not reach the client")
        other = Registry(self.registry._db.execute("PRAGMA database_list").fetchone()[2], self.key,
                         sip_host="gateway.example.com")
        try:
            other.mark_configuration_applied(other.render_snapshot()["generation"])
            self.assertTrue(complete.wait(1), "The worker must be able to acknowledge while the API waits")
        finally:
            other.close()
            thread.join(timeout=2)
        self.assertEqual(200, result[0][0])

    def test_dns_time_reduces_wait_budget_before_the_five_second_client_timeout(self):
        bearer = self.enroll()
        now, waits = [0.0], []
        validator = self.registry.validator.provider
        def slow_provider(raw):
            now[0] += 3.0
            return validator(raw)
        self.registry.validator.provider = slow_provider
        api = Api(self.registry, clock=lambda: now[0], configuration_waiter=lambda generation, timeout: waits.append(timeout) or False)
        with self.assertRaises(GatewayError) as unavailable:
            api.dispatch("POST", "/v1/accounts", bearer,
                {"provider": {"host": "sip.example.com", "username": "alice", "password": "secret"}})
        self.assertEqual(503, unavailable.exception.status)
        self.assertEqual([1.5], waits)

    def test_lost_revocation_reply_can_retry_but_tombstone_cannot_access_other_routes(self):
        bearer = self.enroll()
        self.assertEqual((204, None), self.request("DELETE", "/v1/installation", bearer=bearer))
        # Treat the first reply as lost: the same authenticated revocation is safely repeatable.
        self.assertEqual((204, None), self.request("DELETE", "/v1/installation", bearer=bearer))
        self.assertEqual(401, self.request("GET", "/v1/accounts", bearer=bearer)[0])
        self.assertEqual(401, self.request("POST", "/v1/push/token", {"token": "cannot-register"}, bearer)[0])
        self.assertEqual(401, self.request("DELETE", "/v1/installation", bearer="dpi_" + "0" * 43)[0])

    def test_bounded_json_rejects_duplicates_invalid_utf8_unknown_fields_and_oversize(self):
        bearer = self.enroll()
        for raw in (b'{"token":"one","token":"two"}', b'{"token":"\xff"}', b'{"token":NaN}', b'[]', b'{'):
            self.assertEqual(400, self.request("POST", "/v1/push/token", bearer=bearer, raw=raw)[0])
        self.assertEqual(413, self.request("POST", "/v1/push/token", bearer=bearer, raw=b"x" * (MAX_BODY + 1))[0])
        self.assertEqual(400, self.request("POST", "/v1/push/token", {"token": "one", "installation_id": "another"}, bearer)[0])
        self.assertEqual(400, self.request("GET", "/v1/accounts?token=secret", bearer=bearer)[0])

    def test_non_loopback_http_bind_is_rejected(self):
        with self.assertRaises(GatewayError):
            GatewayServer(("0.0.0.0", 0), self.registry)

    def test_incomplete_request_is_closed_by_total_deadline(self):
        self.server.request_deadline = 0.05
        with socket.create_connection(("127.0.0.1", self.port), timeout=2) as connection:
            connection.settimeout(2)
            connection.sendall(b"POST /v1/enroll HTTP/1.1\r\nHost: local\r\n")
            received = connection.recv(4096)
            # EOF is required even if parsing sends a fixed error before the socket closes.
            while received:
                received = connection.recv(4096)

    def test_rate_limit_window_is_bounded_and_recovers(self):
        now = [0]
        limiter = RateLimiter(clock=lambda: now[0])
        for _ in range(3):
            limiter.check("client", 3)
        with self.assertRaises(GatewayError) as limited:
            limiter.check("client", 3)
        self.assertEqual(429, limited.exception.status)
        now[0] = 61
        limiter.check("client", 3)

    def test_invitation_free_key_enrollment_authenticates_without_returning_bearer(self):
        encode = lambda value: base64.urlsafe_b64encode(value).decode().rstrip("=")
        key = ec.generate_private_key(ec.SECP256R1())
        public = key.public_key().public_bytes(serialization.Encoding.DER, serialization.PublicFormat.SubjectPublicKeyInfo)
        bearer = "dpi_" + encode(os.urandom(32))
        body = {"public_key": encode(public), "client_nonce": encode(os.urandom(32)),
                "bearer_hash": hashlib.sha256(bearer.encode()).hexdigest(), "installation_name": "Android"}
        status, challenge = self.request("POST", "/v1/enrollment/begin", body)
        self.assertEqual(201, status)
        payload = signing_payload(challenge["challenge_id"], challenge["nonce"], hashlib.sha256(public).hexdigest(),
                                  body["client_nonce"], body["bearer_hash"])
        proof = {"challenge_id": challenge["challenge_id"], "signature": encode(key.sign(payload, ec.ECDSA(hashes.SHA256())))}
        status, device = self.request("POST", "/v1/enrollment/complete", proof)
        self.assertEqual(201, status)
        self.assertEqual({"installation_id", "tenant_id"}, set(device))
        self.assertEqual((201, device), self.request("POST", "/v1/enrollment/complete", proof))
        self.assertEqual((200, {"accounts": []}), self.request("GET", "/v1/accounts", bearer=bearer))
        self.assertEqual(413, self.request("POST", "/v1/enrollment/begin", raw=b"x" * (ENROLLMENT_MAX_BODY + 1))[0])

    def test_status_is_credential_free_and_offline_is_distinct_from_deleting_route(self):
        bearer = self.enroll()
        status, account = self.request("POST", "/v1/accounts", {"provider": {
            "host": "sip.example.com", "username": "alice", "password": "synthetic-private-password"}}, bearer)
        self.assertEqual(201, status)
        path = "/v1/accounts/" + account["id"]
        status, off = self.request("PATCH", path, {"desired_enabled": False}, bearer)
        self.assertEqual(200, status)
        self.assertFalse(off["desired_enabled"])
        self.assertEqual({"id", "revision", "desired_enabled", "provider_status", "observed_at", "configuration_ready"}, set(off))
        self.assertEqual((200, off), self.request("GET", path + "/status", bearer=bearer))
        self.assertEqual(off["revision"], self.request("PATCH", path, {"desired_enabled": False}, bearer)[1]["revision"])
        self.assertEqual(400, self.request("PATCH", path, {"desired_enabled": True, "provider": {}}, bearer)[0])
        self.assertEqual(1, len(self.registry.list_accounts(self.registry.authenticate(bearer))))
        self.assertEqual(200, self.request("GET", path, bearer=bearer)[0])

    def test_committed_delete_retry_does_not_bypass_native_cleanup_wait(self):
        bearer = self.enroll()
        _, account = self.request("POST", "/v1/accounts", {"provider": {
            "host": "sip.example.com", "username": "alice", "password": "synthetic-private-password"}}, bearer)
        path = "/v1/accounts/" + account["id"]
        self.server.api.configuration_waiter = lambda generation, timeout: False
        self.assertEqual(503, self.request("DELETE", path, bearer=bearer)[0])
        self.assertEqual(503, self.request("DELETE", path, bearer=bearer)[0])
        def applied(generation, timeout):
            self.registry.mark_configuration_applied(generation)
            return True
        self.server.api.configuration_waiter = applied
        self.assertEqual(404, self.request("DELETE", path, bearer=bearer)[0])

    def test_revocation_retry_waits_for_native_cleanup_before_success(self):
        bearer = self.enroll()
        self.server.api.configuration_waiter = lambda generation, timeout: False
        self.assertEqual(503, self.request("DELETE", "/v1/installation", bearer=bearer)[0])
        self.assertEqual(503, self.request("DELETE", "/v1/installation", bearer=bearer)[0])
        def applied(generation, timeout):
            self.registry.mark_configuration_applied(generation)
            return True
        self.server.api.configuration_waiter = applied
        self.assertEqual((204, None), self.request("DELETE", "/v1/installation", bearer=bearer))


if __name__ == "__main__":
    unittest.main()
