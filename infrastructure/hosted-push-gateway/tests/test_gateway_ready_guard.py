"""Independent cached heartbeats cannot revive a generated route before native REGISTER succeeds."""
import http.client
import json
import threading
import unittest

import test_api as fixtures
from registry import credential_proof


class GatewayReadyGuardHttpTests(unittest.TestCase):
    setUp = fixtures.ApiTest.setUp
    tearDown = fixtures.ApiTest.tearDown
    request = fixtures.ApiTest.request
    enroll = fixtures.ApiTest.enroll

    def pair(self):
        phone, pc = self.enroll(), self.enroll()
        proof = credential_proof("sip.example.com", "Guard", "Guard", "SyntheticRouteGuard")
        group = None
        for index, bearer in enumerate((phone, pc), 1):
            _, linked = self.request("POST", "/v1/presence/accounts", {"accounts": [{
                "client_account_id": f"00000000-0000-4000-8000-{index:012d}", "label": "Synthetic", "proof": proof}]}, bearer)
            group = linked["accounts"][0]["id"]
        return phone, pc, group

    @staticmethod
    def body(group, kind="desktop"):
        return {"kind": kind, "name": kind, "ready_accounts": [group], "enabled_accounts": [group]}

    def hosted(self, phone):
        return self.request("POST", "/v1/accounts", {"provider": {
            "host": "sip.example.com", "username": "Guard", "password": "SyntheticRouteGuard"}}, phone)[1]

    def test_cached_direct_heartbeat_cannot_restore_gateway_ready_during_blocked_route_ack(self):
        phone, pc, group = self.pair()
        self.hosted(phone)
        self.request("POST", "/v1/realtime/sync", self.body(group, "mobile"), phone, gateway_ready=[group])
        entered, release = threading.Event(), threading.Event()
        results = []
        def blocked(generation, timeout):
            entered.set()
            if not release.wait(min(timeout, 2)):
                return False
            self.registry.mark_configuration_applied(generation)
            return True
        self.server.api.configuration_waiter = blocked
        thread = threading.Thread(target=lambda: results.append(self.request("POST", "/v1/presence/route", {"account_id": group}, pc)))
        thread.start()
        try:
            self.assertTrue(entered.wait(1))
            self.assertTrue(thread.is_alive())
            principal = self.registry.authenticate(pc)
            for _ in range(3):
                status, cached = self.request("POST", "/v1/realtime/sync", self.body(group), pc, gateway_ready=[])
                self.assertEqual(200, status)
                self.assertEqual(self.registry.authenticate(phone).installation_id, cached["accounts"][0]["master"]["installation_id"])
                with self.registry._lock:
                    self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM realtime_ready WHERE installation=?", (principal.installation_id,)).fetchone()[0])
                    self.assertEqual(1, self.registry._db.execute("SELECT COUNT(*) FROM realtime_enabled WHERE installation=?", (principal.installation_id,)).fetchone()[0])
            release.set(); thread.join(timeout=2)
            self.assertFalse(thread.is_alive())
            self.assertEqual(200, results[0][0])
            _, actual_native_gateway = self.request("POST", "/v1/realtime/sync", self.body(group), pc, gateway_ready=[group])
            self.assertEqual(principal.installation_id, actual_native_gateway["accounts"][0]["master"]["installation_id"])
        finally:
            release.set(); thread.join(timeout=3)

    def test_direct_404_probe_and_idempotent_gateway_probe_do_not_withdraw_healthy_readiness(self):
        phone, pc, group = self.pair()
        _, direct = self.request("POST", "/v1/realtime/sync", self.body(group), pc, gateway_ready=[])
        for _ in range(3):
            self.assertEqual(404, self.request("POST", "/v1/presence/route", {"account_id": group}, pc)[0])
            _, still_direct = self.request("POST", "/v1/realtime/sync", self.body(group), pc, gateway_ready=[])
            self.assertEqual(direct, still_direct)
        self.hosted(phone)
        self.request("POST", "/v1/presence/route", {"account_id": group}, pc)
        _, gateway = self.request("POST", "/v1/realtime/sync", self.body(group), pc, gateway_ready=[group])
        for _ in range(3):
            self.assertEqual(200, self.request("POST", "/v1/presence/route", {"account_id": group}, pc)[0])
            _, still_gateway = self.request("POST", "/v1/realtime/sync", self.body(group), pc, gateway_ready=[group])
            self.assertEqual(gateway, still_gateway)

    def test_missing_fast_header_fails_closed_but_legacy_sequential_readiness_is_compatible(self):
        phone, _, group = self.pair()
        self.hosted(phone)
        _, guarded = self.request("POST", "/v1/realtime/sync", self.body(group, "mobile"), phone, gateway_ready=None)
        self.assertIsNone(guarded["accounts"][0]["master"])
        _, legacy = self.request("POST", "/v1/realtime/sync", self.body(group, "mobile"), phone, lease_header=None, gateway_ready=None)
        self.assertEqual(15, legacy["lease_seconds"])
        self.assertEqual(self.registry.authenticate(phone).installation_id, legacy["accounts"][0]["master"]["installation_id"])
        _, mismatch = self.request("POST", "/v1/realtime/sync", self.body(group, "mobile"), phone, gateway_ready=[])
        self.assertIsNone(mismatch["accounts"][0]["master"])

    def test_gateway_header_is_bounded_unique_owned_and_a_subset_of_declared_ready(self):
        phone, pc, group = self.pair()
        bad = ("invalid", group + "," + group, group + ",", ",".join([group] * 4), "acc_" + "f" * 32)
        for value in bad:
            self.assertEqual((400, {"error": "invalid_gateway_ready"}),
                self.request("POST", "/v1/realtime/sync", self.body(group), pc, gateway_ready=value))
        self.assertEqual((400, {"error": "invalid_gateway_ready"}), self.request("POST", "/v1/realtime/sync",
            dict(self.body(group), ready_accounts=[]), pc, gateway_ready=[group]))
        unowned = "acc_" + "f" * 32
        self.assertEqual((400, {"error": "invalid_gateway_ready"}), self.request("POST", "/v1/realtime/sync",
            self.body(unowned), pc, gateway_ready=[unowned]))
        connection = http.client.HTTPConnection("127.0.0.1", self.port, timeout=3)
        encoded = json.dumps(self.body(group)).encode()
        try:
            connection.putrequest("POST", "/v1/realtime/sync")
            for name, value in (("Authorization", "Bearer " + pc), ("Content-Type", "application/json"),
                                ("Content-Length", str(len(encoded))), ("X-Dringg-Realtime-Lease", "3"),
                                ("X-Dringg-Realtime-Gateway-Ready", group), ("X-Dringg-Realtime-Gateway-Ready", group)):
                connection.putheader(name, value)
            connection.endheaders(encoded)
            response = connection.getresponse()
            self.assertEqual(400, response.status)
            self.assertEqual({"error": "invalid_gateway_ready"}, json.loads(response.read()))
        finally:
            connection.close()
