"""Synthetic call-handoff contracts (device-to-device channel, first accepted claim wins). No service is contacted."""

import concurrent.futures
import http.client
import json
import os
import sqlite3
import tempfile
import threading
import time
import unittest
from pathlib import Path

from errors import GatewayError
from registry import Limits, Registry
from server import Api, GatewayServer
from validation import ProviderValidator

SLOT = "7*81"
NAME, NUMBER = "Synthetic Caller Zed", "+15550001234"


class HandoffTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.path = str(Path(self.directory.name) / "registry.sqlite")
        self.now = 1700000000.0
        self.key = os.urandom(32)
        self.registry = Registry(self.path, self.key, sip_host="gateway.example.com", clock=lambda: self.now,
                                 validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]),
                                 limits=Limits(devices_per_tenant=8))
        self.phone = self.registry.enroll(self.registry.create_invite(), "Phone")
        self.source = self.registry.authenticate(self.phone["bearer"])
        self.account = self.registry.create_account(self.source, {"label": "Office", "provider": {
            "host": "sip.example.com", "username": "Synthetic", "password": "NeverReturned"}})["id"]
        self.api = Api(self.registry, configuration_waiter=lambda generation, timeout: True)
        self.bearers = {self.source.installation_id: self.phone["bearer"]}
        self.targets = [self.pair("Target %d" % index) for index in range(3)]

    def tearDown(self):
        self.registry.close()
        self.directory.cleanup()

    def pair(self, name):
        credentials = self.registry.enroll(self.registry.pairing_invite(self.source)["invite"], name)
        self.bearers[credentials["installation_id"]] = credentials["bearer"]
        return self.registry.authenticate(credentials["bearer"])

    def call(self, who, action, body, expect=200, limited=False):
        if not limited:
            self.api.rates._entries.clear()
        try:
            status, result = self.api.dispatch("POST", "/v1/handoff/" + action, self.bearers[who.installation_id], body)
        except GatewayError as error:
            status, result = error.status, {"error": error.code}
        self.assertEqual(expect, status, (action, body, result))
        return result

    def offer(self, who=None, targets=None, **overrides):
        body = {"account_id": self.account, "targets": [t.installation_id for t in targets or self.targets], "slot": SLOT,
                "caller_name": NAME, "caller_number": NUMBER}
        body.update(overrides)
        return self.call(who or self.source, "offer", body, 201)

    def listing(self, who):
        return self.call(who, "list", {})["handoffs"]

    def revision(self):
        """Sum of the per-installation handoff revisions of the source and every target (global revision is untouched)."""
        with self.registry._transaction():
            return sum(self.registry._handoff_revision(p) for p in (self.source, *self.targets))

    def test_happy_path_and_slot_only_in_winning_claim(self):
        before = self.revision()
        offered = self.offer()
        self.assertEqual(20, offered["expires_in"])
        self.assertRegex(offered["handoff_id"], r"^hof_[0-9a-f]{32}$")
        self.assertGreater(self.revision(), before)
        hid = {"handoff_id": offered["handoff_id"]}
        views = [self.listing(self.source), self.listing(self.targets[0]), self.listing(self.targets[2])]
        for view in views:
            self.assertEqual(1, len(view))
            self.assertNotIn(SLOT, repr(view))
            self.assertNotIn("slot", view[0])
        source_view, target_view = views[0][0], views[1][0]
        self.assertEqual("source", source_view["role"])
        self.assertEqual("target", target_view["role"])
        self.assertEqual({"handoff_id", "account_id", "role", "state", "from", "caller_name", "caller_number",
                          "claimed_by", "expires_in"}, set(target_view))
        self.assertEqual({"installation_id": self.source.installation_id, "name": "Phone", "kind": "mobile"}, target_view["from"])
        self.assertEqual((NAME, NUMBER, "offered", None, 20), (target_view["caller_name"], target_view["caller_number"],
                                                              target_view["state"], target_view["claimed_by"], target_view["expires_in"]))
        revision = self.revision()
        self.assertEqual({"slot": SLOT}, self.call(self.targets[1], "claim", hid))
        self.assertGreater(self.revision(), revision)
        claimed = self.listing(self.source)[0]
        self.assertEqual("claimed", claimed["state"])
        self.assertEqual(self.targets[1].installation_id, claimed["claimed_by"]["installation_id"])
        self.assertEqual(12, claimed["expires_in"])
        self.assertNotIn(SLOT, repr(self.listing(self.targets[0])))
        for loser in (self.targets[0], self.targets[2]):
            self.assertEqual({"error": "handoff_unavailable"}, self.call(loser, "claim", hid, 409))
        self.assertEqual({"slot": SLOT}, self.call(self.targets[1], "claim", hid))  # winner's retry
        self.call(self.targets[0], "complete", hid, 403)
        revision = self.revision()
        self.assertEqual({"state": "completed"}, self.call(self.targets[1], "complete", hid))
        self.assertGreater(self.revision(), revision)
        for who in (self.source, self.targets[0]):
            self.assertEqual("completed", self.listing(who)[0]["state"])
        self.assertNotIn(SLOT, repr([tuple(r) for r in self.registry._db.execute("SELECT * FROM handoffs")]))
        self.call(self.targets[1], "complete", hid, 409)
        # A new offer is allowed once the first one is finished, even while it is still listed.
        self.offer()

    def test_non_member_gets_404_and_malformed_ids(self):
        other = self.registry.enroll(self.registry.create_invite(), "Stranger")
        stranger = self.registry.authenticate(other["bearer"])
        self.bearers[stranger.installation_id] = other["bearer"]
        body = {"account_id": self.account, "targets": [self.targets[0].installation_id, self.targets[1].installation_id], "slot": SLOT,
                "caller_name": NAME, "caller_number": NUMBER}
        self.call(stranger, "offer", body, 404)
        self.call(self.source, "offer", dict(body, account_id="acc_" + "0" * 32), 404)
        hid = {"handoff_id": self.offer()["handoff_id"]}
        for action in ("claim", "complete", "release", "decline", "cancel"):
            self.call(stranger, action, hid, 404)
        self.assertEqual([], self.listing(stranger))
        self.call(self.source, "claim", {"handoff_id": "nope"}, 404)
        self.call(self.source, "claim", {"handoff_id": "hof_" + "0" * 32}, 404)
        self.call(self.source, "claim", {"handoff_id": 5}, 400)
        self.call(self.source, "claim", dict(hid, extra=1), 400)
        self.call(self.source, "list", {"x": 1}, 400)

    def test_target_and_field_validation(self):
        ids = [t.installation_id for t in self.targets]
        stranger = self.registry.enroll(self.registry.create_invite(), "Stranger")["installation_id"]
        good = {"account_id": self.account, "targets": ids[:1], "slot": SLOT, "caller_name": NAME, "caller_number": NUMBER}
        bad = [dict(targets=[]), dict(targets=ids + ids[:1]), dict(targets=[ids[0], ids[0]]), dict(targets=[self.source.installation_id]),
               dict(targets=[stranger]), dict(targets=["ins_" + "0" * 32]), dict(targets="x"), dict(targets=[7]),
               dict(targets=["ins_%032x" % n for n in range(8)]),
               dict(slot=""), dict(slot="1" * 33), dict(slot="12a"), dict(slot="1 2"), dict(slot=12), dict(slot="1\n"),
               dict(caller_name="x" * 129), dict(caller_name="a\x00b"), dict(caller_name=3), dict(caller_number="1" * 65),
               dict(caller_number="1\n2")]
        for change in bad:
            self.call(self.source, "offer", dict(good, **change), 400)
        for key in ("account_id", "targets", "slot", "caller_name", "caller_number"):
            self.call(self.source, "offer", {k: v for k, v in good.items() if k != key}, 400)
        self.call(self.source, "offer", dict(good, extra=1), 400)
        self.assertEqual([], self.listing(self.source))
        # Empty names, maximal slot/name/number and seven targets (a four-device account here) are accepted.
        self.call(self.source, "offer", dict(good, slot="+*#0123456789" * 2 + "012345", caller_name="", caller_number="n" * 64), 201)

    def test_second_live_offer_is_409(self):
        first = self.offer()
        self.call(self.source, "offer", {"account_id": self.account, "targets": [self.targets[0].installation_id], "slot": "1",
                                         "caller_name": "", "caller_number": ""}, 409)
        # Another source may have its own live offer; a claimed one still blocks the first source.
        self.call(self.targets[0], "claim", {"handoff_id": first["handoff_id"]})
        self.call(self.source, "offer", {"account_id": self.account, "targets": [self.targets[1].installation_id], "slot": "1",
                                         "caller_name": "", "caller_number": ""}, 409)
        self.offer(self.targets[1], targets=[self.source])

    def test_concurrent_claims_have_exactly_one_winner(self):
        more = [self.pair("Extra %d" % index) for index in range(4)]
        everyone = self.targets + more
        for round_number in range(25):
            hid = {"handoff_id": self.offer(targets=everyone)["handoff_id"]}
            barrier = threading.Barrier(len(everyone))
            def attempt(principal):
                barrier.wait()
                try:
                    return self.api.dispatch("POST", "/v1/handoff/claim", self.bearers[principal.installation_id], hid)
                except GatewayError as error:
                    return error.status, {"error": error.code}
            with concurrent.futures.ThreadPoolExecutor(len(everyone)) as pool:
                results = list(pool.map(attempt, everyone))
            winners = [index for index, (status, _) in enumerate(results) if status == 200]
            self.assertEqual(1, len(winners), (round_number, results))
            self.assertEqual({"slot": SLOT}, results[winners[0]][1])
            self.assertTrue(all(status == 409 for status, _ in results if status != 200))
            self.assertEqual(1, len({everyone[i].installation_id for i in winners}))
            claimed = self.listing(self.source)[0]
            self.assertEqual(everyone[winners[0]].installation_id, claimed["claimed_by"]["installation_id"])
            self.call(everyone[winners[0]], "complete", hid)
            self.now += 11  # let the finished handoff leave the listing

    def test_concurrent_claims_across_connections(self):
        # A second Registry connection models another process: BEGIN IMMEDIATE must still arbitrate.
        other = Registry(self.path, self.key, sip_host="gateway.example.com", clock=lambda: self.now)
        self.addCleanup(other.close)
        other_api = Api(other, configuration_waiter=lambda generation, timeout: True)
        for _ in range(15):
            hid = {"handoff_id": self.offer()["handoff_id"]}
            barrier = threading.Barrier(len(self.targets))
            def attempt(index):
                api = (self.api, other_api)[index % 2]
                barrier.wait()
                try:
                    return api.dispatch("POST", "/v1/handoff/claim", self.bearers[self.targets[index].installation_id], hid)[0]
                except GatewayError as error:
                    return error.status
            with concurrent.futures.ThreadPoolExecutor(len(self.targets)) as pool:
                statuses = list(pool.map(attempt, range(len(self.targets))))
            self.assertEqual([200], [s for s in statuses if s == 200], statuses)
            self.assertEqual({200, 409}, set(statuses))
            self.call(self.source, "cancel", hid, 409)
            self.now += 41

    def test_winner_reclaim_is_idempotent_until_deadline_or_finish(self):
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.call(self.targets[0], "claim", hid)
        self.now += 6
        self.assertEqual({"slot": SLOT}, self.call(self.targets[0], "claim", hid))
        self.call(self.targets[1], "claim", hid, 409)
        self.call(self.source, "claim", hid, 403)
        self.now += 6  # original deadline (not extended by the retry)
        self.call(self.targets[0], "claim", hid, 409)
        for finish in ("complete", "release"):
            self.now += 11
            hid = {"handoff_id": self.offer()["handoff_id"]}
            self.call(self.targets[0], "claim", hid)
            self.call(self.targets[0], finish, hid)
            self.call(self.targets[0], "claim", hid, 409)

    def test_peers_are_scoped_to_the_account(self):
        # A second account shared only by the source and one new device must not leak into the first account's peers.
        other_account = self.registry.create_account(self.source, {"label": "Other", "provider": {
            "host": "sip.example.com", "username": "Other", "password": "NeverReturned"}})["id"]
        self.assertNotEqual(self.account, other_account)
        with self.registry._transaction():
            self.registry._db.execute("INSERT INTO presence_members VALUES(?,?,?,?, 'gateway')",
                                      (other_account, self.targets[2].installation_id, "other-client", "Other"))
            self.registry._db.execute("DELETE FROM presence_members WHERE account=? AND installation=?",
                                      (self.account, self.targets[2].installation_id))
        peers = self.call(self.source, "peers", {"account_id": self.account})["devices"]
        self.assertEqual({t.installation_id for t in self.targets[:2]}, {d["installation_id"] for d in peers})
        self.assertEqual({"installation_id", "name", "kind", "online"}, set(peers[0]))
        self.assertEqual({"mobile"}, {d["kind"] for d in peers})
        self.assertEqual([False, False], [d["online"] for d in peers])
        other_peers = self.call(self.source, "peers", {"account_id": other_account})["devices"]
        self.assertEqual([self.targets[2].installation_id], [d["installation_id"] for d in other_peers])
        # The caller is excluded, and a device outside the account sees 404 for it.
        self.assertNotIn(self.source.installation_id, {d["installation_id"] for d in peers})
        self.call(self.targets[2], "peers", {"account_id": self.account}, 404)
        self.call(self.targets[0], "peers", {"account_id": other_account}, 404)
        # online follows the realtime lease.
        self.registry.realtime_sync(self.targets[0], {"kind": "desktop", "name": "Office PC", "ready_accounts": []})
        online = {d["installation_id"]: d for d in self.call(self.source, "peers", {"account_id": self.account})["devices"]}
        self.assertEqual((True, "Office PC", "desktop"), tuple(online[self.targets[0].installation_id][k] for k in ("online", "name", "kind")))
        self.assertFalse(online[self.targets[1].installation_id]["online"])
        self.now += 4
        self.assertEqual([False, False], [d["online"] for d in self.call(self.source, "peers", {"account_id": self.account})["devices"]])
        # strict body, malformed ids and unauthenticated callers
        self.call(self.source, "peers", {}, 400)
        self.call(self.source, "peers", {"account_id": self.account, "x": 1}, 400)
        self.call(self.source, "peers", {"account_id": "nope"}, 404)
        with self.assertRaises(GatewayError) as caught:
            self.api.dispatch("POST", "/v1/handoff/peers", "", {"account_id": self.account})
        self.assertEqual(401, caught.exception.status)

    def test_unknown_actions_and_methods_are_not_found(self):
        bearer = self.phone["bearer"]
        for path in ("/v1/handoff/sweep", "/v1/handoff/_handoff", "/v1/handoff/", "/v1/handoff/finish", "/v1/handoff/claim/x"):
            with self.assertRaises(GatewayError) as caught:
                self.api.dispatch("POST", path, bearer, {})
            self.assertEqual((404, "not_found"), (caught.exception.status, caught.exception.code))
        for method in ("GET", "DELETE", "PATCH"):
            with self.assertRaises(GatewayError) as caught:
                self.api.dispatch(method, "/v1/handoff/list", bearer, {})
            self.assertEqual(404, caught.exception.status)

    def test_over_real_http_server(self):
        server = GatewayServer(("127.0.0.1", 0), self.registry, configuration_waiter=lambda generation, timeout: True)
        thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01}, daemon=True)
        thread.start()
        self.addCleanup(thread.join, 2)
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        def http_call(who, method, path, body):
            connection = http.client.HTTPConnection("127.0.0.1", server.server_address[1], timeout=5)
            headers = {"Content-Type": "application/json", "Authorization": "Bearer " + self.bearers[who.installation_id]}
            connection.request(method, path, body=json.dumps(body).encode() if method == "POST" else None, headers=headers)
            response = connection.getresponse()
            data = response.read()
            connection.close()
            return response.status, json.loads(data) if data else None
        status, offered = http_call(self.source, "POST", "/v1/handoff/offer", {
            "account_id": self.account, "targets": [self.targets[0].installation_id, self.targets[1].installation_id], "slot": SLOT,
            "caller_name": NAME, "caller_number": NUMBER})
        self.assertEqual(201, status)
        hid = {"handoff_id": offered["handoff_id"]}
        self.assertEqual((200, {"slot": SLOT}), http_call(self.targets[0], "POST", "/v1/handoff/claim", hid))
        self.assertEqual((409, {"error": "handoff_unavailable"}), http_call(self.targets[1], "POST", "/v1/handoff/claim", hid))
        self.assertEqual(404, http_call(self.source, "GET", "/v1/handoff/list", {})[0])
        self.assertEqual(404, http_call(self.source, "POST", "/v1/handoff/sweep", {})[0])

    def test_non_target_cannot_claim_and_roles(self):
        hid = {"handoff_id": self.offer(targets=self.targets[:2])["handoff_id"]}
        self.call(self.targets[2], "claim", hid, 404)  # a member of the account, but not a target: existence not disclosed
        self.call(self.source, "claim", hid, 403)
        self.call(self.targets[0], "cancel", hid, 403)
        self.call(self.targets[0], "complete", hid, 403)
        self.call(self.source, "decline", hid, 403)
        self.assertEqual("offered", self.listing(self.source)[0]["state"])
        self.assertEqual([], self.listing(self.targets[2]))

    def test_decline_by_all_targets_and_per_target_idempotence(self):
        hid = {"handoff_id": self.offer()["handoff_id"]}
        revision = self.revision()
        self.assertEqual({"state": "offered"}, self.call(self.targets[0], "decline", hid))
        self.assertEqual(revision, self.revision())  # a partial decline changes nothing any list shows
        self.assertEqual({"state": "offered"}, self.call(self.targets[0], "decline", hid))
        self.assertEqual("offered", self.listing(self.source)[0]["state"])
        self.call(self.targets[0], "claim", hid, 409)  # declined targets cannot claim
        self.call(self.targets[1], "decline", hid)
        self.assertEqual("offered", self.listing(self.source)[0]["state"])
        revision = self.revision()
        self.assertEqual({"state": "declined"}, self.call(self.targets[2], "decline", hid))
        self.assertGreater(self.revision(), revision)
        for who in (self.source, *self.targets):
            self.assertEqual("declined", self.listing(who)[0]["state"])
        self.call(self.targets[2], "claim", hid, 409)
        self.call(self.source, "cancel", hid, 409)
        self.offer()

    def test_cancel_in_offered_and_409_when_claimed(self):
        hid = {"handoff_id": self.offer()["handoff_id"]}
        revision = self.revision()
        self.assertEqual({"state": "cancelled"}, self.call(self.source, "cancel", hid))
        self.assertGreater(self.revision(), revision)
        self.assertEqual("cancelled", self.listing(self.targets[0])[0]["state"])
        self.call(self.targets[0], "claim", hid, 409)
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.call(self.targets[0], "claim", hid)
        self.call(self.source, "cancel", hid, 409)
        states = {h["handoff_id"]: h["state"] for h in self.listing(self.source)}
        self.assertEqual("claimed", states[hid["handoff_id"]])

    def test_release_marks_failed(self):
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.call(self.targets[0], "release", hid, 403)  # not the claimer (nobody has claimed yet)
        self.call(self.targets[0], "claim", hid)
        self.call(self.targets[1], "release", hid, 403)
        revision = self.revision()
        self.assertEqual({"state": "failed"}, self.call(self.targets[0], "release", hid))
        self.assertGreater(self.revision(), revision)
        self.assertEqual("failed", self.listing(self.source)[0]["state"])

    def test_offer_ttl_expiry_and_claim_deadline(self):
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.now += 19
        self.assertEqual(1, self.listing(self.targets[0])[0]["expires_in"])
        revision = self.revision()
        self.now += 1
        self.call(self.targets[0], "claim", hid, 409)
        self.assertGreater(self.revision(), revision)
        self.assertEqual("expired", self.listing(self.source)[0]["state"])
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.call(self.targets[0], "claim", hid)
        self.now += 11
        self.assertEqual("claimed", self.listing(self.source)[-1]["state"])
        revision = self.revision()
        self.now += 1
        self.assertEqual("failed", self.listing(self.source)[-1]["state"])
        self.assertGreater(self.revision(), revision)
        self.call(self.targets[0], "complete", hid, 409)

    def test_finished_handoffs_vanish_and_personal_data_is_erased(self):
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.call(self.source, "cancel", hid)
        rows = [tuple(r) for r in self.registry._db.execute("SELECT * FROM handoffs")]
        self.assertNotIn(SLOT, repr(rows))  # slot erased at finish
        self.assertIn(NAME, repr(rows))  # still displayed during the window
        self.now += 9
        self.assertEqual(1, len(self.listing(self.targets[0])))
        self.now += 1
        self.assertEqual([], self.listing(self.targets[0]))
        self.assertEqual([], self.listing(self.source))
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM handoffs").fetchone()[0])
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM handoff_targets").fetchone()[0])
        self.call(self.targets[0], "claim", hid, 404)
        # maintenance() also purges without any list call.
        self.offer(); self.now += 31
        self.registry.maintenance()
        self.assertEqual("expired", self.registry._db.execute("SELECT state FROM handoffs").fetchone()[0])
        self.now += 10
        self.registry.maintenance()
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM handoffs").fetchone()[0])
        self.registry._db.execute("PRAGMA wal_checkpoint(TRUNCATE)")
        with open(self.path, "rb") as stream:
            self.assertNotIn(NAME.encode(), stream.read())

    def sync_with_handoff(self, principal, **extra):
        sync = {"kind": "mobile", "name": "Phone", "ready_accounts": []}
        return self.registry.realtime_sync(principal, dict(sync, **extra), handoff=True)

    def test_every_transition_changes_handoff_revision_but_not_the_global_one(self):
        def state():
            target = self.sync_with_handoff(self.targets[0])["handoff_revision"]
            first = self.sync_with_handoff(self.source)
            return first["revision"], first["handoff_revision"], target
        seen = [state()]
        def step(action, timed=False):
            action()
            seen.append(state())
            if not timed:
                self.assertEqual(seen[-2][0], seen[-1][0])  # the global realtime revision never moves for handoffs
            self.assertGreater(seen[-1][1] + seen[-1][2], seen[-2][1] + seen[-2][2])
        offered = {}
        step(lambda: offered.update(self.offer()))
        hid = {"handoff_id": offered["handoff_id"]}
        step(lambda: self.call(self.targets[0], "claim", hid))
        step(lambda: self.call(self.targets[0], "complete", hid))
        step(lambda: setattr(self, "now", self.now + 11), True)  # leaves the listing window
        hid = {"handoff_id": self.offer()["handoff_id"]}
        step(lambda: self.call(self.source, "cancel", hid))
        step(lambda: setattr(self, "now", self.now + 11), True)
        hid = {"handoff_id": self.offer(targets=self.targets[:1])["handoff_id"]}
        step(lambda: self.call(self.targets[0], "decline", hid))
        step(lambda: setattr(self, "now", self.now + 11), True)
        offered = self.offer()
        step(lambda: setattr(self, "now", self.now + 21), True)  # expiry
        self.assertEqual("expired", self.listing(self.source)[-1]["state"])
        # An unchanged listing keeps its value; expires_in countdown alone never changes it.
        self.assertEqual(seen[-1][1:], state()[1:])

    def test_source_sync_learns_deadlines_at_response_time(self):
        for claim in (False, True):
            hid = {"handoff_id": self.offer()["handoff_id"]}
            if claim:
                self.call(self.targets[0], "claim", hid)
            before = self.sync_with_handoff(self.source)
            self.now += 31
            held = self.sync_with_handoff(self.source, after_revision=before["revision"], wait_seconds=1)  # applies deadlines
            self.assertGreater(held["handoff_revision"], before["handoff_revision"])
            self.assertEqual("failed" if claim else "expired", self.listing(self.source)[-1]["state"])
            self.now += 11

    def test_handoff_revision_is_opt_in_and_per_installation(self):
        sync = {"kind": "mobile", "name": "Phone", "ready_accounts": []}
        self.assertNotIn("handoff_revision", self.registry.realtime_sync(self.source, sync))
        before = self.registry.realtime_sync(self.targets[2], sync, handoff=True)["handoff_revision"]
        self.offer(targets=self.targets[:2])
        self.assertEqual(before, self.registry.realtime_sync(self.targets[2], sync, handoff=True)["handoff_revision"])
        self.assertGreater(self.registry.realtime_sync(self.targets[0], sync, handoff=True)["handoff_revision"], 0)

    def test_handoff_revision_survives_restart_and_header_over_http(self):
        value = self.sync_with_handoff(self.targets[0])["handoff_revision"]
        self.offer()
        value = self.sync_with_handoff(self.targets[0])["handoff_revision"]
        self.registry.close()
        self.registry = Registry(self.path, self.key, sip_host="gateway.example.com", clock=lambda: self.now,
                                 limits=Limits(devices_per_tenant=8))
        self.api = Api(self.registry, configuration_waiter=lambda generation, timeout: True)
        self.assertEqual(value, self.sync_with_handoff(self.targets[0])["handoff_revision"])
        server = GatewayServer(("127.0.0.1", 0), self.registry, configuration_waiter=lambda generation, timeout: True)
        thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01}, daemon=True)
        thread.start()
        self.addCleanup(thread.join, 2)
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        def post(extra):
            connection = http.client.HTTPConnection("127.0.0.1", server.server_address[1], timeout=5)
            headers = {"Content-Type": "application/json", "Authorization": "Bearer " + self.bearers[self.targets[0].installation_id],
                       "X-Dringg-Realtime-Lease": "3"}
            headers.update(extra)
            connection.request("POST", "/v1/realtime/sync", json.dumps({"kind": "mobile", "name": "Phone", "ready_accounts": []}).encode(), headers)
            response = connection.getresponse()
            data = response.read()
            connection.close()
            return response.status, json.loads(data)
        status, plain = post({})
        self.assertEqual((200, {"revision", "lease_seconds", "accounts", "devices"}), (status, set(plain)))
        status, with_header = post({"X-Dringg-Realtime-Handoff": "1"})
        self.assertEqual(value, with_header["handoff_revision"])
        self.assertEqual(set(plain) | {"handoff_revision"}, set(with_header))
        self.assertEqual(400, post({"X-Dringg-Realtime-Handoff": "2"})[0])

    def test_departed_devices_do_not_leak(self):
        hid = {"handoff_id": self.offer()["handoff_id"]}
        # A target that leaves the account no longer sees, claims or declines the handoff.
        with self.registry._transaction():
            self.registry._db.execute("DELETE FROM presence_members WHERE installation=?", (self.targets[0].installation_id,))
        self.assertEqual([], self.listing(self.targets[0]))
        self.call(self.targets[0], "claim", hid, 404)
        self.call(self.targets[0], "decline", hid, 404)
        # When every remaining target is revoked the offer resolves to declined instead of lingering.
        for target in self.targets[1:]:
            self.registry.revoke_installation(target)
        self.assertEqual("declined", self.listing(self.source)[0]["state"])
        # A revoked source takes its handoffs with it (foreign-key cascade): no leak, no orphan targets.
        hid = {"handoff_id": self.offer(targets=[self.pair("New")])["handoff_id"]}
        self.registry.revoke_installation(self.source)
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM handoffs").fetchone()[0])
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM handoff_targets").fetchone()[0])

    def test_http_routes_unknown_method_and_claimer_leaving(self):
        with self.assertRaises(GatewayError) as caught:
            self.api.dispatch("POST", "/v1/handoff/bogus", self.phone["bearer"], {})
        self.assertEqual(404, caught.exception.status)
        with self.assertRaises(GatewayError) as caught:
            self.api.dispatch("POST", "/v1/handoff/list", "", {})
        self.assertEqual(401, caught.exception.status)
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.call(self.targets[0], "claim", hid)
        self.registry.revoke_installation(self.targets[0])
        self.assertIsNone(self.listing(self.source)[0]["claimed_by"])
        self.now += 12
        self.assertEqual("failed", self.listing(self.source)[0]["state"])

    def test_rate_limit_on_offers(self):
        for _ in range(10):
            body = {"account_id": self.account, "targets": [self.targets[0].installation_id], "slot": "1", "caller_name": "", "caller_number": ""}
            hid = {"handoff_id": self.call(self.source, "offer", body, 201, limited=True)["handoff_id"]}
            self.call(self.source, "cancel", hid, limited=True)
        with self.assertRaises(GatewayError) as caught:
            self.api.dispatch("POST", "/v1/handoff/offer", self.phone["bearer"], {})
        self.assertEqual(429, caught.exception.status)

    # ---- independent verification (2026-12-01) ----

    def test_claim_racing_cancel_has_one_consistent_outcome(self):
        for round_number in range(20):
            hid = {"handoff_id": self.offer()["handoff_id"]}
            barrier = threading.Barrier(2)
            def attempt(who, action):
                barrier.wait()
                try:
                    return self.api.dispatch("POST", "/v1/handoff/" + action, self.bearers[who.installation_id], hid)
                except GatewayError as error:
                    return error.status, {"error": error.code}
            with concurrent.futures.ThreadPoolExecutor(2) as pool:
                claim = pool.submit(attempt, self.targets[0], "claim")
                cancel = pool.submit(attempt, self.source, "cancel")
                results = (claim.result(), cancel.result())
            self.assertEqual([200, 409], sorted(status for status, _ in results), (round_number, results))
            state = self.listing(self.source)[-1]["state"]
            if results[0][0] == 200:
                self.assertEqual(({"slot": SLOT}, "claimed"), (results[0][1], state))
                self.call(self.targets[0], "complete", hid)
            else:
                self.assertEqual("cancelled", state)
            self.now += 11

    def test_cancel_and_decline_at_exactly_the_offer_deadline(self):
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.now += 20  # expires <= now: the offer is over at exactly 20 s, for every action
        self.call(self.source, "cancel", hid, 409)
        self.call(self.targets[0], "decline", hid, 409)
        self.assertEqual("expired", self.listing(self.source)[0]["state"])
        self.assertEqual(10, self.listing(self.source)[0]["expires_in"])
        self.now += 10
        self.assertEqual([], self.listing(self.source))

    def test_slot_never_listed_in_any_state(self):
        for finish in ("offered", "claimed", "complete", "release", "cancel", "decline"):
            hid = {"handoff_id": self.offer(targets=self.targets[:1])["handoff_id"]}
            if finish in ("claimed", "complete", "release"):
                self.call(self.targets[0], "claim", hid)
            if finish in ("complete", "release", "decline"):
                self.call(self.targets[0], finish, hid)
            if finish == "cancel":
                self.call(self.source, "cancel", hid)
            for who in (self.source, *self.targets):
                self.assertNotIn(SLOT, json.dumps(self.listing(who)), finish)
            if finish in ("offered", "claimed"):
                self.now += 30  # let it expire/fail first
            self.now += 11

    def test_peers_list_neither_ids_of_other_tenants_nor_caller_data(self):
        self.offer()
        peers = json.dumps(self.call(self.targets[0], "peers", {"account_id": self.account}))
        for secret in (SLOT, NAME, NUMBER):
            self.assertNotIn(secret, peers)

    def test_personal_data_does_not_survive_in_the_wal_file_after_deletion(self):
        # Slot, caller name and number are gone from storage once the handoff leaves the 10 s listing: secure_delete
        # zeroes freed pages of the main file and the service's WAL truncate checkpoint removes the old page images.
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.call(self.source, "cancel", hid)
        self.now += 11
        self.registry.maintenance()
        self.assertEqual(0, self.registry._db.execute("SELECT COUNT(*) FROM handoffs").fetchone()[0])
        for suffix in ("", "-wal"):
            path = Path(self.path + suffix)
            if path.exists():
                data = path.read_bytes()
                for secret in (SLOT, NAME, NUMBER):
                    self.assertNotIn(secret.encode(), data, suffix or "main file")

    def test_c1_control_characters_are_refused(self):
        # Caller fields refuse Unicode categories Cc (including U+0080-U+009F), Cf, Zl and Zp, because the desktop decoder
        # drops the WHOLE listing when one entry has such a character.
        body = {"account_id": self.account, "targets": [self.targets[0].installation_id], "slot": SLOT,
                "caller_name": "Zed\u0085Caller", "caller_number": NUMBER}
        self.call(self.source, "offer", body, 400)

    def test_format_and_separator_characters_are_refused_everywhere(self):
        base = {"account_id": self.account, "targets": [self.targets[0].installation_id], "slot": SLOT,
                "caller_name": NAME, "caller_number": NUMBER}
        for bad in ("a\u200bb", "a\u202eb", "a\u2028b", "a\u2029b", "a\u0085b", "a\u009fb", "a\ufeffb", "a\x7fb"):
            for key in ("caller_name", "caller_number"):
                self.call(self.source, "offer", dict(base, **{key: bad}), 400)
        self.call(self.source, "offer", dict(base, caller_name="Zo\u00eb \u65e5\u672c"), 201)

    def test_wal_is_truncated_after_finish_and_purge_even_without_requests(self):
        wal = Path(self.path + "-wal")
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.call(self.targets[0], "claim", hid)
        self.call(self.targets[0], "complete", hid)  # slot erased: WAL truncated right away
        self.assertNotIn(SLOT.encode(), wal.read_bytes() if wal.exists() else b"")
        self.now += 11
        self.registry.maintenance()  # the service's timer; no request involved
        for suffix in ("", "-wal"):
            path = Path(self.path + suffix)
            data = path.read_bytes() if path.exists() else b""
            for secret in (SLOT, NAME, NUMBER):
                self.assertNotIn(secret.encode(), data)

    def test_busy_checkpoint_is_retried_on_the_next_pass(self):
        reader = sqlite3.connect(self.path)
        self.addCleanup(reader.close)
        self.call(self.source, "cancel", {"handoff_id": self.offer()["handoff_id"]})
        reader.execute("BEGIN")
        reader.execute("SELECT COUNT(*) FROM handoffs").fetchone()
        self.call(self.source, "list", {})  # must not fail or stall while a reader pins the WAL
        self.registry._wal_dirty = True
        started = time.monotonic()
        self.registry._scrub_wal()
        self.assertLess(time.monotonic() - started, 1)
        reader.execute("COMMIT")
        self.registry._wal_dirty = True
        self.registry._scrub_wal()
        self.assertFalse(self.registry._wal_dirty)

    def test_void_when_source_leaves_the_account(self):
        hid = {"handoff_id": self.offer()["handoff_id"]}
        with self.registry._transaction():
            self.registry._db.execute("DELETE FROM presence_members WHERE installation=?", (self.source.installation_id,))
        self.call(self.targets[0], "claim", hid, 409)
        self.call(self.targets[0], "decline", hid, 409)
        self.call(self.targets[0], "complete", hid, 403)  # never claimed: nothing to complete, and no slot
        self.assertNotIn(SLOT, repr([tuple(r) for r in self.registry._db.execute("SELECT * FROM handoffs")]))
        self.assertEqual([], [h for h in self.listing(self.targets[0]) if h["state"] in ("offered", "claimed")])
        # Same after a claim: the winner's retry no longer returns the slot.
        self.now += 11
        with self.registry._transaction():
            self.registry._db.execute("INSERT INTO presence_members VALUES(?,?,?,?, 'gateway')",
                                      (self.account, self.source.installation_id, "again", "Again"))
        hid = {"handoff_id": self.offer()["handoff_id"]}
        self.call(self.targets[0], "claim", hid)
        with self.registry._transaction():
            self.registry._db.execute("DELETE FROM presence_members WHERE installation=?", (self.source.installation_id,))
        self.call(self.targets[0], "claim", hid, 409)
        self.call(self.targets[0], "complete", hid, 409)

    def test_source_can_find_and_cancel_its_offer_after_losing_the_reply(self):
        self.offer()  # reply discarded
        mine = [h for h in self.listing(self.source) if h["role"] == "source" and h["state"] == "offered"]
        self.assertEqual(1, len(mine))
        self.call(self.source, "cancel", {"handoff_id": mine[0]["handoff_id"]})
        self.call(self.targets[0], "claim", {"handoff_id": mine[0]["handoff_id"]}, 409)

    def test_device_names_are_accepted_as_before_and_sanitised_only_in_handoff_output(self):
        weird = "Ana\u200d\u202ePhone\u2028"
        snapshot_before = self.registry.realtime_sync(self.targets[0], {"kind": "mobile", "name": "Plain", "ready_accounts": []})
        self.registry.realtime_sync(self.targets[0], {"kind": "mobile", "name": weird, "ready_accounts": []})  # still accepted
        snapshot = self.registry.realtime_sync(self.targets[0], {"kind": "mobile", "name": weird, "ready_accounts": []})
        self.assertIn(weird, [d["name"] for d in snapshot["devices"]])  # sync output unchanged, byte for byte
        self.assertEqual(set(snapshot_before), set(snapshot))
        enrolled = self.registry.enroll(self.registry.pairing_invite(self.source)["invite"], "\u200d\u200e")  # enrol still accepted
        silent = self.registry.authenticate(enrolled["bearer"])
        self.bearers[silent.installation_id] = enrolled["bearer"]
        peers = {d["installation_id"]: d["name"] for d in self.call(self.source, "peers", {"account_id": self.account})["devices"]}
        self.assertEqual("AnaPhone", peers[self.targets[0].installation_id])
        self.assertEqual("Android", peers[silent.installation_id])  # empty after sanitising: the default name
        self.call(self.targets[0], "offer", {"account_id": self.account, "targets": [self.source.installation_id], "slot": SLOT,
                                              "caller_name": "", "caller_number": ""}, 201)
        listed = self.listing(self.source)[0]
        self.assertEqual("AnaPhone", listed["from"]["name"])
        hid = {"handoff_id": listed["handoff_id"]}
        self.call(self.source, "claim", hid)
        self.assertEqual("AnaPhone", self.listing(self.targets[0])[0]["from"]["name"])
        self.assertEqual("Phone", self.listing(self.targets[0])[0]["claimed_by"]["name"])

    def test_sync_snapshot_shape_is_unchanged(self):
        snapshot = self.registry.realtime_sync(self.source, {"kind": "mobile", "name": "Phone", "ready_accounts": []})
        self.assertEqual({"revision", "lease_seconds", "accounts", "devices"}, set(snapshot))
        self.assertEqual({"installation_id", "name", "kind", "online"}, set(snapshot["devices"][0]))

    def test_steady_state_handoff_sync_uses_single_write_transaction_and_constant_queries(self):
        body = {"kind": "mobile", "name": "Target 0", "ready_accounts": [self.account], "enabled_accounts": [self.account]}
        target = self.targets[0]
        sync_sql_counts = []
        for stage in range(3):
            if stage == 1:
                self.offer(self.source, targets=[target, self.targets[1]])
            elif stage == 2:
                second = self.offer(self.targets[1], targets=[target, self.source])
                self.call(target, "claim", {"handoff_id": second["handoff_id"]})
            # Warm up handoff_revision for the new listing state.
            warm = self.registry.realtime_sync(target, body, handoff=True)
            statements = []
            self.registry._db.set_trace_callback(statements.append)
            changes_before = self.registry._db.total_changes
            try:
                steady = self.registry.realtime_sync(target, body, handoff=True)
            finally:
                self.registry._db.set_trace_callback(None)
            self.assertEqual(warm["handoff_revision"], steady["handoff_revision"])
            self.assertEqual(1, sum(1 for s in statements if s.strip().upper().startswith("BEGIN IMMEDIATE")))
            self.assertEqual(1, self.registry._db.total_changes - changes_before)
            write_sql = [s.strip().upper() for s in statements if s.strip().upper().startswith(("INSERT", "UPDATE", "DELETE"))]
            for forbidden in ("HANDOFFS", "HANDOFF_REVISIONS", "REALTIME_READY", "REALTIME_ENABLED", "REALTIME_INTENT"):
                self.assertFalse(any(forbidden in sql for sql in write_sql), (stage, forbidden, write_sql))
            sync_sql_counts.append(len(statements))

            # handoff_list_entries must stay a single SQL query regardless of handoff count.
            list_statements = []
            self.registry._db.set_trace_callback(list_statements.append)
            try:
                entries = self.registry.handoff_list_entries(target)
            finally:
                self.registry._db.set_trace_callback(None)
            self.assertEqual(stage, len(entries))
            self.assertEqual(1, len(list_statements))
        self.assertEqual(sync_sql_counts[0], sync_sql_counts[1])
        self.assertEqual(sync_sql_counts[0], sync_sql_counts[2])

    def test_held_poll_handoff_revision_stays_read_only_until_expiry_or_change(self):
        body = {"kind": "mobile", "name": "Phone", "ready_accounts": [self.account], "enabled_accounts": [self.account]}
        first = self.registry.realtime_sync(self.source, body, handoff=True)
        statements = []
        self.registry._db.set_trace_callback(statements.append)
        try:
            held = self.registry.realtime_sync(
                self.source,
                dict(body, after_revision=first["revision"], wait_seconds=0.15),
                handoff=True,
            )
        finally:
            self.registry._db.set_trace_callback(None)
        self.assertEqual(first["handoff_revision"], held["handoff_revision"])
        # Only the initial lease renewal uses BEGIN IMMEDIATE; held-poll and post-poll handoff check stay read-only.
        self.assertEqual(1, sum(1 for s in statements if s.strip().upper().startswith("BEGIN IMMEDIATE")))
        self.assertGreaterEqual(sum(1 for s in statements if s.strip().upper().startswith("BEGIN DEFERRED")), 2)

        # When an active offer expires during a held poll, the sync escalates to write and scrubs the WAL.
        self.offer(self.source, targets=[self.targets[0]])
        before_expiry = self.registry.realtime_sync(self.source, body, handoff=True)
        def advance_clock():
            self.now += 21.0
        timer = threading.Timer(0.05, advance_clock)
        timer.start()
        try:
            after_expiry = self.registry.realtime_sync(
                self.source,
                dict(body, after_revision=before_expiry["revision"], wait_seconds=0.25),
                handoff=True,
            )
        finally:
            timer.join()
        self.assertGreater(after_expiry["handoff_revision"], before_expiry["handoff_revision"])
        self.assertEqual("expired", self.listing(self.source)[0]["state"])
        self.assertFalse(self.registry._wal_dirty)


if __name__ == "__main__":
    unittest.main()
