#!/usr/bin/env bash
# Separate live synthetic SIP fixture; never reuse the zero-provider fixture installation. APK installation/build and public service readiness are separate prerequisites.
# Invitation bytes travel only from a private file to adb stdin; server credentials/tokens stay inside the gateway.
set -euo pipefail
export DRINGG_WAKE_SCRIPT_PATH="${BASH_SOURCE[0]}"
exec python3 - "$@" <<'PY'
import json
from concurrent.futures import ThreadPoolExecutor
import os
from pathlib import Path
import re
import subprocess
import sys
import time

root = Path(os.environ["DRINGG_WAKE_SCRIPT_PATH"]).resolve().parent.parent
helper = root / "infrastructure/hosted-push-gateway/tests/live_sip_fixture.py"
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
from fixture_numeric_evidence import numeric_evidence, stable_startup

TEST_CLASS = "org.dringg.phone.push.HostedSipWakeSetupTest"
PRIVATE_DIR = "no_backup/hosted-sip-wake"
PRIVATE_RESULT = f"{PRIVATE_DIR}/result.json"
CLIENT = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\Z")
ACCOUNT = re.compile(r"acc_[0-9a-f]{32}\Z")
REMOTE_PHASES = {"load_runtime", "check_originate_module", "open_registry", "guard_synthetic_fixture",
    "revoke_synthetic_fixture", "read_native_status", "cancel_synthetic_channels", "cleanup_owned_module",
    "check_empty_call_and_contact", "load_owned_originate_module", "originate_synthetic_local_channel"}
CALL_STATES = {"pending", "answered", "cancelled", "ended", "expired", "failed"}


class RemoteFixtureFailure(RuntimeError):
    def __init__(self, phase, details=None):
        self.phase = phase if phase in REMOTE_PHASES else "unavailable"
        self.details = details if isinstance(details, dict) else {}

parser = build_parser("Actual gateway AGI/FCM/SIP incoming after process death; one strictly owned-IP synthetic account, no external provider or answered media")
parser.add_argument("--expect-stable-startup", action="store_true", help="Require one phone channel and no transport recovery from incoming through caller cancellation")
args = parser.parse_args()

phase = "validate_fixture_inputs"
installation = None
client_account = None
account = None
origin_future = None
origin_pool = None
fixture_touched = False
proof = False
evidence = {"project": "dringgphone", "force_stop_used": False, "provider_accounts": 0, "provider_host": "193.180.212.233", "external_provider_used": False, "answered_call": False}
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
            not isinstance(value.get("installation_id"), str) or not INSTALLATION.fullmatch(value["installation_id"]) or
            not isinstance(value.get("client_account_id"), str) or not CLIENT.fullmatch(value["client_account_id"]) or
            value.get("account_id") is not None and (not isinstance(value["account_id"], str) or not ACCOUNT.fullmatch(value["account_id"]))):
        raise RuntimeError()
    return value


def remote(operation, identifier=None, client=None, *, timeout=25):
    if operation == "check" and identifier is None and client is None:
        arguments = [operation]
    elif (operation in ("status", "originate", "cancel", "cleanup", "revoke") and isinstance(identifier, str) and
            INSTALLATION.fullmatch(identifier) and isinstance(client, str) and CLIENT.fullmatch(client)):
        arguments = [operation, "--installation", identifier, "--client-account", client]
    else:
        raise RuntimeError()
    result = command(["ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", args.ssh_host,
                      "docker", "exec", "-i", args.container, "python3", "-"] + arguments,
                     content=helper.read_bytes(), timeout=timeout, allowed_failure=True)
    if len(result.stdout) > 2048:
        raise RuntimeError()
    value = json.loads(result.stdout)
    if not isinstance(value, dict) or value.get("ok") is not True or result.returncode:
        raise RemoteFixtureFailure(value.get("failure_phase") if isinstance(value, dict) else None, value)
    return value


def origin_diagnostics(value):
    attempts = value.get("phone_channel_attempts")
    if type(attempts) is int and 0 <= attempts <= 64:
        evidence["server_phone_channel_attempts"] = attempts
    for key in ("phone_channel_monitor_complete", "phone_provisional_ringing_seen"):
        if type(value.get(key)) is bool:
            evidence["server_" + key] = value[key]


def capture_numeric_evidence(query_native=False):
    if query_native:
        result = adb("shell", "-T", "run-as", PACKAGE, "touch", f"{PRIVATE_DIR}/query-native-status", allowed_failure=True)
        if result.returncode:
            return False
    deadline = time.monotonic() + 5
    while True:
        result = adb("shell", "-T", "run-as", PACKAGE, "cat", f"{PRIVATE_DIR}/numeric-evidence.json", allowed_failure=True)
        if result.returncode or not 1 <= len(result.stdout) <= 32768:
            return False
        try:
            current_pid = app_pid(adb)
            value = numeric_evidence(json.loads(result.stdout), current_pid)
        except Exception:
            return False
        if value is None or current_pid == old_pid:
            return False
        if not query_native or value["native_status_complete"] == 1 or time.monotonic() >= deadline:
            evidence["numeric_call_evidence"] = value
            return value["native_readout"] == 1 and bool(value["native_events"])
        time.sleep(0.25)


def failure_diagnostics():
    # Fixed metadata only, captured before cancelling/revoking the exact fixture. Never persist dumps or raw errors.
    try:
        foreground, status, incoming = observe_device(adb)
        current_pid = app_pid(adb)
        evidence.update(diagnostic_process_present=current_pid is not None,
            diagnostic_new_process=current_pid is not None and current_pid != old_pid,
            diagnostic_foreground=foreground, diagnostic_status_notification=status,
            diagnostic_incoming_notification=incoming)
    except Exception:
        evidence["diagnostic_android_metadata_unavailable"] = True
    try:
        server = remote("status", installation, client_account)
        evidence.update(diagnostic_call_created=server.get("call_created") is True,
            diagnostic_phone_contact=server.get("phone_contact") is True,
            diagnostic_local_channels_present=type(server.get("local_channels")) is int and server["local_channels"] > 0,
            diagnostic_phone_channels_present=type(server.get("phone_channels")) is int and server["phone_channels"] > 0,
            diagnostic_phone_provisional_ringing_seen=server.get("phone_provisional_ringing_seen") is True)
        state = server.get("call_state")
        evidence["diagnostic_call_state"] = state if state in CALL_STATES else "none" if state is None else "unknown"
    except RemoteFixtureFailure as failure:
        evidence["diagnostic_remote_failure_phase"] = failure.phase
    except Exception:
        evidence["diagnostic_remote_metadata_unavailable"] = True
    evidence["diagnostic_originate_finished"] = origin_future.done()
    if origin_future.done():
        try:
            result = origin_future.result()
            origin_diagnostics(result)
            evidence["diagnostic_originate_completed"] = result.get("local_originate_completed") is True
        except RemoteFixtureFailure as failure:
            origin_diagnostics(failure.details)
            evidence["diagnostic_originate_failure_phase"] = failure.phase
        except Exception:
            evidence["diagnostic_originate_unavailable"] = True


try:
    install_stop_handlers()
    preflight_checks(args, helper, adb_prefix, marker)
    phase = "server_atomic_revocation_capability"
    if remote("check").get("originate_module_available") is not True:
        raise RuntimeError()
    evidence["server_synthetic_fixture_capability"] = True
    phase = "validate_private_invitation"
    invitation = read_private_invitation(args.invite_file)
    phase = "inject_private_invitation"
    inject_private_invitation(adb, PRIVATE_DIR, invitation)
    fixture_touched = True
    invitation = None
    phase = "synthetic_https_enrollment_token_and_native_gateway_registration"
    result = adb("shell", "am", "instrument", "-w", "-r", "-e", "class", TEST_CLASS, RUNNER, timeout=150, allowed_failure=True)
    setup = marker()
    if setup is not None:
        installation, client_account, account = setup["installation_id"], setup["client_account_id"], setup.get("account_id")
    output = result.stdout.decode("utf-8", errors="replace")
    if (result.returncode or "INSTRUMENTATION_CODE: -1" not in output or "FAILURES!!!" in output or
            setup is None or setup.get("ready") is not True or setup.get("native_gateway_registered") is not True or
            setup.get("provider_accounts") != 1 or setup.get("provider_host") != "193.180.212.233" or
            setup.get("provider_port") != 5060 or setup.get("provider_transport") != "udp" or
            not isinstance(account, str) or not ACCOUNT.fullmatch(account) or type(setup.get("setup_pid")) is not int):
        raise RuntimeError()
    evidence["live_https_token_http204_and_native_gateway_registration"] = True
    evidence["fixture_installation"] = installation
    evidence["fixture_account"] = account
    old_pid = setup["setup_pid"]
    phase = "ordinary_process_death"
    ordinary_process_death(adb, evidence)
    evidence["provider_accounts"] = 1
    evidence["process_absent_before_call"] = True
    evidence["package_stopped_flag_false"] = True
    phase = "expired_phone_contact_before_synthetic_call"
    deadline = time.monotonic() + 75
    while True:
        server = remote("status", installation, client_account)
        if server.get("account_id") != account or server.get("call_created") is not False or app_pid(adb) is not None:
            raise RuntimeError()
        if server.get("phone_contact") is False:
            break
        if time.monotonic() >= deadline:
            raise RuntimeError()
        time.sleep(1)
    evidence["phone_contact_absent_before_originate"] = True
    phase = "local_channel_actual_call_worker_fcm_and_native_sip"
    origin_pool = ThreadPoolExecutor(max_workers=1, thread_name_prefix="synthetic-sip-originate")
    origin_future = origin_pool.submit(remote, "originate", installation, client_account, timeout=75)
    deadline = time.monotonic() + 35
    while True:
        foreground, status, incoming = observe_device(adb)
        current_pid = app_pid(adb)
        if foreground and status and incoming and current_pid is not None and current_pid != old_pid:
            break
        if time.monotonic() >= deadline:
            evidence["failure_reason"] = "incoming_observation_deadline"
            raise RuntimeError()
        time.sleep(0.25)
    phase = "verify_call_worker_and_phone_contact"
    server = remote("status", installation, client_account)
    if server.get("account_id") != account or server.get("call_created") is not True or server.get("phone_contact") is not True or server.get("call_state") == "answered":
        raise RuntimeError()
    evidence["actual_call_worker_created_call"] = True
    evidence["native_tls_reregistration_seen"] = True
    evidence["native_180_provisional_received"] = server.get("phone_provisional_ringing_seen") is True
    evidence["new_process_without_activity_launch"] = True
    evidence["foreground_status_notification_seen"] = True
    evidence["actual_native_incoming_notification_seen"] = True
    phase = "scoped_synthetic_caller_cancellation"
    remote("cancel", installation, client_account)
    deadline = time.monotonic() + 15
    while True:
        foreground, status, incoming = observe_device(adb)
        server = remote("status", installation, client_account)
        if not incoming and server.get("local_channels") == 0 and server.get("call_state") in ("cancelled", "ended", "expired", "failed"):
            break
        if time.monotonic() >= deadline:
            raise RuntimeError()
        time.sleep(0.25)
    originated = origin_future.result(timeout=40)
    origin_diagnostics(originated)
    if originated.get("local_originate_completed") is not True:
        raise RuntimeError()
    cleaned = remote("cleanup", installation, client_account)
    if cleaned.get("module_cleanup_confirmed") is not True:
        raise RuntimeError()
    evidence["temporary_originate_module_cleaned"] = True
    evidence["synthetic_call_cancelled"] = True
    evidence["incoming_notification_retracted"] = True
    evidence["fixture_local_channels_cleared"] = True
    phase = "bounded_push_wake_lease_expiry"
    wait_for_lease_expiry(adb)
    evidence["push_only_foreground_lease_expired"] = True
    phase = "capture_bounded_numeric_call_evidence"
    if not capture_numeric_evidence():
        raise RuntimeError()
    if args.expect_stable_startup:
        phase = "verify_incoming_without_transport_churn"
        if not stable_startup(evidence["numeric_call_evidence"], evidence.get("server_phone_channel_attempts"),
                              evidence.get("server_phone_channel_monitor_complete")):
            raise RuntimeError()
        evidence["incoming_call_without_transport_churn"] = True
        evidence["post_call_recovery_count"] = evidence["numeric_call_evidence"]["network_triggers"]
        evidence["post_call_recovery_cause"] = evidence["numeric_call_evidence"]["network_cause"]
    proof = True

except Exception as failure:
    evidence["failure_phase"] = phase
    evidence["failure_kind"] = ("remote_fixture_unavailable" if isinstance(failure, RemoteFixtureFailure) else
        "bounded_subprocess_timeout" if isinstance(failure, subprocess.TimeoutExpired) else
        "invalid_json_metadata" if isinstance(failure, json.JSONDecodeError) else
        "bounded_check_failed" if isinstance(failure, RuntimeError) else "local_probe_unavailable")
    if isinstance(failure, RemoteFixtureFailure):
        evidence["remote_failure_phase"] = failure.phase
finally:
    # Once cleanup begins, a second ordinary termination must not interrupt its bounded revocation attempt.
    ignore_stop_signals()
    if fixture_touched and installation is None:
        try:
            setup = marker()
            if setup is not None:
                installation, client_account, account = setup["installation_id"], setup["client_account_id"], setup.get("account_id")
        except Exception:
            pass
    # Enrollment may have reached the server even if its result marker could not be written/read.
    # Preserve the encrypted app session for recovery unless precise revocation is confirmed.
    revoked = not fixture_touched
    if installation is not None and client_account is not None:
        evidence["fixture_installation"] = installation
        if origin_future is not None:
            if not proof:
                failure_diagnostics()
                try:
                    if not capture_numeric_evidence(query_native=True):
                        evidence["numeric_call_evidence_unavailable"] = True
                except Exception:
                    evidence["numeric_call_evidence_unavailable"] = True
            try:
                remote("cancel", installation, client_account)
            except Exception:
                pass
            try:
                origin_diagnostics(origin_future.result(timeout=40))
            except RemoteFixtureFailure as failure:
                origin_diagnostics(failure.details)
            except Exception: pass
            module_cleaned = evidence.get("temporary_originate_module_cleaned") is True
            try:
                module_cleaned = remote("cleanup", installation, client_account).get("module_cleanup_confirmed") is True or module_cleaned
            except Exception:
                pass
            evidence["temporary_originate_module_cleaned"] = module_cleaned
        if origin_future is not None and evidence.get("temporary_originate_module_cleaned") is not True:
            # Keep the guarded registry/app identity needed for a precise cleanup retry.
            evidence["module_cleanup_required"] = True
            revoked = False
        else:
            try:
                revoked = remote("revoke", installation, client_account).get("revoked") is True
            except Exception:
                revoked = False
    evidence["fixture_revoked"] = revoked
    if fixture_touched and not revoked:
        evidence["cleanup_required"] = True
    uninstalled = uninstall_debug_fixture(adb, fixture_touched=fixture_touched, revoked=revoked, owned_debug_fixture=args.owned_debug_fixture)
    evidence["owned_debug_fixture_uninstalled"] = uninstalled
    if origin_pool is not None:
        origin_pool.shutdown(wait=False, cancel_futures=True)
    raise SystemExit(emit_report(
        args.report,
        passed=proof and revoked and uninstalled,
        evidence=evidence,
        not_verified=["external provider registration or incoming INVITE", "audible ringtone or answered media", "screen-off or Doze", "Force stop delivery", "physical device behavior unless separately identified"],
    ))
PY
