#!/usr/bin/env bash
# Live, explicitly invoked fixture. APK installation/build and public service readiness are separate prerequisites.
# Invitation bytes travel only from a private file to adb stdin; server credentials/tokens stay inside the gateway.
set -euo pipefail
export DRINGG_WAKE_SCRIPT_PATH="${BASH_SOURCE[0]}"
exec python3 - "$@" <<'PY'
import json
import os
from pathlib import Path
import sys
import time

root = Path(os.environ["DRINGG_WAKE_SCRIPT_PATH"]).resolve().parent.parent
helper = root / "infrastructure/hosted-push-gateway/tests/live_fcm_fixture.py"
sys.path.insert(0, str(helper.parent))
from android_wake_runner_common import (
    INSTALLATION,
    PACKAGE,
    RUNNER,
    adb as adb_command,
    build_parser,
    command,
    emit_report,
    ignore_stop_signals,
    inject_private_invitation,
    install_stop_handlers,
    observations as observe_device,
    ordinary_process_death,
    pid as app_pid,
    preflight_checks,
    read_private_invitation,
    uninstall_debug_fixture,
    wait_for_lease_expiry,
)

TEST_CLASS = "org.dringg.phone.push.HostedPushWakeSetupTest"
PRIVATE_DIR = "no_backup/hosted-push-wake"
PRIVATE_RESULT = f"{PRIVATE_DIR}/result.json"

parser = build_parser("Real hosted FCM wake after ordinary debug-app process death; no provider account or phone call")
args = parser.parse_args()

phase = "validate_fixture_inputs"
installation = None
fixture_touched = False
proof = False
evidence = {"project": "dringgphone", "force_stop_used": False, "provider_accounts": 0}
adb_prefix = [args.adb]


def adb(*arguments, content=None, timeout=15, allowed_failure=False):
    return adb_command(adb_prefix, *arguments, content=content, timeout=timeout, allowed_failure=allowed_failure)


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
    install_stop_handlers()
    preflight_checks(args, helper, adb_prefix, marker)
    phase = "server_atomic_revocation_capability"
    if remote("check").get("revoke_guard_supported") is not True:
        raise RuntimeError()
    evidence["server_atomic_revocation_capability"] = True
    phase = "validate_private_invitation"
    invitation = read_private_invitation(args.invite_file)
    phase = "inject_private_invitation"
    inject_private_invitation(adb, PRIVATE_DIR, invitation)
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
    ordinary_process_death(adb, evidence)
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
        foreground, status, incoming = observe_device(adb)
        if incoming:
            raise RuntimeError()
        current_pid = app_pid(adb)
        if foreground and status and current_pid is not None and current_pid != old_pid:
            break
        if time.monotonic() >= deadline:
            raise RuntimeError()
        time.sleep(0.25)
    evidence["new_process_without_activity_launch"] = True
    evidence["foreground_status_notification_seen"] = True
    evidence["incoming_call_notification_seen"] = False
    phase = "bounded_push_wake_lease_expiry"
    observed_seconds = wait_for_lease_expiry(adb)
    evidence["push_only_foreground_lease_expired"] = True
    evidence["observed_foreground_seconds"] = observed_seconds
    proof = True
except Exception:
    evidence["failure_phase"] = phase
finally:
    # Once cleanup begins, a second ordinary termination must not interrupt its bounded revocation attempt.
    ignore_stop_signals()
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
    uninstalled = uninstall_debug_fixture(adb, fixture_touched=fixture_touched, revoked=revoked, owned_debug_fixture=args.owned_debug_fixture)
    evidence["owned_debug_fixture_uninstalled"] = uninstalled
    raise SystemExit(emit_report(
        args.report,
        passed=proof and revoked and uninstalled,
        evidence=evidence,
        not_verified=["SIP incoming call", "audio", "screen-off or Doze", "Force stop delivery", "physical device behavior unless separately identified"],
    ))
PY
