import contextlib
import io
import json
import os
from pathlib import Path
import tempfile
import time
import threading
import unittest
from unittest.mock import patch

from crypto import create_private_file
from push_sender import DeliveryStatus, SendResult
from registry import Registry
from tests.live_fcm_fixture import main
from tests import live_fcm_fixture
from validation import ProviderValidator


class LiveFixtureSafetyTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        root = Path(self.directory.name)
        self.key = os.urandom(32)
        create_private_file(str(root / "key"), self.key)
        self.database = str(root / "registry.sqlite")
        self.registry = Registry(self.database, self.key, sip_host="phone.dringg.com",
                                 validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
        self.enrollment = self.registry.enroll(self.registry.create_invite())
        self.principal = self.registry.authenticate(self.enrollment["bearer"])
        self.token = "Synthetic_Case-Sensitive:FixtureToken"
        self.registry.register_token(self.principal, self.token)
        self.environment = {"DG_GATEWAY_DATABASE": self.database, "DG_GATEWAY_KEY_FILE": str(root / "key"),
                            "DG_GATEWAY_SIP_HOST": "phone.dringg.com", "DG_FIREBASE_PROJECT_ID": "dringgphone",
                            "DG_FCM_SERVICE_ACCOUNT_FILE": str(root / "not-a-real-google-key.json")}

    def tearDown(self):
        self.registry.close()
        self.directory.cleanup()

    def invoke(self, operation="send", identifier=None):
        output = io.StringIO()
        with patch.dict(os.environ, self.environment), contextlib.redirect_stdout(output), \
                patch("push_sender.ServiceAccountTokenProvider") as credentials, patch("push_sender.FcmSender") as sender:
            sender.return_value.send.return_value = SendResult(DeliveryStatus.ACCEPTED, 200)
            arguments = [operation] if operation == "check" else [operation, "--installation", identifier or self.principal.installation_id]
            code = main(arguments)
        data = json.loads(output.getvalue())
        self.assertNotIn(self.token, output.getvalue())
        self.assertNotIn(self.enrollment["bearer"], output.getvalue())
        return code, data, sender

    def test_fresh_empty_fixture_can_send_without_emitting_its_token_or_session(self):
        code, data, sender = self.invoke()
        self.assertEqual(0, code)
        self.assertTrue(data["accepted"])
        self.assertTrue(data["data_only"])
        arguments = sender.return_value.send.call_args.args
        self.assertEqual(self.token, arguments[0])
        self.assertRegex(arguments[1], r"[0-9a-f-]{36}\Z")
        self.assertEqual(("", ""), arguments[2:4])

    def test_fixture_revocation_is_scoped_and_idempotent(self):
        code, data, sender = self.invoke("revoke")
        self.assertEqual(0, code)
        self.assertTrue(data["revoked"])
        sender.assert_not_called()
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM installations WHERE id=?", (self.principal.installation_id,)).fetchone()[0])
        code, data, _ = self.invoke("revoke")
        self.assertEqual(0, code)
        self.assertTrue(data["revoked"])

    def test_preflight_rejects_an_image_without_atomic_revocation_support(self):
        code, data, sender = self.invoke("check")
        self.assertEqual(0, code)
        self.assertTrue(data["revoke_guard_supported"])
        sender.assert_not_called()
        with patch.object(Registry, "_revoke_installation", None):
            code, data, sender = self.invoke("check")
        self.assertEqual(1, code)
        self.assertFalse(data["ok"])
        sender.assert_not_called()
        self.assertIsNotNone(self.registry.authenticate(self.enrollment["bearer"]))

    def test_paired_tenants_cannot_be_sent_or_revoked_by_fixture_helper(self):
        self.registry.enroll(self.registry.create_invite(tenant_id=self.principal.tenant_id))
        for operation in ("send", "revoke"):
            code, data, sender = self.invoke(operation)
            self.assertEqual(1, code)
            self.assertFalse(data["ok"])
            sender.assert_not_called()
        self.assertEqual(2, self.registry._db.execute("SELECT COUNT(*) FROM installations WHERE tenant=?", (self.principal.tenant_id,)).fetchone()[0])

    def test_tenants_with_provider_accounts_cannot_be_touched(self):
        self.registry.create_account(self.principal, {"provider": {"host": "provider.example.com", "username": "fixture", "password": "synthetic-password"}})
        for operation in ("send", "revoke"):
            code, data, sender = self.invoke(operation)
            self.assertEqual(1, code)
            self.assertFalse(data["ok"])
            sender.assert_not_called()
        self.assertEqual(1, self.registry._db.execute("SELECT COUNT(*) FROM accounts WHERE tenant=?", (self.principal.tenant_id,)).fetchone()[0])

    def test_old_installations_and_wrong_project_are_refused(self):
        self.registry._db.execute("UPDATE installations SET created=? WHERE id=?", (int(time.time()) - 7200, self.principal.installation_id))
        code, data, sender = self.invoke()
        self.assertEqual(1, code)
        sender.assert_not_called()
        self.environment["DG_FIREBASE_PROJECT_ID"] = "another-project"
        code, data, sender = self.invoke("revoke")
        self.assertEqual(1, code)
        sender.assert_not_called()

    def test_invalid_request_never_echoes_its_argument(self):
        identifier = "dgi_synthetic-invitation-must-not-be-echoed"
        code, data, sender = self.invoke(identifier=identifier)
        self.assertEqual(2, code)
        self.assertNotIn(identifier, json.dumps(data))
        sender.assert_not_called()

    def test_revoke_guards_and_delete_hold_one_transaction_against_concurrent_account_creation(self):
        validated, finished = threading.Event(), threading.Event()
        results = []
        def resolver(host, port):
            validated.set()
            return ["8.8.8.8"]
        other = Registry(self.database, self.key, sip_host="phone.dringg.com", validator=ProviderValidator(resolver=resolver))
        original_guard = live_fcm_fixture._fixture_record
        threads = []
        def guard_and_race(registry, identifier):
            record = original_guard(registry, identifier)
            def create_provider():
                try:
                    other.create_account(self.principal, {"provider": {"host": "provider.example.com", "username": "fixture", "password": "synthetic-password"}})
                    results.append("created")
                except Exception:
                    results.append("rejected")
                finally:
                    finished.set()
            worker = threading.Thread(target=create_provider)
            threads.append(worker)
            worker.start()
            self.assertTrue(validated.wait(1))
            self.assertFalse(finished.wait(0.05), "Concurrent provider write escaped the revocation guard transaction")
            return record
        try:
            with patch.object(live_fcm_fixture, "_fixture_record", guard_and_race):
                code, data, _ = self.invoke("revoke")
            self.assertEqual(0, code)
            self.assertTrue(data["revoked"])
            self.assertTrue(finished.wait(2))
            self.assertEqual(["rejected"], results)
            self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM accounts").fetchone()[0])
        finally:
            for worker in threads:
                worker.join(timeout=2)
            other.close()


if __name__ == "__main__":
    unittest.main()
