#!/usr/bin/env python3
"""Host-only DringgPhone TLS copy hook. Never reloads Caddy or restarts another service."""

import argparse
import fcntl
import json
import os
import pwd
import socket
import ssl
import stat
import subprocess
import sys
import tempfile
import time
from pathlib import Path

DOMAIN = "phone.dringg.com"
SOURCE = Path("/var/lib/caddy/.local/share/caddy/certificates/acme-v02.api.letsencrypt.org-directory") / DOMAIN
TARGET = Path("/docker_services/dringgphone/secrets")
CONTAINER = "dringgphone-gateway-1"
PENDING = ".tls-restart-pending"
LOCK = "/run/lock/dringgphone-tls.lock"


class TlsError(RuntimeError):
    """Fixed diagnostic only; subprocess output and secret values are never attached."""


def under_lock(action, *, lock_path=LOCK):
    descriptor = os.open(lock_path, os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    with os.fdopen(descriptor, "r+b") as lock:
        info = os.fstat(lock.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid() or info.st_mode & 0o022:
            raise TlsError("TLS lock ownership requires operator review")
        fcntl.flock(lock, fcntl.LOCK_EX)
        return action()


def command(arguments, *, timeout=5):
    try:
        result = subprocess.run(arguments, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                stderr=subprocess.DEVNULL, timeout=timeout, check=False)
    except (OSError, subprocess.TimeoutExpired):
        raise TlsError("TLS hook command unavailable") from None
    if result.returncode or len(result.stdout) > 65536:
        raise TlsError("TLS hook command failed")
    return result.stdout


def read_regular(path, maximum, *, private=False, allowed_owners=None):
    try:
        info = path.stat(follow_symlinks=False)
        if (not stat.S_ISREG(info.st_mode) or info.st_size > maximum or
                private and (info.st_mode & 0o077 or allowed_owners is not None and info.st_uid not in allowed_owners)):
            raise TlsError("TLS file permissions or format require operator review")
        with path.open("rb") as source:
            data = source.read(maximum + 1)
        if len(data) > maximum:
            raise TlsError("TLS file exceeds limit")
        return data
    except OSError:
        raise TlsError("TLS files are unavailable") from None


def validated_pair(directory=SOURCE, *, runner=command, allowed_owners=None, openssl="/usr/bin/openssl"):
    certificate = directory / (DOMAIN + ".crt")
    private_key = directory / (DOMAIN + ".key")
    if allowed_owners is None:
        try:
            allowed_owners = {0, pwd.getpwnam("caddy").pw_uid}
        except KeyError:
            raise TlsError("Caddy service identity unavailable") from None
    chain = read_regular(certificate, 65536)
    key = read_regular(private_key, 32768, private=True, allowed_owners=allowed_owners)
    # Validate the captured bytes, not paths Caddy might rotate after our read. A mixed old/new read fails closed.
    with tempfile.TemporaryDirectory(prefix="dringgphone-tls-validate-") as temporary:
        captured_certificate = Path(temporary) / "chain.pem"
        captured_key = Path(temporary) / "key.pem"
        for path, value in ((captured_certificate, chain), (captured_key, key)):
            descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            with os.fdopen(descriptor, "wb") as target:
                target.write(value)
        runner([openssl, "x509", "-in", str(captured_certificate), "-noout", "-checkhost", DOMAIN])
        runner([openssl, "x509", "-in", str(captured_certificate), "-noout", "-checkend", "604800"])
        certificate_public = runner([openssl, "x509", "-in", str(captured_certificate), "-pubkey", "-noout"])
        key_public = runner([openssl, "pkey", "-in", str(captured_key), "-pubout"])
        if certificate_public.strip() != key_public.strip():
            raise TlsError("TLS certificate and key do not match")
    return chain, key


def container_running(*, runner=command):
    # Query only this Compose service, with no environment variables or authentication configuration.
    template = '{"running":{{json .State.Running}},"labels":{{json .Config.Labels}}}'
    try:
        data = json.loads(runner(["/usr/bin/docker", "container", "inspect", "--format", template, CONTAINER]))
    except (ValueError, TlsError):
        # No automatic start: initial deployment uses --copy-only and is coordinated separately.
        raise TlsError("DringgPhone container state unavailable; use copy-only for initial setup") from None
    labels = data.get("labels") or {}
    if labels.get("com.docker.compose.project") != "dringgphone" or labels.get("com.docker.compose.service") != "gateway":
        raise TlsError("Container ownership does not match DringgPhone")
    return data.get("running") is True


def request_idle_restart(*, runner=command):
    # systemd owns the blocking native request. Repeated starts reuse an already-activating oneshot job.
    runner(["/usr/bin/systemctl", "start", "--no-block", "dringgphone-tls-idle-restart.service"])


def served_certificate_matches(target=TARGET):
    try:
        expected = command(["/usr/bin/openssl", "x509", "-in", str(target / "fullchain.pem"), "-outform", "DER"])
        context = ssl.create_default_context()
        with socket.create_connection(("127.0.0.1", 5061), timeout=2) as connection:
            with context.wrap_socket(connection, server_hostname=DOMAIN) as secure:
                return secure.getpeercert(binary_form=True) == expected
    except (OSError, ssl.SSLError, TlsError):
        return False


def restart_completed(target=TARGET):
    deadline = time.monotonic() + 20
    while not served_certificate_matches(target):
        if time.monotonic() >= deadline:
            raise TlsError("Renewed SIP certificate is not yet verified")
        time.sleep(0.5)
    (target / PENDING).unlink(missing_ok=True)
    return "Verified DringgPhone serves the staged SIP certificate"


def replace_private(path, value, *, owner=100, group=100):
    descriptor, temporary = tempfile.mkstemp(prefix=".tls-", dir=path.parent)
    try:
        with os.fdopen(descriptor, "wb") as destination:
            os.fchown(destination.fileno(), owner, group)
            os.fchmod(destination.fileno(), 0o600)
            destination.write(value)
            destination.flush()
            os.fsync(destination.fileno())
        os.replace(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def update_pair(chain, key, *, target=TARGET, copy_only=False, runner=command, owner=100, group=100):
    if target.is_symlink() or not target.is_dir():
        raise TlsError("DringgPhone secret directory unavailable")
    os.chown(target, owner, group)
    os.chmod(target, 0o700)
    files = {target / "fullchain.pem": chain, target / "privkey.pem": key}
    previous, changed = {}, False
    for path, value in files.items():
        if path.is_symlink():
            raise TlsError("TLS target must not be a symbolic link")
        previous[path] = read_regular(path, 65536) if path.exists() else None
        info = path.stat() if path.exists() else None
        changed |= previous[path] != value or info is None or info.st_uid != owner or info.st_gid != group or info.st_mode & 0o777 != 0o600
    pending = target / PENDING
    if pending.is_symlink():
        raise TlsError("TLS pending marker must not be a symbolic link")
    retry = not copy_only and pending.exists()
    if not changed and retry and served_certificate_matches(target):
        pending.unlink()
        return "Verified DringgPhone serves the staged SIP certificate"
    if not changed and not retry:
        return "TLS files unchanged"
    running = False if copy_only else container_running(runner=runner)
    try:
        if changed:
            for path, value in files.items():
                replace_private(path, value, owner=owner, group=group)
    except Exception:
        for path, value in previous.items():
            if value is None:
                path.unlink(missing_ok=True)
            else:
                replace_private(path, value, owner=owner, group=group)
        raise TlsError("TLS copy failed before restart submission; prior files restored") from None
    if running:
        try:
            replace_private(pending, b"restart-required\n", owner=owner, group=group)
            request_idle_restart(runner=runner)
        except Exception:
            # A submission timeout is ambiguous: the native restart may already be queued. Keep the valid NEW pair.
            raise TlsError("Validated TLS files preserved; idle restart remains pending operator review") from None
        return "DringgPhone TLS files updated; managed restart requested when idle"
    return "DringgPhone TLS files staged; no service started"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--copy-only", action="store_true", help="Initial setup: stage validated files without any restart request")
    parser.add_argument("--verify-container", action="store_true", help="Check only the fixed running Compose service before a managed native request")
    parser.add_argument("--restart-completed", action="store_true", help="Verify the served SIP leaf before clearing a pending restart marker")
    args = parser.parse_args()
    if os.geteuid() != 0:
        print("TLS hook requires the host administrator", file=sys.stderr)
        return 1
    os.umask(0o077)
    try:
        if args.verify_container:
            if not container_running():
                raise TlsError("DringgPhone gateway is not running")
            print("Verified the running DringgPhone Compose service", flush=True)
            return 0
        if args.restart_completed:
            # Verification and marker removal must share the copy lock: never clear a newer renewal's marker.
            print(under_lock(restart_completed), flush=True)
            return 0
        def update():
            chain, key = validated_pair()
            return update_pair(chain, key, copy_only=args.copy_only)
        print(under_lock(update), flush=True)
        return 0
    except Exception:
        print("DringgPhone TLS renewal unavailable; operator review required", file=sys.stderr, flush=True)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
