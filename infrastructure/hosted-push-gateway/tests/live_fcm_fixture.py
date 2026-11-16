#!/usr/bin/env python3
"""Private operator-only live FCM fixture. Never expose this helper as an HTTP route.

Stream source to `docker exec -i <gateway> python3 - send --installation ins_<hex>`.
Only the nonsecret installation ID is an argument. The encrypted token and sender
credential are read inside the service and never emitted, logged or put in argv.
The helper refuses installations older than one hour, paired tenants and tenants
with any SIP/provider account. It can therefore touch only a fresh empty test fixture.
"""

from __future__ import annotations

import json
import os
from pathlib import Path
import re
import sys
import time
from uuid import uuid4

sys.path.insert(0, "/opt/dringg/hosted")
if "__file__" in globals() and __file__ != "<stdin>":
    sys.path.insert(0, str(Path(__file__).resolve().parent.parent))


INSTALLATION = re.compile(r"ins_[0-9a-f]{32}\Z", re.ASCII)


def _fixture_record(registry, installation):
    """Caller must hold BEGIN IMMEDIATE through both these guards and revocation."""
    if not registry._db.in_transaction:
        raise ValueError()
    row = registry._db.execute("SELECT i.id,i.tenant,i.created,t.revision,t.secret FROM installations i LEFT JOIN tokens t ON t.installation=i.id WHERE i.id=?", (installation,)).fetchone()
    if row is None:
        return None
    if not 0 <= time.time() - row["created"] <= 3600:
        raise ValueError()
    if registry._db.execute("SELECT COUNT(*) FROM installations WHERE tenant=?", (row["tenant"],)).fetchone()[0] != 1:
        raise ValueError()
    if registry._db.execute("SELECT COUNT(*) FROM accounts WHERE tenant=?", (row["tenant"],)).fetchone()[0] != 0:
        raise ValueError()
    return row


def main(arguments=None) -> int:
    arguments = sys.argv[1:] if arguments is None else arguments
    check = arguments == ["check"]
    if not check and (len(arguments) != 3 or arguments[0] not in ("send", "revoke") or arguments[1] != "--installation" or
                      not INSTALLATION.fullmatch(arguments[2])):
        print(json.dumps({"ok": False, "reason": "invalid_fixture_request"}))
        return 2
    registry = None
    try:
        from crypto import load_key
        from push_sender import DeliveryStatus, FcmSender, ServiceAccountTokenProvider
        from registry import Principal, Registry

        if os.environ.get("DG_FIREBASE_PROJECT_ID") != "dringgphone":
            raise ValueError()
        if not callable(getattr(Registry, "_revoke_installation", None)):
            raise ValueError()
        registry = Registry(os.environ["DG_GATEWAY_DATABASE"], load_key(os.environ["DG_GATEWAY_KEY_FILE"]),
                            sip_host=os.environ["DG_GATEWAY_SIP_HOST"])
        if check:
            print(json.dumps({"ok": True, "revoke_guard_supported": True}))
            return 0
        revoked = False
        with registry._transaction():
            row = _fixture_record(registry, arguments[2])
            if row is None:
                if arguments[0] == "revoke":
                    revoked = True
                else:
                    raise ValueError()
            elif arguments[0] == "revoke":
                # Reuse the registry's internal mutation while this same transaction still owns the guards.
                registry._revoke_installation(Principal(row["tenant"], row["id"]))
                revoked = True
            else:
                if row["secret"] is None:
                    raise ValueError()
                token = registry.vault.open(row["secret"], row["tenant"], row["id"], "fcm-token", row["revision"])["token"]
        if revoked:
            print(json.dumps({"ok": True, "revoked": True}))
            return 0
        credentials = ServiceAccountTokenProvider(os.environ["DG_FCM_SERVICE_ACCOUNT_FILE"])
        sender = FcmSender("dringgphone", credentials)
        result = sender.send(token, str(uuid4()), "", "", int(time.time()))
        accepted = result.status == DeliveryStatus.ACCEPTED
        print(json.dumps({"ok": accepted, "accepted": accepted, "transport": "fcm-http-v1", "data_only": True}))
        return 0 if accepted else 1
    except Exception:
        # Secret-bearing exceptions/rows/HTTP responses never enter stdout or stderr.
        print(json.dumps({"ok": False, "reason": "live_fixture_operation_unavailable"}))
        return 1
    finally:
        if registry is not None:
            registry.close()


if __name__ == "__main__":
    raise SystemExit(main())
