"""IT-002: call flows against the real Asterisk server (extensions 600-606, 699)."""
import time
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

    # ---- multiple calls / audio focus (CORE-032) ----------------------------------------

    def media_count(self, cid, state):
        return len(self.c.find_events(lambda o: o.get("event") == "call_media" and o.get("call_id") == cid
                                      and o.get("media_state") == state))

    def wait_media_count(self, cid, state, n, timeout=10):
        ok = h.wait_until(lambda: self.media_count(cid, state) >= n, timeout)
        self.assertTrue2(self.c, ok, "call %d: no call_media %s #%d" % (cid, state, n))

    def rx_grows(self, cid, by=25, timeout=5):
        r0 = self.c.run("stats %d" % cid)["rx_packets"]
        return h.wait_until(lambda: self.c.run("stats %d" % cid)["rx_packets"] > r0 + by, timeout)

    def two_calls(self):
        """Two echo calls; returns (a, b) once b is active and a auto-held."""
        c = self.c
        acc = self.start()
        a = self.place(acc, "600")
        c.ev("call_state", call_id=a, call_state="active")
        self.wait_media_count(a, "active", 1)
        b = self.place(acc, "600")
        self.assertTrue2(c, a != b, "same call id")
        c.ev("call_state", call_id=b, call_state="active")
        # Core policy: one call has the audio focus; the first call is put on local hold
        # automatically when the second becomes active (not ended).
        self.wait_media_count(a, "local_hold", 1)
        return a, b

    def hang_up(self, cid):
        self.assertEq(self.c, self.c.run("hangup %d" % cid)["status"], "DG_OK")
        self.c.ev("call_state", call_id=cid, call_state="ended")

    def test_two_simultaneous_calls(self):
        c = self.c
        a, b = self.two_calls()
        a_events = c.find_events(lambda o: o.get("type") == "event" and o.get("call_id") == a)
        self.assertTrue2(c, not [o for o in a_events if o.get("call_state") == "ended"], "first call ended")
        st = c.stats_after(b)
        self.assertTrue2(c, st["rx_packets"] > 50 and st["tx_packets"] > 50, "call %d: %s" % (b, st))
        self.assertTrue2(c, self.rx_grows(b), "focused call's RTP stopped")
        self.assertEq(c, self.media_count(b, "local_hold"), 0, "focused call was held")
        self.hang_up(b)
        self.hang_up(a)

    def test_two_calls_swap_and_no_auto_resume(self):
        c = self.c
        a, b = self.two_calls()
        # Resume A: B is held automatically, A's echo flows again.
        self.assertEq(c, c.run("resume %d" % a)["status"], "DG_OK")
        self.wait_media_count(a, "active", 2)
        self.wait_media_count(b, "local_hold", 1)
        self.assertTrue2(c, self.rx_grows(a), "resumed call has no RTP")
        # Swap back to B.
        self.assertEq(c, c.run("resume %d" % b)["status"], "DG_OK")
        self.wait_media_count(b, "active", 2)
        self.wait_media_count(a, "local_hold", 2)
        self.assertTrue2(c, self.rx_grows(b), "resumed call has no RTP")
        # Ending the focused call does not resume the held one.
        self.hang_up(b)
        time.sleep(2)
        self.assertEq(c, self.media_count(a, "active"), 2, "held call was resumed automatically")
        self.assertTrue2(c, not c.find_events(lambda o: o.get("call_id") == a and o.get("call_state") == "ended"),
                         "held call ended")
        self.assertEq(c, c.run("resume %d" % a)["status"], "DG_OK")
        self.wait_media_count(a, "active", 3)
        self.hang_up(a)

    def test_call_waiting_603_callback(self):
        """603 calls back ~2 s after hanging up; meanwhile an echo call becomes active."""
        c = self.c
        acc = self.start()
        first = self.place(acc, "603")
        c.ev("call_state", call_id=first, call_state="ended", timeout=8)
        a = self.place(acc, "600")
        c.ev("call_state", call_id=a, call_state="active")
        self.wait_media_count(a, "active", 1)
        inc = c.wait_for_event(lambda o: o.get("event") == "call_state" and o.get("call_state") == "incoming",
                               timeout=15, from_start=True)
        cw = inc["call_id"]
        self.assertTrue2(c, cw not in (first, a), "incoming reused a call id")
        # Call waiting: presented, the active call is not disturbed while it rings.
        time.sleep(1)
        self.assertEq(c, self.media_count(a, "local_hold"), 0, "ringing call put the active call on hold")
        self.assertTrue2(c, self.rx_grows(a), "active call's RTP stopped while the second call rang")
        # Answering it holds the active call.
        self.assertEq(c, c.run("answer %d" % cw)["status"], "DG_OK")
        c.ev("call_state", call_id=cw, call_state="active")
        self.wait_media_count(a, "local_hold", 1)
        self.hang_up(cw)
        self.hang_up(a)


if __name__ == "__main__":
    unittest.main()
