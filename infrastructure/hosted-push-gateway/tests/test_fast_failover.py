"""Real transport polling and exact lease boundaries; synthetic credentials never leave loopback."""
import threading
import time
import unittest

import test_api as http_fixtures
from tests import test_realtime as registry_fixtures


class LeaseBoundaryTests(unittest.TestCase):
    setUp = registry_fixtures.RealtimeTests.setUp
    tearDown = registry_fixtures.RealtimeTests.tearDown
    open = registry_fixtures.RealtimeTests.open
    applied = registry_fixtures.RealtimeTests.applied
    sync = registry_fixtures.RealtimeTests.sync
    pair = registry_fixtures.RealtimeTests.pair

    def test_three_second_boundary_preserves_preference_and_sleeping_mobile_fallback(self):
        self.sync(ready_accounts=[], enabled_accounts=[self.account["id"]])
        pc, _ = self.pair()
        first = self.sync(pc, kind="desktop", name="PC")
        self.assertEqual(3, first["lease_seconds"])
        self.registry.select_master(pc, {"account_id": self.account["id"], "mode": "this_device"})
        target = self.registry.push_targets(self.account["id"])[0]
        started = self.now
        self.now = started + 2.999
        self.assertEqual(pc.installation_id, self.registry._master(self.account["id"])["installation_id"])
        self.assertFalse(self.registry.push_target_allowed(self.account["id"], target["installation_id"], target["gateway_username"], target["token"]))
        self.now = started + 3
        self.assertEqual(self.account["gateway"]["username"], self.registry.master_endpoint(self.account["id"]))
        self.assertTrue(self.registry.push_target_allowed(self.account["id"], target["installation_id"], target["gateway_username"], target["token"]))
        self.assertEqual(pc.installation_id, self.registry._db.execute("SELECT installation FROM master_preferences WHERE account=?", (self.account["id"],)).fetchone()[0])
        self.assertEqual(pc.installation_id, self.sync(pc, kind="desktop", name="PC")["accounts"][0]["master"]["installation_id"])
        self.sync(ready_accounts=[], enabled_accounts=[])
        self.now += 3
        self.assertIsNone(self.registry.master_endpoint(self.account["id"]))


class FastFailoverHttpTests(unittest.TestCase):
    setUp = http_fixtures.ApiTest.setUp
    tearDown = http_fixtures.ApiTest.tearDown
    request = http_fixtures.ApiTest.request
    enroll = http_fixtures.ApiTest.enroll

    def test_abrupt_desktop_silence_wakes_peer_at_three_seconds_and_explicit_withdraw_is_immediate(self):
        phone = self.enroll()
        _, account = self.request("POST", "/v1/accounts", {"label": "Synthetic", "provider": {
            "host": "sip.example.com", "username": "FastFailover", "password": "SyntheticOnly"}}, phone)
        self.assertEqual(204, self.request("POST", "/v1/push/token", {"token": "SyntheticFastFallback"}, phone)[0])
        invitation = self.registry.pairing_invite(self.registry.authenticate(phone))
        _, session = self.request("POST", "/v1/enroll", {"invite": invitation["invite"], "installation_name": "PC"})
        pc = session["bearer"]
        self.request("GET", "/v1/accounts", bearer=pc)
        group = account["id"]
        mobile = {"kind": "mobile", "name": "Phone", "ready_accounts": [], "enabled_accounts": [group]}
        desktop = {"kind": "desktop", "name": "PC", "ready_accounts": [group], "enabled_accounts": [group]}
        _, before = self.request("POST", "/v1/realtime/sync", mobile, phone)
        _, live = self.request("POST", "/v1/realtime/sync", desktop, pc)
        _, live = self.request("POST", "/v1/realtime/master", {"account_id": group, "mode": "this_device"}, pc)
        with self.registry._lock:
            expires = self.registry._db.execute("SELECT expires FROM realtime_devices WHERE installation=?", (session["installation_id"],)).fetchone()[0]
        revision = live["revision"]
        # The desktop now vanishes without a withdrawal. Only the phone continues HTTP polling.
        for _ in range(5):
            _, observed = self.request("POST", "/v1/realtime/sync", dict(mobile, after_revision=revision, wait_seconds=1), phone)
            revision = observed["revision"]
            if observed["accounts"][0]["master"]["installation_id"] != session["installation_id"]:
                break
            self.assertLess(time.time(), expires + .15)
        else:
            self.fail("Desktop silence did not expire")
        self.assertGreaterEqual(time.time(), expires)
        self.assertLess(time.time() - expires, .5)
        self.assertEqual(self.registry.authenticate(phone).installation_id, observed["accounts"][0]["master"]["installation_id"])
        _, restored = self.request("POST", "/v1/realtime/sync", desktop, pc)
        self.assertEqual(session["installation_id"], restored["accounts"][0]["master"]["installation_id"])
        result = []
        thread = threading.Thread(target=lambda: result.append(self.request("POST", "/v1/realtime/sync", dict(mobile, after_revision=restored["revision"], wait_seconds=1), phone)))
        thread.start()
        time.sleep(.12)
        began = time.monotonic()
        self.request("POST", "/v1/realtime/sync", dict(desktop, ready_accounts=[], enabled_accounts=[]), pc)
        thread.join(timeout=1)
        self.assertFalse(thread.is_alive())
        self.assertLess(time.monotonic() - began, .5)
        self.assertEqual(self.registry.authenticate(phone).installation_id, result[0][1]["accounts"][0]["master"]["installation_id"])

    def test_legacy_four_second_hold_returns_before_its_three_second_lease_expires(self):
        bearer = self.enroll()
        body = {"kind": "desktop", "name": "PC", "ready_accounts": [], "enabled_accounts": []}
        _, first = self.request("POST", "/v1/realtime/sync", body, bearer)
        began = time.monotonic()
        status, observed = self.request("POST", "/v1/realtime/sync", dict(body, after_revision=first["revision"], wait_seconds=4), bearer)
        self.assertEqual(200, status)
        self.assertLess(time.monotonic() - began, 1.5)
        self.assertGreaterEqual(time.monotonic() - began, .9)
        self.assertEqual(first["revision"], observed["revision"])
        self.assertEqual(3, observed["lease_seconds"])
        self.assertTrue(observed["devices"][0]["online"])

    def test_legacy_wire_compatibility_cannot_extend_the_authoritative_lease(self):
        bearer = self.enroll()
        body = {"kind": "desktop", "name": "PC", "ready_accounts": [], "enabled_accounts": []}
        status, legacy = self.request("POST", "/v1/realtime/sync", body, bearer, lease_header=None)
        self.assertEqual((200, 15), (status, legacy["lease_seconds"]))
        principal = self.registry.authenticate(bearer)
        with self.registry._lock:
            expires = self.registry._db.execute("SELECT expires FROM realtime_devices WHERE installation=?", (principal.installation_id,)).fetchone()[0]
        self.assertGreater(expires - time.time(), 2.5)
        self.assertLessEqual(expires - time.time(), 3)
        self.assertEqual(3, self.registry._realtime_snapshot(principal)["lease_seconds"])
        status, current = self.request("POST", "/v1/realtime/sync", body, bearer)
        self.assertEqual((200, 3), (status, current["lease_seconds"]))
        group = self.registry.associate_presence(principal, {"accounts": [{
            "client_account_id": "00000000-0000-4000-8000-000000000001", "label": "Synthetic", "proof": "0" * 64}]})["accounts"][0]["id"]
        choice = {"account_id": group, "mode": "automatic"}
        self.assertEqual(15, self.request("POST", "/v1/realtime/master", choice, bearer, lease_header=None)[1]["lease_seconds"])
        self.assertEqual(3, self.request("POST", "/v1/realtime/master", choice, bearer)[1]["lease_seconds"])
        self.assertEqual((400, {"error": "invalid_realtime_lease"}),
                         self.request("POST", "/v1/realtime/sync", body, bearer, lease_header="30"))
