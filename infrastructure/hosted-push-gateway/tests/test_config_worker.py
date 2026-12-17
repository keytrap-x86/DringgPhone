import subprocess
import json
import unittest
import os
import tempfile
from pathlib import Path

from registry import Registry
from validation import ProviderValidator

from config_worker import AsteriskControl, ConfigurationWorker


class ControlTests(unittest.TestCase):
    def test_command_is_fixed_and_bounded(self):
        seen = []
        def run(args, **options):
            seen.append((args, options))
            return subprocess.CompletedProcess(args, 0, "Dialplan reloaded.\n", "")
        control = AsteriskControl(run=run)
        control.reload()
        self.assertEqual([entry[0][-1] for entry in seen], ["module reload res_pjsip.so", "module reload res_pjsip_outbound_registration.so", "dialplan reload"])
        self.assertTrue(all(entry[1]["timeout"] == 5 for entry in seen))
        with self.assertRaises(ValueError):
            control.command("dialplan add extension malicious")
        control.unregister("acc_" + "a" * 32, 2)
        self.assertEqual("pjsip send unregister dgr_" + "a" * 32 + "_r2", seen[-1][0][-1])
        control.refresh_registration("acc_" + "a" * 32, 2)
        self.assertEqual("pjsip send register dgr_" + "a" * 32 + "_r2", seen[-1][0][-1])
        for account, revision in (("acc_" + "a" * 32 + ";quit", 2), ("acc_" + "a" * 32, True), ("acc_" + "a" * 32, -1)):
            with self.assertRaises(ValueError):
                control.unregister(account, revision)
            with self.assertRaises(ValueError):
                control.refresh_registration(account, revision)
        with self.assertRaises(ValueError):
            control.command("pjsip send unregister dgr_" + "a" * 32 + "_r1;core stop now")
        with self.assertRaises(ValueError):
            control.command("pjsip send register dgr_" + "a" * 32 + "_r1;core stop now")

    def test_desktop_handoff_refresh_waits_for_observed_gateway_tls_and_retries_only_until_ack(self):
        with tempfile.TemporaryDirectory() as temporary:
            from registry import credential_proof
            import uuid
            root = Path(temporary)
            registry = Registry(str(root / "registry.sqlite"), os.urandom(32), sip_host="gateway.example.com",
                                validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
            phone = registry.authenticate(registry.enroll(registry.create_invite())["bearer"])
            pc = registry.authenticate(registry.enroll(registry.create_invite())["bearer"])
            account = registry.create_account(phone, {"provider": {"host": "sip.example.com", "username": "alice", "password": "synthetic"}})
            registry.register_token(phone, "RefreshNativeFixtureToken")
            registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"])
            registry.associate_presence(pc, {"accounts": [{"client_account_id": str(uuid.uuid4()), "label": "PC", "proof": credential_proof("sip.example.com", "alice", "alice", "synthetic")}]})
            registry.attach_presence_route(pc, {"account_id": account["id"]})
            endpoint = registry.get_account(pc, account["id"])["gateway"]["username"]
            registry.realtime_sync(pc, {"kind": "desktop", "name": "PC", "ready_accounts": [account["id"]], "enabled_accounts": [account["id"]]})
            class Native:
                contacts = set()
                refreshes = 0
                fail = False
                def reload(self): pass
                def verify_endpoints(self, snapshot): pass
                def registrations(self): return {(account["id"], 1): "registered"}
                def tls_contacts(self): return self.contacts
                def refresh_registration(self, account_id, revision):
                    if self.fail: raise RuntimeError("Fixed synthetic native failure")
                    self.refreshes += 1
            native = Native()
            worker = ConfigurationWorker(registry, root / "generated", native, require_tmpfs=False)
            try:
                worker.apply_once(); worker.apply_once()
                self.assertEqual(0, native.refreshes, "Client-reported readiness alone must not replace the provider Contact")
                self.assertEqual(1, len(registry.pending_upstream_refreshes()))
                native.contacts = {endpoint}; native.fail = True
                with self.assertRaises(RuntimeError): worker.apply_once()
                self.assertEqual(1, len(registry.pending_upstream_refreshes()))
                native.fail = False
                worker.apply_once()
                self.assertEqual(1, native.refreshes)
                self.assertEqual([], registry.pending_upstream_refreshes())
                worker.apply_once()
                self.assertEqual(1, native.refreshes)
            finally: registry.close()

    def test_only_reachable_tls_contacts_can_activate_accounts(self):
        first, second, third = ["dgp_" + value * 32 for value in "abc"]
        now = 1_700_000_000
        def record(endpoint, uri, expiry):
            return f" /registrar/contact/{endpoint};@{'a' * 32} : " + json.dumps({"endpoint": endpoint, "uri": uri, "expiration_time": str(expiry)}) + "\n"
        def run(args, **options):
            return subprocess.CompletedProcess(args, 0,
                record(first, f"sip:{first}@127.0.0.1;transport=TLS;pn-prid=opaque-token", now + 300) +
                record(second, "sip:phone@127.0.0.1;transport=udp", now + 300) +
                record(third, "sips:phone@127.0.0.1", now + 300) +
                record(third, "sip:phone@127.0.0.1;transport=TLS", now - 1), "")
        self.assertEqual({first}, AsteriskControl(run=run, now=lambda: now).tls_contacts())

    def test_failed_cli_does_not_expose_native_output(self):
        def run(args, **options):
            return subprocess.CompletedProcess(args, 1, "credential-not-for-logs", "another-secret")
        with self.assertRaisesRegex(RuntimeError, "^Asterisk control unavailable$"):
            AsteriskControl(run=run).reload()

    def test_only_versioned_owned_registrations_become_status(self):
        def run(args, **options):
            return subprocess.CompletedProcess(args, 0,
                " dgr_" + "a" * 32 + "_r2/sip:provider.example dga_ab Registered (exp. 200s)\n" +
                " dgr_" + "b" * 32 + "_r1/sip:provider.example dga_cd Rejected\n" +
                " dgr_" + "d" * 32 + "_r1/sip:provider.example dga_ef Stopping\n" +
                " dgr_" + "c" * 32 + "/sip:old.example dga_cd Registered\n", "")
        self.assertEqual({("acc_" + "a" * 32, 2): "registered", ("acc_" + "b" * 32, 1): "failed",
                          ("acc_" + "d" * 32, 1): "pending"},
                         AsteriskControl(run=run).registrations())
        for output in ("", "Unexpected successful CLI response"):
            with self.assertRaises(RuntimeError):
                AsteriskControl(run=lambda args, **options: subprocess.CompletedProcess(args, 0, output, "")).registrations()

    def test_native_endpoint_snapshot_requires_every_exact_generated_endpoint_and_no_removed_ones(self):
        account = "acc_" + "a" * 32
        phone = "dgp_" + "b" * 32
        snapshot = {"accounts": [{"id": account, "devices": [{"endpoint": phone}]}]}
        output = [" Endpoint:  <Endpoint/CID.....................................>  <State.....>\n" +
                  " Endpoint:  dgt_" + "a" * 32 + " Unavailable 0 of inf\n" +
                  " Endpoint:  " + phone + "/displayname Not in use 0 of inf\n"]
        seen = []
        def run(args, **options):
            seen.append(args[-1])
            return subprocess.CompletedProcess(args, 0, output[0], "")
        control = AsteriskControl(run=run)
        control.verify_endpoints(snapshot)
        self.assertEqual(["pjsip show endpoints"], seen)
        output[0] += " Endpoint:  dgp_" + "c" * 32 + " Unavailable 0 of inf\n"
        with self.assertRaisesRegex(RuntimeError, "^Asterisk configuration is not ready$"):
            control.verify_endpoints(snapshot)
        output[0] = " Endpoint: dgt_" + "a" * 32 + " Unavailable\n"
        with self.assertRaises(RuntimeError):
            control.verify_endpoints(snapshot)
        snapshot["accounts"][0]["desired_enabled"] = False
        output[0] = " Endpoint: " + phone + " Not in use 0 of inf\n"
        control.verify_endpoints(snapshot)
        output[0] += " Endpoint: dgt_" + "a" * 32 + " Unavailable\n"
        with self.assertRaises(RuntimeError):
            control.verify_endpoints(snapshot)

    def test_offline_waits_for_reload_ack_and_every_old_registration_object_to_disappear(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            registry = Registry(str(root / "registry.sqlite"), os.urandom(32), sip_host="gateway.example.com",
                                validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
            enrollment = registry.enroll(registry.create_invite())
            principal = registry.authenticate(enrollment["bearer"])
            account = registry.create_account(principal, {"provider": {"host": "sip.example.com", "username": "alice", "password": "private"}})
            registry.register_token(principal, "OfflineControlFixture")
            registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"])
            events = []
            class Native:
                rows = {(account["id"], 1): "registered"}
                def reload(self): events.append("reload")
                def verify_endpoints(self, snapshot): events.append("verify")
                def registrations(self): return dict(self.rows)
                def unregister(self, account_id, revision): events.append(("unregister", account_id, revision))
                def tls_contacts(self): return {account["gateway"]["username"]}
            native = Native()
            worker = ConfigurationWorker(registry, root / "generated", native, require_tmpfs=False)
            try:
                worker.apply_once()
                worker.apply_once()
                self.assertEqual("registered", registry.account_status(principal, account["id"])["provider_status"])
                registry.set_account_enabled(principal, account["id"], False)
                events.clear()
                worker.apply_once()
                self.assertEqual([("unregister", account["id"], 1), "reload", "verify"], events)
                status = registry.account_status(principal, account["id"])
                self.assertTrue(status["configuration_ready"])
                self.assertEqual("pending", status["provider_status"])
                worker.apply_once()
                self.assertEqual("pending", registry.account_status(principal, account["id"])["provider_status"])
                native.rows = {(account["id"], 1): "pending"}  # Native Stopped/unregister in progress.
                worker.apply_once()
                self.assertEqual("pending", registry.account_status(principal, account["id"])["provider_status"])
                native.rows = {}
                worker.apply_once()
                status = registry.account_status(principal, account["id"])
                self.assertEqual("disabled", status["provider_status"])
                self.assertIsInstance(status["observed_at"], int)
                registry.set_account_enabled(principal, account["id"], True)
                worker.apply_once()
                native.rows = {(account["id"], 1): "pending"}
                worker.apply_once()
                self.assertFalse(registry.render_snapshot()["accounts"][0]["activated"], "Old unregister must finish before resume")
                native.rows = {}
                worker.apply_once()
                self.assertTrue(registry.render_snapshot()["accounts"][0]["activated"])
            finally:
                registry.close()

    def test_generation_ack_follows_successful_native_reload_and_endpoint_verification_only(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            registry = Registry(str(root / "registry.sqlite"), os.urandom(32), sip_host="gateway.example.com",
                                validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
            enrollment = registry.enroll(registry.create_invite())
            principal = registry.authenticate(enrollment["bearer"])
            raw = {"provider": {"host": "sip.example.com", "username": "alice", "password": "private"}}
            account = registry.create_account(principal, raw)
            events = []
            class Native:
                fail = False
                def reload(self):
                    events.append("reload")
                def verify_endpoints(self, snapshot):
                    events.append("verify")
                    if self.fail:
                        raise RuntimeError("Asterisk configuration is not ready")
                    self_snapshot = registry.render_snapshot()
                    if registry.configuration_applied(self_snapshot["generation"]):
                        raise AssertionError("Native readiness was acknowledged before verification")
            native = Native()
            worker = ConfigurationWorker(registry, root / "generated", native, require_tmpfs=False)
            try:
                worker.apply_once()
                generation = registry.render_snapshot()["generation"]
                self.assertEqual(["reload", "verify"], events)
                self.assertTrue(registry.configuration_applied(generation))
                old_target = os.readlink(root / "generated/current")
                raw["provider"]["password"] = "updated"
                registry.update_account(principal, account["id"], raw)
                new_generation = registry.render_snapshot()["generation"]
                native.fail = True
                with self.assertRaises(RuntimeError):
                    worker.apply_once()
                self.assertFalse(registry.configuration_applied(new_generation))
                self.assertEqual(generation, worker.applied)
                self.assertEqual(old_target, os.readlink(root / "generated/current"))
                native.fail = False
                worker.apply_once()
                self.assertTrue(registry.configuration_applied(new_generation))
            finally:
                registry.close()

    def test_idle_polling_gates_snapshot_decryption_and_batches_status_heartbeats(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            now = [1_700_000_000]
            registry = Registry(str(root / "registry.sqlite"), os.urandom(32), sip_host="gateway.example.com",
                                validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]),
                                clock=lambda: now[0])
            first = registry.authenticate(registry.enroll(registry.create_invite())["bearer"])
            second = registry.authenticate(registry.enroll(registry.create_invite())["bearer"])
            credential_a = f"synthetic-a-{os.urandom(4).hex()}"
            credential_b = f"synthetic-b-{os.urandom(4).hex()}"
            account_a = registry.create_account(first, {"provider": {"host": "sip.example.com", "username": "alice", "password": credential_a}})
            account_b = registry.create_account(second, {"provider": {"host": "sip.example.com", "username": "bob", "password": credential_b}})
            registry.register_token(first, "IdlePollTokenA")
            registry.register_token(second, "IdlePollTokenB")
            registry.activate_account(account_a["id"], 1, verified_endpoint=account_a["gateway"]["username"])
            registry.activate_account(account_b["id"], 1, verified_endpoint=account_b["gateway"]["username"])

            class Native:
                rows = {(account_a["id"], 1): "registered", (account_b["id"], 1): "registered"}
                def reload(self): pass
                def verify_endpoints(self, snapshot): pass
                def registrations(self): return dict(self.rows)
                def tls_contacts(self): return {account_a["gateway"]["username"], account_b["gateway"]["username"]}

            native = Native()
            worker = ConfigurationWorker(registry, root / "generated", native, require_tmpfs=False)
            vault_opens = []
            original_open = registry.vault.open
            def counted_open(*args, **kwargs):
                vault_opens.append(args[3])
                return original_open(*args, **kwargs)
            sql_statements = []
            try:
                worker.apply_once()
                worker.apply_once()
                self.assertEqual("registered", registry.account_status(first, account_a["id"])["provider_status"])
                self.assertEqual("registered", registry.account_status(second, account_b["id"])["provider_status"])

                registry.vault.open = counted_open
                registry._db.set_trace_callback(sql_statements.append)

                # Non-heartbeat idle tick: 0 Vault.open() calls and 0 write transactions.
                now[0] += 2
                vault_opens.clear()
                sql_statements.clear()
                worker.apply_once()
                self.assertEqual(0, len(vault_opens))
                self.assertEqual(0, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))

                # Heartbeat tick (+15s from initial observation): 0 Vault.open() calls and 1 batched write transaction.
                now[0] += 13
                vault_opens.clear()
                sql_statements.clear()
                worker.apply_once()
                self.assertEqual(0, len(vault_opens))
                self.assertEqual(1, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))
                self.assertEqual(now[0], registry.account_status(first, account_a["id"])["observed_at"])
                self.assertEqual(now[0], registry.account_status(second, account_b["id"])["observed_at"])

                # Status change tick: 0 Vault.open() calls, immediate write in 1 transaction.
                now[0] += 2
                native.rows[(account_a["id"], 1)] = "failed"
                vault_opens.clear()
                sql_statements.clear()
                worker.apply_once()
                self.assertEqual(0, len(vault_opens))
                self.assertEqual(1, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))
                self.assertEqual("failed", registry.account_status(first, account_a["id"])["provider_status"])

                # Direct worker.applied assignment (without record_applied) still skips render_snapshot on idle ticks.
                direct_worker = ConfigurationWorker(registry, root / "generated", native, require_tmpfs=False)
                direct_worker.applied = registry.configuration_generation()
                now[0] += 2
                vault_opens.clear()
                sql_statements.clear()
                direct_worker.apply_once()
                self.assertEqual(0, len(vault_opens))
                self.assertEqual(0, sum(stmt.strip().upper().startswith("BEGIN IMMEDIATE") for stmt in sql_statements))

                # Generation change triggers render_snapshot() and reloads.
                credential_a_updated = f"updated-a-{os.urandom(4).hex()}"
                registry.update_account(first, account_a["id"], {"provider": {"host": "sip.example.com", "username": "alice", "password": credential_a_updated}})
                vault_opens.clear()
                worker.apply_once()
                self.assertGreater(len(vault_opens), 0)
                self.assertEqual(registry.configuration_generation(), worker.applied)
            finally:
                registry._db.set_trace_callback(None)
                registry.vault.open = original_open
                registry.close()

    def test_refresh_provider_addresses_updates_permit_and_bumps_generation_without_revising(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            ips = [["8.8.8.8"]]
            registry = Registry(str(root / "registry.sqlite"), os.urandom(32), sip_host="gateway.example.com",
                                validator=ProviderValidator(resolver=lambda host, port: list(ips[0])))
            enrollment = registry.enroll(registry.create_invite())
            principal = registry.authenticate(enrollment["bearer"])
            account = registry.create_account(principal, {"provider": {"host": "sip.example.com", "username": "alice", "password": "private"}})
            registry.register_token(principal, "DnsRefreshFixture")
            registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"])
            try:
                gen_before = registry.configuration_generation()
                self.assertEqual(0, registry.refresh_provider_addresses())
                self.assertEqual(gen_before, registry.configuration_generation())

                ips[0] = ["1.1.1.1", "8.8.8.8"]
                self.assertEqual(1, registry.refresh_provider_addresses())
                self.assertGreater(registry.configuration_generation(), gen_before)
                snap = registry.render_snapshot()
                self.assertEqual(1, snap["accounts"][0]["revision"])
                self.assertEqual(["1.1.1.1", "8.8.8.8"], snap["accounts"][0]["provider"]["resolved_addresses"])
            finally:
                registry.close()


if __name__ == "__main__":
    unittest.main()
