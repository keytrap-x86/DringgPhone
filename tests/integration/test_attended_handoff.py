"""Call handoff through an Asterisk service extension, then attended transfer (REFER with Replaces).

Parties (each its own dringg-cli): A = 1001 (transferor, the user), R = 1002 (remote party),
T = 1004 (handoff target, plain RTP), U = 1003 (second parallel target in F5, SDES-SRTP required).

Flow: A and R are in a call bridged by Asterisk; A holds it and calls a service extension
(650/651/652 in infrastructure/sip-test-server/asterisk/extensions.conf) that never answers itself
but only Dial()s the target, so A's consultation call becomes ACTIVE only when T answers. A then
sends `attended <source> <consultation>`; Asterisk must bridge R with T and drop both of A's legs.

Media proof: with --null-audio every party sends silence, so RTP counters alone cannot show who is
bridged with whom. RFC 4733 DTMF sent by one party and received as `dtmf` events by the other is the
end-to-end check (Asterisk relays DTMF across a bridge), plus RTP counters on both ends: in a simple
bridge Asterisk only forwards what the peer sends, so rx growing at both ends means both directions
of both legs work.

Media on Docker Desktop (macOS): a client on the host advertises its LAN address in SDP; Asterisk's first
RTP goes there, leaves the VM through NAT and arrives from the VM address, so PJSIP logs "Remote RTP address
switched to 192.168.64.2:100xx" and that client's audio is lost for the call (one-way audio, also on a plain
1001 -> 1002 call, re-armed by every re-INVITE). No unprivileged fix exists (see harness.media_check), so every
media assertion (RTP counters, DTMF crossing) goes through media_check(): it runs everywhere and is excused only
when that switch is in a client's log; the test then prints "[MEDIA NOT VERIFIED]" and all signaling assertions
(states, SIP statuses, NOTIFY sequence, BYE counts, channel counts) still apply. On Linux/CI the media checks
are strict. DRINGG_IT_MEDIA_REQUIRED=1 makes "not verified" a failure.

Observed Asterisk 20.6 behaviour (pinned below):
- REFER -> 202 Accepted; NOTIFY sipfrag "100 Trying" (active), NOTIFY "200 OK" (terminated).
  Asterisk swaps R's channel into the consultation's bridge (R <-> T) right after the 202.
- Consultation leg: Asterisk sends BYE (Reason: Q.850;cause=16). Source leg: Asterisk sends no BYE,
  the core hangs up after its 2 s grace (as for blind transfer, test_transfer.py).
- R gets no re-INVITE at any point (hold, transfer): hold lives only in Asterisk's bridge; R's
  media state stays ACTIVE and its call id/dialog is unchanged.
"""
import re
import sys
import time
import unittest

import harness as h


def note(msg):
    sys.stderr.write("    [handoff] %s\n" % msg)


def channel_count():
    m = re.search(r"(\d+) active channels?", h.asterisk("core show channels count"))
    return int(m.group(1)) if m else -1


class AttendedHandoff(h.ItCase):
    def setUp(self):
        super().setUp()
        if not h.wait_until(lambda: channel_count() == 0, 10, 0.2):
            self.fail("Asterisk channels left over from an earlier test:\n" + h.asterisk("core show channels concise"))

    def tearDown(self):
        self.media_report()  # runs before the CLI cleanup (see the docstring)
        super().tearDown()

    # helpers ---------------------------------------------------------------------------------
    def parties(self, with_u=False):
        r = self.cli("--log-level", "4")  # level 4 logs "Remote RTP address switched" (tearDown)
        self.acc_r = self.registered(r, "1002", "IT_PW_1002")
        t = self.cli("--log-level", "4")
        self.acc_t = self.registered(t, "1004", "IT_PW_1004")
        u = None
        if with_u:
            u = self.cli("--log-level", "4")
            self.acc_u = self.registered(u, "1003", "IT_PW_1003", srtp="mandatory")  # 1003 requires SRTP
        a = self.cli("--log-level", "5")  # SIP trace on stderr: who sent which BYE
        self.acc_a = self.registered(a, "1001", "IT_PW_1001")
        return a, r, t, u

    def seen(self, c, kind, timeout=h.EVENT_TIMEOUT, **match):
        """Like Cli.ev, but searches every event so far (call and media events race each other)."""
        return c.wait_for_event(lambda o: o.get("type") == "event" and o.get("event") == kind and
                                all(o.get(k) == v for k, v in match.items()), timeout, from_start=True)

    def ended_events(self, c, cid):
        return c.find_events(lambda o: o.get("event") == "call_state" and o.get("call_state") == "ended"
                             and o.get("call_id") == cid)

    def wait_ended(self, c, cid, timeout=10):
        return self.seen(c, "call_state", timeout, call_state="ended", call_id=cid)

    def not_ended(self, c, cid, what):
        self.assertTrue2(c, not self.ended_events(c, cid), "%s ended" % what)

    def two_way(self, c1, id1, c2, id2, timeout=3):
        """Both ends of a bridged pair receive RTP (see the module docstring)."""
        return self.media_check(c1, "RTP both ways", lambda: self.rx_grows(c1, id1, 25, timeout, False) and
                                self.rx_grows(c2, id2, 25, timeout, False))

    def established(self, caller, callee, dial, also_ringing=()):
        """caller runs `dial`, callee answers, both directions carry RTP.
        `also_ringing`: further parties that ring too and must end (cancelled) when callee answers.
        Returns (caller's call id, callee's call id)."""
        res = caller.run(dial)
        self.assertEq(caller, res["status"], "DG_OK", dial)
        out = res["call_id"]
        inc = callee.call_state("incoming", timeout=15)["call_id"]
        others = [(c, c.call_state("incoming", timeout=15)["call_id"]) for c in also_ringing]
        self.seen(caller, "call_state", call_state="ringing", call_id=out)
        self.assertTrue2(caller, not caller.find_events(
            lambda o: o.get("call_id") == out and o.get("call_state") == "active"), "ACTIVE before the answer")
        self.answered_at = time.time()
        self.assertEq(callee, callee.run("answer %d" % inc)["status"], "DG_OK", "answer")
        for c, cid in ((caller, out), (callee, inc)):
            self.seen(c, "call_state", call_state="active", call_id=cid)
            self.seen(c, "call_media", media_state="active", call_id=cid)
        self.active_at = time.time()
        for c, cid in others:
            e = self.wait_ended(c, cid)
            note("other target ENDED %s %r when the first answered" % (e["sip_status"], e.get("reason")))
            self.assertEq(c, e["sip_status"], 487, "other target got CANCEL")
        self.assertTrue2(caller, self.two_way(caller, out, callee, inc), "one-way RTP on '%s'" % dial)
        return out, inc

    def connect(self, a, r, a_calls=True):
        """A <-> R through Asterisk (Dial bridge); returns (A's call id, R's call id)."""
        if a_calls:
            src, r_cid = self.established(a, r, "call %d 1002" % self.acc_a)
        else:
            r_cid, src = self.established(r, a, "call %d 1001" % self.acc_r)
        self.dtmf_crosses(a, src, r, r_cid, "1")
        self.dtmf_crosses(r, r_cid, a, src, "2")
        return src, r_cid

    def hold(self, a, r, src):
        """A holds the source call. OBSERVED: R is not told (no re-INVITE from Asterisk, no media event)."""
        mark = len(r.objs)
        self.assertEq(a, a.run("hold %d" % src)["status"], "DG_OK", "hold")
        self.seen(a, "call_media", media_state="local_hold", call_id=src)
        time.sleep(0.5)
        self.assertTrue2(r, not [o for o in r.objs[mark:] if o.get("event") == "call_media"],
                         "R got a media event when A held")

    def hold_and_consult(self, a, r, src, ext):
        """A holds the source call and calls the service extension; returns the consultation id."""
        self.hold(a, r, src)
        res = a.run("call %d %s" % (self.acc_a, ext))
        self.assertEq(a, res["status"], "DG_OK", "consultation call")
        return res["call_id"]

    def dtmf_crosses(self, sender, scid, receiver, rcid, digits, timeout=8):
        """Digits sent by `sender` arrive at `receiver` as RFC 4733 events; returns the delay."""
        t0 = time.time()
        self.assertEq(sender, sender.run("dtmf %d %s" % (scid, digits))["status"], "DG_OK", "dtmf")
        self.media_check(receiver, "DTMF %s crosses" % digits, lambda: all(
            self.seen(receiver, "dtmf", timeout, call_id=rcid, digit=d) for d in digits))
        return time.time() - t0

    def rx_grows(self, c, cid, by=25, timeout=5, check=True):
        """RTP packets keep arriving at `c` (a media check: excused only per harness.media_check)."""
        def grows():
            rx = c.run("stats %d" % cid)["rx_packets"]
            return h.wait_until(lambda: c.run("stats %d" % cid)["rx_packets"] > rx + by, timeout, 0.1)
        return self.media_check(c, "RTP arrives", grows) if check else grows()

    def transfer_seq(self, a, src):
        seq = []
        while True:
            o = a.ev("call_transfer", timeout=15, call_id=src)
            seq.append((o["transfer_state"], o["sip_status"]))
            if o["transfer_state"] in ("succeeded", "failed"):
                return seq

    def bye_lines(self, a, direction):
        return [l for l in list(a.err) if direction in l and "Request msg BYE/" in l]

    def resume_and_talk(self, a, src, r, r_cid):
        """The held source call is still up: resume it, then DTMF crosses A <-> R both ways."""
        self.not_ended(a, src, "A's source call")
        self.not_ended(r, r_cid, "R's call")
        with a.cond:
            a.cursor = len(a.objs)  # only a media event after the resume counts
        self.assertEq(a, a.run("resume %d" % src)["status"], "DG_OK", "resume")
        a.media("active", call_id=src)
        self.dtmf_crosses(a, src, r, r_cid, "34")
        self.dtmf_crosses(r, r_cid, a, src, "56")

    def hang_up_all(self, *pairs):
        for c, cid in pairs:
            if not self.ended_events(c, cid):
                c.run("hangup %d" % cid)
                self.wait_ended(c, cid)

    def no_channels_left(self, timeout=10):
        if not h.wait_until(lambda: channel_count() == 0, timeout, 0.2):
            self.fail("Asterisk channels left over:\n" + h.asterisk("core show channels concise"))

    # main flow -------------------------------------------------------------------------------
    def handoff(self, a, r, t, src, r_cid, ext="650", loser=None):
        """Consultation via `ext`, `t` answers, attended transfer, R <-> T verified."""
        self.hold(a, r, src)
        cons, t_cid = self.established(a, t, "call %d %s" % (self.acc_a, ext),
                                       also_ringing=(loser,) if loser else ())
        t_answer, t_cons_active = self.answered_at, self.active_at
        rang = len(t.find_events(lambda o: o.get("call_state") == "incoming"))

        self.assertEq(a, a.run("attended %d %d" % (src, cons))["status"], "DG_OK", "attended transfer")
        t_refer = time.time()
        seq = self.transfer_seq(a, src)
        t_final = time.time()
        self.assertEq(a, seq, [("requested", 0), ("accepted", 202), ("progress", 100), ("succeeded", 200)],
                      "transfer event sequence")
        bridges = h.asterisk("bridge show all")

        # R and T hear each other through the new bridge.
        d1 = self.dtmf_crosses(t, t_cid, r, r_cid, "159")
        t_talk = time.time()
        d2 = self.dtmf_crosses(r, r_cid, t, t_cid, "260")
        self.assertTrue2(t, self.rx_grows(t, t_cid), "no RTP towards T after the transfer")
        self.assertTrue2(r, self.rx_grows(r, r_cid), "no RTP towards R after the transfer")
        note("timing from T's answer: consult ACTIVE %.2f s, REFER sent %.2f s, final NOTIFY %.2f s, "
             "T->R DTMF received %.2f s (sending 3 digits took %.2f s; R->T %.2f s)" %
             (t_cons_active - t_answer, t_refer - t_answer, t_final - t_answer, t_talk - t_answer, d1, d2))
        note("bridges right after the final NOTIFY:\n" + bridges.rstrip())

        # A's legs: both end exactly once.
        e_src = self.wait_ended(a, src)
        e_cons = self.wait_ended(a, cons)
        t_src_end = time.time()
        time.sleep(1.0)
        for cid in (src, cons):
            self.assertEq(a, len(self.ended_events(a, cid)), 1, "exactly one ENDED for call %d" % cid)
        rx_bye, tx_bye = self.bye_lines(a, "RX"), self.bye_lines(a, "TX")
        note("A: source ENDED %s %r, consultation ENDED %s %r, %.2f s after SUCCEEDED (last of both); "
             "BYE received %d, BYE sent %d" % (e_src["sip_status"], e_src.get("reason"), e_cons["sip_status"],
                                                e_cons.get("reason"), t_src_end - t_final, len(rx_bye), len(tx_bye)))
        # OBSERVED: Asterisk BYEs the consultation leg; the core BYEs the source leg after its grace.
        self.assertEq(a, (len(rx_bye), len(tx_bye)), (1, 1), "BYE received / sent by A")
        self.assertEq(a, e_cons["sip_status"], 200, "consultation ended by Asterisk's BYE")
        self.assertEq(a, e_src["sip_status"], 200, "source ended by the core's BYE")
        self.assertTrue2(a, 1.5 <= t_src_end - t_final < 6, "source ENDED %.2f s after SUCCEEDED (2 s grace)"
                         % (t_src_end - t_final))

        # R and T keep their dialogs (Asterisk is a B2BUA) and still talk after A left.
        self.assertEq(t, len(t.find_events(lambda o: o.get("call_state") == "incoming")), rang,
                      "T rang again (a blind transfer to the service extension instead of Replaces?)")
        self.not_ended(r, r_cid, "R's call")
        self.not_ended(t, t_cid, "T's call")
        self.assertTrue2(r, not r.find_events(lambda o: o.get("event") == "call_transfer"), "R saw a REFER")
        self.assertTrue2(r, [o["media_state"] for o in r.objs if o.get("event") == "call_media"] == ["active"],
                         "R's media state changed")
        self.dtmf_crosses(t, t_cid, r, r_cid, "7")
        self.dtmf_crosses(r, r_cid, t, t_cid, "8")
        self.assertTrue2(r, self.rx_grows(r, r_cid), "RTP towards R stopped after A left")
        self.assertTrue2(t, self.rx_grows(t, t_cid), "RTP towards T stopped after A left")

        self.assertEq(r, r.run("hangup %d" % r_cid)["status"], "DG_OK", "R hangs up")
        self.wait_ended(r, r_cid)
        e = self.wait_ended(t, t_cid)
        note("R hung up -> T ENDED %s %r" % (e["sip_status"], e.get("reason")))
        self.no_channels_left()

    def test_handoff_a_called_r(self):
        a, r, t, _ = self.parties()
        src, r_cid = self.connect(a, r, a_calls=True)
        self.handoff(a, r, t, src, r_cid)

    def test_handoff_r_called_a(self):
        a, r, t, _ = self.parties()
        src, r_cid = self.connect(a, r, a_calls=False)
        self.handoff(a, r, t, src, r_cid)

    def test_f5_two_targets_first_answer_wins(self):
        """652 rings 1004 and 1003; 1003 (SRTP) answers, 1004 is cancelled; the handoff goes to 1003."""
        a, r, t, u = self.parties(with_u=True)
        src, r_cid = self.connect(a, r)
        self.handoff(a, r, u, src, r_cid, ext="652", loser=t)

    # failure paths ---------------------------------------------------------------------------
    def test_f1_target_never_answers(self):
        a, r, t, _ = self.parties()
        src, r_cid = self.connect(a, r)
        cons = self.hold_and_consult(a, r, src, "651")  # Dial timeout 5 s
        t_cid = t.call_state("incoming", timeout=15)["call_id"]
        t0 = time.time()
        e_t = self.wait_ended(t, t_cid, 12)
        e_a = self.wait_ended(a, cons, 12)
        note("F1: after %.1f s T ENDED %s %r, A's consultation ENDED %s %r" % (
            time.time() - t0, e_t["sip_status"], e_t.get("reason"), e_a["sip_status"], e_a.get("reason")))
        # OBSERVED: Dial() times out -> Asterisk CANCELs T (487) and rejects A's call with 603 Decline
        # (the code comes from the dialplan's Hangup() after Dial; DIALSTATUS NOANSWER).
        self.assertEq(t, e_t["sip_status"], 487, "T cancelled")
        self.assertEq(a, e_a["sip_status"], 603, "consultation failure status")
        self.resume_and_talk(a, src, r, r_cid)
        self.hang_up_all((a, src))
        self.wait_ended(r, r_cid)
        self.no_channels_left()

    def test_f2_target_declines(self):
        a, r, t, _ = self.parties()
        src, r_cid = self.connect(a, r)
        cons = self.hold_and_consult(a, r, src, "650")
        t_cid = t.call_state("incoming", timeout=15)["call_id"]
        self.assertEq(t, t.run("hangup %d 486" % t_cid)["status"], "DG_OK", "T declines")
        e_a = self.wait_ended(a, cons)
        note("F2: A's consultation ENDED %s %r" % (e_a["sip_status"], e_a.get("reason")))
        self.assertEq(a, e_a["sip_status"], 486, "consultation failure status (T's 486 relayed)")
        self.resume_and_talk(a, src, r, r_cid)
        self.hang_up_all((a, src))
        self.wait_ended(r, r_cid)
        self.no_channels_left()

    def test_f3_a_cancels_while_target_rings(self):
        a, r, t, _ = self.parties()
        src, r_cid = self.connect(a, r)
        cons = self.hold_and_consult(a, r, src, "650")
        t_cid = t.call_state("incoming", timeout=15)["call_id"]
        self.seen(a, "call_state", call_state="ringing", call_id=cons)
        self.assertEq(a, a.run("hangup %d" % cons)["status"], "DG_OK", "A cancels")
        e_a = self.wait_ended(a, cons)
        e_t = self.wait_ended(t, t_cid)
        note("F3: A's consultation ENDED %s %r, T ENDED %s %r" % (
            e_a["sip_status"], e_a.get("reason"), e_t["sip_status"], e_t.get("reason")))
        self.assertEq(t, e_t["sip_status"], 487, "T got CANCEL")
        self.resume_and_talk(a, src, r, r_cid)
        self.hang_up_all((a, src))
        self.wait_ended(r, r_cid)
        self.no_channels_left()

    def test_f4_r_hangs_up_while_target_rings(self):
        a, r, t, _ = self.parties()
        src, r_cid = self.connect(a, r)
        cons = self.hold_and_consult(a, r, src, "650")
        t_cid = t.call_state("incoming", timeout=15)["call_id"]
        self.assertEq(r, r.run("hangup %d" % r_cid)["status"], "DG_OK", "R hangs up")
        e_src = self.wait_ended(a, src)
        note("F4: A's held source ENDED %s %r after R hung up; BYE received by A: %d" % (
            e_src["sip_status"], e_src.get("reason"), len(self.bye_lines(a, "RX"))))
        self.assertEq(a, len(self.bye_lines(a, "RX")), 1, "Asterisk BYEs A's held source leg")
        self.not_ended(t, t_cid, "T (still ringing)")
        self.assertEq(a, a.run("hangup %d" % cons)["status"], "DG_OK", "A cancels the consultation")
        e_a = self.wait_ended(a, cons)
        e_t = self.wait_ended(t, t_cid)
        note("F4: consultation ENDED %s %r, T ENDED %s %r" % (
            e_a["sip_status"], e_a.get("reason"), e_t["sip_status"], e_t.get("reason")))
        self.assertEq(t, e_t["sip_status"], 487, "T got CANCEL")
        self.no_channels_left()


if __name__ == "__main__":
    unittest.main()
