"""Upgrade of an EXISTING registry (captured from the pre-handoff code, schema user_version 9) by the current code.
The fixture is a SQL dump of a database built by the committed code; regenerate it only for a future schema change."""

import os
import shutil
import sqlite3
import tempfile
import unittest
from pathlib import Path

from registry import Registry
from server import Api
from validation import ProviderValidator

FIXTURE = Path(__file__).with_name("fixtures") / "registry_pre_handoff.sql"
KEY = b"k" * 32
VOLATILE = {"metadata", "realtime_devices"}


def tables(path):
    connection = sqlite3.connect(path)
    try:
        return {name: sorted(map(repr, connection.execute("SELECT * FROM " + name).fetchall())) for (name,) in connection.execute(
            "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'").fetchall()}
    finally:
        connection.close()


class UpgradeTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        text = FIXTURE.read_text()
        self.account, self.bearer_a, self.bearer_b = (next(l for l in text.splitlines() if l.startswith("-- " + k)).split()[-1]
                                                      for k in ("account", "bearer-a", "bearer-b"))
        self.clean = str(Path(self.directory.name) / "clean.sqlite")
        connection = sqlite3.connect(self.clean)
        connection.executescript(text)
        connection.close()
        # A copy taken while the writer is still open: its WAL and shared-memory files are present, never closed cleanly.
        self.unclean = str(Path(self.directory.name) / "unclean.sqlite")
        live = sqlite3.connect(self.clean)
        live.execute("PRAGMA journal_mode=WAL")
        live.execute("UPDATE metadata SET value=value WHERE key='realtime_revision'")
        for suffix in ("", "-wal", "-shm"):
            if os.path.exists(self.clean + suffix):
                shutil.copy(self.clean + suffix, self.unclean + suffix)
        live.close()
        for path in (self.clean, self.unclean):
            os.chmod(path, 0o600)

    def open(self, path):
        registry = Registry(path, KEY, sip_host="gateway.example.com",
                            validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
        self.addCleanup(registry.close)
        return registry

    def test_both_copies_upgrade_in_place_and_serve_a_handoff(self):
        for path in (self.clean, self.unclean):
            before = tables(path)
            self.assertNotIn("handoffs", before)
            registry = self.open(path)
            names = {row[0] for row in registry._db.execute("SELECT name FROM sqlite_master")}
            self.assertLessEqual({"handoffs", "handoff_targets", "handoffs_live"}, names)
            self.assertEqual(9, registry._db.execute("PRAGMA user_version").fetchone()[0])
            self.assertEqual(1, registry._db.execute("PRAGMA secure_delete").fetchone()[0])
            api = Api(registry, configuration_waiter=lambda generation, timeout: True)
            call = lambda bearer, action, body: api.dispatch("POST", "/v1/handoff/" + action, bearer, body)
            peers = call(self.bearer_a, "peers", {"account_id": self.account})[1]["devices"]
            self.assertEqual(1, len(peers))
            status, offered = call(self.bearer_a, "offer", {"account_id": self.account, "targets": [peers[0]["installation_id"]],
                                                            "slot": "7*1", "caller_name": "N", "caller_number": "1"})
            self.assertEqual(201, status)
            hid = {"handoff_id": offered["handoff_id"]}
            self.assertEqual(1, len(call(self.bearer_b, "list", {})[1]["handoffs"]))
            self.assertEqual((200, {"slot": "7*1"}), call(self.bearer_b, "claim", hid))
            self.assertEqual((200, {"state": "completed"}), call(self.bearer_b, "complete", hid))
            registry._wal_dirty = True
            registry._scrub_wal()
            self.assertFalse(registry._wal_dirty)
            registry.close()
            after = tables(path)
            for name, rows in before.items():
                if name not in VOLATILE:
                    self.assertEqual(rows, after[name], name)  # every pre-existing table, including master_preferences
            self.assertEqual(before["installations"], after["installations"])

    def test_new_tables_are_additive_only(self):
        # Rollback safety: the old code accepts user_version 9 and ignores unknown tables, so the version must not move
        # and no pre-existing table may change shape.
        registry = self.open(self.clean)
        self.assertEqual(9, registry._db.execute("PRAGMA user_version").fetchone()[0])
        old = sqlite3.connect(":memory:")
        old.executescript(FIXTURE.read_text())
        old_schema = dict(old.execute("SELECT name,sql FROM sqlite_master WHERE type='table'").fetchall())
        new_schema = dict(registry._db.execute("SELECT name,sql FROM sqlite_master WHERE type='table'").fetchall())
        for name, sql in old_schema.items():
            self.assertEqual(sql, new_schema[name], name)


if __name__ == "__main__":
    unittest.main()
