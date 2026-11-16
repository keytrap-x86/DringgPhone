#!/usr/bin/env bash
# Live, explicitly invoked fixture. APK installation/build and public service readiness are separate prerequisites.
# Invitation bytes travel only from a private file to adb stdin; server credentials/tokens stay inside the gateway.
set -euo pipefail
export DRINGG_WAKE_SCRIPT_PATH="${BASH_SOURCE[0]}"
exec python3 - "$@" <<'PY'
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import signal
import stat
import subprocess
import sys
import time

PACKAGE = "org.dringg.phone.dev"
TEST_PACKAGE = PACKAGE + ".test"
RUNNER = TEST_PACKAGE + "/androidx.test.runner.AndroidJUnitRunner"
TEST_CLASS = "org.dringg.phone.push.HostedPushWakeSetupTest"
PRIVATE_RESULT = "no_backup/hosted-push-wake/result.json"
INSTALLATION = re.compile(r"ins_[0-9a-f]{32}\Z")

parser = argparse.ArgumentParser(description="Real hosted FCM wake after ordinary debug-app process death; no provider account or phone call")
parser.add_argument("--invite-file", required=True, help="Private mode0600 one-time invitation file; contents never enter argv")
parser.add_argument("--owned-debug-fixture", action="store_true", help="Confirm these preinstalled debug APKs/data belong to this disposable test; uninstall after successful revocation")
parser.add_argument("--adb", default=shutil.which("adb") or str(Path.home() / "Library/Android/sdk/platform-tools/adb"))
parser.add_argument("--serial")
parser.add_argument("--ssh-host", default="dringg-deploy")
parser.add_argument("--container", default="dringgphone-gateway-1")
parser.add_argument("--report", help="New credential-free JSON evidence file; never overwrite an existing artifact")
args = parser.parse_args()

phase = "validate_fixture_inputs"
installation = None
fixture_touched = False
proof = False
evidence = {"project": "dringgphone", "force_stop_used": False, "provider_accounts": 0}
root = Path(os.environ["DRINGG_WAKE_SCRIPT_PATH"]).resolve().parent.parent
helper = root / "infrastructure/hosted-push-gateway/tests/live_fcm_fixture.py"
adb_prefix = [args.adb]


def command(arguments, *, content=None, timeout=15, allowed_failure=False):
    result = subprocess.run(arguments, input=content, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout, check=False)
    if len(result.stdout) > 4 * 1024 * 1024 or len(result.stderr) > 1024 * 1024:
        raise RuntimeError()
    if result.returncode and not allowed_failure:
        raise RuntimeError()
    return result


def adb(*arguments, content=None, timeout=15, allowed_failure=False):
    return command(adb_prefix + list(arguments), content=content, timeout=timeout, allowed_failure=allowed_failure)


def marker():
    # shell v2 preserves the remote exit code; exec-out can report success for a missing file.
    result = adb("shell", "-T", "run-as", PACKAGE, "cat", PRIVATE_RESULT, allowed_failure=True)
    if result.returncode or not 1 <= len(result.stdout) <= 2048:
        return None
    value = json.loads(result.stdout)
    if (not isinstance(value, dict) or value.get("version") != 1 or
            not isinstance(value.get("installation_id"), str) or not INSTALLATION.fullmatch(value["installation_id"])):
        raise RuntimeError()
    return value


def pid():
    result = adb("shell", "pidof", PACKAGE, allowed_failure=True)
    value = result.stdout.decode("ascii", errors="ignore").strip()
    if not value:
        return None
    if not re.fullmatch(r"[0-9]+", value):
        raise RuntimeError()
    return int(value)


def is_stopped():
    dump = adb("shell", "dumpsys", "package", PACKAGE).stdout.decode("utf-8", errors="replace")
    # Android also prints bare "User 0:" headings for unrelated package metadata.
    states = re.findall(r"(?m)^\s*User 0:[^\r\n]*\bstopped=(true|false)\b", dump)
    if len(states) != 1:
        evidence["failure_reason"] = "package_stopped_field_missing" if not states else "package_stopped_field_ambiguous"
        raise RuntimeError()
    return states[0] == "true"


def ordinary_process_death():
    if is_stopped():
        evidence["failure_reason"] = "package_stopped_before_death"
        raise RuntimeError()
    method = "am_kill"
    deadline = time.monotonic() + 8
    while pid() is not None and time.monotonic() < deadline:
        # Instrumentation teardown can temporarily keep the target above cached priority.
        adb("shell", "am", "kill", PACKAGE)
        time.sleep(0.25)
    target = pid()
    if target is not None:
        # Simulate an OS memory kill under this disposable debug app's own UID. Validate its
        # exact process name first; run-as cannot signal an unrelated UID if the PID races.
        name = adb("shell", "-T", "run-as", PACKAGE, "cat", f"/proc/{target}/cmdline", allowed_failure=True)
        if name.returncode or name.stdout.split(b"\0", 1)[0] != PACKAGE.encode():
            if pid() is not None:
                evidence["failure_reason"] = "debug_process_identity_unavailable"
                raise RuntimeError()
        else:
            method = "debug_uid_sigkill"
            result = adb("shell", "-T", "run-as", PACKAGE, "/system/bin/kill", "-9", str(target), allowed_failure=True)
            if result.returncode and pid() is not None:
                evidence["failure_reason"] = "debug_uid_signal_failed"
                raise RuntimeError()
    evidence["process_death_method"] = method
    deadline = time.monotonic() + 5
    while pid() is not None:
        if time.monotonic() >= deadline:
            evidence["failure_reason"] = "package_process_survived_death"
            raise RuntimeError()
        time.sleep(0.2)
    if is_stopped():
        evidence["failure_reason"] = "package_stopped_after_death"
        raise RuntimeError()


def observations():
    # Capture metadata in memory only. Never use --noredact, logcat, a bugreport or a notification snapshot artifact.
    services = adb("shell", "dumpsys", "activity", "services", PACKAGE).stdout.decode("utf-8", errors="replace")
    notices = adb("shell", "dumpsys", "notification").stdout.decode("utf-8", errors="replace")
    records = [line for line in notices.splitlines() if "NotificationRecord(" in line and re.search(r"\bpkg=" + re.escape(PACKAGE) + r"(?:\s|,|$)", line)]
    foreground = "org.dringg.phone.telecom.BackgroundCallingService" in services and "isForeground=true" in services
    status = any(re.search(r"\bid=1001\b", line) for line in records)
    incoming = any(re.search(r"\bid=1002\b", line) for line in records)
    return foreground, status, incoming


def remote(operation, identifier=None):
    if operation == "check" and identifier is None:
        arguments = [operation]
    elif operation in ("send", "revoke") and isinstance(identifier, str) and INSTALLATION.fullmatch(identifier):
        arguments = [operation, "--installation", identifier]
    else:
        raise RuntimeError()
    result = command(["ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", args.ssh_host,
                      "docker", "exec", "-i", args.container, "python3", "-"] + arguments,
                     content=helper.read_bytes(), timeout=25)
    if len(result.stdout) > 2048:
        raise RuntimeError()
    value = json.loads(result.stdout)
    if not isinstance(value, dict) or value.get("ok") is not True:
        raise RuntimeError()
    return value


try:
    def stop_fixture(signum, frame):
        raise RuntimeError()
    for stop_signal in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        signal.signal(stop_signal, stop_fixture)
    if not args.owned_debug_fixture or not helper.is_file():
        raise RuntimeError()
    if (args.ssh_host.startswith("-") or args.container.startswith("-") or
            not re.fullmatch(r"[A-Za-z0-9_.@-]{1,128}", args.ssh_host) or not re.fullmatch(r"[A-Za-z0-9_.-]{1,128}", args.container)):
        raise RuntimeError()
    if args.serial:
        if not re.fullmatch(r"[A-Za-z0-9_.:-]{1,128}", args.serial):
            raise RuntimeError()
        adb_prefix += ["-s", args.serial]
    else:
        devices = command([args.adb, "devices"]).stdout.decode("utf-8", errors="replace")
        connected = [line.split()[0] for line in devices.splitlines() if line.endswith("\tdevice")]
        if len(connected) != 1:
            raise RuntimeError()
        adb_prefix += ["-s", connected[0]]
    for package in (PACKAGE, TEST_PACKAGE):
        if not adb("shell", "pm", "path", package).stdout.startswith(b"package:"):
            raise RuntimeError()
    if marker() is not None:
        raise RuntimeError()
    phase = "server_atomic_revocation_capability"
    if remote("check").get("revoke_guard_supported") is not True:
        raise RuntimeError()
    evidence["server_atomic_revocation_capability"] = True
    phase = "validate_private_invitation"
    descriptor = os.open(args.invite_file, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0))
    with os.fdopen(descriptor, "rb") as source:
        information = os.fstat(source.fileno())
        if not stat.S_ISREG(information.st_mode) or information.st_mode & 0o077 or information.st_uid != os.getuid():
            raise RuntimeError()
        invitation = source.read(97)
    if not re.fullmatch(rb"dgi_[A-Za-z0-9_-]{43}\s*", invitation) or len(invitation) > 96:
        raise RuntimeError()
    phase = "inject_private_invitation"
    # Fixed shell command only; the invitation is stdin, never interpolated into a command or argument.
    adb("exec-in", "run-as", PACKAGE, "sh", "-c",
        "umask 077; mkdir -p no_backup/hosted-push-wake; cat > no_backup/hosted-push-wake/invite", content=invitation)
    # exec-in has the same exit-status limitation. Check fixed-path metadata without reading its contents.
    written_size = adb("shell", "-T", "run-as", PACKAGE, "stat", "-c", "%s", "no_backup/hosted-push-wake/invite").stdout.strip()
    if not re.fullmatch(rb"[0-9]{1,3}", written_size) or int(written_size) != len(invitation):
        raise RuntimeError()
    fixture_touched = True
    invitation = None
    phase = "live_https_enrollment_and_firebase_token_registration"
    result = adb("shell", "am", "instrument", "-w", "-r", "-e", "class", TEST_CLASS, RUNNER, timeout=85, allowed_failure=True)
    setup = marker()
    if setup is not None:
        installation = setup["installation_id"]
    output = result.stdout.decode("utf-8", errors="replace")
    if (result.returncode or "INSTRUMENTATION_CODE: -1" not in output or "FAILURES!!!" in output or
            setup is None or setup.get("ready") is not True or setup.get("engine_started") is not False or
            setup.get("provider_accounts") != 0 or type(setup.get("setup_pid")) is not int):
        raise RuntimeError()
    evidence["live_https_enrollment_and_token_http204"] = True
    evidence["fixture_installation"] = installation
    old_pid = setup["setup_pid"]
    phase = "ordinary_process_death"
    ordinary_process_death()
    evidence["process_absent_before_push"] = True
    evidence["package_stopped_flag_false"] = True
    phase = "private_server_real_fcm_send"
    accepted = remote("send", installation)
    if accepted.get("accepted") is not True or accepted.get("data_only") is not True:
        raise RuntimeError()
    evidence["server_fcm_http_v1_accepted"] = True
    phase = "automatic_new_process_and_foreground_wake"
    deadline = time.monotonic() + 35
    while True:
        foreground, status, incoming = observations()
        if incoming:
            raise RuntimeError()
        current_pid = pid()
        if foreground and status and current_pid is not None and current_pid != old_pid:
            break
        if time.monotonic() >= deadline:
            raise RuntimeError()
        time.sleep(0.25)
    evidence["new_process_without_activity_launch"] = True
    evidence["foreground_status_notification_seen"] = True
    evidence["incoming_call_notification_seen"] = False
    phase = "bounded_push_wake_lease_expiry"
    observed = time.monotonic()
    deadline = observed + 45
    while True:
        foreground, status, incoming = observations()
        if incoming:
            raise RuntimeError()
        if not foreground and not status:
            break
        if time.monotonic() >= deadline:
            raise RuntimeError()
        time.sleep(0.25)
    evidence["push_only_foreground_lease_expired"] = True
    evidence["observed_foreground_seconds"] = round(time.monotonic() - observed, 1)
    proof = True
except Exception:
    evidence["failure_phase"] = phase
finally:
    # Once cleanup begins, a second ordinary termination must not interrupt its bounded revocation attempt.
    for stop_signal in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        signal.signal(stop_signal, signal.SIG_IGN)
    if fixture_touched and installation is None:
        try:
            setup = marker()
            if setup is not None:
                installation = setup["installation_id"]
        except Exception:
            pass
    # Enrollment may have reached the server even if its result marker could not be written/read.
    # Preserve the encrypted app session for recovery unless precise revocation is confirmed.
    revoked = not fixture_touched
    if installation is not None:
        evidence["fixture_installation"] = installation
        try:
            revoked = remote("revoke", installation).get("revoked") is True
        except Exception:
            revoked = False
    evidence["fixture_revoked"] = revoked
    if fixture_touched and not revoked:
        evidence["cleanup_required"] = True
    uninstalled = False
    if fixture_touched and revoked and args.owned_debug_fixture:
        try:
            # Both names are fixed debug-only constants. Production org.dringg.phone is never cleared or uninstalled.
            results = [adb("uninstall", package, allowed_failure=True) for package in (TEST_PACKAGE, PACKAGE)]
            uninstalled = all(result.returncode == 0 for result in results)
        except Exception:
            pass
    evidence["owned_debug_fixture_uninstalled"] = uninstalled
    report = {"result": "passed" if proof and revoked and uninstalled else "failed", "evidence": evidence,
              "not_verified": ["SIP incoming call", "audio", "screen-off or Doze", "Force stop delivery", "physical device behavior unless separately identified"]}
    if args.report:
        try:
            descriptor = os.open(args.report, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            with os.fdopen(descriptor, "w") as target:
                json.dump(report, target, sort_keys=True)
        except Exception:
            report["result"] = "failed"
            report["evidence"]["evidence_file_unavailable"] = True
    print(json.dumps(report, sort_keys=True))
    raise SystemExit(0 if report["result"] == "passed" else 1)
PY
