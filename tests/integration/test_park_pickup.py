"""Call parking and call pickup on a stock-configured Asterisk 20 (res_parking, chan_pjsip pickup),
standing in for an Asterisk-based provider Centrex. The core is used as it is today: parking is a
blind transfer (dg_call_transfer, REFER) to a parking extension, retrieval and pickup are ordinary
calls to feature extensions.

Test-server configuration (infrastructure/sip-test-server/asterisk):
- res_parking.conf: lot `default` parkext 700, spaces 701-720 (stock values) plus parkinghints=yes
  (not stock); lot `short` parkext 750, spaces 751-755, parkingtime 6 s, comebackdialtime 6 s.
- extensions.conf: `include => parkedcalls`; 87XX = park in the chosen space 7XX (custom dialplan:
  Set(PARKINGEXTEN) + Park()); **100X = PickupChan(PJSIP/100X) (directed pickup, custom dialplan).
- features.conf pickupexten *8 + pjsip.conf call_group/pickup_group 1 on 1001 and 1003 (group pickup).
- musiconhold.conf + asterisk-moh-opsound-gsm: a parked call hears music (remote level > 0).
- 1005: max_contacts=1 (a provider that allows a single registration per extension).

Parties: A = 1001 (parker), R = 1002 (parked / calling party), T = 1003 (retriever, SDES-SRTP).
Media checks: RFC 4733 DTMF in both directions + `level` (dg_call_get_audio_level) for hold music. They go
through harness.media_check: strict on Linux/CI, excused (with a "[MEDIA NOT VERIFIED]" notice) only when a client
logged "Remote RTP address switched" (Docker Desktop NAT path, see test_attended_handoff.py).
Observed behaviour is pinned in assertions; `note()` lines print what the report quotes.
"""
import re
import sys
import time
import unittest

import harness as h


def note(msg):
    sys.stderr.write("    [park] %s\n" % msg)


def channel_count():
    m = re.search(r"(\d+) active channels?", h.asterisk("core show channels count"))
    return int(m.group(1)) if m else -1


def parked_space(lot="default"):
    """Space numbers currently occupied in a lot, from `parking show`."""
    return re.findall(r"Space\s*:\s*(\d+)", h.asterisk("parking show %s" % lot))


class ParkPickup(h.ItCase):
    def setUp(self):
        super().setUp()
        if not h.wait_until(lambda: channel_count() == 0, 10, 0.2):
            self.fail("Asterisk channels left over:\n" + h.asterisk("core show channels concise"))

    def tearDown(self):
        self.media_report()  # media checks are excused only on the Docker Desktop signature (harness.media_check)
        super().tearDown()

    # helpers ---------------------------------------------------------------------------------
    def party(self, user, register=True, level="4"):
        c = self.cli("--log-level", level)
        srtp = "mandatory" if user == "1003" else None
        if register:
            acc = self.registered(c, user, "IT_PW_" + user, srtp=srtp)
        else:
            acc = c.add_account(user, "IT_PW_" + user, srtp=srtp, extra="register=0")
        return c, acc

    def seen(self, c, kind, timeout=h.EVENT_TIMEOUT, **match):
        return c.wait_for_event(lambda o: o.get("type") == "event" and o.get("event") == kind and
                                all(o.get(k) == v for k, v in match.items()), timeout, from_start=True)

    def ended(self, c, cid, timeout=10):
        return self.seen(c, "call_state", timeout, call_state="ended", call_id=cid)

    def is_ended(self, c, cid):
        return bool(c.find_events(lambda o: o.get("call_state") == "ended" and o.get("call_id") == cid))

    def active(self, c, cid, timeout=h.EVENT_TIMEOUT):
        self.seen(c, "call_state", timeout, call_state="active", call_id=cid)
        self.seen(c, "call_media", timeout, media_state="active", call_id=cid)

    def call(self, c, acc, dest):
        r = c.run("call %d %s" % (acc, dest))
        self.assertEq(c, r["status"], "DG_OK", "call " + dest)
        return r["call_id"]

    def answer_next(self, c, timeout=15):
        inc = c.call_state("incoming", timeout=timeout)
        self.assertEq(c, c.run("answer %d" % inc["call_id"])["status"], "DG_OK", "answer")
        return inc

    def dtmf_crosses(self, sender, scid, receiver, rcid, digits, timeout=8):
        self.assertEq(sender, sender.run("dtmf %d %s" % (scid, digits))["status"], "DG_OK", "dtmf")
        self.media_check(receiver, "DTMF %s crosses" % digits, lambda: all(
            self.seen(receiver, "dtmf", timeout, call_id=rcid, digit=d) for d in digits))

    def two_way(self, c1, id1, c2, id2, digits=("13", "24")):
        self.dtmf_crosses(c1, id1, c2, id2, digits[0])
        self.dtmf_crosses(c2, id2, c1, id1, digits[1])

    def max_level(self, c, cid, seconds=2.0):
        best, end = 0.0, time.time() + seconds
        while time.time() < end:
            r = c.run("level %d" % cid)
            if r["status"] == "DG_OK":
                best = max(best, r["remote_level"])
            time.sleep(0.1)
        return best

    def a_with_r(self):
        """A (1001) calls R (1002); both ACTIVE with two-way media."""
        a, acc_a = self.party("1001", level="5")  # level 5: full SIP messages in stderr
        r, acc_r = self.party("1002")
        src = self.call(a, acc_a, "1002")
        r_cid = self.answer_next(r)["call_id"]
        self.active(a, src)
        self.active(r, r_cid)
        self.two_way(a, src, r, r_cid, ("1", "2"))
        return a, acc_a, src, r, acc_r, r_cid

    def park(self, a, src, dest="700"):
        """Blind transfer to a parking extension; returns the transfer event sequence."""
        self.assertEq(a, a.run("transfer %d %s" % (src, dest))["status"], "DG_OK", "transfer " + dest)
        seq = []
        while True:
            o = a.ev("call_transfer", timeout=15, call_id=src)
            seq.append((o["transfer_state"], o["sip_status"]))
            if o["transfer_state"] in ("succeeded", "failed"):
                return seq

    def sip_msgs(self, c, start):
        """Header blocks of SIP messages in c's trace (log level >= 4) whose first line starts with `start`."""
        out, cur = [], None
        for l in list(c.err):
            if l.startswith(start):
                cur = [l]
                out.append(cur)
            elif cur is not None:
                if not l.strip() or l.startswith("[dg:"):
                    cur = None
                else:
                    cur.append(l)
        return out

    def sipfrags(self, a):
        """Sipfrag bodies of the REFER NOTIFYs in A's SIP trace (log level 5)."""
        txt = "\n".join(list(a.err))
        return re.findall(r"Content-Type: message/sipfrag[^\n]*\n(?:[^\n]*\n)*?\n(SIP/2\.0 [^\n]*)", txt)

    def no_channels_left(self, timeout=10):
        if not h.wait_until(lambda: channel_count() == 0, timeout, 0.2):
            self.fail("Asterisk channels left over:\n" + h.asterisk("core show channels concise"))

    # B1 + B3: park, music on hold, retrieve by T, empty-space retrieve -------------------------
    def test_b1_b3_park_then_retrieve_by_other_device(self):
        a, acc_a, src, r, acc_r, r_cid = self.a_with_r()
        t, acc_t = self.party("1003")
        pres = t.run("presence %d 701" % acc_t)
        note("B2 presence subscribe 701: %s" % pres["status"])
        level_before = self.max_level(r, r_cid, 1.0)

        t0 = time.time()
        seq = self.park(a, src)
        note("B1 transfer events %r, NOTIFY sipfrags %r" % (seq, self.sipfrags(a)))
        e = self.ended(a, src)
        time.sleep(0.5)
        note("B1 A's leg ENDED %s %r %.2f s after the REFER; BYE received %d sent %d" % (
            e["sip_status"], e.get("reason"), time.time() - t0,
            sum("RX" in l and "Request msg BYE/" in l for l in a.err),
            sum("TX" in l and "Request msg BYE/" in l for l in a.err)))
        spaces = parked_space()
        level_parked = self.max_level(r, r_cid, 2.0)
        note("B1 parked in %r; R remote level before %.3f, parked %.3f; R media events %r" % (
            spaces, level_before, level_parked,
            [o["media_state"] for o in r.objs if o.get("event") == "call_media"]))
        # OBSERVED: no slot in any SIP signal to A: plain 100/200 sipfrags; Asterisk speaks "7 0 1" on A's
        # leg (audio) before the final NOTIFY; A's leg is then ended by the core's own BYE (grace).
        self.assertEq(a, seq, [("requested", 0), ("accepted", 202), ("progress", 100), ("succeeded", 200)], "park")
        self.assertEq(a, self.sipfrags(a), ["SIP/2.0 100 Trying", "SIP/2.0 200 OK"], "sipfrags")
        self.assertEq(a, e["sip_status"], 200, "A's leg")
        self.assertEq(r, spaces, ["701"], "parked space")
        self.media_check(r, "hold music heard by R", lambda: level_before < 0.05 and level_parked > 0.1)
        self.assertEq(r, [o["media_state"] for o in r.objs if o.get("event") == "call_media"], ["active"],
                      "R's media state (no re-INVITE when parked)")
        time.sleep(0.5)
        note("B2 presence events for 701: %r" % [(o["presence_state"], o.get("reason")) for o in t.objs
                                                if o.get("event") == "presence"])

        # B3: T retrieves the space; R and T talk.
        t_cid = self.call(t, acc_t, spaces[0] if spaces else "701")
        self.active(t, t_cid)
        self.two_way(t, t_cid, r, r_cid)
        note("B3 T retrieved %s: ACTIVE, DTMF both ways; R level now %.3f" % (
            spaces[0] if spaces else "?", self.max_level(r, r_cid, 1.0)))
        # A second retriever on the now empty space.
        self.assertTrue2(t, any(o.get("reason") == "On the phone" for o in t.objs if o.get("event") == "presence"),
                         "space 701 presence did not change while parked (parkinghints)")
        a2 = self.call(a, acc_a, "701")
        e2 = self.ended(a, a2)
        # OBSERVED: ParkedCall() answers, plays pbx-invalidpark and hangs up: 200 + BYE, not an error code.
        self.assertEq(a, e2["sip_status"], 200, "empty-space retrieve")
        note("B3 second retrieve of empty 701: ENDED %s %r; ACTIVE before? %s" % (
            e2["sip_status"], e2.get("reason"),
            bool(a.find_events(lambda o: o.get("call_id") == a2 and o.get("call_state") == "active"))))
        r.run("hangup %d" % r_cid)
        self.ended(t, t_cid)
        self.no_channels_left()

    # B2: park in a chosen space (custom dialplan 87XX) ------------------------------------------
    def test_b2_park_in_chosen_space(self):
        a, acc_a, src, r, acc_r, r_cid = self.a_with_r()
        seq = self.park(a, src, "8705")
        self.ended(a, src)
        spaces = parked_space()
        note("B2 transfer to 8705: events %r, parked in %r" % (seq, spaces))
        self.assertEq(r, spaces, ["705"], "chosen space")
        t, acc_t = self.party("1003")
        t_cid = self.call(t, acc_t, "705")
        self.active(t, t_cid)
        self.two_way(t, t_cid, r, r_cid)
        r.run("hangup %d" % r_cid)
        self.ended(t, t_cid)
        self.no_channels_left()

    # B2b: park into a space that is already occupied -------------------------------------------
    def test_b2_park_into_occupied_space(self):
        """A second blind-transfer park into an OCCUPIED space (stock Asterisk 20 res_parking, `87XX` dial string).

        A1 (1001) parks R1 (1002) in 705 via `8705`; A2 (1004) then parks R2 (1003, SRTP) via `8705` too.
        PINNED: no refusal and no signal: A2 sees the same events as a normal park (202, 100, 200) and its leg
        ends; Asterisk silently parks R2 in the NEXT FREE space (706) and leaves R1 in 705 untouched ("Parking
        ... at space 706" in the Asterisk log, `parking show` lists 705 and 706). Dialing 705 reaches R1, 706 R2.
        Consequence for the app: a blindly chosen space never fails on a clash, but the call may sit in a space
        other than the one the app announced, and nothing in SIP tells it which; a retriever dialing the chosen
        number gets the OTHER parked party (here R1), and the real space of R2 is unknown to the app.
        """
        a1, acc_a1, src1, r1, acc_r1, r1_cid = self.a_with_r()
        s1 = self.park(a1, src1, "8705")
        self.ended(a1, src1)
        self.assertEq(r1, parked_space(), ["705"], "first park")
        self.assertEq(a1, s1, [("requested", 0), ("accepted", 202), ("progress", 100), ("succeeded", 200)], "first park")

        a2 = self.cli("--log-level", "5")
        acc_a2 = self.registered(a2, "1004", "IT_PW_1004", srtp="mandatory")
        r2, acc_r2 = self.party("1003")
        src2 = self.call(a2, acc_a2, "1003")
        r2_cid = self.answer_next(r2)["call_id"]
        self.active(a2, src2)
        self.active(r2, r2_cid)
        self.two_way(a2, src2, r2, r2_cid, ("5", "6"))

        s2 = self.park(a2, src2, "8705")
        e2 = self.ended(a2, src2)
        spaces = parked_space()
        note("OCC second park to 8705: events %r, sipfrags %r, A2 leg ENDED %s; parked %r" % (
            s2, self.sipfrags(a2), e2["sip_status"], spaces))
        self.assertEq(a2, s2, [("requested", 0), ("accepted", 202), ("progress", 100), ("succeeded", 200)],
                      "second park into the occupied space looks like a success")
        self.assertEq(a2, self.sipfrags(a2), ["SIP/2.0 100 Trying", "SIP/2.0 200 OK"], "sipfrags")
        self.assertEq(a2, e2["sip_status"], 200, "A2's leg")
        self.assertEq(r1, sorted(spaces), ["705", "706"], "second call relocated to the next free space")
        self.assertEq(r1, self.is_ended(r1, r1_cid) or self.is_ended(r2, r2_cid), False, "parked calls disturbed")
        txt = h.asterisk("parking show default")
        self.assertTrue2(r1, re.search(r"Space\s*:\s*705\s+Channel\s*:\s*PJSIP/1002-\w+\s+Parker Dial String\s*:\s*PJSIP/1001", txt),
                         "705 still holds R1 (1002, parked by 1001):\n" + txt)
        self.assertTrue2(r2, re.search(r"Space\s*:\s*706\s+Channel\s*:\s*PJSIP/1003-\w+\s+Parker Dial String\s*:\s*PJSIP/1004", txt),
                         "706 holds R2 (1003, parked by 1004):\n" + txt)

        # Who does a device get on 705? Retriever 1005 sends "7"; only the call really bridged hears it.
        t, acc_t = self.party("1005")
        t_cid = self.call(t, acc_t, "705")
        self.active(t, t_cid)
        self.dtmf_crosses(t, t_cid, r1, r1_cid, "7")
        self.dtmf_crosses(r1, r1_cid, t, t_cid, "8")
        self.media_check(r2, "R2 (parked in 706) does not hear the retriever of 705", lambda: not r2.find_events(
            lambda o: o.get("event") == "dtmf" and o.get("call_id") == r2_cid and o.get("digit") == "7"))
        self.assertEq(r2, parked_space(), ["706"], "only 706 left parked")
        note("OCC dialing 705 bridged the retriever with R1 (1002); R2 still parked in %r" % parked_space())
        t.run("hangup %d" % t_cid)
        self.ended(r1, r1_cid)
        t2_cid = self.call(t, acc_t, "706")
        self.active(t, t2_cid)
        self.two_way(t, t2_cid, r2, r2_cid, ("3", "4"))
        note("OCC dialing 706 bridged the retriever with R2 (1003)")
        t.run("hangup %d" % t2_cid)
        self.ended(r2, r2_cid)
        self.no_channels_left()

    def test_b2_blind_transfer_to_short_lot_parkext_parks_in_default_lot(self):
        a, acc_a, src, r, acc_r, r_cid = self.a_with_r()
        self.park(a, src, "750")
        self.ended(a, src)
        note("B2 blind transfer to 750 (short lot's parkext): default %r, short %r" % (
            parked_space(), parked_space("short")))
        self.assertEq(r, (parked_space(), parked_space("short")), (["701"], []), "lot of a blind-transfer park")
        r.run("hangup %d" % r_cid)
        self.ended(r, r_cid)
        self.no_channels_left()

    # B3: the parker itself retrieves ---------------------------------------------------------
    def test_b3_parker_retrieves(self):
        a, acc_a, src, r, acc_r, r_cid = self.a_with_r()
        self.park(a, src)
        self.ended(a, src)
        back = self.call(a, acc_a, "701")
        self.active(a, back)
        self.two_way(a, back, r, r_cid)
        note("B3 parker retrieved 701 on a new call: two-way DTMF ok")
        a.run("hangup %d" % back)
        self.ended(r, r_cid)
        self.no_channels_left()

    # B4: retrieve from a second instance with A's credentials ----------------------------------
    def test_b4_unregistered_instance_retrieves(self):
        a, acc_a, src, r, acc_r, r_cid = self.a_with_r()
        self.park(a, src)
        self.ended(a, src)
        a2, acc_a2 = self.party("1001", register=False)
        cid = self.call(a2, acc_a2, "701")
        self.active(a2, cid)
        self.two_way(a2, cid, r, r_cid)
        note("B4 unregistered 1001 instance retrieved 701; contacts: %r" % [
            l.strip() for l in h.contacts().splitlines() if "1001/" in l])
        a2.run("hangup %d" % cid)
        self.ended(r, r_cid)
        self.no_channels_left()

    def test_b4_single_registration_account(self):
        """1005 allows one contact: a second instance registering evicts A's contact mid-call."""
        a, acc_a = self.party("1005", level="5")
        r, acc_r = self.party("1002")
        src = self.call(a, acc_a, "1002")
        r_cid = self.answer_next(r)["call_id"]
        self.active(a, src)
        self.active(r, r_cid)
        a2, acc_a2 = self.party("1005")
        note("B4 after the second 1005 REGISTER: contacts %r" % [
            l.strip() for l in h.contacts().splitlines() if "1005/" in l])
        self.two_way(a, src, r, r_cid, ("5", "6"))
        note("B4 A's ongoing call still two-way after its contact was replaced")
        seq = self.park(a, src)
        self.ended(a, src)
        note("B4 A (contact evicted) parked R: %r in %r" % (seq, parked_space()))
        cid = self.call(a2, acc_a2, "701")
        self.active(a2, cid)
        self.two_way(a2, cid, r, r_cid)
        note("B4 registered second 1005 instance retrieved 701")
        a2.run("hangup %d" % cid)
        self.ended(r, r_cid)
        self.no_channels_left()

    # B5: parking timeout -> call back to the parker --------------------------------------------
    def comeback(self, answer):
        a, acc_a, src, r, acc_r, r_cid = self.a_with_r()
        mark = len(a.objs)
        self.park(a, src, "8751")
        self.ended(a, src)
        note("B5 parked in short lot %r" % parked_space("short"))
        t0 = time.time()
        with a.cond:
            a.cursor = mark
        inc = a.call_state("incoming", timeout=20)
        note("B5 call back after %.1f s: remote_uri %r" % (time.time() - t0, inc["remote_uri"]))
        self.assertIn2(a, "1002", inc["remote_uri"], "call back shows the parked caller")
        invites = self.sip_msgs(a, "INVITE sip:")
        if invites:
            note("B5 call-back INVITE: %r" % [l for l in invites[-1] if not re.match(
                r"^(Via|Max-Forwards|Content-|Allow|Supported|Session-Expires|Min-SE|Call-ID|CSeq)", l)])
        # OBSERVED: the only marker of a returning parked call is Referred-By: the parker's own URI.
        self.assertTrue2(a, invites and any(l.startswith("Referred-By:") and "1001" in l for l in invites[-1]),
                         "no Referred-By in the call-back INVITE")
        return a, acc_a, r, r_cid, inc["call_id"], t0

    def test_b5_timeout_parker_answers(self):
        a, acc_a, r, r_cid, cid, _ = self.comeback(True)
        self.assertEq(a, a.run("answer %d" % cid)["status"], "DG_OK", "answer the call back")
        self.active(a, cid)
        self.two_way(a, cid, r, r_cid)
        note("B5 parker answered the call back: bridged with R, DTMF both ways")
        a.run("hangup %d" % cid)
        self.ended(r, r_cid)
        self.no_channels_left()

    def test_b5_timeout_parker_does_not_answer(self):
        a, acc_a, r, r_cid, cid, t0 = self.comeback(False)
        e = self.ended(a, cid, 20)
        note("B5 unanswered call back ENDED at A %s %r after %.1f s" % (e["sip_status"], e.get("reason"), time.time() - t0))
        self.assertEq(a, e["sip_status"], 487, "call back cancelled after comebackdialtime")
        er = h.wait_until(lambda: self.is_ended(r, r_cid), 20)
        self.assertTrue2(r, er, "R not hung up after the unanswered call back")
        note("B5 R afterwards: %s, parked spaces %r, channels %d" % (
            "ENDED %r" % [(o["sip_status"], o.get("reason")) for o in r.objs if o.get("call_state") == "ended"]
            if er else "still up", parked_space("short") + parked_space(), channel_count()))
        if not er:
            r.run("hangup %d" % r_cid)
        self.no_channels_left(15)

    # B6: R hangs up while parked --------------------------------------------------------------
    def test_b6_parked_party_hangs_up(self):
        a, acc_a, src, r, acc_r, r_cid = self.a_with_r()
        self.park(a, src)
        self.ended(a, src)
        r.run("hangup %d" % r_cid)
        self.ended(r, r_cid)
        time.sleep(0.5)
        note("B6 after R hung up: parked %r" % parked_space())
        t, acc_t = self.party("1003")
        cid = self.call(t, acc_t, "701")
        e = self.ended(t, cid)
        note("B6 retrieve of abandoned 701: ENDED %s %r" % (e["sip_status"], e.get("reason")))
        self.assertEq(t, e["sip_status"], 200, "abandoned-space retrieve (answered, invalid-park prompt, BYE)")
        self.no_channels_left()

    # B7: pickup -------------------------------------------------------------------------------
    def pickup(self, code, picker_user="1003", register=True):
        a, acc_a = self.party("1001", level="5")
        r, acc_r = self.party("1002")
        p, acc_p = self.party(picker_user, register=register)
        out = self.call(r, acc_r, "1001")
        ring = a.call_state("incoming", timeout=15)["call_id"]
        self.seen(r, "call_state", call_state="ringing", call_id=out)
        cid = self.call(p, acc_p, code)
        self.active(p, cid)
        e = self.ended(a, ring)
        cancels = self.sip_msgs(a, "CANCEL sip:")
        reason = [l for l in (cancels[-1] if cancels else []) if l.startswith("Reason")]
        self.active(r, out)
        self.two_way(r, out, p, cid)
        note("B7 %s by %s%s: picker ACTIVE, ringing 1001 ENDED %s %r, CANCEL Reason %r, caller ACTIVE "
             "(remote_uri %r), DTMF both ways" % (
                 code, picker_user, "" if register else " (unregistered)", e["sip_status"], e.get("reason"),
                 reason, [o["remote_uri"] for o in r.objs if o.get("call_state") == "active"][-1:]))
        # OBSERVED: the core reports 487 whatever the CANCEL's Reason says; the app cannot tell
        # "picked up elsewhere" from "caller gave up" today.
        self.assertEq(a, e["sip_status"], 487, "ringing device")
        self.assertTrue2(a, reason, "CANCEL without Reason")
        r.run("hangup %d" % out)
        self.ended(p, cid)
        self.no_channels_left()

    def test_b7_directed_pickup_by_other_extension(self):
        self.pickup("**1001")

    def test_b7_group_pickup_by_other_extension(self):
        self.pickup("*8")

    def test_b7_directed_pickup_by_unregistered_1001_instance(self):
        self.pickup("**1001", "1001", register=False)

    def test_b7_group_pickup_by_unregistered_1001_instance(self):
        self.pickup("*8", "1001", register=False)


if __name__ == "__main__":
    unittest.main()
