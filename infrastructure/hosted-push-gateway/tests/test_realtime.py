"""Synthetic, credential-free presence and routing contracts; no hosted service is contacted."""

import json
import concurrent.futures
import os
from pathlib import Path
import tempfile
import threading
import time
import unittest

from errors import GatewayError
from registry import Registry
from server import Api
from validation import ProviderValidator


class RealtimeTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.path = str(Path(self.directory.name) / "registry.sqlite")
        self.key = os.urandom(32)
        self.now = 1700000000
        self.validator = ProviderValidator(resolver=lambda host, port: ["8.8.8.8"])
        self.registry = self.open()
        self.phone = self.registry.enroll(self.registry.create_invite(), "Phone")
        self.principal = self.registry.authenticate(self.phone["bearer"])
        self.account = self.registry.create_account(self.principal, {"label": "Office", "provider": {
            "host": "sip.example.com", "username": "Synthetic", "password": "NeverReturnedInRealtime"}})
        self.registry.register_token(self.principal, "SyntheticPhoneToken")
        self.api = Api(self.registry, configuration_waiter=self.applied)

    def open(self):
        return Registry(self.path, self.key, sip_host="gateway.example.com", validator=self.validator, clock=lambda: self.now)

    def applied(self, generation, timeout):
        self.registry.mark_configuration_applied(generation)
        return True

    def tearDown(self):
        self.registry.close()
        self.directory.cleanup()

    def sync(self, principal=None, **overrides):
        raw = {"kind": "mobile", "name": "Phone", "ready_accounts": [self.account["id"]]}
        raw.update(overrides)
        return self.registry.realtime_sync(principal or self.principal, raw)

    def pair(self, name="Computer"):
        invitation = self.registry.pairing_invite(self.principal)
        credentials = self.registry.enroll(invitation["invite"], name)
        return self.registry.authenticate(credentials["bearer"]), credentials

    def test_phone_fallback_desktop_priority_and_immediate_shared_master(self):
        snapshot = self.sync()
        self.assertEqual(self.phone["installation_id"], snapshot["accounts"][0]["master"]["installation_id"])
        pc, _ = self.pair()
        desktop = self.sync(pc, kind="desktop", name="Office PC")
        self.assertEqual({"installation_id": pc.installation_id, "name": "Office PC", "kind": "desktop"},
                         desktop["accounts"][0]["master"])
        self.assertEqual(desktop["accounts"], self.sync()["accounts"])
        self.assertEqual(self.registry.get_account(pc, self.account["id"])["gateway"]["username"],
                         self.registry.master_endpoint(self.account["id"]))
        phone = self.registry.push_targets(self.account["id"])[0]
        self.assertFalse(self.registry.push_target_allowed(self.account["id"], phone["installation_id"],
                                                         phone["gateway_username"], phone["token"]))
        # Offline/suspended phone remains push-reachable after the desktop lease expires.
        self.now += 4
        fallback = self.sync(ready_accounts=[])
        self.assertEqual(self.phone["installation_id"], fallback["accounts"][0]["master"]["installation_id"])
        self.assertFalse(next(device for device in fallback["devices"] if device["kind"] == "desktop")["online"])

    def test_desktop_requires_account_ready_and_ties_do_not_flap_on_heartbeats(self):
        first, _ = self.pair("First PC")
        second, _ = self.pair("Second PC")
        no_ready = self.sync(first, kind="desktop", name="First PC", ready_accounts=[])
        self.assertEqual(self.phone["installation_id"], no_ready["accounts"][0]["master"]["installation_id"])
        self.sync(first, kind="desktop", name="First PC")
        a = self.sync(second, kind="desktop", name="Second PC")
        expected = min(first.installation_id, second.installation_id)
        self.assertEqual(expected, a["accounts"][0]["master"]["installation_id"])
        self.assertEqual(a["revision"], self.sync(first, kind="desktop", name="First PC")["revision"])
        self.assertEqual(expected, self.sync(second, kind="desktop", name="Second PC")["accounts"][0]["master"]["installation_id"])

    def test_pairing_scoped_expiring_single_use_and_adopts_existing_account(self):
        status, invite = self.api.dispatch("POST", "/v1/pairing-invites", self.phone["bearer"], {})
        self.assertEqual(201, status)
        self.assertEqual(self.now + 300, invite["expires_at"])
        status, paired = self.api.dispatch("POST", "/v1/enroll", "", {"invite": invite["invite"], "installation_name": "PC"})
        self.assertEqual(201, status)
        with self.assertRaises(GatewayError):
            self.registry.enroll(invite["invite"])
        status, accounts = self.api.dispatch("GET", "/v1/accounts", paired["bearer"], {})
        self.assertEqual([self.account["id"]], [account["id"] for account in accounts["accounts"]])
        self.assertNotEqual(self.account["gateway"]["username"], accounts["accounts"][0]["gateway"]["username"])
        expired = self.registry.pairing_invite(self.principal)
        self.now += 300
        with self.assertRaises(GatewayError):
            self.registry.enroll(expired["invite"])

    def test_tenant_ownership_validation_and_safe_projection(self):
        outsider = self.registry.enroll(self.registry.create_invite(), "Outside")
        stranger = self.registry.authenticate(outsider["bearer"])
        with self.assertRaises(GatewayError) as denied:
            self.sync(stranger)
        self.assertEqual(404, denied.exception.status)
        empty = self.registry.realtime_sync(stranger, {"kind": "desktop", "name": "Outside", "ready_accounts": []})
        self.assertEqual([], empty["accounts"])
        self.assertEqual([stranger.installation_id], [device["installation_id"] for device in empty["devices"]])
        for invalid in ({"kind": "browser"}, {"name": "bad\nname"}, {"ready_accounts": [self.account["id"]] * 2},
                        {"after_revision": True}, {"wait_seconds": 5}, {"wait_seconds": True}, {"secret": "unexpected"}):
            with self.assertRaises(GatewayError, msg=repr(invalid)):
                self.sync(**invalid)
        serialized = json.dumps(self.sync())
        for secret in (self.phone["bearer"], self.account["gateway"]["password"], "NeverReturnedInRealtime", "SyntheticPhoneToken", "password"):
            self.assertNotIn(secret, serialized)

    def test_long_poll_observes_other_process_commit_and_revocation(self):
        pc, _ = self.pair()
        first = self.sync()
        other = self.open()
        timer = threading.Timer(0.12, lambda: other.realtime_sync(pc, {"kind": "desktop", "name": "PC", "ready_accounts": [self.account["id"]]}))
        try:
            timer.start()
            started = time.monotonic()
            changed = self.sync(after_revision=first["revision"], wait_seconds=1)
            self.assertLess(time.monotonic() - started, 0.8)
            self.assertEqual(pc.installation_id, changed["accounts"][0]["master"]["installation_id"])
            self.assertGreater(changed["revision"], first["revision"])
            self.registry.revoke_installation(pc)
            self.assertEqual(self.phone["installation_id"], self.sync()["accounts"][0]["master"]["installation_id"])
        finally:
            timer.join()
            other.close()

    def test_restart_invalidates_lease_but_worker_open_preserves_it(self):
        pc, _ = self.pair()
        live = self.sync(pc, kind="desktop", name="PC")
        worker = self.open()
        try:
            self.assertEqual(self.registry.master_endpoint(self.account["id"]), worker.master_endpoint(self.account["id"]))
            worker.reset_realtime()
            self.assertEqual(self.account["gateway"]["username"], self.registry.master_endpoint(self.account["id"]))
            after = self.sync(ready_accounts=[])
            self.assertGreater(after["revision"], live["revision"])
        finally:
            worker.close()

    def test_desktop_activation_needs_live_own_account_lease_and_observed_tls(self):
        pc, _ = self.pair()
        endpoint = self.registry.get_account(pc, self.account["id"])["gateway"]["username"]
        self.assertFalse(self.registry.activate_account(self.account["id"], 1, verified_endpoint=endpoint))
        self.sync(pc, kind="desktop", name="PC", ready_accounts=[])
        self.assertFalse(self.registry.activate_account(self.account["id"], 1, verified_endpoint=endpoint))
        self.sync(pc, kind="desktop", name="PC")
        self.assertTrue(self.registry.activate_account(self.account["id"], 1, verified_endpoint=endpoint))
        self.registry.set_account_enabled(self.principal, self.account["id"], False)
        self.assertIsNone(self.sync()["accounts"][0]["master"])

    def test_local_mobile_opt_out_is_durable_while_suspended_enabled_mobile_remains_fallback(self):
        self.sync(ready_accounts=[], enabled_accounts=[self.account["id"]])
        self.now += 4
        self.assertEqual(self.account["gateway"]["username"], self.registry.master_endpoint(self.account["id"]))
        opted_out = self.sync(ready_accounts=[], enabled_accounts=[])
        self.assertIsNone(opted_out["accounts"][0]["master"])
        self.assertIsNone(self.registry.master_endpoint(self.account["id"]))
        self.assertFalse(self.registry.activate_account(self.account["id"], 1, verified_endpoint=self.account["gateway"]["username"]))
        # Token remains stored for a future explicit enable, but cannot bypass the local opt-out.
        target = self.registry.push_targets(self.account["id"])[0]
        self.assertFalse(self.registry.push_target_allowed(self.account["id"], target["installation_id"], target["gateway_username"], target["token"]))
        self.now += 4
        self.registry.reset_realtime()
        other = self.open()
        try:
            self.assertIsNone(other.master_endpoint(self.account["id"]))
        finally:
            other.close()
        self.sync(ready_accounts=[], enabled_accounts=[self.account["id"]])
        self.assertEqual(self.account["gateway"]["username"], self.registry.master_endpoint(self.account["id"]))

    def test_mobile_opt_out_does_not_pause_paired_computer_or_global_account(self):
        pc, _ = self.pair()
        self.sync(pc, kind="desktop", name="PC", enabled_accounts=[self.account["id"]])
        snapshot = self.sync(ready_accounts=[], enabled_accounts=[])
        self.assertEqual(pc.installation_id, snapshot["accounts"][0]["master"]["installation_id"])
        self.assertTrue(self.registry.account_status(self.principal, self.account["id"])["desired_enabled"])
        self.now += 4
        self.assertIsNone(self.registry.master_endpoint(self.account["id"]))
        with self.assertRaises(GatewayError):
            self.sync(ready_accounts=[self.account["id"]], enabled_accounts=[])
        self.registry.revoke_installation(pc)
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM realtime_enabled WHERE installation=?", (pc.installation_id,)).fetchone()[0])

    def test_pairing_private_bearer_recovers_lost_reply_after_expiry_without_new_device(self):
        invitation = self.registry.pairing_invite(self.principal)["invite"]
        private_bearer = "dpi_" + "a" * 43
        body = {"invite": invitation, "installation_name": "PC", "installation_bearer": private_bearer}
        status, first = self.api.dispatch("POST", "/v1/enroll", "", body)
        self.assertEqual(201, status)
        self.now += 301
        # Cleanup may erase consumed invitations; the private retry receipt belongs to the live installation.
        self.registry.pairing_invite(self.principal)
        status, retried = self.api.dispatch("POST", "/v1/enroll", "", body)
        self.assertEqual((201, first), (status, retried))
        self.assertEqual(2, self.registry._db.execute("SELECT COUNT(*) FROM installations WHERE tenant=?", (self.principal.tenant_id,)).fetchone()[0])
        with self.assertRaises(GatewayError):
            self.registry.enroll(invitation, "Intruder", installation_bearer="dpi_" + "b" * 43)
        with self.assertRaises(GatewayError):
            self.registry.enroll(invitation)
        self.registry.revoke_bearer(private_bearer)
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM pairing_redemptions WHERE installation=?", (first["installation_id"],)).fetchone()[0])
        with self.assertRaises(GatewayError):
            self.registry.enroll(invitation, installation_bearer=private_bearer)
        other_invitation = self.registry.pairing_invite(self.principal)["invite"]
        with self.assertRaises(GatewayError):
            self.registry.enroll(other_invitation, installation_bearer=private_bearer)

    def test_concurrent_pairing_retries_create_one_installation_and_enforce_caps(self):
        invitation = self.registry.pairing_invite(self.principal)["invite"]
        private_bearer = "dpi_" + "c" * 43
        def enroll(_):
            return self.registry.enroll(invitation, "PC", installation_bearer=private_bearer)
        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
            results = list(pool.map(enroll, range(8)))
        self.assertTrue(all(result == results[0] for result in results))
        self.pair("Third device")
        # Exact retries recover an existing slot at the cap; a new invitation cannot create an extra device.
        self.assertEqual(results[0], enroll(0))
        with self.assertRaises(GatewayError):
            self.registry.pairing_invite(self.principal)


if __name__ == "__main__":
    unittest.main()
