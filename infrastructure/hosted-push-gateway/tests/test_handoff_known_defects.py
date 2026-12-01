"""Regression tests for defects found by the independent verification of 2026-12-01 (now fixed): implicit cascade
deletions of handoffs must not leave slot or caller data in the WAL."""

import os
import tempfile
import unittest
from pathlib import Path

from registry import Registry
from validation import ProviderValidator

SLOT, NAME, NUMBER = "98765", "Zqx Synthetic Caller", "+15550009876"


class HandoffWalScrubDefects(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.path = str(Path(self.directory.name) / "registry.sqlite")
        self.registry = Registry(self.path, os.urandom(32), sip_host="gateway.example.com",
                                 validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
        self.source = self.registry.authenticate(self.registry.enroll(self.registry.create_invite(), "Phone")["bearer"])
        self.account = self.registry.create_account(self.source, {"label": "Office", "provider": {
            "host": "sip.example.com", "username": "Synthetic", "password": "NeverReturned"}})["id"]
        self.target = self.registry.authenticate(
            self.registry.enroll(self.registry.pairing_invite(self.source)["invite"], "Target")["bearer"])

    def tearDown(self):
        self.registry.close()
        self.directory.cleanup()

    def test_revoking_the_source_of_a_live_offer_scrubs_the_wal(self):
        # Revoking the source cascade-deletes its live handoff; the WAL must be scrubbed so slot, caller name and number
        # do not stay in registry.sqlite-wal.
        self.registry.handoff_offer(self.source, {"account_id": self.account, "targets": [self.target.installation_id],
                                                  "slot": SLOT, "caller_name": NAME, "caller_number": NUMBER})
        self.registry.revoke_installation(self.source)
        self.registry.maintenance()  # the service's 2 s housekeeping pass; no request involved
        for suffix in ("", "-wal"):
            path = Path(self.path + suffix)
            data = path.read_bytes() if path.exists() else b""
            for secret in (SLOT, NAME, NUMBER):
                self.assertNotIn(secret.encode(), data, suffix or "main file")

    def test_forgetting_the_unused_presence_account_scrubs_the_wal(self):
        # delete_account only detaches hosted devices; the presence account (and its handoffs) goes via _forget_unused_account.
        self.registry.handoff_offer(self.source, {"account_id": self.account, "targets": [self.target.installation_id],
                                                  "slot": SLOT, "caller_name": NAME, "caller_number": NUMBER})
        with self.registry._transaction():
            self.registry._db.execute("DELETE FROM presence_members WHERE account=?", (self.account,))
            self.registry._forget_unused_account(self.account)
        self.registry.maintenance()
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM handoffs").fetchone()[0])
        for suffix in ("", "-wal"):
            path = Path(self.path + suffix)
            data = path.read_bytes() if path.exists() else b""
            for secret in (SLOT, NAME, NUMBER):
                self.assertNotIn(secret.encode(), data, suffix or "main file")


if __name__ == "__main__":
    unittest.main()
