#!/usr/bin/env python3
"""Private trusted operator fixture: Local channel -> actual AGI/FCM -> Android SIP.

No HTTP route, no provider credential on argv, no firewall change. Guarded cleanup can touch only a fresh sole
installation with zero accounts (partial setup) or exactly the owned-IP synthetic account selected by its UUID.
"""

from __future__ import annotations

import json
import contextlib
import fcntl
import os
from pathlib import Path
import re
import subprocess
import stat
import sys
import time
from uuid import UUID

sys.path.insert(0, "/opt/dringg/hosted")
if "__file__" in globals() and __file__ != "<stdin>":
    sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

OWNED_HOST = "193.180.212.233"
USERNAME_PREFIX = "dg_sip_fixture_"
PASSWORD_PREFIX = "fixture-only-"
INSTALLATION = re.compile(r"ins_[0-9a-f]{32}\Z", re.ASCII)
ACCOUNT = re.compile(r"acc_[0-9a-f]{32}\Z", re.ASCII)
RUNTIME = Path("/run/dringg")


def canonical_uuid(value):
    parsed = str(UUID(value))
    if value != parsed:
        raise ValueError()
    return parsed


def module_available():
    directories = [Path("/usr/lib/asterisk/modules"), *Path("/usr/lib").glob("*/asterisk/modules")]
    return any((directory / "res_clioriginate.so").is_file() for directory in directories)


def fixture_record(registry, installation, client_id, *, allow_empty=False, require_token=True):
    if not registry._db.in_transaction:
        raise ValueError()
    row = registry._db.execute("SELECT id,tenant,created FROM installations WHERE id=?", (installation,)).fetchone()
    if row is None:
        return None
    if not 0 <= time.time() - row["created"] <= 3600:
        raise ValueError()
    if registry._db.execute("SELECT COUNT(*) FROM installations WHERE tenant=?", (row["tenant"],)).fetchone()[0] != 1:
        raise ValueError()
    accounts = registry._db.execute("SELECT * FROM accounts WHERE tenant=?", (row["tenant"],)).fetchall()
    if not accounts and allow_empty:
        return {"installation": row, "account": None, "endpoints": []}
    if len(accounts) != 1:
        raise ValueError()
    account = accounts[0]
    if not ACCOUNT.fullmatch(account["id"]) or account["client_account_id"] != client_id or account["label"] != "Dringg live SIP fixture":
        raise ValueError()
    provider = registry._provider(account)
    expected_username = USERNAME_PREFIX + client_id.replace("-", "")[:16]
    password = provider.get("password", "")
    if (provider.get("host") != OWNED_HOST or provider.get("port") != 5060 or provider.get("transport") != "udp" or
            provider.get("domain") != OWNED_HOST or provider.get("username") != expected_username or
            provider.get("auth_username") != expected_username or provider.get("outbound_proxy") is not None or
            provider.get("srtp") != "no" or provider.get("registration_expiry") != 300 or
            provider.get("resolved_addresses") != [OWNED_HOST] or not isinstance(password, str) or
            not password.startswith(PASSWORD_PREFIX)):
        raise ValueError()
    canonical_uuid(password[len(PASSWORD_PREFIX):])
    endpoints = registry.account_device_endpoints(account["id"])
    if len(endpoints) != 1 or not re.fullmatch(r"dgp_[0-9a-f]{32}", endpoints[0]):
        raise ValueError()
    if require_token and registry._db.execute("SELECT 1 FROM tokens WHERE installation=?", (installation,)).fetchone() is None:
        raise ValueError()
    return {"installation": row, "account": account, "endpoints": endpoints}


def cli(command, timeout=5):
    allowed = command in {"module show like res_clioriginate.so", "module load res_clioriginate.so",
                          "module unload res_clioriginate.so", "core show channels concise"}
    allowed |= bool(re.fullmatch(r"channel originate Local/s@dgh_in_[0-9a-f]{32}/n application Wait 60", command))
    allowed |= bool(re.fullmatch(r"channel request hangup Local/s@dgh_in_[0-9a-f]{32}-[0-9a-f]+;[12]", command))
    if not allowed or not 0 < timeout <= 35:
        raise ValueError()
    result = subprocess.run(["asterisk", "-C", "/run/dringg/etc/asterisk.conf", "-rx", command],
                            capture_output=True, text=True, timeout=timeout, check=False)
    if result.returncode or len(result.stdout) > 65536 or len(result.stderr) > 65536:
        raise ValueError()
    if any(marker in result.stdout.lower() for marker in ("no such command", "unable to connect", "error loading module", "unable to load module")):
        raise ValueError()
    return result.stdout


def fixture_channel_rows(account, *, endpoint=None, listing=None):
    expression = (re.compile(r"PJSIP/" + re.escape(endpoint) + r"-[0-9a-f]+\Z") if endpoint is not None else
                  re.compile(r"Local/s@dgh_in_" + re.escape(account[4:]) + r"-[0-9a-f]+;[12]\Z"))
    listing = cli("core show channels concise") if listing is None else listing
    return [line.split("!") for line in listing.splitlines()
            if expression.fullmatch(line.split("!", 1)[0])]


def fixture_channels(account):
    return sorted({fields[0] for fields in fixture_channel_rows(account)})


def originate_observed(account, endpoint, observed):
    """Only opaque fixture channel identities stay in memory; report bounded counts/booleans, never names."""
    seen = set()
    failed = False
    ringing = False

    def sample():
        nonlocal failed, ringing
        try:
            listing = cli("core show channels concise")
            for fields in fixture_channel_rows(account, endpoint=endpoint, listing=listing):
                if len(seen) < 64:
                    seen.add(fields[0])
                elif fields[0] not in seen:
                    failed = True
                ringing |= len(fields) > 4 and fields[4] == "Ringing"
            return bool(fixture_channel_rows(account, listing=listing))
        except Exception:
            failed = True
            return True

    # The CLI schedules originate asynchronously. Keep observing until the actual Local caller has ended.
    caller_seen = False
    deadline = time.monotonic() + 50
    try:
        cli("channel originate Local/s@dgh_in_" + account[4:] + "/n application Wait 60", timeout=35)
        while time.monotonic() < deadline:
            local_present = sample()
            caller_seen |= local_present
            if caller_seen and not local_present:
                break
            time.sleep(0.1)
        else:
            failed = True
    finally:
        observed.update(phone_channel_attempts=len(seen), phone_channel_monitor_complete=not failed and caller_seen,
                        phone_provisional_ringing_seen=ringing)


@contextlib.contextmanager
def module_guard():
    descriptor = os.open(RUNTIME / ".sip-fixture-module.lock", os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    with os.fdopen(descriptor, "r+b") as lock:
        info = os.fstat(lock.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077:
            raise ValueError()
        fcntl.flock(lock, fcntl.LOCK_EX)
        yield


def module_loaded():
    return any(line.strip().startswith("res_clioriginate.so ") for line in cli("module show like res_clioriginate.so").splitlines())


def ensure_module(account, client_id):
    with module_guard():
        marker = RUNTIME / (".sip-fixture-module-" + account)
        if module_loaded():
            return marker.exists()
        if not module_available():
            raise ValueError()
        descriptor = os.open(marker, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        with os.fdopen(descriptor, "w") as target:
            target.write(client_id)
        cli("module load res_clioriginate.so")
        if not module_loaded():
            raise ValueError()
        return True


def cleanup_module(account, client_id):
    with module_guard():
        marker = RUNTIME / (".sip-fixture-module-" + account)
        if not marker.exists():
            return True  # A pre-existing operator-loaded module never belongs to this fixture.
        descriptor = os.open(marker, os.O_RDONLY | os.O_NOFOLLOW)
        with os.fdopen(descriptor, "r") as source:
            info = os.fstat(source.fileno())
            if not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077 or source.read(64) != client_id:
                raise ValueError()
        if fixture_channels(account):
            return False
        if module_loaded():
            cli("module unload res_clioriginate.so")
        if module_loaded():
            return False
        marker.unlink()
        return True


def main(arguments=None):
    arguments = sys.argv[1:] if arguments is None else arguments
    check = arguments == ["check"]
    if not check and (len(arguments) != 5 or arguments[0] not in ("status", "originate", "cancel", "cleanup", "revoke") or
                      arguments[1] != "--installation" or not INSTALLATION.fullmatch(arguments[2]) or arguments[3] != "--client-account"):
        print(json.dumps({"ok": False, "reason": "invalid_synthetic_fixture_request"}))
        return 2
    registry = None
    loaded_module = False
    account = client_id = None
    observed = {}
    phase = "load_runtime"
    try:
        from config_worker import AsteriskControl
        from crypto import load_key
        from registry import Principal, Registry
        if (os.environ.get("DG_FIREBASE_PROJECT_ID") != "dringgphone" or os.environ.get("DG_GATEWAY_PUBLIC_ADDRESS") != OWNED_HOST or
                os.environ.get("DG_GATEWAY_SIP_HOST") != "phone.dringg.com" or not callable(getattr(Registry, "_revoke_installation", None))):
            raise ValueError()
        if check:
            phase = "check_originate_module"
            if not module_available():
                raise ValueError()
            print(json.dumps({"ok": True, "synthetic_provider_only": True, "originate_module_available": True}))
            return 0
        client_id = canonical_uuid(arguments[4])
        operation, installation = arguments[0], arguments[2]
        phase = "open_registry"
        registry = Registry(os.environ["DG_GATEWAY_DATABASE"], load_key(os.environ["DG_GATEWAY_KEY_FILE"]), sip_host="phone.dringg.com")
        phase = "guard_synthetic_fixture"
        with registry._transaction():
            record = fixture_record(registry, installation, client_id, allow_empty=operation == "revoke", require_token=operation in ("status", "originate"))
            if operation == "revoke":
                phase = "revoke_synthetic_fixture"
                if record is not None:
                    row = record["installation"]
                    registry._revoke_installation(Principal(row["tenant"], row["id"]))
                print(json.dumps({"ok": True, "revoked": True}))
                return 0
            if record is None or record["account"] is None:
                raise ValueError()
            account = record["account"]["id"]
            upstream_registered = record["account"]["status"] == "registered"
            endpoints = record["endpoints"]
            if upstream_registered:
                raise ValueError()
            calls = registry._db.execute("SELECT state FROM calls WHERE account=? ORDER BY created DESC", (account,)).fetchall()
        if operation == "status":
            phase = "read_native_status"
            contacts = AsteriskControl().tls_contacts()
            phone_channels = fixture_channel_rows(account, endpoint=endpoints[0])
            print(json.dumps({"ok": True, "account_id": account, "phone_contact": endpoints[0] in contacts,
                              "upstream_registered": False, "call_created": bool(calls),
                              "call_state": calls[0]["state"] if calls else None, "local_channels": len(fixture_channels(account)),
                              "phone_channels": len(phone_channels),
                              "phone_provisional_ringing_seen": any(len(fields) > 4 and fields[4] == "Ringing" for fields in phone_channels)}))
            return 0
        if operation == "cancel":
            phase = "cancel_synthetic_channels"
            channels = fixture_channels(account)
            for channel in channels:
                cli("channel request hangup " + channel)
            print(json.dumps({"ok": True, "account_id": account, "cancelled_channels": len(channels)}))
            return 0
        if operation == "cleanup":
            phase = "cleanup_owned_module"
            print(json.dumps({"ok": True, "account_id": account, "module_cleanup_confirmed": cleanup_module(account, client_id)}))
            return 0
        phase = "check_empty_call_and_contact"
        if calls or endpoints[0] in AsteriskControl().tls_contacts():
            raise ValueError()
        phase = "load_owned_originate_module"
        loaded_module = ensure_module(account, client_id)
        phase = "originate_synthetic_local_channel"
        originate_observed(account, endpoints[0], observed)
        print(json.dumps({"ok": True, "account_id": account, "local_originate_completed": True,
                          "actual_call_worker_path": True, "synthetic_provider_only": True,
                          "temporary_module_owned": loaded_module, **observed}))
        return 0
    except Exception:
        print(json.dumps({"ok": False, "reason": "synthetic_sip_fixture_unavailable", "failure_phase": phase, **observed}))
        return 1
    finally:
        if loaded_module:
            try:
                cleanup_module(account, client_id)
            except Exception:
                pass
        if registry is not None:
            registry.close()


if __name__ == "__main__":
    raise SystemExit(main())
