"""Captures what the REAL gateway answers on /v1/handoff/* into a shared JSON fixture for the Android and iOS decoder tests.

The real Registry and GatewayServer run on 127.0.0.1 (ephemeral port) with a temporary database and a fixed clock; nothing
else is contacted (the provider validator's resolver is replaced). Every request body and every answer body is recorded
byte for byte as it crossed HTTP. Random ids (hof_/ins_/acc_) are renamed to deterministic valid ids in order of first
appearance (and generated in a fixed order), so the output is reproducible and test_handoff_contract.py can check the checked-in fixture is current.

    python tests/handoff_contract_capture.py            # prints the fixture
    python tests/handoff_contract_capture.py --write    # rewrites tests/handoff_contract.json

Consumers: apps/android/core-logic/src/test/kotlin/org/dringg/app/core/HandoffGatewayContractTest.kt and
apps/apple-shared/Tests/DringgAppCoreTests/HandoffGatewayContractTests.swift (both read tests/handoff_contract.json).
The desktop has its own live check (internal/realtime/handoff_gateway_contract_test.go).
"""

import http.client
import json
import re
import sys
import tempfile
import threading
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import registry as registry_module  # noqa: E402
from registry import Limits, Registry  # noqa: E402
from server import GatewayServer  # noqa: E402
from validation import ProviderValidator  # noqa: E402

FIXTURE = Path(__file__).resolve().parent / "handoff_contract.json"
SLOT = "8*71"
NAME, NUMBER = "Synthetic Caller", "+15550001234"
# 128 / 64 code points, with characters outside the BMP (two UTF-16 units each) and combining marks.
LONG_NAME = ("Zo\u00eb \U0001F600 \u65e5\u672c e\u0301 " * 16)[:128]
LONG_NUMBER = ("+1 555 \U0001D7D8 " * 8)[:64]
IDS = re.compile(r"(hof|ins|acc)_[0-9a-f]{32}")


def capture() -> dict:
    # Ids in creation order, so listings ordered by id (peers) are reproducible; renamed below anyway.
    counter = iter(range(1, 1 << 30))
    original_id, registry_module._id = registry_module._id, lambda prefix: "%s%032x" % (prefix, 0xa0000000 + next(counter))
    try:
        return _capture()
    finally:
        registry_module._id = original_id


def _capture() -> dict:
    now = [1700000000.0]
    exchanges = []
    with tempfile.TemporaryDirectory() as directory:
        registry = Registry(str(Path(directory) / "registry.sqlite"), bytes(range(32)), sip_host="gateway.example.com",
                            clock=lambda: now[0], validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]),
                            limits=Limits(devices_per_tenant=8))
        enrolled = {"source": registry.enroll(registry.create_invite(), "Desk\u200btop A")}
        source = registry.authenticate(enrolled["source"]["bearer"])
        account = registry.create_account(source, {"label": "Office", "provider": {
            "host": "sip.example.com", "username": "Synthetic", "password": "NeverReturned"}})["id"]
        # Names as enrolment/sync accept them (<= 80 UTF-8 bytes, no C0/DEL); the listing strips Cc/Cf/Zl/Zp.
        for key, name in (("target", "Phone\u0085 B"), ("other", "\u00e9" * 40), ("idle", "\u202e\u2028")):
            enrolled[key] = registry.enroll(registry.pairing_invite(source)["invite"], name)
        who = {key: registry.authenticate(c["bearer"]) for key, c in enrolled.items()}
        registry.realtime_sync(who["source"], {"kind": "desktop", "name": "Desk\u2029top A", "ready_accounts": []})
        registry.realtime_sync(who["target"], {"kind": "mobile", "name": "Phone\u200e B", "ready_accounts": []})
        registry.realtime_sync(who["other"], {"kind": "desktop", "name": "\u00e9" * 40, "ready_accounts": []})
        server = GatewayServer(("127.0.0.1", 0), registry, configuration_waiter=lambda generation, timeout: True)
        thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01}, daemon=True)
        thread.start()
        port = server.server_address[1]

        def post(label, key, action, body):
            raw = json.dumps(body, ensure_ascii=False, separators=(",", ":"))
            server.api.rates._entries.clear()
            connection = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
            connection.request("POST", "/v1/handoff/" + action, raw.encode(), {
                "Authorization": "Bearer " + enrolled[key]["bearer"], "Content-Type": "application/json"})
            response = connection.getresponse()
            answer = response.read().decode()
            connection.close()
            exchanges.append({"label": label, "action": action, "request": raw, "status": response.status, "response": answer})
            return json.loads(answer) if answer else None

        def sync(label, key, extra_headers):
            raw = json.dumps({"kind": "desktop", "name": "Desk top", "ready_accounts": []}, separators=(",", ":"))
            server.api.rates._entries.clear()
            connection = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
            headers = {"Authorization": "Bearer " + enrolled[key]["bearer"], "Content-Type": "application/json",
                       "X-Dringg-Realtime-Lease": "3"}
            headers.update(extra_headers)
            connection.request("POST", "/v1/realtime/sync", raw.encode(), headers)
            response = connection.getresponse()
            answer = response.read().decode()
            connection.close()
            exchanges.append({"label": label, "action": "sync", "headers": extra_headers, "request": raw,
                              "status": response.status, "response": answer})

        targets = [who["target"].installation_id, who["other"].installation_id]

        def offer(label, **overrides):
            body = {"account_id": account, "targets": targets, "slot": SLOT, "caller_name": NAME, "caller_number": NUMBER}
            body.update(overrides)
            return {"handoff_id": post(label, "source", "offer", body)["handoff_id"]}

        try:
            post("peers", "source", "peers", {"account_id": account})
            hid = offer("offer")
            post("list_offered_source", "source", "list", {})
            post("list_offered_target", "target", "list", {})
            post("claim", "target", "claim", hid)
            post("claim_retry_by_winner", "target", "claim", hid)
            post("claim_lost", "other", "claim", hid)
            post("cancel_after_claim", "source", "cancel", hid)
            post("list_claimed_source", "source", "list", {})
            post("complete", "target", "complete", hid)
            post("complete_again", "target", "complete", hid)
            post("list_completed_target", "target", "list", {})
            now[0] += 11  # the completed one leaves the listing

            hid = offer("offer_long_text", caller_name=LONG_NAME, caller_number=LONG_NUMBER)
            post("claim_for_release", "other", "claim", hid)
            post("release", "other", "release", hid)
            post("list_failed_source", "source", "list", {})
            now[0] += 11

            hid = offer("offer_empty_caller", caller_name="", caller_number="")
            post("decline_one", "target", "decline", hid)
            post("decline_last", "other", "decline", hid)
            post("list_declined_source", "source", "list", {})
            now[0] += 11

            hid = offer("offer_for_cancel")
            post("cancel", "source", "cancel", hid)
            post("cancel_again", "source", "cancel", hid)
            post("list_cancelled_target", "target", "list", {})
            now[0] += 11

            hid = offer("offer_for_expiry")
            now[0] += 21
            post("list_expired_source", "source", "list", {})
            post("claim_expired", "target", "claim", hid)
            now[0] += 11

            hid = offer("offer_claimer_leaves")
            post("claim_then_leave", "target", "claim", hid)
            with registry._transaction():
                registry._db.execute("DELETE FROM presence_members WHERE installation=?", (who["target"].installation_id,))
            post("list_claimed_by_departed_source", "source", "list", {})
            post("claim_not_found", "other", "claim", {"handoff_id": "hof_" + "0" * 32})
            post("claim_forbidden_source", "source", "claim", hid)
            post("offer_invalid_body", "source", "offer", {"account_id": account})
            sync("sync_without_handoff_header", "source", {})
            sync("sync_with_handoff_header", "source", {"X-Dringg-Realtime-Handoff": "1"})
        finally:
            server.shutdown()
            server.server_close()
            registry.close()
    names = {}

    def rename(match):
        value = match.group(0)
        if value not in names:
            names[value] = "%s_%032x" % (match.group(1), len(names) + 1)
        return names[value]

    for exchange in exchanges:
        exchange["request"] = IDS.sub(rename, exchange["request"])
        exchange["response"] = IDS.sub(rename, exchange["response"])
    return {"comment": "Generated by infrastructure/hosted-push-gateway/tests/handoff_contract_capture.py from the real "
                       "gateway code; do not edit by hand.", "slot": SLOT, "exchanges": exchanges}


def render(fixture: dict) -> str:
    return json.dumps(fixture, ensure_ascii=False, indent=1) + "\n"


if __name__ == "__main__":
    text = render(capture())
    if sys.argv[1:] == ["--write"]:
        FIXTURE.write_text(text, encoding="utf-8")
    else:
        sys.stdout.write(text)
