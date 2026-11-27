"""Account-scoped direct SIP recovery tokens; temporary DB and loopback HTTP only."""
import concurrent.futures
import contextlib
import http.client
import json
import sqlite3
import threading
import time
import unittest
import uuid

import test_api as http_fixtures
from errors import GatewayError
from registry import MAX_DIRECT_REGISTRATION_EPOCH, Registry, credential_proof
from tests import test_auto_presence as model_fixtures


class DirectRecoveryTests(unittest.TestCase):
    setUp = model_fixtures.AutomaticPresenceTests.setUp
    tearDown = model_fixtures.AutomaticPresenceTests.tearDown
    open = model_fixtures.AutomaticPresenceTests.open
    device = model_fixtures.AutomaticPresenceTests.device
    proof = model_fixtures.AutomaticPresenceTests.proof
    claim = model_fixtures.AutomaticPresenceTests.claim
    hosted = model_fixtures.AutomaticPresenceTests.hosted

    def pair(self):
        phone, credentials = self.device()
        pc, _ = self.device()
        a, phone_claim = self.claim(phone)
        b, pc_claim = self.claim(pc)
        self.assertEqual(a["id"], b["id"])
        group = a["id"]
        self.sync(phone, [group], kind="mobile")
        self.sync(pc, [group])
        return phone, pc, group, credentials, phone_claim, pc_claim

    def sync(self, principal, enabled, *, ready=None, kind="desktop"):
        return self.registry.realtime_sync(principal, {"kind": kind, "name": kind,
            "ready_accounts": list(enabled if ready is None else ready), "enabled_accounts": list(enabled)}, direct_recovery=True)

    def snapshot(self, principal):
        with self.registry._transaction():
            return self.registry._realtime_snapshot(principal, direct_recovery=True)

    def account(self, principal, group):
        return next(a for a in self.snapshot(principal)["accounts"] if a["account_id"] == group)

    def test_phone_disable_advances_epoch_even_when_desktop_master_is_unchanged(self):
        phone, pc, group, *_ = self.pair()
        before = self.account(pc, group)
        self.assertEqual(pc.installation_id, before["master"]["installation_id"])
        self.assertEqual(0, before["direct_registration_epoch"])
        self.sync(phone, [], kind="mobile")
        after = self.account(pc, group)
        self.assertEqual(before["master"], after["master"])
        self.assertEqual(1, after["direct_registration_epoch"])
        for _ in range(3):
            self.sync(phone, [], kind="mobile")
            self.sync(pc, [group])
        self.assertEqual(1, self.account(pc, group)["direct_registration_epoch"])
        self.sync(phone, [group], kind="mobile")
        self.sync(phone, [], kind="mobile")
        self.assertEqual(2, self.account(pc, group)["direct_registration_epoch"])
        self.assertEqual([], self.registry.pending_upstream_refreshes())

    def test_desktop_disable_advances_epoch_without_changing_preferred_phone_master(self):
        phone, pc, group, *_ = self.pair()
        self.registry.select_master(phone, {"account_id": group, "mode": "this_device"})
        before = self.account(phone, group)
        self.assertEqual(phone.installation_id, before["master"]["installation_id"])
        self.sync(pc, [])
        after = self.account(phone, group)
        self.assertEqual(before["master"], after["master"])
        self.assertEqual(1, after["direct_registration_epoch"])

    def test_readiness_renewal_lease_reset_and_unrelated_revisions_never_advance_epoch(self):
        phone, pc, group, *_ = self.pair()
        self.sync(pc, [group], ready=[])
        self.sync(pc, [group])
        self.registry.select_master(pc, {"account_id": group, "mode": "this_device"})
        self.registry.select_master(pc, {"account_id": group, "mode": "automatic"})
        self.now += 4
        self.assertEqual(0, self.account(pc, group)["direct_registration_epoch"])
        self.registry.reset_realtime()
        self.sync(pc, [group])
        self.sync(phone, [group], kind="mobile")
        self.registry.register_token(phone, "SyntheticRecoveryToken")
        self.registry.delete_token(phone)
        self.assertEqual(0, self.account(pc, group)["direct_registration_epoch"])

    def test_withdrawal_is_account_scoped_and_cannot_be_forged_by_an_outsider(self):
        phone, pc, group, _, _, pc_claim = self.pair()
        private = {"client_account_id": str(uuid.uuid4()), "label": "Separate", "proof": self.proof(username="separate")}
        linked = self.registry.associate_presence(pc, {"accounts": [pc_claim, private]})["accounts"]
        other = next(a["id"] for a in linked if a["id"] != group)
        self.sync(pc, [group, other])
        outsider, _ = self.device()
        with self.assertRaises(GatewayError) as unauthorized:
            self.sync(outsider, [group])
        self.assertEqual(404, unauthorized.exception.status)
        with self.assertRaises(GatewayError):
            self.registry.realtime_sync(phone, {"kind": "mobile", "name": "phone", "ready_accounts": [],
                "enabled_accounts": [], "direct_registration_epoch": 99}, direct_recovery=True)
        self.assertEqual(0, self.account(pc, group)["direct_registration_epoch"])
        self.sync(phone, [], kind="mobile")
        self.assertEqual(1, self.account(pc, group)["direct_registration_epoch"])
        self.assertEqual(0, self.account(pc, other)["direct_registration_epoch"])
        self.assertEqual([], self.snapshot(outsider)["accounts"])

    def test_enabled_direct_claim_removal_and_revocation_each_signal_once(self):
        phone, pc, group, credentials, phone_claim, _ = self.pair()
        self.registry.associate_presence(phone, {"accounts": []})
        self.assertEqual(1, self.account(pc, group)["direct_registration_epoch"])
        self.registry.associate_presence(phone, {"accounts": []})
        self.assertEqual(1, self.account(pc, group)["direct_registration_epoch"])
        self.registry.associate_presence(phone, {"accounts": [phone_claim]})
        self.sync(phone, [group], kind="mobile")
        self.registry.revoke_bearer(credentials["bearer"])
        self.assertEqual(2, self.account(pc, group)["direct_registration_epoch"])
        self.registry.revoke_bearer(credentials["bearer"])
        self.assertEqual(2, self.account(pc, group)["direct_registration_epoch"])
        self.assertEqual([], self.registry._db.execute("PRAGMA foreign_key_check").fetchall())

    def test_disabled_member_removal_and_gateway_member_disable_do_not_signal(self):
        phone, pc, group, *_ = self.pair()
        self.sync(phone, [], kind="mobile")
        self.registry.associate_presence(phone, {"accounts": []})
        self.assertEqual(1, self.account(pc, group)["direct_registration_epoch"])
        # A hosted registration does not correspond to a direct provider Contact.
        self.claim(phone)
        self.hosted(phone)
        self.sync(phone, [group], kind="mobile")
        self.sync(phone, [], kind="mobile")
        self.assertEqual(1, self.account(pc, group)["direct_registration_epoch"])
        self.registry.associate_presence(phone, {"accounts": []})
        self.assertEqual(1, self.account(pc, group)["direct_registration_epoch"])

    def test_repeated_alias_claims_do_not_look_like_membership_withdrawal(self):
        phone, pc, group, _, phone_claim, _ = self.pair()
        alias = dict(phone_claim, client_account_id=str(uuid.uuid4()))
        for claims in ([phone_claim, alias], [alias], [phone_claim]):
            self.registry.associate_presence(phone, {"accounts": claims})
            self.assertEqual(0, self.account(pc, group)["direct_registration_epoch"])

    def test_schema_eight_migrates_to_zero_without_losing_membership_and_persists_epochs(self):
        phone, pc, group, *_ = self.pair()
        self.registry.close()
        with contextlib.closing(sqlite3.connect(self.path)) as db:
            db.execute("DROP TABLE direct_registration_epochs")
            db.execute("PRAGMA user_version=8")
        with self.assertRaises(ValueError):
            Registry(self.path, b"x" * 32, sip_host="gateway.example.com", validator=self.validator)
        with contextlib.closing(sqlite3.connect(self.path)) as db:
            self.assertEqual(8, db.execute("PRAGMA user_version").fetchone()[0])
            self.assertIsNone(db.execute("SELECT name FROM sqlite_master WHERE type='table' AND name='direct_registration_epochs'").fetchone())
        self.registry = self.open()
        self.assertEqual(9, self.registry._db.execute("PRAGMA user_version").fetchone()[0])
        self.assertEqual(0, self.account(pc, group)["direct_registration_epoch"])
        self.sync(phone, [], kind="mobile")
        self.registry.close()
        self.registry = self.open()
        self.assertEqual(1, self.account(pc, group)["direct_registration_epoch"])
        self.assertEqual(2, self.registry._db.execute("SELECT COUNT(*) FROM presence_members").fetchone()[0])

    def test_epoch_saturates_without_wrapping_or_becoming_a_float(self):
        phone, pc, group, *_ = self.pair()
        with self.registry._transaction():
            self.registry._db.execute("INSERT INTO direct_registration_epochs VALUES(?,?)", (group, MAX_DIRECT_REGISTRATION_EPOCH - 1))
        for _ in range(2):
            self.sync(phone, [], kind="mobile")
            self.sync(phone, [group], kind="mobile")
        epoch = self.account(pc, group)["direct_registration_epoch"]
        self.assertIs(type(epoch), int)
        self.assertEqual(MAX_DIRECT_REGISTRATION_EPOCH, epoch)

    def test_concurrent_direct_withdrawals_are_serialized_per_account(self):
        phone, pc, group, *_ = self.pair()
        peer, _ = self.device()
        self.claim(peer)
        self.sync(peer, [group], kind="mobile")
        with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
            list(pool.map(lambda p: self.sync(p, [], kind="mobile"), [phone, peer]))
        self.assertEqual(2, self.account(pc, group)["direct_registration_epoch"])


class DirectRecoveryHttpTests(unittest.TestCase):
    setUp = http_fixtures.ApiTest.setUp
    tearDown = http_fixtures.ApiTest.tearDown
    request = http_fixtures.ApiTest.request
    enroll = http_fixtures.ApiTest.enroll

    def pair(self):
        phone, pc = self.enroll(), self.enroll()
        proof = credential_proof("sip.example.com", "Recovery", "Recovery", "SyntheticRecoveryOnly")
        group = None
        for i, bearer in enumerate([phone, pc], 1):
            status, linked = self.request("POST", "/v1/presence/accounts", {"accounts": [{
                "client_account_id": f"00000000-0000-4000-8000-{i:012d}", "label": "Synthetic", "proof": proof}]}, bearer)
            self.assertEqual(200, status)
            group = linked["accounts"][0]["id"]
        self.request("POST", "/v1/realtime/sync", self.body(group, "mobile"), phone)
        self.request("POST", "/v1/realtime/sync", self.body(group), pc)
        return phone, pc, group

    @staticmethod
    def body(group, kind="desktop", enabled=True):
        return {"kind": kind, "name": kind, "ready_accounts": [group] if enabled else [],
                "enabled_accounts": [group] if enabled else []}

    def test_mixed_legacy_phone_disable_updates_negotiated_pc_without_changing_legacy_shape(self):
        phone, pc, group = self.pair()
        _, old = self.request("POST", "/v1/realtime/sync", self.body(group), pc)
        self.assertEqual({"revision", "lease_seconds", "accounts", "devices"}, set(old))
        self.assertEqual({"account_id", "label", "master"}, set(old["accounts"][0]))
        _, initial = self.request("POST", "/v1/realtime/sync", self.body(group), pc, direct_recovery="1")
        self.assertEqual(0, initial["accounts"][0]["direct_registration_epoch"])
        self.assertEqual(old, {**initial, "accounts": [{k: v for k, v in a.items() if k != "direct_registration_epoch"} for a in initial["accounts"]]})
        self.request("POST", "/v1/realtime/sync", self.body(group, "mobile", False), phone, lease_header=None)
        status, negotiated = self.request("POST", "/v1/realtime/sync", self.body(group), pc, direct_recovery="1")
        self.assertEqual(200, status)
        self.assertEqual(initial["accounts"][0]["master"], negotiated["accounts"][0]["master"])
        self.assertEqual(1, negotiated["accounts"][0]["direct_registration_epoch"])
        _, selected = self.request("POST", "/v1/realtime/master", {"account_id": group, "mode": "this_device"}, pc, direct_recovery="1")
        self.assertEqual(1, selected["accounts"][0]["direct_registration_epoch"])
        for lease in (None, "3"):
            _, legacy = self.request("POST", "/v1/realtime/master", {"account_id": group, "mode": "this_device"}, pc, lease_header=lease)
            self.assertEqual({"account_id", "label", "master"}, set(legacy["accounts"][0]))
            self.assertEqual(15 if lease is None else 3, legacy["lease_seconds"])

    def test_held_negotiated_sync_observes_committed_epoch_from_another_installation(self):
        phone, pc, group = self.pair()
        _, before = self.request("POST", "/v1/realtime/sync", self.body(group), pc, direct_recovery="1")
        results = []
        body = dict(self.body(group), after_revision=before["revision"], wait_seconds=1)
        thread = threading.Thread(target=lambda: results.append(self.request("POST", "/v1/realtime/sync", body, pc, direct_recovery="1")))
        thread.start()
        try:
            deadline = time.monotonic() + 2
            installation = self.registry.authenticate(pc).installation_id
            while time.monotonic() < deadline:
                with self.server.api._realtime_lock:
                    active = installation in self.server.api._realtime_active
                if active:
                    break
                time.sleep(.005)
            self.assertTrue(active)
            self.request("POST", "/v1/realtime/sync", self.body(group, "mobile", False), phone)
            thread.join(2)
            self.assertFalse(thread.is_alive())
            self.assertEqual(200, results[0][0])
            self.assertEqual(1, results[0][1]["accounts"][0]["direct_registration_epoch"])
        finally:
            thread.join(3)

    def test_capability_header_is_exact_single_and_cannot_write_an_epoch_or_expand_scope(self):
        phone, pc, group = self.pair()
        for value in ("", "0", "2", "true", "1,1", "x" * 200):
            self.assertEqual((400, {"error": "invalid_direct_recovery"}), self.request("POST", "/v1/realtime/sync", self.body(group), pc, direct_recovery=value))
        self.assertEqual(400, self.request("POST", "/v1/realtime/sync", dict(self.body(group), direct_registration_epoch=100), pc, direct_recovery="1")[0])
        outsider = self.enroll()
        self.assertEqual((404, {"error": "not_found"}), self.request("POST", "/v1/realtime/sync", self.body(group), outsider, direct_recovery="1"))
        self.assertEqual(401, self.request("POST", "/v1/realtime/sync", self.body(group), direct_recovery="1")[0])
        connection = http.client.HTTPConnection("127.0.0.1", self.port, timeout=3)
        encoded = json.dumps(self.body(group)).encode()
        try:
            connection.putrequest("POST", "/v1/realtime/sync")
            for key, value in (("Authorization", "Bearer " + pc), ("Content-Type", "application/json"),
                    ("Content-Length", str(len(encoded))), ("X-Dringg-Realtime-Direct-Recovery", "1"),
                    ("X-Dringg-Realtime-Direct-Recovery", "1")):
                connection.putheader(key, value)
            connection.endheaders(encoded)
            response = connection.getresponse()
            self.assertEqual(400, response.status)
            self.assertEqual({"error": "invalid_direct_recovery"}, json.loads(response.read()))
        finally:
            connection.close()
        _, unchanged = self.request("POST", "/v1/realtime/sync", self.body(group), pc, direct_recovery="1")
        self.assertEqual(0, unchanged["accounts"][0]["direct_registration_epoch"])


if __name__ == "__main__":
    unittest.main()
