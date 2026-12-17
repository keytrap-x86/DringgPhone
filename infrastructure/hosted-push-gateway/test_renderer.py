import json
import os
import tempfile
import unittest
from pathlib import Path

from errors import GatewayError
from registry import Registry
from renderer import render, write_generation
from validation import ProviderValidator


class RendererTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.registry = Registry(str(Path(self.directory.name) / "registry.sqlite"), os.urandom(32), sip_host="gateway.example.com",
                                 validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))

    def tearDown(self):
        self.registry.close()
        self.directory.cleanup()

    def account(self, *, activate=True):
        enrollment = self.registry.enroll(self.registry.create_invite())
        principal = self.registry.authenticate(enrollment["bearer"])
        account = self.registry.create_account(principal, {"provider": {"host": "same.example.com", "username": "same-user", "password": "safe;with\\delimiters"}})
        if activate:
            self.registry.register_token(principal, "RendererFixture:" + principal.installation_id)
            self.registry.activate_account(account["id"], account["revision"], verified_endpoint=account["gateway"]["username"])
        return principal, account

    def test_phone_endpoint_is_provisioned_before_any_upstream_registration(self):
        principal, account = self.account(activate=False)
        suffix = account["id"][4:]
        snapshot = self.registry.render_snapshot()
        self.assertFalse(snapshot["accounts"][0]["activated"])
        initial = render(snapshot)["pjsip.conf"]
        self.assertIn("[" + account["gateway"]["username"] + "]", initial)
        self.assertIn("[dgt_" + suffix + "]", initial)
        self.assertNotIn("type=registration", initial)
        self.registry.register_token(principal, "RendererActivationFixture")
        self.assertTrue(self.registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"]))
        activated = render(self.registry.render_snapshot())["pjsip.conf"]
        self.assertIn("[dgr_" + suffix + "_r1]", activated)
        self.assertIn("max_retries=0\n", activated)
        self.assertIn("auth_rejection_permanent=no\n", activated)
        self.assertEqual("pending", self.registry.get_account(principal, account["id"])["status"])

    def test_offline_retains_phone_identity_but_omits_provider_secrets_and_rejects_call_contexts(self):
        principal, account = self.account()
        self.registry.set_account_enabled(principal, account["id"], False)
        files = render(self.registry.render_snapshot())
        suffix = account["id"][4:]
        self.assertIn("[" + account["gateway"]["username"] + "]", files["pjsip.conf"])
        self.assertNotIn("[dgt_" + suffix + "]", files["pjsip.conf"])
        self.assertNotIn("[dga_" + suffix + "]", files["pjsip.conf"])
        self.assertNotIn("type=registration", files["pjsip.conf"])
        self.assertNotIn("safe\\;with\\delimiters", files["pjsip.conf"])
        self.assertNotIn("AGI(", files["extensions.conf"])
        self.assertNotIn("Dial(", files["extensions.conf"])
        self.assertIn("[dgh_in_" + suffix + "]\nexten => s,1,Hangup(21)", files["extensions.conf"])
        self.assertIn("[dgh_out_" + suffix + "]", files["extensions.conf"])

    def test_shared_provider_and_username_keep_tenant_routes_and_credentials_distinct(self):
        first, one = self.account()
        second, two = self.account()
        snapshot = self.registry.render_snapshot()
        files = render(snapshot)
        for account in (one, two):
            suffix = account["id"][4:]
            self.assertIn("line=yes\nendpoint=dgt_" + suffix, files["pjsip.conf"])
            self.assertIn("contact_user=dgc_" + suffix, files["pjsip.conf"])
            self.assertIn("context=dgh_in_" + suffix, files["pjsip.conf"])
            self.assertIn("call_worker.py," + account["id"], files["extensions.conf"])
            self.assertIn("@dgt_" + suffix, files["extensions.conf"])
        self.assertNotEqual(one["gateway"]["username"], two["gateway"]["username"])
        self.assertNotIn("type=identify", files["pjsip.conf"])
        self.assertIn("deny=0.0.0.0/0", files["pjsip.conf"])
        self.assertIn("permit=8.8.8.8/32", files["pjsip.conf"])
        self.assertIn("safe\\;with\\delimiters", files["pjsip.conf"])
        self.assertIn("\\;transport=udp", files["pjsip.conf"])
        self.assertIn("_[0-9a-zA-Z+*#]!", files["extensions.conf"])
        self.assertIn("FILTER(0-9a-zA-Z+*#_.~\\x2d,${EXTEN})", files["extensions.conf"])
        self.assertIn("${LEN(${DG_TARGET})} != ${LEN(${EXTEN})}", files["extensions.conf"])
        self.assertNotIn('"${EXTEN}"', files["extensions.conf"])

    def test_atomic_generation_private_modes_stale_rejection_and_reload_rollback(self):
        principal, account = self.account()
        runtime = Path(self.directory.name) / "runtime"
        first = self.registry.render_snapshot()
        write_generation(first, str(runtime), require_tmpfs=False)
        old = os.readlink(runtime / "current")
        for filename in ("pjsip.conf", "extensions.conf", "revision.json"):
            self.assertEqual(0o600, (runtime / "current" / filename).stat().st_mode & 0o777)
        self.registry.delete_account(principal, account["id"])
        next_generation = self.registry.render_snapshot()
        def fail_reload():
            raise RuntimeError("synthetic reload failure")
        with self.assertRaises(RuntimeError):
            write_generation(next_generation, str(runtime), reload_callback=fail_reload, require_tmpfs=False)
        self.assertEqual(old, os.readlink(runtime / "current"))
        write_generation(next_generation, str(runtime), require_tmpfs=False)
        self.assertNotEqual(old, os.readlink(runtime / "current"))
        self.assertNotIn(account["gateway"]["username"], (runtime / "current" / "pjsip.conf").read_text())
        with self.assertRaises(GatewayError) as stale:
            write_generation(first, str(runtime), require_tmpfs=False)
        self.assertEqual(409, stale.exception.status)

    def test_plain_persistent_directory_is_rejected_by_default(self):
        with self.assertRaises(GatewayError) as denied:
            write_generation(self.registry.render_snapshot(), str(Path(self.directory.name) / "runtime"))
        self.assertEqual("runtime_directory_must_be_tmpfs", denied.exception.code)

    def test_proxy_source_addresses_are_allowed_without_broad_provider_identification(self):
        self.registry.validator = ProviderValidator(resolver=lambda host, port: ["8.8.4.4"] if host.startswith("proxy") else ["8.8.8.8"])
        enrollment = self.registry.enroll(self.registry.create_invite())
        principal = self.registry.authenticate(enrollment["bearer"])
        self.registry.create_account(principal, {"provider": {"host": "sip.example.com", "username": "alice", "password": "secret",
                                                             "outbound_proxy": {"host": "proxy.example.com"}}})
        output = render(self.registry.render_snapshot())["pjsip.conf"]
        self.assertIn("permit=8.8.8.8/32", output)
        self.assertIn("permit=8.8.4.4/32", output)
        self.assertNotIn("type=identify", output)

    def test_all_uri_config_values_escape_transport_and_proxy_loose_route_delimiters(self):
        enrollment = self.registry.enroll(self.registry.create_invite())
        principal = self.registry.authenticate(enrollment["bearer"])
        self.registry.register_token(principal, "UriSerializationFixture")
        for transport in ("udp", "tcp", "tls"):
            port = 5061 if transport == "tls" else 5060
            account = self.registry.create_account(principal, {"provider": {
                "host": "sip.example.com", "port": port, "transport": transport, "username": "alice" + transport, "password": "secret",
                "outbound_proxy": {"host": "proxy.example.com", "port": port, "transport": transport},
            }})
            self.registry.activate_account(account["id"], 1, verified_endpoint=account["gateway"]["username"])
            output = render(self.registry.render_snapshot())["pjsip.conf"]
            server = f"sip:sip.example.com:{port}\\;transport={transport}"
            proxy = f"outbound_proxy=sip:proxy.example.com:{port}\\;transport={transport}\\;lr\n"
            self.assertIn("contact=" + server + "\n", output)
            self.assertIn("server_uri=" + server + "\n", output)
            self.assertEqual(2, output.count(proxy), "Both endpoint and registration must preserve the loose-route parameter")
            self.assertNotIn(f"outbound_proxy=sip:proxy.example.com:{port};transport={transport}", output)


if __name__ == "__main__":
    unittest.main()
