"""IT-002: call flows against the real Asterisk server (extensions 600-606, 699)."""
import unittest

import harness as h


class Calls(h.ItCase):
    def setUp(self):
        super().setUp()
        self.c = self.cli()

    def start(self, transport="udp", user="1002", pw="IT_PW_1002", **kw):
        acc = self.registered(self.c, user, pw, transport=transport, **kw)
        return acc

    def place(self, acc, dest):
        r = self.c.run("call %d %s" % (acc, dest))
        self.assertEq(self.c, r["status"], "DG_OK", "call " + dest)
        return r["call_id"]

    def echo_flow(self, transport):
        c = self.c
        acc = self.start(transport)
        cid = self.place(acc, "600")
        d = c.call_state("dialing")
        self.assertEq(c, d["direction"], "outgoing")
        c.call_state("connecting")
        m = c.media("active")
        self.assertTrue2(c, m.get("codec"), "no codec in call_media")
        c.call_state("active")
        st = c.stats_after(cid)
        self.assertTrue2(c, st["rx_packets"] > 50 and st["tx_packets"] > 50, "RTP not flowing: %s" % st)
        self.assertTrue2(c, st["rx_lost"] <= max(5, st["rx_packets"] // 20), "excess loss: %s" % st)
        self.end_call(c, cid)

    def test_echo_udp(self):
        self.echo_flow("udp")

    def test_echo_tcp(self):
        self.echo_flow("tcp")

    def test_server_hangup_602(self):
        c = self.c
        cid = self.place(self.start(), "602")
        c.call_state("active")
        e = c.call_state("ended", timeout=8)   # server Wait(1) + BYE
        self.assertEq(c, e["call_id"], cid)

    def test_busy_604(self):
        c = self.c
        self.place(self.start(), "604")
        e = c.call_state("ended")
        self.assertEq(c, e["sip_status"], 486)
        self.assertTrue2(c, not c.find_events(lambda o: o.get("call_state") == "active"), "must never be active")

    def test_cancel_during_ringing_605(self):
        c = self.c
        cid = self.place(self.start(), "605")
        c.call_state("ringing")
        r = c.run("hangup %d" % cid)
        self.assertEq(c, r["status"], "DG_OK")
        e = c.call_state("ended")
        self.assertEq(c, e["sip_status"], 487)

    def test_nonexistent_699(self):
        c = self.c
        self.place(self.start(), "699")
        e = c.call_state("ended")
        # Observed server behaviour: dialplan has no 699 -> Asterisk answers 404 Not Found.
        self.assertEq(c, e["sip_status"], 404)

    def _callback(self):
        """Call 603, wait for server hangup and the callback INVITE; return (acc, incoming event)."""
        c = self.c
        acc = self.start()
        first = self.place(acc, "603")
        c.call_state("active")
        c.call_state("ended", timeout=8)
        inc = c.call_state("incoming", timeout=15)
        self.assertEq(c, inc["direction"], "incoming")
        self.assertTrue2(c, inc["call_id"] != first, "incoming reused the dead call id")
        return acc, inc

    def test_callback_603_answer(self):
        c = self.c
        acc, inc = self._callback()
        cid = inc["call_id"]
        r = c.run("answer %d" % cid)
        self.assertEq(c, r["status"], "DG_OK")
        c.call_state("active")
        # for incoming calls call_media(active) is emitted before connecting/active
        self.assertTrue2(c, c.find_events(lambda o: o.get("event") == "call_media" and o.get("call_id") == cid
                                          and o.get("media_state") == "active"), "no call_media active")
        st = c.stats_after(cid, min_packets=0)
        self.assertTrue2(c, st["rx_packets"] > 0 and st["tx_packets"] > 0, "no media: %s" % st)
        self.end_call(c, cid)

    def test_callback_603_reject(self):
        c = self.c
        acc, inc = self._callback()
        r = c.run("hangup %d 486" % inc["call_id"])
        self.assertEq(c, r["status"], "DG_OK")
        e = c.call_state("ended")
        self.assertEq(c, e["call_id"], inc["call_id"])
        self.assertTrue2(c, not c.find_events(lambda o: o.get("call_state") == "active"
                                              and o.get("call_id") == inc["call_id"]), "rejected call went active")

    def test_two_simultaneous_calls(self):
        c = self.c
        acc = self.start()
        a = self.place(acc, "600")
        c.ev("call_state", call_id=a, call_state="active")
        b = self.place(acc, "600")
        self.assertTrue2(c, a != b, "same call id")
        c.ev("call_state", call_id=b, call_state="active")
        # Core behaviour (observed): the first call is NOT ended and NOT auto-held when the
        # second becomes active; both stay active with media flowing.
        a_events = c.find_events(lambda o: o.get("type") == "event" and o.get("call_id") == a)
        self.assertTrue2(c, not [o for o in a_events if o.get("call_state") == "ended"], "first call ended")
        self.assertTrue2(c, not [o for o in a_events if o.get("media_state") in ("local_hold", "remote_hold")],
                         "first call was put on hold")
        for cid in (a, b):
            st = c.stats_after(cid)
            self.assertTrue2(c, st["rx_packets"] > 50 and st["tx_packets"] > 50, "call %d: %s" % (cid, st))
        self.end_call(c, b)
        c.run("hangup %d" % a)
        c.ev("call_state", call_id=a, call_state="ended")


if __name__ == "__main__":
    unittest.main()
