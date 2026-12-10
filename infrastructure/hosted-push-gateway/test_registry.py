import concurrent.futures
import os
import sqlite3
import tempfile
import unittest
from pathlib import Path

from cryptography.exceptions import InvalidTag

from crypto import Vault
from errors import GatewayError
from registry import Limits, Principal, Registry
from validation import ProviderValidator, public_ip


class RegistryTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.path = str(Path(self.directory.name) / "registry.sqlite")
        self.key = os.urandom(32)
        self.now = 1700000000
        self.validator = ProviderValidator(resolver=lambda host, port: ["8.8.8.8"])
        self.registry = Registry(self.path, self.key, sip_host="gateway.example.com", validator=self.validator, clock=lambda: self.now)

    def tearDown(self):
        self.registry.close()
        self.directory.cleanup()

    def enroll(self, tenant=None):
        invite = self.registry.create_invite(tenant_id=tenant)
        credentials = self.registry.enroll(invite)
        return self.registry.authenticate(credentials["bearer"]), credentials, invite

    def configuration(self, **overrides):
        provider = {"host": "sip.example.com", "username": "same-user", "password": "provider-secret-unique"}
        provider.update(overrides)
        return {"label": "Test account", "provider": provider}

    def test_offline_is_idempotent_owner_scoped_and_preserves_provider_and_device_secrets(self):
        principal, _, _ = self.enroll()
        account = self.registry.create_account(principal, self.configuration())
        self.registry.register_token(principal, "OfflineFixtureToken")
        self.assertTrue(self.registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"]))
        pending = self.registry.create_call(account["id"], "Synthetic", "1")
        target = self.registry.push_targets(account["id"])[0]
        off = self.registry.set_account_enabled(principal, account["id"], False)
        generation = self.registry.render_snapshot()["generation"]
        self.assertEqual({"id", "revision", "desired_enabled", "provider_status", "observed_at", "configuration_ready"}, set(off))
        self.assertEqual((False, 2, "pending", None, False),
                         (off["desired_enabled"], off["revision"], off["provider_status"], off["observed_at"], off["configuration_ready"]))
        self.assertEqual(off, self.registry.set_account_enabled(principal, account["id"], False))
        self.assertEqual(generation, self.registry.render_snapshot()["generation"])
        self.assertEqual(account["gateway"], self.registry.get_account(principal, account["id"])["gateway"])
        self.assertEqual("provider-secret-unique", self.registry.render_snapshot()["accounts"][0]["provider"]["password"])
        self.assertEqual([], self.registry.push_targets(account["id"]))
        self.assertEqual([], self.registry.account_device_endpoints(account["id"]))
        self.assertFalse(self.registry.account_call_enabled(account["id"]))
        self.assertFalse(self.registry.push_target_allowed(account["id"], target["installation_id"],
                                                          target["gateway_username"], target["token"]))
        self.assertEqual("cancelled", self.registry.get_call(pending["call_token"])["state"])
        with self.assertRaises(GatewayError) as denied:
            self.registry.create_call(account["id"], "Synthetic", "1")
        self.assertEqual(409, denied.exception.status)
        self.assertFalse(self.registry.activate_account(account["id"], 2, verified_endpoint=account["gateway"]["username"]))
        self.assertFalse(self.registry.set_account_status(account["id"], "registered", expected_revision=1, observed=True))
        self.assertFalse(self.registry.set_account_status(account["id"], "disabled", expected_revision=2, observed=True))
        self.registry.mark_configuration_applied(generation)
        self.assertFalse(self.registry.set_account_status(account["id"], "disabled", expected_revision=2))
        self.assertTrue(self.registry.set_account_status(account["id"], "disabled", expected_revision=2, observed=True))
        status = self.registry.account_status(principal, account["id"])
        self.assertEqual(("disabled", self.now, True), (status["provider_status"], status["observed_at"], status["configuration_ready"]))
        outsider, _, _ = self.enroll()
        for operation in (lambda: self.registry.account_status(outsider, account["id"]),
                          lambda: self.registry.set_account_enabled(outsider, account["id"], True)):
            with self.assertRaises(GatewayError) as forbidden:
                operation()
            self.assertEqual(404, forbidden.exception.status)
        with self.assertRaises(GatewayError):
            self.registry.set_account_enabled(principal, account["id"], 1)
        resumed = self.registry.set_account_enabled(principal, account["id"], True)
        self.assertEqual((True, 3, "pending"), (resumed["desired_enabled"], resumed["revision"], resumed["provider_status"]))
        self.assertFalse(self.registry.render_snapshot()["accounts"][0]["activated"])
        self.assertTrue(self.registry.activate_account(account["id"], 3, verified_endpoint=account["gateway"]["username"]))

    def test_schema_four_migration_defaults_existing_accounts_to_enabled(self):
        principal, _, _ = self.enroll()
        account = self.registry.create_account(principal, self.configuration())
        self.registry.close()
        connection = sqlite3.connect(self.path)
        connection.execute("ALTER TABLE accounts DROP COLUMN desired_enabled")
        connection.execute("ALTER TABLE accounts DROP COLUMN observed_at")
        connection.execute("PRAGMA user_version=4")
        connection.commit()
        connection.close()
        self.registry = Registry(self.path, self.key, sip_host="gateway.example.com", validator=self.validator)
        self.assertTrue(self.registry.account_status(principal, account["id"])["desired_enabled"])
        self.assertEqual(account["gateway"], self.registry.get_account(principal, account["id"])["gateway"])

    def test_schema_five_upgrade_preserves_credentials_routing_and_metadata_and_is_idempotent(self):
        principal, credentials, _ = self.enroll()
        account = self.registry.create_account(principal, self.configuration())
        self.registry.register_token(principal, "MigrationCaseSensitiveToken")
        self.registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"])
        generation = self.registry.configuration_generation()
        self.registry.mark_configuration_applied(generation)
        self.assertTrue(self.registry.set_account_status(account["id"], "registered", expected_revision=1, observed=True))
        before = self.registry.get_account(principal, account["id"])
        # Reconstruct the last deployed schema5 layout from this fully populated synthetic encrypted database.
        self.registry.close()
        connection = sqlite3.connect(self.path)
        for table in ("realtime_enabled", "realtime_intent", "realtime_ready", "realtime_devices", "pairing_redemptions", "presence_aliases", "presence_members", "presence_accounts"):
            connection.execute("DROP TABLE " + table)
        connection.execute("DELETE FROM metadata WHERE key='realtime_revision'")
        connection.execute("PRAGMA user_version=5")
        connection.commit()
        connection.close()
        # A mistaken key must fail without promoting the schema marker, allowing a correct-key retry.
        with self.assertRaises(ValueError):
            Registry(self.path, os.urandom(32), sip_host="gateway.example.com", validator=self.validator)
        connection = sqlite3.connect(self.path)
        self.assertEqual(5, connection.execute("PRAGMA user_version").fetchone()[0])
        connection.close()
        self.registry = Registry(self.path, self.key, sip_host="gateway.example.com", validator=self.validator, clock=lambda: self.now)
        self.assertEqual(9, self.registry._db.execute("PRAGMA user_version").fetchone()[0])
        self.assertEqual(principal, self.registry.authenticate(credentials["bearer"]))
        self.assertEqual(before, self.registry.get_account(principal, account["id"]))
        self.assertEqual(generation, self.registry.configuration_generation())
        self.assertTrue(self.registry.configuration_applied(generation))
        self.assertEqual("MigrationCaseSensitiveToken", self.registry.push_targets(account["id"])[0]["token"])
        self.assertEqual(account["gateway"]["username"], self.registry.master_endpoint(account["id"]), "Legacy mobile push fallback survives migration")
        other = Registry(self.path, self.key, sip_host="gateway.example.com", validator=self.validator, clock=lambda: self.now)
        try:
            self.assertEqual(before, other.get_account(principal, account["id"]))
            self.assertEqual(generation, other.configuration_generation())
            self.assertEqual([], other._db.execute("PRAGMA foreign_key_check").fetchall())
        finally:
            other.close()

    def test_native_configuration_ack_is_shared_monotonic_and_explicitly_invalidated_at_boot(self):
        principal, _, _ = self.enroll()
        account = self.registry.create_account(principal, self.configuration())
        generation = self.registry.render_snapshot()["generation"]
        self.assertFalse(self.registry.configuration_applied(generation))
        self.registry.mark_configuration_applied(generation)
        self.registry.mark_configuration_applied(0)
        self.assertTrue(self.registry.configuration_applied(generation))
        other = Registry(self.path, self.key, sip_host="gateway.example.com")
        try:
            self.assertTrue(other.configuration_applied(generation), "Opening an API/AGI registry must preserve native readiness")
            self.registry.update_account(principal, account["id"], self.configuration(password="updated"))
            next_generation = self.registry.render_snapshot()["generation"]
            self.assertFalse(other.configuration_applied(next_generation), "An old worker ACK cannot cover a new mutation")
            with self.assertRaises(GatewayError):
                other.mark_configuration_applied(next_generation + 1)
            other.mark_configuration_applied(next_generation)
            self.assertTrue(self.registry.configuration_applied(next_generation))
            self.registry.reset_configuration_applied()
            self.assertFalse(other.configuration_applied(0), "A prior process ACK must not survive supervisor boot invalidation")
        finally:
            other.close()

    def test_invites_are_expiring_one_use_and_bearers_are_not_invites(self):
        principal, credentials, invite = self.enroll()
        with self.assertRaises(GatewayError) as used:
            self.registry.enroll(invite)
        self.assertEqual(401, used.exception.status)
        with self.assertRaises(GatewayError):
            self.registry.authenticate(invite)
        expired = self.registry.create_invite(ttl_seconds=60)
        self.now += 60
        with self.assertRaises(GatewayError):
            self.registry.enroll(expired)
        self.assertEqual(principal.tenant_id, credentials["tenant_id"])

    def test_concurrent_invite_redemption_has_one_winner_across_connections(self):
        invite = self.registry.create_invite()
        other = Registry(self.path, self.key, sip_host="gateway.example.com", validator=self.validator, clock=lambda: self.now)
        def redeem(registry):
            try:
                return registry.enroll(invite)["installation_id"]
            except GatewayError:
                return None
        try:
            with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
                results = list(pool.map(redeem, (self.registry, other)))
            self.assertEqual(1, sum(value is not None for value in results))
        finally:
            other.close()

    def test_account_and_call_operations_cannot_cross_tenants(self):
        owner, _, _ = self.enroll()
        outsider, _, _ = self.enroll()
        account = self.registry.create_account(owner, self.configuration())
        call = self.registry.create_call(account["id"], "Bob", "123")
        for action in (
            lambda: self.registry.get_account(outsider, account["id"]),
            lambda: self.registry.update_account(outsider, account["id"], self.configuration()),
            lambda: self.registry.delete_account(outsider, account["id"]),
            lambda: self.registry.owned_call(outsider, call["call_token"]),
        ):
            with self.assertRaises(GatewayError) as denied:
                action()
            self.assertEqual(404, denied.exception.status)
        with self.assertRaises(GatewayError):
            self.registry.list_accounts(Principal(owner.tenant_id, outsider.installation_id))
        self.assertEqual([], self.registry.list_accounts(outsider))

    def test_ciphertext_cannot_be_moved_between_tenants_records_purposes_or_revisions(self):
        vault = Vault(self.key)
        encrypted = vault.seal({"password": "secret"}, "tenant1", "account1", "provider", 1)
        self.assertEqual({"password": "secret"}, vault.open(encrypted, "tenant1", "account1", "provider", 1))
        for arguments in (("tenant2", "account1", "provider", 1), ("tenant1", "account2", "provider", 1),
                          ("tenant1", "account1", "device-sip", 1), ("tenant1", "account1", "provider", 2)):
            with self.assertRaises(InvalidTag):
                vault.open(encrypted, *arguments)

    def test_database_and_journal_do_not_contain_plaintext_credentials(self):
        principal, credentials, invite = self.enroll()
        account = self.registry.create_account(principal, self.configuration())
        self.registry.register_token(principal, "FCM-CASE-PRESERVED:Token_123")
        content = b"".join(path.read_bytes() for path in Path(self.directory.name).iterdir() if path.is_file())
        for secret in ("provider-secret-unique", account["gateway"]["password"], "FCM-CASE-PRESERVED:Token_123", credentials["bearer"], invite):
            self.assertNotIn(secret.encode(), content)
        self.assertNotIn("password", account["provider"])
        self.assertEqual(0o600, Path(self.path).stat().st_mode & 0o777)
        with self.assertRaisesRegex(ValueError, "storage key"):
            Registry(self.path, os.urandom(32), sip_host="gateway.example.com")

    def test_device_pairing_token_rotation_fanout_and_compare_delete(self):
        first, _, _ = self.enroll()
        account = self.registry.create_account(first, self.configuration())
        second, _, _ = self.enroll(first.tenant_id)
        outsider, _, _ = self.enroll()
        self.registry.register_token(first, "First:CaseSensitive")
        self.registry.register_token(second, "Second:CaseSensitive")
        self.registry.register_token(outsider, "Outside:CaseSensitive")
        self.assertEqual({"First:CaseSensitive", "Second:CaseSensitive"}, {target["token"] for target in self.registry.push_targets(account["id"])})
        first_endpoint = self.registry.get_account(first, account["id"])["gateway"]["username"]
        second_endpoint = self.registry.get_account(second, account["id"])["gateway"]["username"]
        self.assertNotEqual(first_endpoint, second_endpoint)
        self.registry.register_token(first, "Rotated:CaseSensitive")
        self.assertFalse(self.registry.remove_push_token(first.installation_id, "First:CaseSensitive"))
        self.assertEqual(2, len(self.registry.push_targets(account["id"])))
        self.assertTrue(self.registry.remove_push_token(first.installation_id, "Rotated:CaseSensitive"))
        self.assertEqual(["Second:CaseSensitive"], [target["token"] for target in self.registry.push_targets(account["id"])])

    def test_revocation_removes_only_device_then_last_device_removes_provider(self):
        first, first_credentials, _ = self.enroll()
        account = self.registry.create_account(first, self.configuration())
        second, _, _ = self.enroll(first.tenant_id)
        self.registry.register_token(first, "FirstToken")
        self.registry.register_token(second, "SecondToken")
        self.registry.revoke_installation(first)
        with self.assertRaises(GatewayError):
            self.registry.authenticate(first_credentials["bearer"])
        self.assertEqual(1, len(self.registry.render_snapshot()["accounts"]))
        self.assertEqual(["SecondToken"], [target["token"] for target in self.registry.push_targets(account["id"])])
        self.registry.revoke_installation(second)
        self.assertEqual([], self.registry.render_snapshot()["accounts"])
        self.assertEqual([], self.registry.push_targets(account["id"]))

    def test_provider_updates_increase_revision_without_rotating_device_credentials(self):
        principal, _, _ = self.enroll()
        initial = self.registry.create_account(principal, self.configuration())
        updated = self.registry.update_account(principal, initial["id"], self.configuration(password="changed-provider-secret"))
        self.assertEqual(2, updated["revision"])
        self.assertEqual(initial["gateway"], updated["gateway"])
        self.assertEqual("pending", updated["status"])
        self.assertEqual("changed-provider-secret", self.registry.render_snapshot()["accounts"][0]["provider"]["password"])
        self.assertFalse(self.registry.set_account_status(initial["id"], "registered", expected_revision=1))
        self.assertEqual("pending", self.registry.get_account(principal, initial["id"])["status"])
        self.assertFalse(self.registry.set_account_status(initial["id"], "registered", expected_revision=2))
        self.registry.register_token(principal, "RevisionActivationFixture")
        self.assertTrue(self.registry.activate_account(initial["id"], 2, verified_endpoint=initial["gateway"]["username"]))
        self.assertTrue(self.registry.set_account_status(initial["id"], "registered", expected_revision=2))
        self.assertEqual("registered", self.registry.get_account(principal, initial["id"])["status"])

    def test_lost_reply_retry_is_idempotent_but_changed_credentials_require_patch(self):
        principal, _, _ = self.enroll()
        request = self.configuration()
        request["client_account_id"] = "3aa3fb4a-e69f-46f4-97df-0848ac24ec14"
        first, created = self.registry.create_account(principal, request, with_created=True)
        again, retried_created = self.registry.create_account(principal, request, with_created=True)
        self.assertTrue(created)
        self.assertFalse(retried_created)
        self.assertEqual(first, again)
        self.assertEqual(1, len(self.registry.list_accounts(principal)))
        request["provider"]["password"] = "different-secret"
        with self.assertRaises(GatewayError) as conflict:
            self.registry.create_account(principal, request)
        self.assertEqual("idempotency_conflict", conflict.exception.code)
        self.assertEqual(409, conflict.exception.status)

    def test_pending_call_limits_expiry_and_terminal_state_are_bounded(self):
        principal, _, _ = self.enroll()
        account = self.registry.create_account(principal, self.configuration())
        first = self.registry.create_call(account["id"], "Bob", "123", ttl_seconds=10)
        self.registry.create_call(account["id"], "Alice", "456", ttl_seconds=10)
        with self.assertRaises(GatewayError):
            self.registry.create_call(account["id"], "Third", "789")
        self.assertTrue(self.registry.end_call(first["call_token"], "answered"))
        self.assertFalse(self.registry.end_call(first["call_token"], "cancelled"))
        self.now += 11
        states = [self.registry.get_call(row["call_token"])["state"] for row in (first,)]
        self.assertEqual(["answered"], states)
        self.registry.create_call(account["id"], "Later", "111")

    def test_public_only_validation_checks_all_dns_results_and_malformed_fields(self):
        for address in ("127.0.0.1", "10.1.2.3", "169.254.169.254", "::1", "fd00::1", "fe80::1", "224.0.0.1", "::ffff:8.8.8.8"):
            with self.assertRaises(GatewayError):
                public_ip(address)
        for provider in (
            self.configuration(host="localhost")["provider"], self.configuration(port=22)["provider"],
            self.configuration(password="injection\n[admin]")["provider"], self.configuration(username="x;bad")["provider"],
            self.configuration(host="sip.example.com/path")["provider"], self.configuration(extra="ignored?")["provider"],
            self.configuration(password="\ud800")["provider"],
            self.configuration(password=" leading")["provider"], self.configuration(password="trailing ")["provider"],
            self.configuration(transport="tls", outbound_proxy={"host": "proxy.example.com", "transport": "udp"})["provider"],
        ):
            with self.assertRaises(GatewayError):
                self.validator.provider(provider)
        mixed = ProviderValidator(resolver=lambda host, port: ["8.8.8.8", "10.0.0.1"])
        with self.assertRaises(GatewayError):
            mixed.provider(self.configuration()["provider"])

    def test_account_limits_and_token_ownership_prevent_resource_or_device_takeover(self):
        owner, _, _ = self.enroll()
        outsider, _, _ = self.enroll()
        for index in range(3):
            self.registry.create_account(owner, self.configuration(username="limit" + str(index)))
        with self.assertRaises(GatewayError) as limit:
            self.registry.create_account(owner, self.configuration())
        self.assertEqual("account_limit", limit.exception.code)
        self.registry.register_token(owner, "uniqueDeviceToken")
        with self.assertRaises(GatewayError) as token:
            self.registry.register_token(outsider, "uniqueDeviceToken")
        self.assertEqual(409, token.exception.status)

    def test_device_limit_preserves_invite_until_a_device_is_revoked(self):
        first, _, _ = self.enroll()
        self.enroll(first.tenant_id)
        self.enroll(first.tenant_id)
        spare = self.registry.create_invite(tenant_id=first.tenant_id)
        with self.assertRaises(GatewayError) as limit:
            self.registry.enroll(spare)
        self.assertEqual("device_limit", limit.exception.code)
        self.registry.revoke_installation(first)
        recovered = self.registry.enroll(spare)
        self.assertEqual(first.tenant_id, recovered["tenant_id"])

    def test_expired_unused_invites_release_tenant_capacity(self):
        self.registry.limits = Limits(tenants=2)
        self.registry.create_invite(ttl_seconds=60)
        self.registry.create_invite(ttl_seconds=60)
        with self.assertRaises(GatewayError) as limit:
            self.registry.create_invite()
        self.assertEqual("tenant_limit", limit.exception.code)
        self.now += 61
        next_invite = self.registry.create_invite()
        self.assertTrue(self.registry.enroll(next_invite)["bearer"])

    def test_revocation_retry_hash_expires_and_grants_no_principal(self):
        principal, credentials, _ = self.enroll()
        bearer = credentials["bearer"]
        self.registry.revoke_installation(principal)
        self.registry.revoke_bearer(bearer)
        with self.assertRaises(GatewayError):
            self.registry.authenticate(bearer)
        connection = sqlite3.connect(self.path)
        try:
            row = connection.execute("SELECT bearer_hash,expires FROM revocations").fetchone()
            self.assertEqual(32, len(row[0]))
            self.assertNotEqual(bearer.encode(), row[0])
            self.assertEqual(self.now + 30 * 86400, row[1])
        finally:
            connection.close()
        self.now += 30 * 86400 + 1
        with self.assertRaises(GatewayError):
            self.registry.revoke_bearer(bearer)
        self.registry.maintenance()

    def test_activation_requires_current_revision_and_own_account_device(self):
        owner, _, _ = self.enroll()
        other, _, _ = self.enroll()
        account = self.registry.create_account(owner, self.configuration())
        outside = self.registry.create_account(other, self.configuration(password="different-account-credential"))
        generation = self.registry.render_snapshot()["generation"]
        self.assertFalse(self.registry.activate_account(account["id"], 1, verified_endpoint=outside["gateway"]["username"]))
        self.assertFalse(self.registry.activate_account(account["id"], 2, verified_endpoint=account["gateway"]["username"]))
        self.assertFalse(self.registry.activate_account("acc_" + "0" * 32, 1, verified_endpoint=account["gateway"]["username"]))
        self.assertEqual(generation, self.registry.render_snapshot()["generation"])
        self.registry.register_token(owner, "OwnerActivationFixture")
        self.assertTrue(self.registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"]))
        self.assertFalse(self.registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"]))
        snapshot = self.registry.render_snapshot()
        self.assertEqual(generation + 1, snapshot["generation"])
        self.assertTrue(next(row for row in snapshot["accounts"] if row["id"] == account["id"])["activated"])
        self.assertFalse(next(row for row in snapshot["accounts"] if row["id"] == outside["id"])["activated"])
        self.registry.update_account(owner, account["id"], self.configuration(password="new-password"))
        edited = next(row for row in self.registry.render_snapshot()["accounts"] if row["id"] == account["id"])
        self.assertFalse(edited["activated"])
        self.assertFalse(self.registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"]))
        self.assertTrue(self.registry.activate_account(account["id"], 2, verified_endpoint=account["gateway"]["username"]))

    def test_observed_tls_endpoint_cannot_activate_without_its_own_push_token(self):
        owner, _, _ = self.enroll()
        other, _, _ = self.enroll()
        account = self.registry.create_account(owner, self.configuration())
        self.registry.register_token(other, "OtherTenantTokenDoesNotCount")
        generation = self.registry.render_snapshot()["generation"]
        self.assertFalse(self.registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"]))
        self.assertFalse(self.registry.render_snapshot()["accounts"][0]["activated"])
        self.assertEqual(generation, self.registry.render_snapshot()["generation"])
        self.registry.register_token(owner, "OwnRegisteredPushTarget")
        self.assertTrue(self.registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"]))

    def test_reconcile_state_skips_vault_decryption_and_batches_device_loads(self):
        first, _, _ = self.enroll()
        second, _, _ = self.enroll()
        account_a = self.registry.create_account(first, self.configuration(username="alice"))
        paired, _, _ = self.enroll(first.tenant_id)
        account_b = self.registry.create_account(second, self.configuration(username="bob", password="other-secret"))
        self.registry.register_token(first, "ReconcileFirstToken")
        self.registry.register_token(second, "ReconcileSecondToken")

        vault_opens = []
        original_open = self.registry.vault.open
        def counted_open(*args, **kwargs):
            vault_opens.append(args[3])
            return original_open(*args, **kwargs)
        self.registry.vault.open = counted_open
        sql_statements = []
        self.registry._db.set_trace_callback(sql_statements.append)
        try:
            state = self.registry.reconcile_state()
            self.assertEqual([], vault_opens)
            self.assertEqual(2, len(state["accounts"]))
            self.assertTrue(all("provider" not in acc for acc in state["accounts"]))
            self.assertEqual(
                1,
                sum("FROM devices" in stmt for stmt in sql_statements),
                "Unactivated accounts should load all device endpoints in one query",
            )
            by_id = {acc["id"]: acc for acc in state["accounts"]}
            expected_a_endpoints = sorted([
                self.registry.get_account(first, account_a["id"])["gateway"]["username"],
                self.registry.get_account(paired, account_a["id"])["gateway"]["username"],
            ])
            self.assertEqual([{"endpoint": ep} for ep in expected_a_endpoints], by_id[account_a["id"]]["devices"])

            self.assertTrue(self.registry.activate_account(account_a["id"], 1, verified_endpoint=account_a["gateway"]["username"]))
            self.assertTrue(self.registry.activate_account(account_b["id"], 1, verified_endpoint=account_b["gateway"]["username"]))

            vault_opens.clear()
            sql_statements.clear()
            activated_state = self.registry.reconcile_state()
            self.assertEqual([], vault_opens)
            self.assertEqual(0, sum("FROM devices" in stmt for stmt in sql_statements))
            self.assertTrue(all(acc["devices"] == [] for acc in activated_state["accounts"]))

            sql_statements.clear()
            snapshot = self.registry.render_snapshot()
            self.assertEqual(1, sum("FROM devices" in stmt for stmt in sql_statements))
            snap_by_id = {acc["id"]: acc for acc in snapshot["accounts"]}
            self.assertEqual(expected_a_endpoints, [d["endpoint"] for d in snap_by_id[account_a["id"]]["devices"]])
            self.assertEqual(sorted(snap_by_id), [acc["id"] for acc in snapshot["accounts"]])
        finally:
            self.registry._db.set_trace_callback(None)
            self.registry.vault.open = original_open

    def test_pending_upstream_refreshes_skips_write_transaction_when_empty(self):
        sql_statements = []
        self.registry._db.set_trace_callback(sql_statements.append)
        try:
            self.assertEqual([], self.registry.pending_upstream_refreshes())
            self.assertEqual(0, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))
        finally:
            self.registry._db.set_trace_callback(None)

    def test_set_account_statuses_batches_writes_enforces_guardrails_and_heartbeats(self):
        first, _, _ = self.enroll()
        second, _, _ = self.enroll()
        account_a = self.registry.create_account(first, self.configuration(username="alice"))
        account_b = self.registry.create_account(second, self.configuration(username="bob", password="other-secret"))
        self.registry.register_token(first, "BatchStatusTokenA")
        self.registry.register_token(second, "BatchStatusTokenB")
        self.assertTrue(self.registry.activate_account(account_a["id"], 1, verified_endpoint=account_a["gateway"]["username"]))

        sql_statements = []
        self.registry._db.set_trace_callback(sql_statements.append)
        try:
            # Guardrail: unactivated account cannot become registered/failed; stale revision is ignored.
            self.assertEqual(0, self.registry.set_account_statuses([
                (account_b["id"], "registered", 1),
                (account_a["id"], "registered", 99),
                (account_a["id"], "disabled", 1),
            ], observed=True))
            self.assertEqual(0, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))

            # Activate second account and apply both in a single write transaction.
            self.assertTrue(self.registry.activate_account(account_b["id"], 1, verified_endpoint=account_b["gateway"]["username"]))
            self.registry.mark_configuration_applied(self.registry.configuration_generation())
            sql_statements.clear()
            self.assertEqual(2, self.registry.set_account_statuses([
                (account_a["id"], "registered", 1),
                (account_b["id"], "registered", 1),
            ], observed=True))
            self.assertEqual(1, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))
            self.assertEqual(("registered", self.now), (
                self.registry.account_status(first, account_a["id"])["provider_status"],
                self.registry.account_status(first, account_a["id"])["observed_at"],
            ))
            self.assertEqual(("registered", self.now), (
                self.registry.account_status(second, account_b["id"])["provider_status"],
                self.registry.account_status(second, account_b["id"])["observed_at"],
            ))

            # Within 15s refresh window: no write transaction.
            initial_observed = self.now
            self.now += 14
            sql_statements.clear()
            self.assertEqual(0, self.registry.set_account_statuses([
                (account_a["id"], "registered", 1),
                (account_b["id"], "registered", 1),
            ], observed=True))
            self.assertEqual(0, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))
            self.assertEqual(initial_observed, self.registry.account_status(first, account_a["id"])["observed_at"])

            # At 15s boundary: refreshes both in one write transaction.
            self.now += 1
            sql_statements.clear()
            self.assertEqual(2, self.registry.set_account_statuses([
                (account_a["id"], "registered", 1),
                (account_b["id"], "registered", 1),
            ], observed=True))
            self.assertEqual(1, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))
            self.assertEqual(self.now, self.registry.account_status(first, account_a["id"])["observed_at"])
            self.assertEqual(self.now, self.registry.account_status(second, account_b["id"])["observed_at"])

            # Immediate write on status change even within 15s window.
            heartbeat_observed = self.now
            self.now += 2
            sql_statements.clear()
            self.assertEqual(1, self.registry.set_account_statuses([
                (account_a["id"], "failed", 1),
                (account_b["id"], "registered", 1),
            ], observed=True))
            self.assertEqual(1, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))
            self.assertEqual(("failed", self.now), (
                self.registry.account_status(first, account_a["id"])["provider_status"],
                self.registry.account_status(first, account_a["id"])["observed_at"],
            ))
            self.assertEqual(heartbeat_observed, self.registry.account_status(second, account_b["id"])["observed_at"])

            # Immediate write on backward clock jump.
            self.now -= 10
            sql_statements.clear()
            self.assertEqual(2, self.registry.set_account_statuses([
                (account_a["id"], "failed", 1),
                (account_b["id"], "registered", 1),
            ], observed=True))
            self.assertEqual(1, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))
            self.assertEqual(self.now, self.registry.account_status(first, account_a["id"])["observed_at"])

            # observed=False clears observed_at, and repeated identical call skips write tx.
            sql_statements.clear()
            self.assertEqual(1, self.registry.set_account_statuses([(account_a["id"], "pending", 1)], observed=False))
            self.assertEqual(1, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))
            self.assertIsNone(self.registry.account_status(first, account_a["id"])["observed_at"])
            sql_statements.clear()
            self.assertEqual(0, self.registry.set_account_statuses([(account_a["id"], "pending", 1)], observed=False))
            self.assertEqual(0, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))

            # Disabled guardrail: requires applied_generation >= generation and observed=True.
            self.registry.set_account_enabled(second, account_b["id"], False)
            self.assertEqual(0, self.registry.set_account_statuses([(account_b["id"], "disabled", 2)], observed=True))
            self.registry.mark_configuration_applied(self.registry.configuration_generation())
            self.assertEqual(0, self.registry.set_account_statuses([(account_b["id"], "disabled", 2)], observed=False))
            self.assertEqual(1, self.registry.set_account_statuses([(account_b["id"], "disabled", 2)], observed=True))
            self.assertEqual("disabled", self.registry.account_status(second, account_b["id"])["provider_status"])
        finally:
            self.registry._db.set_trace_callback(None)


if __name__ == "__main__":
    unittest.main()
