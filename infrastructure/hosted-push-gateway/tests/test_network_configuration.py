import ipaddress
import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from entrypoint import configuration


PACKAGE = Path(__file__).resolve().parents[1]


class PortableNetworkTests(unittest.TestCase):
    def native_configuration(self, environment):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            fake_lib = root / "usr/lib"
            modules = fake_lib / "test-architecture/asterisk/modules"
            modules.mkdir(parents=True)
            (modules / "res_pjsip.so").write_bytes(b"fixture")
            certificate, key = root / "chain.pem", root / "key.pem"
            certificate.touch()
            key.touch()
            def filesystem_path(value):
                return fake_lib if value == "/usr/lib" else Path(value)
            with patch.dict(os.environ, environment, clear=True), patch("entrypoint.Path", side_effect=filesystem_path):
                configuration(root / "etc", "8.8.8.8", str(certificate), str(key))
            return (root / "etc/pjsip.conf").read_text()

    def test_existing_native_default_is_preserved_for_phone_and_all_trunks(self):
        native = self.native_configuration({})
        self.assertEqual(4, native.count("local_net=172.31.84.0/24\n"))

    def test_custom_private_network_is_used_for_phone_and_all_trunks(self):
        native = self.native_configuration({"DG_GATEWAY_LOCAL_NET": "172.30.84.0/24"})
        self.assertEqual(4, native.count("local_net=172.30.84.0/24\n"))
        self.assertNotIn("172.31.84", native)

    def test_invalid_native_network_fails_before_any_runtime_files(self):
        values = ("", "0.0.0.0/0", "8.8.8.0/24", "127.0.0.0/24", "169.254.0.0/16",
                  "172.30.84.2/24", "172.30.84.0/32", "172.30.84.0/024", "2001:db8::/64",
                  "172.30.84.0/24;bad", "172.30.84.0/24\nother=value")
        with tempfile.TemporaryDirectory() as temporary:
            target = Path(temporary) / "runtime"
            for value in values:
                with self.subTest(value=value), patch.dict(os.environ, {"DG_GATEWAY_LOCAL_NET": value}):
                    with self.assertRaisesRegex(ValueError, "canonical private IPv4"):
                        configuration(target, "8.8.8.8", "/not-read/chain", "/not-read/key")
                    self.assertFalse(target.exists())

    def firewall_validation(self, **network):
        environment = {key: value for key, value in os.environ.items()
                       if key not in ("DG_GATEWAY_LOCAL_NET", "DG_GATEWAY_DOCKER_ADDRESS")}
        environment.update(network)
        return subprocess.run(["bash", str(PACKAGE / "enforce-egress.sh"), "--validate-network"],
                              capture_output=True, text=True, env=environment, timeout=5, check=False)

    def test_firewall_default_and_custom_config_validate_without_root_or_mutations(self):
        for values in ({}, {"DG_GATEWAY_LOCAL_NET": "172.30.84.0/24", "DG_GATEWAY_DOCKER_ADDRESS": "172.30.84.2"}):
            with self.subTest(custom=bool(values)):
                result = self.firewall_validation(**values)
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertIn("no firewall changes", result.stdout)
                self.assertEqual("", result.stderr)

    def test_firewall_rejects_public_reserved_mismatched_and_shell_inputs(self):
        cases = [
            {"DG_GATEWAY_DOCKER_ADDRESS": address} for address in
            ("8.8.8.8", "127.0.0.2", "172.31.84.0", "172.31.84.1", "172.31.84.255",
             "172.31.84.2/32", "172.31.84.2;false", "172.31.84.2\nother=value", "::1")
        ]
        cases += [
            {"DG_GATEWAY_LOCAL_NET": "172.30.84.0/24"},
            {"DG_GATEWAY_LOCAL_NET": "0.0.0.0/0"},
            {"DG_GATEWAY_LOCAL_NET": "192.168.1.2/24", "DG_GATEWAY_DOCKER_ADDRESS": "192.168.1.3"},
        ]
        for values in cases:
            with self.subTest(values=values):
                result = self.firewall_validation(**values)
                self.assertNotEqual(0, result.returncode)
                self.assertEqual("", result.stdout)
                self.assertEqual("Invalid DringgPhone private Docker network configuration.\n", result.stderr)

    def test_compose_and_both_boot_units_share_managed_network_environment(self):
        compose = (PACKAGE / "compose.yml").read_text()
        self.assertIn("DG_GATEWAY_LOCAL_NET: ${DG_GATEWAY_LOCAL_NET:-172.31.84.0/24}", compose)
        self.assertIn("subnet: ${DG_GATEWAY_LOCAL_NET:-172.31.84.0/24}", compose)
        self.assertIn("ipv4_address: ${DG_GATEWAY_DOCKER_ADDRESS:-172.31.84.2}", compose)
        for name in ("dringgphone-gateway.service", "dringgphone-firewall.service"):
            unit = (PACKAGE / "ops" / name).read_text()
            self.assertIn("EnvironmentFile=/docker_services/dringgphone/.env\n", unit)

    @unittest.skipUnless(shutil.which("docker"), "Docker Compose CLI is required for configuration expansion")
    def test_compose_resolves_public_dns_for_default_and_custom_networks(self):
        # Expand the actual YAML, with no operator .env or private files: an indentation/merge error must fail.
        for custom in ({}, {"DG_GATEWAY_LOCAL_NET": "172.30.84.0/24", "DG_GATEWAY_DOCKER_ADDRESS": "172.30.84.2"}):
            with self.subTest(custom=bool(custom)):
                environment = {key: os.environ[key] for key in ("PATH", "HOME") if key in os.environ}
                environment.update({"DG_GATEWAY_PUBLIC_ADDRESS": "8.8.8.8", **custom})
                result = subprocess.run(["docker", "compose", "-f", str(PACKAGE / "compose.yml"), "--env-file",
                                         "/dev/null", "config", "--format", "json"], capture_output=True, text=True,
                                        timeout=15, check=False, env=environment)
                self.assertEqual(0, result.returncode, "Actual Compose configuration expansion failed")
                config = json.loads(result.stdout)
                resolvers = config["services"]["gateway"]["dns"]
                self.assertEqual(["1.1.1.1", "1.0.0.1"], resolvers)
                self.assertTrue(all(ipaddress.IPv4Address(value).is_global for value in resolvers))


if __name__ == "__main__":
    unittest.main()
