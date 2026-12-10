import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest

try:
    from tests.android_wake_runner_common import is_stopped, observations, ordinary_process_death
except ImportError:
    from android_wake_runner_common import is_stopped, observations, ordinary_process_death


class HostRunnerSafetyTests(unittest.TestCase):
    def runtime(self, *, cached_after=None, process_name=b"org.dringg.phone.dev\0", package_dump=None):
        state = {"alive": True, "time": 0.0, "am_kills": 0, "signals": []}
        evidence = {}

        def adb(*arguments, **options):
            output = b""
            if arguments[:3] == ("shell", "dumpsys", "package"):
                output = package_dump or b"  User 0: installed=true stopped=false notLaunched=false\n  User 0:\n"
            elif arguments[:3] == ("shell", "am", "kill"):
                state["am_kills"] += 1
                if cached_after is not None and state["am_kills"] >= cached_after:
                    state["alive"] = False
            elif arguments[4:5] == ("cat",):
                output = process_name
            elif arguments[4:5] == ("/system/bin/kill",):
                state["signals"].append(arguments)
                state["alive"] = False
            else:
                raise AssertionError("Unexpected fixed fixture operation")
            return SimpleNamespace(returncode=0, stdout=output)

        def sleep(seconds):
            state["time"] += seconds

        return {
            "is_stopped": lambda: is_stopped(adb, evidence),
            "ordinary_process_death": lambda: ordinary_process_death(
                adb,
                evidence,
                pid_fn=lambda: 4242 if state["alive"] else None,
                monotonic=lambda: state["time"],
                sleep=sleep,
            ),
            "evidence": evidence,
        }, state

    def test_android_extra_user_heading_does_not_make_stopped_state_ambiguous(self):
        namespace, _ = self.runtime()
        self.assertFalse(namespace["is_stopped"]())
        namespace, _ = self.runtime(package_dump=b"User 0: stopped=false\nUser 0: stopped=true\n")
        with self.assertRaises(RuntimeError):
            namespace["is_stopped"]()
        self.assertEqual("package_stopped_field_ambiguous", namespace["evidence"]["failure_reason"])

    def test_am_kill_retries_instrumentation_teardown_without_force_stop(self):
        namespace, state = self.runtime(cached_after=2)
        namespace["ordinary_process_death"]()
        self.assertEqual(2, state["am_kills"])
        self.assertEqual([], state["signals"])
        self.assertEqual("am_kill", namespace["evidence"]["process_death_method"])

    def test_uncached_debug_process_can_only_be_signalled_after_exact_identity_check(self):
        namespace, state = self.runtime()
        namespace["ordinary_process_death"]()
        self.assertEqual([("shell", "-T", "run-as", "org.dringg.phone.dev", "/system/bin/kill", "-9", "4242")], state["signals"])
        self.assertEqual("debug_uid_sigkill", namespace["evidence"]["process_death_method"])
        namespace, state = self.runtime(process_name=b"different-process\0")
        with self.assertRaises(RuntimeError):
            namespace["ordinary_process_death"]()
        self.assertEqual([], state["signals"])
        self.assertEqual("debug_process_identity_unavailable", namespace["evidence"]["failure_reason"])

    def test_observations_filters_active_notification_list_and_ignores_enqueued_records(self):
        def make_adb(services_output, notification_output):
            def adb(*arguments, **options):
                if arguments[:4] == ("shell", "dumpsys", "activity", "services"):
                    return SimpleNamespace(returncode=0, stdout=services_output)
                if arguments[:3] == ("shell", "dumpsys", "notification"):
                    return SimpleNamespace(returncode=0, stdout=notification_output)
                raise AssertionError("Unexpected fixed fixture operation")
            return adb

        services = b"org.dringg.phone.telecom.BackgroundCallingService isForeground=true\n"
        queued_only_incoming = (
            b"Current Notification Manager state:\n"
            b"  Notification List:\n"
            b"    NotificationRecord(0x1 pkg=org.dringg.phone.dev id=1001 )\n"
            b"    NotificationRecord(0x2 pkg=org.dringg.phone.other id=1002 )\n"
            b"  mEnqueuedNotifications:\n"
            b"    NotificationRecord(0x3 pkg=org.dringg.phone.dev id=1002 )\n"
        )
        self.assertEqual((True, True, False), observations(make_adb(services, queued_only_incoming)))

        active_incoming = (
            b"Current Notification Manager state:\n"
            b"  Notification List:\n"
            b"    NotificationRecord(0x1 pkg=org.dringg.phone.dev id=1001 )\n"
            b"    NotificationRecord(0x2 pkg=org.dringg.phone.dev id=1002 )\n"
            b"  mEnqueuedNotifications:\n"
            b"    NotificationRecord(0x3 pkg=org.dringg.phone.dev id=1002 )\n"
        )
        self.assertEqual((True, True, True), observations(make_adb(services, active_incoming)))

    def test_observations_fails_when_notification_manager_header_is_missing(self):
        def adb(*arguments, **options):
            if arguments[:4] == ("shell", "dumpsys", "activity", "services"):
                return SimpleNamespace(returncode=0, stdout=b"")
            if arguments[:3] == ("shell", "dumpsys", "notification"):
                return SimpleNamespace(returncode=0, stdout=b"  Notification List:\n    NotificationRecord(0x1 pkg=org.dringg.phone.dev id=1001 )\n")
            raise AssertionError("Unexpected fixed fixture operation")

        with self.assertRaises(RuntimeError):
            observations(adb)

    def test_missing_marker_after_enrollment_preserves_debug_data_for_precise_revocation(self):
        root = Path(__file__).resolve().parents[3]
        runner = root / "scripts/test-android-hosted-push-wake.sh"
        with tempfile.TemporaryDirectory() as directory:
            folder = Path(directory)
            invitation = folder / "invite"
            descriptor = os.open(invitation, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            with os.fdopen(descriptor, "wb") as target:
                target.write(b"dgi_" + b"x" * 43 + b"\n")
            fake_adb = folder / "adb"
            fake_adb.write_text("#!" + sys.executable + "\n" + '''
import os, sys
from pathlib import Path
arguments = sys.argv[1:]
if arguments[:2] == ["-s", "fixture"]:
    arguments = arguments[2:]
root = Path(os.environ["DRINGG_FAKE_ADB_DIRECTORY"])
if arguments[:3] == ["shell", "pm", "path"]:
    print("package:/synthetic-fixture.apk")
elif arguments[:5] == ["shell", "-T", "run-as", "org.dringg.phone.dev", "cat"]:
    # Simulate an enrolled installation whose safe marker could not be written/read.
    raise SystemExit(1)
elif arguments[:1] == ["exec-in"]:
    (root / "injected-size").write_text(str(len(sys.stdin.buffer.read())))
    (root / "injected").write_text("true")
elif arguments[:5] == ["shell", "-T", "run-as", "org.dringg.phone.dev", "stat"]:
    print((root / "injected-size").read_text())
elif arguments[:3] == ["shell", "am", "instrument"]:
    print("INSTRUMENTATION_CODE: -1")
elif arguments[:1] == ["uninstall"]:
    (root / "uninstall-called").write_text("true")
    print("Success")
else:
    raise SystemExit(1)
''')
            fake_adb.chmod(0o700)
            fake_ssh = folder / "ssh"
            fake_ssh.write_text("#!" + sys.executable + "\n" + '''
import json, os, sys
from pathlib import Path
sys.stdin.buffer.read()
root = Path(os.environ["DRINGG_FAKE_ADB_DIRECTORY"])
if sys.argv[-1] == "check" and "--installation" not in sys.argv:
    print(json.dumps({"ok": True, "revoke_guard_supported": True}))
else:
    (root / "remote-mutation-called").write_text("true")
    raise SystemExit(1)
''')
            fake_ssh.chmod(0o700)
            environment = dict(os.environ, DRINGG_FAKE_ADB_DIRECTORY=str(folder), PATH=str(folder) + os.pathsep + os.environ["PATH"])
            result = subprocess.run(["bash", str(runner), "--invite-file", str(invitation), "--owned-debug-fixture",
                                     "--adb", str(fake_adb), "--serial", "fixture"],
                                    cwd=root, env=environment, capture_output=True, text=True, timeout=10)
            self.assertEqual(1, result.returncode)
            report = json.loads(result.stdout)
            self.assertEqual("failed", report["result"])
            self.assertTrue((folder / "injected").exists())
            self.assertFalse(report["evidence"]["fixture_revoked"])
            self.assertTrue(report["evidence"]["cleanup_required"])
            self.assertFalse(report["evidence"]["owned_debug_fixture_uninstalled"])
            self.assertFalse((folder / "uninstall-called").exists())
            self.assertFalse((folder / "remote-mutation-called").exists())
            self.assertNotIn("dgi_" + "x" * 43, result.stdout + result.stderr)


if __name__ == "__main__":
    unittest.main()
