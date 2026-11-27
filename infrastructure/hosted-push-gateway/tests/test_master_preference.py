"""Only an account member can select itself; preference never changes a running call or bypasses readiness."""
import concurrent.futures
import json
import sqlite3
import threading
import unittest
import uuid

from errors import GatewayError
from tests import test_auto_presence as fixtures


class MasterPreferenceTests(unittest.TestCase):
    setUp = fixtures.AutomaticPresenceTests.setUp
    open = fixtures.AutomaticPresenceTests.open
    tearDown = fixtures.AutomaticPresenceTests.tearDown
    device = fixtures.AutomaticPresenceTests.device
    proof = fixtures.AutomaticPresenceTests.proof
    claim = fixtures.AutomaticPresenceTests.claim
    hosted = fixtures.AutomaticPresenceTests.hosted
    sync = fixtures.AutomaticPresenceTests.sync

    def select(self, principal, account, mode="this_device"):
        return self.registry.select_master(principal, {"account_id": account, "mode": mode})

    @staticmethod
    def master(view, account):
        return next(row["master"] for row in view["accounts"] if row["account_id"] == account)

    def direct_pair(self):
        phone, _ = self.device(); pc, _ = self.device()
        group, phone_claim = self.claim(phone)
        self.claim(pc)
        self.sync(phone, group["id"], kind="mobile")
        view = self.sync(pc, group["id"])
        self.assertEqual(pc.installation_id, self.master(view, group["id"])["installation_id"])
        return phone, pc, group["id"], phone_claim

    def gateway_pair(self):
        phone, _ = self.device(); pc, _ = self.device()
        account = self.hosted(phone)
        self.registry.register_token(phone, "MasterPreferenceSyntheticToken")
        self.claim(pc); self.registry.attach_presence_route(pc, {"account_id": account["id"]})
        self.sync(phone, account["id"], kind="mobile")
        self.sync(pc, account["id"])
        return phone, pc, account

    def test_mobile_choice_overrides_desktop_and_reset_restores_automatic_without_config_reload(self):
        phone, pc, account, _ = self.direct_pair()
        generation = self.registry.configuration_generation()
        selected = self.select(phone, account)
        self.assertEqual(phone.installation_id, self.master(selected, account)["installation_id"])
        repeated = self.select(phone, account)
        self.assertEqual(selected, repeated)
        reset = self.select(pc, account, "automatic")
        self.assertEqual(pc.installation_id, self.master(reset, account)["installation_id"])
        self.assertGreater(reset["revision"], selected["revision"])
        self.assertEqual(reset, self.select(pc, account, "automatic"))
        self.assertEqual(generation, self.registry.configuration_generation())
        self.assertEqual({"revision", "lease_seconds", "accounts", "devices"}, set(selected))
        self.assertEqual({"account_id", "label", "master"}, set(selected["accounts"][0]))

    def test_preference_persists_across_expiry_reconnect_storage_open_and_claim_refresh(self):
        phone, pc, account, phone_claim = self.direct_pair()
        self.select(phone, account)
        self.registry.associate_presence(phone, {"accounts": [phone_claim]})
        self.assertEqual(phone.installation_id, self.registry._master(account)["installation_id"])
        self.now += 4
        fallback = self.sync(pc, account)
        self.assertEqual(pc.installation_id, self.master(fallback, account)["installation_id"])
        self.assertEqual(phone.installation_id, self.registry._db.execute("SELECT installation FROM master_preferences WHERE account=?", (account,)).fetchone()[0])
        restored = self.sync(phone, account, kind="mobile")
        self.assertEqual(phone.installation_id, self.master(restored, account)["installation_id"])
        other = self.open()
        try:
            self.assertEqual(phone.installation_id, other._master(account)["installation_id"])
            other.reset_realtime()
            self.assertIsNone(other._master(account))
            self.sync(pc, account)
            restored = self.sync(phone, account, kind="mobile")
            self.assertEqual(phone.installation_id, self.master(restored, account)["installation_id"])
        finally:
            other.close()

    def test_unavailable_choice_uses_enabled_peer_then_restores_when_ready(self):
        phone, pc, account, _ = self.direct_pair()
        self.select(phone, account)
        fallback = self.sync(phone, account, kind="mobile", ready=False, enabled=False)
        self.assertEqual(pc.installation_id, self.master(fallback, account)["installation_id"])
        with self.assertRaises(GatewayError) as disabled:
            self.select(phone, account)
        self.assertEqual((409, "device_not_ready"), (disabled.exception.status, disabled.exception.code))
        reconnected = self.sync(phone, account, kind="mobile")
        self.assertEqual(phone.installation_id, self.master(reconnected, account)["installation_id"])

    def test_gateway_mobile_push_fallback_is_eligible_and_token_loss_falls_back_without_erasing_choice(self):
        phone, pc, account = self.gateway_pair()
        group = account["id"]
        self.sync(phone, group, kind="mobile", ready=False)
        selected = self.select(phone, group)
        self.assertEqual(phone.installation_id, self.master(selected, group)["installation_id"])
        self.now += 4
        self.sync(pc, group)
        self.assertEqual(account["gateway"]["username"], self.registry.master_endpoint(group))
        self.registry.delete_token(phone)
        self.assertEqual(pc.installation_id, self.registry._master(group)["installation_id"])
        self.registry.register_token(phone, "ReplacementMasterPreferenceToken")
        self.assertEqual(phone.installation_id, self.registry._master(group)["installation_id"])

    def test_direct_member_cannot_take_hosted_calls_before_generated_route_ready(self):
        phone, _ = self.device(); pc, _ = self.device()
        hosted = self.hosted(phone); self.claim(pc)
        self.sync(pc, hosted["id"])
        with self.assertRaises(GatewayError) as direct:
            self.select(pc, hosted["id"])
        self.assertEqual((409, "gateway_route_required"), (direct.exception.status, direct.exception.code))
        self.registry.attach_presence_route(pc, {"account_id": hosted["id"]})
        with self.assertRaises(GatewayError) as not_registered:
            self.select(pc, hosted["id"])
        self.assertEqual("device_not_ready", not_registered.exception.code)
        self.sync(pc, hosted["id"])
        self.assertEqual(pc.installation_id, self.master(self.select(pc, hosted["id"]), hosted["id"])["installation_id"])

    def test_selection_is_scoped_per_account_and_never_accepts_arbitrary_target_or_stranger(self):
        phone, pc, first, phone_claim = self.direct_pair()
        phone_second = {"client_account_id": str(uuid.uuid4()), "label": "Other account", "proof": self.proof(username="bob")}
        pc_first = {"client_account_id": str(uuid.uuid4()), "label": "First", "proof": self.proof()}
        pc_second = {"client_account_id": str(uuid.uuid4()), "label": "Second", "proof": self.proof(username="bob")}
        self.registry.associate_presence(phone, {"accounts": [phone_claim, phone_second]})
        linked = self.registry.associate_presence(pc, {"accounts": [pc_first, pc_second]})["accounts"]
        groups = [row["id"] for row in linked]
        for principal, kind in ((phone, "mobile"), (pc, "desktop")):
            self.registry.realtime_sync(principal, {"kind": kind, "name": kind, "ready_accounts": groups, "enabled_accounts": groups})
        selected = self.select(phone, first)
        self.assertEqual(phone.installation_id, self.master(selected, first)["installation_id"])
        self.assertEqual(pc.installation_id, self.master(selected, groups[1])["installation_id"])
        stranger, _ = self.device()
        with self.assertRaises(GatewayError) as denied:
            self.select(stranger, first)
        self.assertEqual(404, denied.exception.status)
        for raw in ({"account_id": first, "mode": "this_device", "installation_id": pc.installation_id},
                    {"account_id": first, "mode": "peer"}, {"account_id": first, "mode": None}):
            with self.assertRaises(GatewayError):
                self.registry.select_master(phone, raw)
        self.assertEqual(phone.installation_id, self.registry._master(first)["installation_id"])

    def test_preference_does_not_mutate_existing_call_or_provider_registration(self):
        phone, pc, hosted = self.gateway_pair()
        pending = self.registry.create_call(hosted["id"], "Synthetic", "1")
        generation = self.registry.configuration_generation()
        before_status = self.registry.account_status(phone, hosted["id"])
        selected = self.select(phone, hosted["id"])
        self.assertEqual(phone.installation_id, self.master(selected, hosted["id"])["installation_id"])
        self.assertEqual(pending, self.registry.get_call(pending["call_token"]))
        self.assertEqual(generation, self.registry.configuration_generation())
        self.assertEqual(before_status, self.registry.account_status(phone, hosted["id"]))
        self.assertEqual([], self.registry.pending_upstream_refreshes())

    def test_revocation_removes_chosen_installation_preference_without_harming_other_members(self):
        phone, pc, hosted = self.gateway_pair()
        self.select(phone, hosted["id"])
        pc_secret = self.registry.get_account(pc, hosted["id"])["gateway"]
        self.registry.revoke_installation(phone)
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM master_preferences").fetchone()[0])
        self.assertEqual(pc_secret, self.registry.get_account(pc, hosted["id"])["gateway"])
        self.assertEqual(pc.installation_id, self.registry._master(hosted["id"])["installation_id"])
        self.assertEqual([], self.registry._db.execute("PRAGMA foreign_key_check").fetchall())

    def test_concurrent_self_selections_are_serialized_and_last_revision_wins(self):
        phone, pc, account, _ = self.direct_pair()
        other = self.open()
        try:
            with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
                results = list(pool.map(lambda item: item[0].select_master(item[1], {"account_id": account, "mode": "this_device"}),
                                        ((self.registry, phone), (other, pc))))
            winner = max(results, key=lambda view: view["revision"])
            self.assertEqual(self.master(winner, account)["installation_id"], self.registry._master(account)["installation_id"])
        finally:
            other.close()

    def test_selection_wakes_a_held_observation_and_revision_fences_stale_poll(self):
        phone, pc, account, _ = self.direct_pair()
        before = self.sync(pc, account)
        selected = {}
        timer = threading.Timer(.12, lambda: selected.update(self.select(phone, account)))
        try:
            timer.start()
            observed = self.registry.realtime_sync(pc, {"kind": "desktop", "name": "PC", "ready_accounts": [account],
                "enabled_accounts": [account], "after_revision": before["revision"], "wait_seconds": 1})
            timer.join()
            self.assertGreaterEqual(observed["revision"], selected["revision"])
            self.assertEqual(phone.installation_id, self.master(observed, account)["installation_id"])
            self.assertNotIn("password", json.dumps(observed))
        finally:
            timer.join()

    def test_v7_upgrade_adds_empty_preferences_and_preserves_original_gateway_records(self):
        phone, pc, hosted = self.gateway_pair()
        original = self.registry.get_account(phone, hosted["id"])
        self.registry.close()
        db = sqlite3.connect(self.path)
        db.execute("DROP TABLE master_preferences"); db.execute("PRAGMA user_version=7"); db.commit(); db.close()
        self.registry = self.open()
        self.assertEqual(9, self.registry._db.execute("PRAGMA user_version").fetchone()[0])
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM master_preferences").fetchone()[0])
        self.assertEqual(original, self.registry.get_account(phone, hosted["id"]))
        self.assertEqual(pc.installation_id, self.registry._master(hosted["id"])["installation_id"])
        self.assertEqual([], self.registry._db.execute("PRAGMA foreign_key_check").fetchall())
