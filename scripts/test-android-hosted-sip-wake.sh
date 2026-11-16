#!/usr/bin/env bash
# Separate live synthetic SIP fixture; never reuse the zero-provider fixture installation. APK installation/build and public service readiness are separate prerequisites.
# Invitation bytes travel only from a private file to adb stdin; server credentials/tokens stay inside the gateway.
set -euo pipefail
export DRINGG_WAKE_SCRIPT_PATH="${BASH_SOURCE[0]}"
exec python3 - "$@" <<'PY'
import argparse
import json
from concurrent.futures import ThreadPoolExecutor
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
TEST_CLASS = "org.dringg.phone.push.HostedSipWakeSetupTest"
PRIVATE_RESULT = "no_backup/hosted-sip-wake/result.json"
INSTALLATION = re.compile(r"ins_[0-9a-f]{32}\Z")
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

parser = argparse.ArgumentParser(description="Actual gateway AGI/FCM/SIP incoming after process death; one strictly owned-IP synthetic account, no external provider or answered media")
parser.add_argument("--invite-file", required=True, help="Private mode0600 one-time invitation file; contents never enter argv")
parser.add_argument("--owned-debug-fixture", action="store_true", help="Confirm these preinstalled debug APKs/data belong to this disposable test; uninstall after successful revocation")
parser.add_argument("--adb", default=shutil.which("adb") or str(Path.home() / "Library/Android/sdk/platform-tools/adb"))
parser.add_argument("--serial")
parser.add_argument("--ssh-host", default="dringg-deploy")
parser.add_argument("--container", default="dringgphone-gateway-1")
parser.add_argument("--report", help="New credential-free JSON evidence file; never overwrite an existing artifact")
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
root = Path(os.environ["DRINGG_WAKE_SCRIPT_PATH"]).resolve().parent.parent
helper = root / "infrastructure/hosted-push-gateway/tests/live_sip_fixture.py"
sys.path.insert(0, str(helper.parent))
from fixture_numeric_evidence import numeric_evidence, stable_startup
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
            not isinstance(value.get("installation_id"), str) or not INSTALLATION.fullmatch(value["installation_id"]) or
            not isinstance(value.get("client_account_id"), str) or not CLIENT.fullmatch(value["client_account_id"]) or
            value.get("account_id") is not None and (not isinstance(value["account_id"], str) or not ACCOUNT.fullmatch(value["account_id"]))):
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
    # NMS also dumps queued/inactive records elsewhere. Only the active Notification List is evidence of delivery.
    if "Current Notification Manager state" not in notices:
        raise RuntimeError()
    records = []
    in_active = False
    for line in notices.splitlines():
        if line.strip() == "Notification List:":
            in_active = True
            continue
        if in_active and line.strip() and len(line) - len(line.lstrip()) <= 2:
            break
        if in_active and re.match(r"^\s+NotificationRecord\(", line) and re.search(r"\bpkg=" + re.escape(PACKAGE) + r"(?:\s|,|$)", line):
            records.append(line)
    foreground = "org.dringg.phone.telecom.BackgroundCallingService" in services and "isForeground=true" in services
    status = any(re.search(r"\bid=1001\b", line) for line in records)
    incoming = any(re.search(r"\bid=1002\b", line) for line in records)
    return foreground, status, incoming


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
        result = adb("shell", "-T", "run-as", PACKAGE, "touch", "no_backup/hosted-sip-wake/query-native-status", allowed_failure=True)
        if result.returncode:
            return False
    deadline = time.monotonic() + 5
    while True:
        result = adb("shell", "-T", "run-as", PACKAGE, "cat", "no_backup/hosted-sip-wake/numeric-evidence.json", allowed_failure=True)
        if result.returncode or not 1 <= len(result.stdout) <= 32768:
            return False
        try:
            current_pid = pid()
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
        foreground, status, incoming = observations()
        current_pid = pid()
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
    if remote("check").get("originate_module_available") is not True:
        raise RuntimeError()
    evidence["server_synthetic_fixture_capability"] = True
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
        "umask 077; mkdir -p no_backup/hosted-sip-wake; cat > no_backup/hosted-sip-wake/invite", content=invitation)
    # exec-in has the same exit-status limitation. Check fixed-path metadata without reading its contents.
    written_size = adb("shell", "-T", "run-as", PACKAGE, "stat", "-c", "%s", "no_backup/hosted-sip-wake/invite").stdout.strip()
    if not re.fullmatch(rb"[0-9]{1,3}", written_size) or int(written_size) != len(invitation):
        raise RuntimeError()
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
    ordinary_process_death()
    evidence["provider_accounts"] = 1
    evidence["process_absent_before_call"] = True
    evidence["package_stopped_flag_false"] = True
    phase = "expired_phone_contact_before_synthetic_call"
    deadline = time.monotonic() + 75
    while True:
        server = remote("status", installation, client_account)
        if server.get("account_id") != account or server.get("call_created") is not False or pid() is not None:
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
        foreground, status, incoming = observations()
        current_pid = pid()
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
        foreground, status, incoming = observations()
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
    deadline = time.monotonic() + 45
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
    for stop_signal in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
        signal.signal(stop_signal, signal.SIG_IGN)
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
    uninstalled = False
    if fixture_touched and revoked and args.owned_debug_fixture:
        try:
            # Both names are fixed debug-only constants. Production org.dringg.phone is never cleared or uninstalled.
            results = [adb("uninstall", package, allowed_failure=True) for package in (TEST_PACKAGE, PACKAGE)]
            uninstalled = all(result.returncode == 0 for result in results)
        except Exception:
            pass
    evidence["owned_debug_fixture_uninstalled"] = uninstalled
    if origin_pool is not None:
        origin_pool.shutdown(wait=False, cancel_futures=True)
    report = {"result": "passed" if proof and revoked and uninstalled else "failed", "evidence": evidence,
              "not_verified": ["external provider registration or incoming INVITE", "audible ringtone or answered media", "screen-off or Doze", "Force stop delivery", "physical device behavior unless separately identified"]}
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
