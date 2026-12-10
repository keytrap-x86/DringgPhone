"""Shared host-side runner helpers for Android hosted push/SIP wake fixtures."""

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import signal
import stat
import subprocess
import time

PACKAGE = "org.dringg.phone.dev"
TEST_PACKAGE = PACKAGE + ".test"
RUNNER = TEST_PACKAGE + "/androidx.test.runner.AndroidJUnitRunner"
INSTALLATION = re.compile(r"ins_[0-9a-f]{32}\Z")
STOP_SIGNALS = (signal.SIGINT, signal.SIGTERM, signal.SIGHUP)
ALLOWED_PRIVATE_DIRS = frozenset({"no_backup/hosted-push-wake", "no_backup/hosted-sip-wake"})


def build_parser(description):
    parser = argparse.ArgumentParser(description=description)
    parser.add_argument("--invite-file", required=True, help="Private mode0600 one-time invitation file; contents never enter argv")
    parser.add_argument("--owned-debug-fixture", action="store_true", help="Confirm these preinstalled debug APKs/data belong to this disposable test; uninstall after successful revocation")
    parser.add_argument("--adb", default=shutil.which("adb") or str(Path.home() / "Library/Android/sdk/platform-tools/adb"))
    parser.add_argument("--serial")
    parser.add_argument("--ssh-host", default="dringg-deploy")
    parser.add_argument("--container", default="dringgphone-gateway-1")
    parser.add_argument("--report", help="New credential-free JSON evidence file; never overwrite an existing artifact")
    return parser


def _stop_fixture(signum, frame):
    raise RuntimeError()


def install_stop_handlers():
    for stop_signal in STOP_SIGNALS:
        signal.signal(stop_signal, _stop_fixture)


def ignore_stop_signals():
    for stop_signal in STOP_SIGNALS:
        signal.signal(stop_signal, signal.SIG_IGN)


def command(arguments, *, content=None, timeout=15, allowed_failure=False):
    result = subprocess.run(arguments, input=content, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout, check=False)
    if len(result.stdout) > 4 * 1024 * 1024 or len(result.stderr) > 1024 * 1024:
        raise RuntimeError()
    if result.returncode and not allowed_failure:
        raise RuntimeError()
    return result


def adb(adb_prefix, *arguments, content=None, timeout=15, allowed_failure=False):
    return command(list(adb_prefix) + list(arguments), content=content, timeout=timeout, allowed_failure=allowed_failure)


def preflight_checks(args, helper, adb_prefix, marker_fn):
    if not args.owned_debug_fixture or not helper.is_file():
        raise RuntimeError()
    if (args.ssh_host.startswith("-") or args.container.startswith("-") or
            not re.fullmatch(r"[A-Za-z0-9_.@-]{1,128}", args.ssh_host) or
            not re.fullmatch(r"[A-Za-z0-9_.-]{1,128}", args.container)):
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
        if not adb(adb_prefix, "shell", "pm", "path", package).stdout.startswith(b"package:"):
            raise RuntimeError()
    if marker_fn() is not None:
        raise RuntimeError()


def pid(adb_fn):
    result = adb_fn("shell", "pidof", PACKAGE, allowed_failure=True)
    value = result.stdout.decode("ascii", errors="ignore").strip()
    if not value:
        return None
    if not re.fullmatch(r"[0-9]+", value):
        raise RuntimeError()
    return int(value)


def is_stopped(adb_fn, evidence):
    dump = adb_fn("shell", "dumpsys", "package", PACKAGE).stdout.decode("utf-8", errors="replace")
    # Android also prints bare "User 0:" headings for unrelated package metadata.
    states = re.findall(r"(?m)^\s*User 0:[^\r\n]*\bstopped=(true|false)\b", dump)
    if len(states) != 1:
        evidence["failure_reason"] = "package_stopped_field_missing" if not states else "package_stopped_field_ambiguous"
        raise RuntimeError()
    return states[0] == "true"


def ordinary_process_death(adb_fn, evidence, *, pid_fn=None, monotonic=time.monotonic, sleep=time.sleep):
    get_pid = pid_fn or (lambda: pid(adb_fn))
    if is_stopped(adb_fn, evidence):
        evidence["failure_reason"] = "package_stopped_before_death"
        raise RuntimeError()
    method = "am_kill"
    deadline = monotonic() + 8
    while get_pid() is not None and monotonic() < deadline:
        # Instrumentation teardown can temporarily keep the target above cached priority.
        adb_fn("shell", "am", "kill", PACKAGE)
        sleep(0.25)
    target = get_pid()
    if target is not None:
        # Simulate an OS memory kill under this disposable debug app's own UID. Validate its
        # exact process name first; run-as cannot signal an unrelated UID if the PID races.
        name = adb_fn("shell", "-T", "run-as", PACKAGE, "cat", f"/proc/{target}/cmdline", allowed_failure=True)
        if name.returncode or name.stdout.split(b"\0", 1)[0] != PACKAGE.encode():
            if get_pid() is not None:
                evidence["failure_reason"] = "debug_process_identity_unavailable"
                raise RuntimeError()
        else:
            method = "debug_uid_sigkill"
            result = adb_fn("shell", "-T", "run-as", PACKAGE, "/system/bin/kill", "-9", str(target), allowed_failure=True)
            if result.returncode and get_pid() is not None:
                evidence["failure_reason"] = "debug_uid_signal_failed"
                raise RuntimeError()
    evidence["process_death_method"] = method
    deadline = monotonic() + 5
    while get_pid() is not None:
        if monotonic() >= deadline:
            evidence["failure_reason"] = "package_process_survived_death"
            raise RuntimeError()
        sleep(0.2)
    if is_stopped(adb_fn, evidence):
        evidence["failure_reason"] = "package_stopped_after_death"
        raise RuntimeError()


def observations(adb_fn):
    # Capture metadata in memory only. Never use --noredact, logcat, a bugreport or a notification snapshot artifact.
    services = adb_fn("shell", "dumpsys", "activity", "services", PACKAGE).stdout.decode("utf-8", errors="replace")
    notices = adb_fn("shell", "dumpsys", "notification").stdout.decode("utf-8", errors="replace")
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


def read_private_invitation(invite_file):
    descriptor = os.open(invite_file, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0))
    with os.fdopen(descriptor, "rb") as source:
        information = os.fstat(source.fileno())
        if not stat.S_ISREG(information.st_mode) or information.st_mode & 0o077 or information.st_uid != os.getuid():
            raise RuntimeError()
        invitation = source.read(97)
    if not re.fullmatch(rb"dgi_[A-Za-z0-9_-]{43}\s*", invitation) or len(invitation) > 96:
        raise RuntimeError()
    return invitation


def inject_private_invitation(adb_fn, private_dir, invitation):
    if private_dir not in ALLOWED_PRIVATE_DIRS:
        raise RuntimeError()
    # Fixed shell command only; the invitation is stdin, never interpolated into a command or argument.
    adb_fn("exec-in", "run-as", PACKAGE, "sh", "-c",
           f"umask 077; mkdir -p {private_dir}; cat > {private_dir}/invite", content=invitation)
    # exec-in has the same exit-status limitation. Check fixed-path metadata without reading its contents.
    written_size = adb_fn("shell", "-T", "run-as", PACKAGE, "stat", "-c", "%s", f"{private_dir}/invite").stdout.strip()
    if not re.fullmatch(rb"[0-9]{1,3}", written_size) or int(written_size) != len(invitation):
        raise RuntimeError()


def wait_for_lease_expiry(adb_fn, *, timeout=45, monotonic=time.monotonic, sleep=time.sleep):
    observed = monotonic()
    deadline = observed + timeout
    while True:
        foreground, status, incoming = observations(adb_fn)
        if incoming:
            raise RuntimeError()
        if not foreground and not status:
            return round(monotonic() - observed, 1)
        if monotonic() >= deadline:
            raise RuntimeError()
        sleep(0.25)


def uninstall_debug_fixture(adb_fn, *, fixture_touched, revoked, owned_debug_fixture):
    uninstalled = False
    if fixture_touched and revoked and owned_debug_fixture:
        try:
            # Both names are fixed debug-only constants. Production org.dringg.phone is never cleared or uninstalled.
            results = [adb_fn("uninstall", package, allowed_failure=True) for package in (TEST_PACKAGE, PACKAGE)]
            uninstalled = all(result.returncode == 0 for result in results)
        except Exception:
            pass
    return uninstalled


def emit_report(report_path, *, passed, evidence, not_verified):
    report = {
        "result": "passed" if passed else "failed",
        "evidence": evidence,
        "not_verified": not_verified,
    }
    if report_path:
        try:
            descriptor = os.open(report_path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            with os.fdopen(descriptor, "w") as target:
                json.dump(report, target, sort_keys=True)
        except Exception:
            report["result"] = "failed"
            report["evidence"]["evidence_file_unavailable"] = True
    print(json.dumps(report, sort_keys=True))
    return 0 if report["result"] == "passed" else 1
