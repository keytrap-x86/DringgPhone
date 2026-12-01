"""Presence states of a colleague's extension (pick-up support): 1003 watches 1001 (Event: presence,
PIDF via the dialplan hint PJSIP/1001) while 1002 calls 1001.

Asterisk sends RPID <on-the-phone/> for ringing, in-call and on-hold; only the note differs
("Ringing" / "On the phone" / "On hold"); idle is "Ready" without an activity. The core maps that to
presence_state ringing / in_call / available (see dg_presence_state).
"""
import unittest

import harness as h


class PresenceStates(h.ItCase):
    def setUp(self):
        super().setUp()
        self.w = self.cli()   # watcher 1003 (SRTP-required account; presence needs no media)
        self.a = self.cli()   # watched 1001
        self.b = self.cli()   # caller 1002
        self.acc_w = self.registered(self.w, "1003", "IT_PW_1003", srtp="mandatory")
        self.acc_a = self.registered(self.a, "1001", "IT_PW_1001")
        self.acc_b = self.registered(self.b, "1002", "IT_PW_1002")
        r = self.w.run("presence %d 1001" % self.acc_w)
        self.assertEq(self.w, r["status"], "DG_OK", "presence subscribe 1001")
        self.pid = r["presence_id"]
        # Start from idle: wait for it (1001 may still be settling from an earlier module).
        self.w.wait_for_event(lambda o: o.get("event") == "presence" and o.get("presence_id") == self.pid and
                              (o.get("presence_state"), o.get("reason")) == ("available", "Ready"))
        self._last = "available"
        self._mark = self.w.cursor - 1   # index of that idle event

    def expect(self, state, reason):
        """Next presence event of our subscription with a different state must be (state, reason)."""
        w = self.w
        prev = getattr(self, "_last", None)

        def pred(o):
            return (o.get("type") == "event" and o.get("event") == "presence" and
                    o.get("presence_id") == self.pid and o.get("presence_state") not in ("unknown", prev))
        e = w.wait_for_event(pred)
        self.assertEq(w, (e["presence_state"], e["reason"]), (state, reason), "presence of 1001")
        self.assertEq(w, e["remote_uri"], "sip:1001@127.0.0.1:5060", "presence remote_uri")
        self._last = state
        return e

    def states(self):
        """Presence states of our subscription since the idle start, consecutive repeats merged."""
        with self.w.cond:
            events = [o for o in self.w.objs[self._mark:]
                      if o.get("event") == "presence" and o.get("presence_id") == self.pid]
        seq = []
        for o in events:
            if not seq or seq[-1] != o["presence_state"]:
                seq.append(o["presence_state"])
        return seq

    def incoming(self):
        e = self.a.call_state("incoming")
        return e["call_id"]

    def test_ring_answer_hangup(self):
        r = self.b.run("call %d 1001" % self.acc_b)
        self.assertEq(self.b, r["status"], "DG_OK", "1002 calls 1001")
        call_a = self.incoming()
        self.expect("ringing", "Ringing")
        self.assertEq(self.a, self.a.run("answer %d" % call_a)["status"], "DG_OK", "1001 answers")
        self.a.call_state("active")
        self.expect("in_call", "On the phone")
        self.end_call(self.a, call_a)       # 1001 hangs up
        self.b.call_state("ended")
        self.expect("available", "Ready")
        self.assertEq(self.w, self.states(), ["available", "ringing", "in_call", "available"], "state sequence")

    def test_ring_cancelled_by_caller(self):
        r = self.b.run("call %d 1001" % self.acc_b)
        self.assertEq(self.b, r["status"], "DG_OK", "1002 calls 1001")
        self.incoming()
        self.expect("ringing", "Ringing")
        self.end_call(self.b, r["call_id"])  # CANCEL before 1001 answers
        self.a.call_state("ended")
        self.expect("available", "Ready")
        self.assertEq(self.w, self.states(), ["available", "ringing", "available"], "state sequence")


if __name__ == "__main__":
    unittest.main()
