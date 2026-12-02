"""Independent rollout review probes for call handoff (shared rate bucket, global revision, WAL scrub). No service is contacted."""

import os
import sqlite3
import tempfile
import unittest
from pathlib import Path

from errors import GatewayError
from registry import Limits, Registry
from server import Api
from validation import ProviderValidator

SYNC = {"kind": "desktop", "name": "Desk", "ready_accounts": []}


class HandoffRolloutReviewTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.path = str(Path(self.directory.name) / "registry.sqlite")
        self.now = 1700000000.0
        self.registry = Registry(self.path, os.urandom(32), sip_host="gateway.example.com", clock=lambda: self.now,
                                 validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]),
                                 limits=Limits(devices_per_tenant=8))
        self.api = Api(self.registry, configuration_waiter=lambda generation, timeout: True)
        self.a = self.registry.enroll(self.registry.create_invite(), "Tenant A phone")
        self.b = self.registry.enroll(self.registry.create_invite(), "Tenant B phone")

    def tearDown(self):
        self.registry.close()
        self.directory.cleanup()

    def dispatch(self, bearer, path, body):
        try:
            return self.api.dispatch("POST", path, bearer, body)
        except GatewayError as error:
            return error.status, {"error": error.code}

    def test_unknown_handoff_route_does_not_consume_the_sync_budget(self):
        for _ in range(60):
            self.assertEqual(404, self.dispatch(self.a["bearer"], "/v1/handoff/unknown", {})[0])
        self.assertEqual(429, self.dispatch(self.a["bearer"], "/v1/handoff/unknown", {})[0])  # its own 60/min bucket
        for _ in range(120):
            self.assertEqual(200, self.dispatch(self.a["bearer"], "/v1/realtime/sync", SYNC)[0])
        self.assertEqual(429, self.dispatch(self.a["bearer"], "/v1/realtime/sync", SYNC)[0])  # sync keeps its own 120/min

    def test_a_burst_of_handoff_lists_never_starves_sync(self):
        statuses = [self.dispatch(self.a["bearer"], "/v1/handoff/list", {})[0] for _ in range(200)]
        self.assertEqual(60, statuses.count(200))
        self.assertEqual(140, statuses.count(429))
        self.assertEqual([200] * 100, [self.dispatch(self.a["bearer"], "/v1/realtime/sync", SYNC)[0] for _ in range(100)])

    def test_handoff_429_carries_retry_after(self):
        try:
            for _ in range(61):
                self.api.dispatch("POST", "/v1/handoff/list", self.a["bearer"], {})
        except GatewayError as error:
            self.assertEqual((429, "rate_limited"), (error.status, error.code))
            self.assertGreaterEqual(error.retry_after, 1)  # the Handler sends it as the Retry-After header
        else:
            self.fail("expected rate limit")

    def test_another_tenants_activity_does_not_change_handoff_revision_or_realtime_revision_for_handoffs(self):
        first = self.api.dispatch("POST", "/v1/realtime/sync", self.a["bearer"], SYNC, handoff=True)[1]
        self.dispatch(self.b["bearer"], "/v1/realtime/sync", dict(SYNC, name="Other"))
        second = self.api.dispatch("POST", "/v1/realtime/sync", self.a["bearer"], SYNC, handoff=True)[1]
        self.assertEqual(first["handoff_revision"], second["handoff_revision"])
        self.assertGreater(second["revision"], first["revision"])  # presence changes still use the global revision

    def test_scrub_is_a_no_op_inside_a_transaction_and_never_raises_with_a_reader(self):
        self.registry._wal_dirty = True
        with self.registry._transaction():
            self.registry._scrub_wal()  # must return without committing or raising
            self.assertTrue(self.registry._db.in_transaction)
        self.assertTrue(self.registry._wal_dirty)
        reader = sqlite3.connect(self.path)
        try:
            reader.execute("BEGIN")
            reader.execute("SELECT count(*) FROM installations").fetchone()
            with self.registry._transaction():
                self.registry._db.execute("UPDATE metadata SET value=value+1 WHERE key='realtime_revision'")
            self.registry._wal_dirty = True
            self.registry._scrub_wal()  # a reader pins the WAL: busy, flag stays set, no exception
            self.assertTrue(self.registry._wal_dirty)
            self.assertEqual(5000, self.registry._db.execute("PRAGMA busy_timeout").fetchone()[0])
        finally:
            reader.close()
        self.registry._scrub_wal()
        self.assertFalse(self.registry._wal_dirty)


import tests.test_handoff as _handoff  # noqa: E402  (module import: reuse its fixture without re-collecting its tests)


class HandoffRevisionReviewTests(unittest.TestCase):
    setUp, tearDown, pair, call, offer, revision = tuple(getattr(_handoff.HandoffTests, name) for name in
        ("setUp", "tearDown", "pair", "call", "offer", "revision"))

    def hrev(self, who):
        self.api.rates._entries.clear()
        return self.api.dispatch("POST", "/v1/realtime/sync", self.bearers[who.installation_id],
                                 {"kind": "mobile", "name": "D", "ready_accounts": []}, handoff=True)[1]["handoff_revision"]

    def test_handoff_changes_do_not_bump_the_global_revision(self):
        before = self.revision()
        offered = self.offer(targets=self.targets[:1])
        self.call(self.targets[0], "claim", {"handoff_id": offered["handoff_id"]})
        self.call(self.targets[0], "complete", {"handoff_id": offered["handoff_id"]})
        self.now += 60
        self.registry.maintenance()
        self.assertEqual(before, self.revision())

    def test_handoff_revision_moves_for_involved_devices_only_including_expiry_and_purge(self):
        bystander = self.targets[2]
        src, tgt, by = self.hrev(self.source), self.hrev(self.targets[0]), self.hrev(bystander)
        self.offer(targets=self.targets[:2])
        self.assertGreater(self.hrev(self.source), src)
        self.assertGreater(self.hrev(self.targets[0]), tgt)
        self.assertEqual(by, self.hrev(bystander))
        listed = self.hrev(self.targets[0])
        self.now += 5
        self.assertEqual(listed, self.hrev(self.targets[0]), "expires_in alone must not move it")
        self.now += 16  # offer (20 s) expires: state change
        expired = self.hrev(self.targets[0])
        self.assertGreater(expired, listed)
        self.now += 11  # finished row leaves the listing (10 s)
        purged = self.hrev(self.targets[0])
        self.assertGreater(purged, expired)
        self.assertEqual(purged, self.hrev(self.targets[0]))
        self.assertEqual(by, self.hrev(bystander))

    def test_handoff_revision_adds_no_write_per_steady_sync_and_survives_restart(self):
        self.hrev(self.source)
        body = {"kind": "mobile", "name": "D", "ready_accounts": []}
        def changes(handoff):
            before = self.registry._db.total_changes
            self.api.dispatch("POST", "/v1/realtime/sync", self.phone["bearer"], body, handoff=handoff)
            return self.registry._db.total_changes - before
        self.assertEqual(changes(False), changes(True))
        value = self.hrev(self.source)
        self.registry.close()
        self.registry = Registry(self.path, self.key, sip_host="gateway.example.com", clock=lambda: self.now,
                                 validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]), limits=Limits(devices_per_tenant=8))
        self.api = Api(self.registry, configuration_waiter=lambda generation, timeout: True)
        self.source = self.registry.authenticate(self.phone["bearer"])
        self.assertEqual(value, self.hrev(self.source))

    def test_without_the_header_the_sync_shape_is_unchanged_and_nothing_is_stored(self):
        result = self.api.dispatch("POST", "/v1/realtime/sync", self.phone["bearer"],
                                   {"kind": "mobile", "name": "D", "ready_accounts": []})[1]
        self.assertEqual({"revision", "lease_seconds", "accounts", "devices"}, set(result))
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM handoff_revisions").fetchone()[0])


if __name__ == "__main__":
    unittest.main()
