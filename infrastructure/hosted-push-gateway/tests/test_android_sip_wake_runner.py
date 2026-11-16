import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


class SyntheticSipHostRunnerSafetyTests(unittest.TestCase):
    def test_failed_owned_module_cleanup_preserves_server_and_debug_fixture_identity(self):
        root = Path(__file__).resolve().parents[3]
        runner = root / "scripts/test-android-hosted-sip-wake.sh"
        with tempfile.TemporaryDirectory() as directory:
            folder = Path(directory)
            invite = folder / "invite"
            descriptor = os.open(invite, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            with os.fdopen(descriptor, "wb") as target:
                target.write(b"dgi_" + b"x" * 43)
            adb = folder / "adb"
            adb.write_text("#!" + sys.executable + "\n" + '''
import json,os,sys
from pathlib import Path
a=sys.argv[1:]
if a[:2]==["-s","fixture"]:a=a[2:]
p=Path(os.environ["DG_SIP_RUNNER_TEST"])
if a[:3]==["shell","pm","path"]:print("package:/fixture.apk")
elif a[:5]==["shell","-T","run-as","org.dringg.phone.dev","cat"]:
 if not (p/"result").exists():raise SystemExit(1)
 print((p/"result").read_text())
elif a[:1]==["exec-in"]:(p/"size").write_text(str(len(sys.stdin.buffer.read())))
elif a[:5]==["shell","-T","run-as","org.dringg.phone.dev","stat"]:print((p/"size").read_text())
elif a[:3]==["shell","am","instrument"]:
 (p/"pid").write_text("100")
 (p/"result").write_text(json.dumps({"version":1,"installation_id":"ins_"+"1"*32,"client_account_id":"11111111-1111-4111-8111-111111111111","account_id":"acc_"+"2"*32,"setup_pid":100,"ready":True,"native_gateway_registered":True,"provider_accounts":1,"provider_host":"193.180.212.233","provider_port":5060,"provider_transport":"udp"}))
 print("INSTRUMENTATION_CODE: -1")
elif a[:3]==["shell","am","kill"]:(p/"pid").write_text("")
elif a[:2]==["shell","pidof"]:
 if (p/"origin").exists():print("200")
 elif (p/"pid").exists():print((p/"pid").read_text())
elif a[:3]==["shell","dumpsys","package"]:print(" User 0: installed=true stopped=false")
elif a[:4]==["shell","dumpsys","activity","services"]:
 if (p/"origin").exists():print("org.dringg.phone.telecom.BackgroundCallingService isForeground=true")
elif a[:3]==["shell","dumpsys","notification"]:
 print("Current Notification Manager state:")
 print("  Notification List:")
 if (p/"origin").exists():
  print("    NotificationRecord(0x pkg=org.dringg.phone.dev id=1001 )")
  if not (p/"cancel").exists():print("    NotificationRecord(0x pkg=org.dringg.phone.dev id=1002 )")
 print("  mEnqueuedNotifications:")
 print("    NotificationRecord(0x pkg=org.dringg.phone.dev id=1002 )")
elif a[:1]==["uninstall"]:(p/"unsafe-uninstall").write_text("true")
else:raise SystemExit(1)
''')
            ssh = folder / "ssh"
            ssh.write_text("#!" + sys.executable + "\n" + '''
import json,os,sys
from pathlib import Path
sys.stdin.buffer.read()
p=Path(os.environ["DG_SIP_RUNNER_TEST"])
operation="check" if sys.argv[-1]=="check" else sys.argv[-5]
value={"ok":True,"account_id":"acc_"+"2"*32}
if operation=="check":value["originate_module_available"]=True
elif operation=="originate":
 (p/"origin").write_text("true")
 value["local_originate_completed"]=True
elif operation=="status":value.update(phone_contact=(p/"origin").exists(),call_created=(p/"origin").exists(),call_state="cancelled" if (p/"cancel").exists() else "pending",local_channels=0)
elif operation=="cancel":(p/"cancel").write_text("true")
elif operation=="cleanup":value["module_cleanup_confirmed"]=False
elif operation=="revoke":
 (p/"unsafe-revoke").write_text("true")
 value["revoked"]=True
print(json.dumps(value))
''')
            adb.chmod(0o755)
            ssh.chmod(0o755)
            environment = {**os.environ, "DG_SIP_RUNNER_TEST": str(folder), "PATH": str(folder) + os.pathsep + os.environ["PATH"]}
            result = subprocess.run([str(runner), "--invite-file", str(invite), "--owned-debug-fixture", "--adb", str(adb),
                "--serial", "fixture", "--ssh-host", "fixture", "--container", "fixture"],
                capture_output=True, text=True, timeout=15, env=environment)
            self.assertEqual(1, result.returncode)
            report = json.loads(result.stdout)
            self.assertTrue(report["evidence"]["actual_native_incoming_notification_seen"])
            self.assertEqual("scoped_synthetic_caller_cancellation", report["evidence"]["failure_phase"])
            self.assertTrue(report["evidence"]["diagnostic_new_process"])
            self.assertTrue(report["evidence"]["diagnostic_foreground"])
            self.assertTrue(report["evidence"]["diagnostic_status_notification"])
            self.assertFalse(report["evidence"]["diagnostic_incoming_notification"])
            self.assertTrue(report["evidence"]["diagnostic_call_created"])
            self.assertEqual("cancelled", report["evidence"]["diagnostic_call_state"])
            self.assertTrue(report["evidence"]["diagnostic_originate_completed"])
            self.assertTrue(report["evidence"]["module_cleanup_required"])
            self.assertTrue(report["evidence"]["cleanup_required"])
            self.assertFalse(report["evidence"]["fixture_revoked"])
            self.assertFalse(report["evidence"]["owned_debug_fixture_uninstalled"])
            self.assertFalse((folder / "unsafe-revoke").exists())
            self.assertFalse((folder / "unsafe-uninstall").exists())

    def test_enrollment_without_result_marker_never_uninstalls_or_claims_revocation(self):
        root = Path(__file__).resolve().parents[3]
        runner = root / "scripts/test-android-hosted-sip-wake.sh"
        with tempfile.TemporaryDirectory() as directory:
            folder = Path(directory)
            invite = folder / "invite"
            descriptor = os.open(invite, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            secret = b"dgi_" + b"x" * 43 + b"\n"
            with os.fdopen(descriptor, "wb") as target:
                target.write(secret)
            adb = folder / "adb"
            adb.write_text("#!" + sys.executable + "\n" + '''
import os,sys
from pathlib import Path
a=sys.argv[1:]
if a[:2]==["-s","fixture"]:a=a[2:]
p=Path(os.environ["DG_SIP_RUNNER_TEST"])
if a[:3]==["shell","pm","path"]:print("package:/fixture.apk")
elif a[:5]==["shell","-T","run-as","org.dringg.phone.dev","cat"]:raise SystemExit(1)
elif a[:1]==["exec-in"]:(p/"size").write_text(str(len(sys.stdin.buffer.read())))
elif a[:5]==["shell","-T","run-as","org.dringg.phone.dev","stat"]:print((p/"size").read_text())
elif a[:3]==["shell","am","instrument"]:print("INSTRUMENTATION_CODE: -1")
elif a[:1]==["uninstall"]:(p/"unsafe-uninstall").write_text("true")
else:raise SystemExit(1)
''')
            ssh = folder / "ssh"
            ssh.write_text("#!" + sys.executable + "\n" + '''
import sys
sys.stdin.buffer.read()
print('{"ok":true,"originate_module_available":true}')
''')
            adb.chmod(0o755)
            ssh.chmod(0o755)
            environment = {**os.environ, "DG_SIP_RUNNER_TEST": str(folder), "PATH": str(folder) + os.pathsep + os.environ["PATH"]}
            result = subprocess.run([str(runner), "--invite-file", str(invite), "--owned-debug-fixture", "--adb", str(adb),
                "--serial", "fixture", "--ssh-host", "fixture", "--container", "fixture"],
                capture_output=True, text=True, timeout=10, env=environment)
            self.assertEqual(1, result.returncode)
            self.assertNotIn(secret.decode().strip(), result.stdout + result.stderr)
            report = json.loads(result.stdout)
            self.assertEqual("failed", report["result"])
            self.assertTrue(report["evidence"]["cleanup_required"])
            self.assertFalse(report["evidence"]["fixture_revoked"])
            self.assertFalse(report["evidence"]["owned_debug_fixture_uninstalled"])
            self.assertFalse((folder / "unsafe-uninstall").exists())


if __name__ == "__main__":
    unittest.main()
