import json
import os
import tempfile
import threading
import unittest
from pathlib import Path

from ops.renew_tls import CONTAINER, DOMAIN, TlsError, under_lock, update_pair, validated_pair


class TlsRenewTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.source = Path(self.directory.name) / "source"
        self.target = Path(self.directory.name) / "target"
        self.source.mkdir(mode=0o700)
        self.target.mkdir(mode=0o700)
        (self.source / (DOMAIN + ".crt")).write_bytes(b"TEST-CHAIN-A")
        key = self.source / (DOMAIN + ".key")
        key.write_bytes(b"TEST-KEY-A")
        key.chmod(0o600)
        self.owner, self.group = os.getuid(), os.getgid()

    def tearDown(self):
        self.directory.cleanup()

    def update(self, chain=b"TEST-CHAIN-A", key=b"TEST-KEY-A", **options):
        return update_pair(chain, key, target=self.target, owner=self.owner, group=self.group, **options)

    def test_validation_uses_exact_captured_bytes_even_if_caddy_rotates_original_files(self):
        calls = []
        def runner(arguments):
            path = Path(arguments[arguments.index("-in") + 1])
            calls.append(arguments)
            self.assertNotEqual(self.source, path.parent)
            self.assertEqual(0o600, path.stat().st_mode & 0o777)
            self.assertEqual(0o700, path.parent.stat().st_mode & 0o777)
            if len(calls) == 1:
                (self.source / (DOMAIN + ".crt")).write_bytes(b"TEST-CHAIN-B")
                (self.source / (DOMAIN + ".key")).write_bytes(b"TEST-KEY-B")
            expected = b"TEST-CHAIN-A" if arguments[1] == "x509" else b"TEST-KEY-A"
            self.assertTrue(path.read_bytes() == expected, "Only captured test bytes are validated")
            return b"PUBLIC-TEST-MATCH"
        chain, key = validated_pair(self.source, runner=runner, allowed_owners={self.owner})
        self.assertTrue(chain == b"TEST-CHAIN-A" and key == b"TEST-KEY-A")
        self.assertEqual(4, len(calls))

    def test_mismatching_pair_and_permissive_private_key_are_rejected(self):
        def runner(arguments):
            return b"PUBLIC-CERT" if arguments[1] == "x509" else b"OTHER-PUBLIC-KEY"
        with self.assertRaises(TlsError):
            validated_pair(self.source, runner=runner, allowed_owners={self.owner})
        (self.source / (DOMAIN + ".key")).chmod(0o644)
        with self.assertRaises(TlsError):
            validated_pair(self.source, runner=runner, allowed_owners={self.owner})

    def test_copy_only_and_unchanged_files_never_query_or_start_docker(self):
        def forbidden(_):
            raise AssertionError("Docker must not be called")
        result = self.update(copy_only=True, runner=forbidden)
        self.assertIn("no service started", result)
        self.assertEqual(0o700, self.target.stat().st_mode & 0o777)
        for name in ("fullchain.pem", "privkey.pem"):
            self.assertEqual(0o600, (self.target / name).stat().st_mode & 0o777)
        self.assertEqual("TLS files unchanged", self.update(runner=forbidden))

    def test_restart_request_targets_only_owned_dringgphone_native_idle_command(self):
        calls = []
        def runner(arguments):
            calls.append(arguments)
            if arguments[1:3] == ["container", "inspect"]:
                return json.dumps({"running": True, "labels": {"com.docker.compose.project": "dringgphone", "com.docker.compose.service": "gateway"}}).encode()
            return b"Asterisk will restart when convenient"
        self.assertIn("requested when idle", self.update(runner=runner))
        self.assertEqual(2, len(calls))
        self.assertEqual(["/usr/bin/systemctl", "start", "--no-block", "dringgphone-tls-idle-restart.service"], calls[1])
        self.assertTrue(all("caddy" not in argument and "stop" != argument for arguments in calls for argument in arguments))

    def test_other_compose_project_is_never_restarted_or_reconfigured(self):
        def runner(_):
            return json.dumps({"running": True, "labels": {"com.docker.compose.project": "dringg", "com.docker.compose.service": "gateway"}}).encode()
        with self.assertRaises(TlsError):
            self.update(runner=runner)
        self.assertFalse((self.target / "privkey.pem").exists())

    def test_uncertain_restart_submission_keeps_validated_new_pair_and_pending_marker(self):
        self.update(copy_only=True)
        def runner(arguments):
            if arguments[1:3] == ["container", "inspect"]:
                return json.dumps({"running": True, "labels": {"com.docker.compose.project": "dringgphone", "com.docker.compose.service": "gateway"}}).encode()
            raise TlsError("Synthetic fixed command failure")
        with self.assertRaisesRegex(TlsError, "Validated TLS files preserved"):
            self.update(b"TEST-CHAIN-B", b"TEST-KEY-B", runner=runner)
        self.assertTrue((self.target / "fullchain.pem").read_bytes() == b"TEST-CHAIN-B")
        self.assertTrue((self.target / "privkey.pem").read_bytes() == b"TEST-KEY-B")
        self.assertTrue((self.target / ".tls-restart-pending").is_file())

    def test_symlink_target_fails_before_reading_or_replacing_another_file(self):
        elsewhere = Path(self.directory.name) / "elsewhere"
        elsewhere.write_bytes(b"OTHER-FILE")
        (self.target / "privkey.pem").symlink_to(elsewhere)
        with self.assertRaises(TlsError):
            self.update(copy_only=True)
        self.assertTrue(elsewhere.read_bytes() == b"OTHER-FILE")

    def test_copy_and_completion_actions_share_one_exclusive_lock(self):
        path = str(Path(self.directory.name) / "renew.lock")
        entered, release, completed = threading.Event(), threading.Event(), threading.Event()
        def verify_and_clear():
            entered.set()
            self.assertTrue(release.wait(2))
        first = threading.Thread(target=lambda: under_lock(verify_and_clear, lock_path=path))
        second = threading.Thread(target=lambda: under_lock(completed.set, lock_path=path))
        first.start()
        self.assertTrue(entered.wait(2))
        second.start()
        self.assertFalse(completed.wait(0.05), "A concurrent copy cannot enter while verification clears its marker")
        release.set()
        first.join(2);second.join(2)
        self.assertTrue(completed.is_set())


if __name__ == "__main__":
    unittest.main()
