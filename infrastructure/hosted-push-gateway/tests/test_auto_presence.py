"""Credential-scoped automatic association. No manual invitation is sent between clients."""
import concurrent.futures
import json
import os
from pathlib import Path
import sqlite3
import tempfile
import unittest
import uuid

from call_worker import IncomingCallWorker
from errors import GatewayError
from registry import Registry, credential_proof
from server import Api
from validation import ProviderValidator


class AutomaticPresenceTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.path = str(Path(self.directory.name) / "registry.sqlite")
        self.key = os.urandom(32)
        self.now = 1700000000
        self.validator = ProviderValidator(resolver=lambda host, port: ["8.8.8.8"])
        self.registry = self.open()

    def open(self):
        return Registry(self.path, self.key, sip_host="gateway.example.com", validator=self.validator, clock=lambda: self.now)

    def tearDown(self):
        self.registry.close()
        self.directory.cleanup()

    def device(self):
        # Trusted fixture issuance only: independent tenant enrollment, never a cross-device pairing invitation.
        credentials = self.registry.enroll(self.registry.create_invite())
        return self.registry.authenticate(credentials["bearer"]), credentials

    def proof(self, password="synthetic-secret", username="alice"):
        return credential_proof("sip.example.com", username, username, password)

    def claim(self, principal, *, password="synthetic-secret", local=None, label="Own account", username="alice"):
        body = {"client_account_id": local or str(uuid.uuid4()), "label": label, "proof": self.proof(password, username)}
        result = self.registry.associate_presence(principal, {"accounts": [body]})["accounts"][0]
        return result, body

    def hosted(self, principal, *, password="synthetic-secret", local=None):
        return self.registry.create_account(principal, {"client_account_id": local or str(uuid.uuid4()), "label": "Hosted phone", "provider": {
            "host": "sip.example.com", "username": "alice", "password": password}})

    def sync(self, principal, account, *, kind="desktop", ready=True, enabled=True):
        return self.registry.realtime_sync(principal, {"kind": kind, "name": "PC" if kind == "desktop" else "Phone",
            "ready_accounts": [account] if ready else [], "enabled_accounts": [account] if enabled else []})

    def test_cross_language_proof_vector_and_field_boundaries(self):
        self.assertEqual("4b717a03faac0a89b3d5a4a828af8082818949ce08e0f0a9aa24ef36a798126d",
                         credential_proof("sip.example.com", "Alice", "Alice", "sëcret"))
        self.assertEqual(self.proof(), credential_proof("SIP.EXAMPLE.COM.", "alice", "alice", "synthetic-secret"))
        self.assertNotEqual(credential_proof("sip.example.com", "ab", "c", "d"), credential_proof("sip.example.com", "a", "bc", "d"))

    def test_independent_devices_match_credentials_without_uploading_or_storing_a_verifier(self):
        first, _ = self.device(); second, _ = self.device()
        a, raw = self.claim(first); b, _ = self.claim(second)
        self.assertNotEqual(first.tenant_id, second.tenant_id)
        self.assertEqual(a["id"], b["id"])
        self.assertEqual("direct", b["mode"])
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM accounts").fetchone()[0])
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM devices").fetchone()[0])
        self.assertNotEqual(bytes.fromhex(raw["proof"]), self.registry._db.execute("SELECT identity_hash FROM presence_accounts").fetchone()[0])
        dump = "\n".join(self.registry._db.iterdump())
        self.assertNotIn(raw["proof"], dump)
        self.assertNotIn("synthetic-secret", dump)
        self.assertEqual([], self.registry.list_accounts(second))

    def test_password_mismatch_and_unrelated_accounts_never_expand_membership_scope(self):
        first, _ = self.device(); second, _ = self.device(); stranger, _ = self.device()
        shared, raw = self.claim(first, label="Private first label")
        private = {"client_account_id": str(uuid.uuid4()), "label": "Never shared", "proof": self.proof("other-password")}
        self.registry.associate_presence(first, {"accounts": [raw, private]})
        shared_second, _ = self.claim(second, label="My own label")
        wrong, _ = self.claim(stranger, password="wrong-password")
        self.assertEqual(shared["id"], shared_second["id"])
        self.assertNotEqual(shared["id"], wrong["id"])
        view = self.sync(second, shared["id"])
        self.assertEqual([shared["id"]], [row["account_id"] for row in view["accounts"]])
        self.assertEqual("My own label", view["accounts"][0]["label"])
        self.assertEqual({first.installation_id, second.installation_id}, {row["installation_id"] for row in view["devices"]})
        self.assertNotIn("Never shared", json.dumps(view)); self.assertNotIn("Private first label", json.dumps(view))
        with self.assertRaises(GatewayError): self.sync(stranger, shared["id"])

    def test_hosted_upload_joins_existing_direct_group_and_does_not_reveal_gateway_credentials(self):
        pc, _ = self.device(); phone, _ = self.device()
        direct, _ = self.claim(pc)
        hosted = self.hosted(phone)
        self.assertEqual(direct["id"], hosted["id"])
        self.assertEqual(1, self.registry._db.execute("SELECT COUNT(*) FROM accounts").fetchone()[0])
        self.assertEqual(1, self.registry._db.execute("SELECT COUNT(*) FROM devices").fetchone()[0])
        self.assertEqual([], self.registry.list_accounts(pc))
        with self.assertRaises(GatewayError): self.registry.get_account(pc, hosted["id"])
        with self.assertRaises(GatewayError): self.registry.set_account_enabled(pc, hosted["id"], False)
        with self.assertRaises(GatewayError): self.registry.delete_account(pc, hosted["id"])
        with self.assertRaises(GatewayError): self.registry.update_account(pc, hosted["id"], {"provider": {"host": "sip.example.com", "username": "alice", "password": "replacement"}})

    def test_desktop_reuses_gateway_before_taking_master_and_expiry_restores_phone(self):
        phone, _ = self.device(); pc, _ = self.device()
        hosted = self.hosted(phone); self.registry.register_token(phone, "SyntheticPhoneToken")
        group, _ = self.claim(pc)
        self.sync(phone, hosted["id"], kind="mobile")
        direct = self.sync(pc, group["id"])
        self.assertEqual(phone.installation_id, direct["accounts"][0]["master"]["installation_id"])
        self.registry.attach_presence_route(pc, {"account_id": group["id"]})
        # Withheld until generated-route REGISTER is ready, so a direct registration cannot steal an undeliverable leg.
        self.assertEqual(hosted["gateway"]["username"], self.registry.master_endpoint(hosted["id"]))
        gateway = self.sync(pc, group["id"])
        self.assertEqual(pc.installation_id, gateway["accounts"][0]["master"]["installation_id"])
        self.assertEqual("gateway", self.registry.master_mode(hosted["id"]))
        target = self.registry.push_targets(hosted["id"])[0]
        self.assertFalse(self.registry.push_target_allowed(hosted["id"], target["installation_id"], target["gateway_username"], target["token"]))
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM calls").fetchone()[0])
        self.now += 4
        self.assertEqual(hosted["gateway"]["username"], self.registry.master_endpoint(hosted["id"]))

    def test_duplicate_local_profiles_share_one_membership_and_own_aliases(self):
        first, _ = self.device()
        claims = [{"client_account_id": str(uuid.uuid4()), "label": label, "proof": self.proof()} for label in ("UDP profile", "TLS profile")]
        response = self.registry.associate_presence(first, {"accounts": claims})["accounts"]
        self.assertEqual(response[0]["id"], response[1]["id"])
        self.assertEqual([row["client_account_id"] for row in claims], [row["client_account_id"] for row in response])
        self.assertEqual(1, self.registry._db.execute("SELECT COUNT(*) FROM presence_members").fetchone()[0])
        self.assertEqual(2, self.registry._db.execute("SELECT COUNT(*) FROM presence_aliases").fetchone()[0])
        self.registry.associate_presence(first, {"accounts": [claims[1]]})
        self.assertEqual(1, self.registry._db.execute("SELECT COUNT(*) FROM presence_aliases").fetchone()[0])

    def test_removing_claim_revokes_only_that_device_and_preserves_other_members(self):
        first, _ = self.device(); second, _ = self.device()
        hosted = self.hosted(first); group, _ = self.claim(second)
        self.sync(second, group["id"])
        self.registry.associate_presence(second, {"accounts": []})
        self.assertEqual(hosted["gateway"], self.registry.get_account(first, hosted["id"])["gateway"])
        self.assertEqual([], self.registry.realtime_sync(second, {"kind": "desktop", "name": "PC", "ready_accounts": []})["accounts"])
        with self.assertRaises(GatewayError): self.sync(second, group["id"])

    def test_two_consented_gateways_deduplicate_upstream_and_owner_revocation_preserves_survivor(self):
        first, _ = self.device(); second, _ = self.device()
        a = self.hosted(first); b = self.hosted(second)
        self.assertEqual(a["id"], b["id"]); self.assertNotEqual(a["gateway"], b["gateway"])
        self.assertEqual(1, len(self.registry.render_snapshot()["accounts"]))
        self.registry.revoke_installation(first)
        self.assertEqual(b["gateway"], self.registry.get_account(second, b["id"])["gateway"])
        self.assertEqual("synthetic-secret", self.registry.render_snapshot()["accounts"][0]["provider"]["password"])
        self.assertEqual([], self.registry._db.execute("PRAGMA foreign_key_check").fetchall())

    def test_proof_member_can_reuse_consented_gateway_without_provider_password_upload(self):
        phone, _ = self.device(); pc, _ = self.device(); stranger, _ = self.device()
        hosted = self.hosted(phone)
        direct, _ = self.claim(pc)
        self.sync(pc, direct["id"])
        self.assertIsNone(self.registry.master_mode(hosted["id"]))
        with self.assertRaises(GatewayError): self.registry.attach_presence_route(stranger, {"account_id": hosted["id"]})
        account = self.registry.attach_presence_route(pc, {"account_id": direct["id"]})
        own = self.registry.get_account(pc, account)
        self.assertEqual(hosted["id"], own["id"])
        self.assertNotEqual(hosted["gateway"], own["gateway"])
        self.assertEqual(1, len(self.registry.render_snapshot()["accounts"]))
        # Readiness is withdrawn atomically until the client registers the new effective route.
        self.assertIsNone(self.registry.master_mode(account))
        self.sync(pc, account)
        self.assertEqual("gateway", self.registry.master_mode(account))
        self.assertEqual(own, self.registry.get_account(pc, self.registry.attach_presence_route(pc, {"account_id": account})))

    def test_presence_route_never_creates_provider_or_resumes_paused_hosted_account(self):
        first, _ = self.device(); second, _ = self.device()
        direct, _ = self.claim(first)
        with self.assertRaises(GatewayError) as missing: self.registry.attach_presence_route(first, {"account_id": direct["id"]})
        self.assertEqual(404, missing.exception.status)
        hosted = self.hosted(second)
        self.registry.set_account_enabled(second, hosted["id"], False)
        with self.assertRaises(GatewayError) as disabled: self.registry.attach_presence_route(first, {"account_id": direct["id"]})
        self.assertEqual((409, "account_disabled"), (disabled.exception.status, disabled.exception.code))

    def test_hosted_disable_detaches_only_own_gateway_and_retains_direct_group(self):
        first, _ = self.device(); second, _ = self.device()
        a = self.hosted(first); b = self.hosted(second)
        self.registry.delete_account(first, a["id"])
        self.assertEqual([], self.registry.list_accounts(first))
        self.assertEqual(b["gateway"], self.registry.get_account(second, b["id"])["gateway"])
        member = self.registry._db.execute("SELECT mode FROM presence_members WHERE account=? AND installation=?", (a["id"], first.installation_id)).fetchone()
        self.assertEqual("direct", member[0])

    def test_password_rotation_evicts_old_proof_members_and_devices(self):
        first, _ = self.device(); second, _ = self.device()
        a = self.hosted(first); self.hosted(second)
        self.registry.update_account(first, a["id"], {"provider": {"host": "sip.example.com", "username": "alice", "password": "rotated-password"}})
        self.assertEqual([], self.registry.list_accounts(second))
        with self.assertRaises(GatewayError): self.registry.account_status(second, a["id"])
        old, _ = self.claim(second)
        self.assertNotEqual(a["id"], old["id"])

    def test_exact_claim_retries_are_idempotent_and_concurrent_claims_share_one_group(self):
        first, _ = self.device(); second, _ = self.device()
        a, body = self.claim(first)
        generation = self.registry.configuration_generation()
        self.assertEqual(a, self.registry.associate_presence(first, {"accounts": [body]})["accounts"][0])
        self.assertEqual(generation, self.registry.configuration_generation())
        other = self.open()
        try:
            raw = {"accounts": [{"client_account_id": str(uuid.uuid4()), "label": "PC", "proof": self.proof()}]}
            with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
                values = list(pool.map(lambda r: r.associate_presence(second, raw), (self.registry, other)))
            self.assertEqual(values[0], values[1]); self.assertEqual(a["id"], values[0]["accounts"][0]["id"])
        finally: other.close()

    def test_claim_validation_and_per_account_device_budget(self):
        first, _ = self.device()
        for bad in ({"accounts": None}, {"accounts": [{"client_account_id": str(uuid.uuid4()), "label": "PC", "proof": "0" * 63}]},
                    {"accounts": [], "tenant_id": "not-accepted"}):
            with self.assertRaises(GatewayError): self.registry.associate_presence(first, bad)
        self.claim(first)
        for _ in range(7): self.claim(self.device()[0])
        with self.assertRaises(GatewayError) as limited: self.claim(self.device()[0])
        self.assertEqual("device_limit", limited.exception.code)

    def test_gateway_desktop_ready_refresh_is_edge_triggered_and_stale_ack_cannot_erase_new_handoff(self):
        phone, _ = self.device(); pc, _ = self.device()
        hosted = self.hosted(phone); self.registry.register_token(phone, "RefreshFixtureToken")
        self.claim(pc); self.registry.attach_presence_route(pc, {"account_id": hosted["id"]})
        self.assertTrue(self.registry.activate_account(hosted["id"], 1, verified_endpoint=hosted["gateway"]["username"]))
        self.sync(pc, hosted["id"])
        first = self.registry.pending_upstream_refreshes()[0]
        self.sync(pc, hosted["id"])
        self.assertEqual([first], self.registry.pending_upstream_refreshes(), "Ordinary heartbeat must not send a provider REGISTER")
        self.sync(pc, hosted["id"], ready=False)
        self.sync(pc, hosted["id"])
        second = self.registry.pending_upstream_refreshes()[0]
        self.assertNotEqual(first["request"], second["request"])
        self.registry.acknowledge_upstream_refresh(first)
        self.assertEqual([second], self.registry.pending_upstream_refreshes())
        self.registry.set_account_enabled(phone, hosted["id"], False)
        self.assertEqual([], self.registry.pending_upstream_refreshes())

    def test_unactivated_synthetic_provider_and_direct_or_mobile_readiness_never_queue_refresh(self):
        phone, _ = self.device(); pc, _ = self.device()
        hosted = self.hosted(phone)
        self.claim(pc); self.sync(pc, hosted["id"])
        self.sync(phone, hosted["id"], kind="mobile")
        self.registry.attach_presence_route(pc, {"account_id": hosted["id"]}); self.sync(pc, hosted["id"])
        self.assertEqual([], self.registry.pending_upstream_refreshes())

    def test_v6_migration_preserves_gateway_secrets_and_realtime_foreign_keys(self):
        first, _ = self.device(); account = self.hosted(first)
        self.sync(first, account["id"], kind="mobile")
        self.registry.close()
        db = sqlite3.connect(self.path)
        for table in ("realtime_ready", "realtime_enabled"):
            values = db.execute("SELECT * FROM " + table).fetchall()
            db.execute("DROP TABLE " + table)
            db.execute("CREATE TABLE " + table + "(installation TEXT NOT NULL REFERENCES installations(id) ON DELETE CASCADE,account TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,PRIMARY KEY(installation,account))")
            db.executemany("INSERT INTO " + table + " VALUES(?,?)", values)
        for table in ("presence_aliases", "presence_members", "presence_accounts"): db.execute("DROP TABLE " + table)
        db.execute("PRAGMA user_version=6"); db.commit(); db.close()
        self.registry = self.open()
        self.assertEqual(9, self.registry._db.execute("PRAGMA user_version").fetchone()[0])
        self.assertEqual(account, self.registry.get_account(first, account["id"]))
        self.assertEqual("gateway", self.registry.master_mode(account["id"]))
        self.assertEqual([], self.registry._db.execute("PRAGMA foreign_key_check").fetchall())

    def test_public_api_authenticated_batch_claim_shape(self):
        first, credentials = self.device()
        api = Api(self.registry)
        body = {"accounts": [{"client_account_id": str(uuid.uuid4()), "label": "PC", "proof": self.proof()}]}
        status, result = api.dispatch("POST", "/v1/presence/accounts", credentials["bearer"], body)
        self.assertEqual(200, status)
        self.assertEqual({"id", "client_account_id", "label", "mode"}, set(result["accounts"][0]))
        with self.assertRaises(GatewayError): api.dispatch("POST", "/v1/presence/accounts", "", body)
