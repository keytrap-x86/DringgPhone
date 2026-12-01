"""Disposable loopback-only gateway for the desktop call-handoff end-to-end test.

The real Registry and GatewayServer on 127.0.0.1 (ephemeral port) with a temporary database: three synthetic installations
(source, target, second target) enrolled through the real API and sharing one account. No provider, DNS or remote host is
contacted (the provider validator's resolver is replaced). Nothing is logged.

stdout, first line: {"port", "account_id", "installations": {name: {"id", "bearer"}}}. Then commands on stdin, one per line,
each answered by one "ok" line: "advance <seconds>" moves the gateway clock, "sync" renews the realtime lease of every
installation (so peers are online), "quit" stops. Driven by apps/desktop-mygo/internal/core/intents/handoff_gateway_e2e_test.go.
"""

import json
import sys
import tempfile
import threading
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from registry import Registry  # noqa: E402
from server import GatewayServer  # noqa: E402
from validation import ProviderValidator  # noqa: E402


def main():
    offset = [0.0]
    with tempfile.TemporaryDirectory() as directory:
        registry = Registry(str(Path(directory) / "registry.sqlite"), bytes(range(32)), sip_host="gateway.example.com",
                            clock=lambda: time.time() + offset[0],
                            validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
        source_credentials = registry.enroll(registry.create_invite(), "Desktop A")
        source = registry.authenticate(source_credentials["bearer"])
        account = registry.create_account(source, {"label": "Office", "provider": {
            "host": "sip.example.com", "username": "Synthetic", "password": "NeverReturned"}})["id"]
        installations = {"source": source_credentials}
        for name in ("target", "other"):
            installations[name] = registry.enroll(registry.pairing_invite(source)["invite"], "Desktop " + name)
        principals = {name: registry.authenticate(c["bearer"]) for name, c in installations.items()}
        server = GatewayServer(("127.0.0.1", 0), registry, configuration_waiter=lambda generation, timeout: True)
        thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01}, daemon=True)
        thread.start()
        print(json.dumps({"port": server.server_address[1], "account_id": account,
                          "installations": {n: {"id": c["installation_id"], "bearer": c["bearer"]} for n, c in installations.items()}}),
              flush=True)
        for line in sys.stdin:
            words = line.split()
            if not words or words[0] == "quit":
                break
            if words[0] == "advance":
                offset[0] += float(words[1])
            elif words[0] == "sync":
                for name, principal in principals.items():
                    registry.realtime_sync(principal, {"kind": "desktop", "name": "Desktop " + name, "ready_accounts": []})
            print("ok", flush=True)
        server.shutdown()
        server.server_close()
        registry.close()


if __name__ == "__main__":
    main()
