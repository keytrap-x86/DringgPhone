import contextlib
import io
import json
import os
from pathlib import Path
import tempfile
import time
import unittest
from unittest.mock import patch
from uuid import uuid4

from crypto import create_private_file
from registry import Registry
from tests import live_sip_fixture as helper
from validation import ProviderValidator


class SyntheticSipFixtureSafetyTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        root = Path(self.directory.name)
        self.key = os.urandom(32)
        create_private_file(str(root / "key"), self.key)
        self.database = str(root / "registry.sqlite")
        self.registry = Registry(self.database, self.key, sip_host="phone.dringg.com",
            validator=ProviderValidator(resolver=lambda host, port: [helper.OWNED_HOST]))
        self.enrollment = self.registry.enroll(self.registry.create_invite())
        self.principal = self.registry.authenticate(self.enrollment["bearer"])
        self.client_id = str(uuid4())
        self.password = helper.PASSWORD_PREFIX + str(uuid4())
        self.provider = {"host": helper.OWNED_HOST, "port": 5060, "transport": "udp",
            "username": helper.USERNAME_PREFIX + self.client_id.replace("-", "")[:16],
            "password": self.password, "domain": helper.OWNED_HOST, "srtp": "no", "registration_expiry": 300}
        self.account = self.registry.create_account(self.principal,
            {"client_account_id": self.client_id, "label": "Dringg live SIP fixture", "provider": self.provider})
        self.token = "Synthetic_Sip:FixtureToken"
        self.registry.register_token(self.principal, self.token)
        self.endpoint = self.registry.account_device_endpoints(self.account["id"])[0]
        self.environment = {"DG_GATEWAY_DATABASE": self.database, "DG_GATEWAY_KEY_FILE": str(root / "key"),
            "DG_GATEWAY_SIP_HOST": "phone.dringg.com", "DG_FIREBASE_PROJECT_ID": "dringgphone",
            "DG_GATEWAY_PUBLIC_ADDRESS": helper.OWNED_HOST}
        self.commands = []
        self.module_loaded = False
        self.active_channels = False
        self.origin_samples = None

    def tearDown(self):
        self.registry.close()
        self.directory.cleanup()

    def fake_cli(self, command, timeout=5):
        self.commands.append(command)
        if command == "core show channels concise":
            result = (("Local/s@dgh_in_" + self.account["id"][4:] + "-00000001;1!fixture\nPJSIP/" + self.endpoint + "-00000003!fixture!s!1!Ringing!Dial\n")
                    if self.active_channels else "") + "Local/s@dgh_in_" + "f" * 32 + "-00000002;1!unrelated\nPJSIP/dgp_" + "f" * 32 + "-00000004!unrelated\n"
            if self.origin_samples is not None:
                self.origin_samples -= 1
                if self.origin_samples <= 0:
                    self.active_channels = False
            return result
        if command.startswith("channel originate "):
            self.active_channels = True
            self.origin_samples = 2
        if command == "module show like res_clioriginate.so":
            return "res_clioriginate.so Fixture module\n" if self.module_loaded else ""
        if command == "module load res_clioriginate.so":
            self.module_loaded = True
        if command == "module unload res_clioriginate.so":
            self.module_loaded = False
        return ""

    def invoke(self, operation, client=None):
        output = io.StringIO()
        with patch.dict(os.environ, self.environment), contextlib.redirect_stdout(output), \
                patch.object(helper, "cli", self.fake_cli), patch.object(helper, "module_available", return_value=True), \
                patch.object(helper, "RUNTIME", Path(self.directory.name)), \
                patch("config_worker.AsteriskControl") as control:
            control.return_value.tls_contacts.return_value = set()
            code = helper.main([operation, "--installation", self.principal.installation_id, "--client-account", client or self.client_id])
        self.assertNotIn(self.token, output.getvalue())
        self.assertNotIn(self.enrollment["bearer"], output.getvalue())
        self.assertNotIn(self.password, output.getvalue())
        self.assertTrue(all(self.password not in command and self.token not in command for command in self.commands))
        return code, json.loads(output.getvalue())

    def test_originate_uses_only_exact_opaque_context_and_temporary_module(self):
        code, result = self.invoke("originate")
        self.assertEqual(0, code)
        self.assertTrue(result["local_originate_completed"])
        self.assertIn("channel originate Local/s@dgh_in_" + self.account["id"][4:] + "/n application Wait 60", self.commands)
        self.assertEqual("module load res_clioriginate.so", self.commands[1])
        self.assertIn("module unload res_clioriginate.so", self.commands)
        self.assertFalse(self.module_loaded)

    def test_monitor_outlives_async_cli_and_counts_only_exact_replacement_phone_channels(self):
        local = "Local/s@dgh_in_" + self.account["id"][4:] + "-00000001;1!fixture\n"
        phone = "PJSIP/" + self.endpoint
        listings = iter(["", local + phone + "-00000002!context!s!1!Ringing\n",
                         local + phone + "-00000003!context!s!1!Ringing\n", ""])
        def asynchronous_cli(command, timeout=5):
            if command.startswith("channel originate "):
                return ""  # Successful CLI return precedes channel creation and FCM delivery.
            self.assertEqual("core show channels concise", command)
            return next(listings)
        observed = {}
        with patch.object(helper, "cli", asynchronous_cli):
            helper.originate_observed(self.account["id"], self.endpoint, observed)
        self.assertEqual(2, observed["phone_channel_attempts"])
        self.assertTrue(observed["phone_channel_monitor_complete"])
        self.assertTrue(observed["phone_provisional_ringing_seen"])

    def test_cancel_never_hangs_up_another_account_or_all_channels(self):
        self.active_channels = True
        code, result = self.invoke("cancel")
        self.assertEqual(0, code)
        self.assertEqual(1, result["cancelled_channels"])
        hangups = [command for command in self.commands if command.startswith("channel request hangup")]
        self.assertEqual(["channel request hangup Local/s@dgh_in_" + self.account["id"][4:] + "-00000001;1"], hangups)
        self.assertNotIn("channel request hangup all", self.commands)
        code, result = self.invoke("status")
        self.assertEqual(0, code)
        self.assertEqual(1, result["phone_channels"])
        self.assertTrue(result["phone_provisional_ringing_seen"])

    def test_wrong_original_identity_or_provider_is_never_originated_or_revoked(self):
        code, _ = self.invoke("revoke", client=str(uuid4()))
        self.assertEqual(1, code)
        self.assertFalse(self.commands)
        self.registry.update_account(self.principal, self.account["id"],
            {"provider": {**self.provider, "host": "another-provider.example"}})
        for operation in ("originate", "revoke"):
            code, _ = self.invoke(operation)
            self.assertEqual(1, code)
            self.assertFalse(self.commands)
        self.assertEqual(1, self.registry._db.execute("SELECT COUNT(*) FROM accounts").fetchone()[0])

    def test_paired_extra_and_old_fixtures_are_never_touched(self):
        self.registry.enroll(self.registry.create_invite(tenant_id=self.principal.tenant_id))
        code, _ = self.invoke("revoke")
        self.assertEqual(1, code)
        self.assertFalse(self.commands)
        self.registry._db.execute("UPDATE installations SET created=? WHERE id=?", (int(time.time()) - 7200, self.principal.installation_id))
        code, _ = self.invoke("originate")
        self.assertEqual(1, code)
        self.assertFalse(self.commands)

    def test_partial_setup_without_token_can_be_revoked_but_not_originated(self):
        self.registry.delete_token(self.principal)
        code, _ = self.invoke("originate")
        self.assertEqual(1, code)
        code, result = self.invoke("revoke")
        self.assertEqual(0, code)
        self.assertTrue(result["revoked"])
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM installations").fetchone()[0])
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM accounts").fetchone()[0])
        code, result = self.invoke("revoke")
        self.assertEqual(0, code)
        self.assertTrue(result["revoked"])

    def test_zero_account_partial_enrollment_cleanup_is_scoped(self):
        self.registry.delete_account(self.principal, self.account["id"])
        code, result = self.invoke("revoke")
        self.assertEqual(0, code)
        self.assertTrue(result["revoked"])
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM tenants").fetchone()[0])

    def test_guard_reads_and_revoke_use_same_transaction(self):
        original = helper.fixture_record
        def checked(registry, installation, client_id, **kwargs):
            self.assertTrue(registry._db.in_transaction)
            return original(registry, installation, client_id, **kwargs)
        with patch.object(helper, "fixture_record", checked):
            code, _ = self.invoke("revoke")
        self.assertEqual(0, code)

    def test_cleanup_does_not_unload_preexisting_operator_module(self):
        self.module_loaded = True
        code, result = self.invoke("cleanup")
        self.assertEqual(0, code)
        self.assertTrue(result["module_cleanup_confirmed"])
        self.assertTrue(self.module_loaded)
        self.assertNotIn("module unload res_clioriginate.so", self.commands)

    def test_owned_module_cleanup_waits_for_fixture_channels_then_retries(self):
        marker = Path(self.directory.name) / (".sip-fixture-module-" + self.account["id"])
        descriptor = os.open(marker, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, "w") as target:
            target.write(self.client_id)
        self.module_loaded = self.active_channels = True
        code, result = self.invoke("cleanup")
        self.assertEqual(0, code)
        self.assertFalse(result["module_cleanup_confirmed"])
        self.assertTrue(self.module_loaded)
        self.active_channels = False
        code, result = self.invoke("cleanup")
        self.assertEqual(0, code)
        self.assertTrue(result["module_cleanup_confirmed"])
        self.assertFalse(marker.exists())
        self.assertFalse(self.module_loaded)


if __name__ == "__main__":
    unittest.main()
