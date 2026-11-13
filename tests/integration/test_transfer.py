"""IT-030 (CORE-030): blind transfer we initiate, end to end through Asterisk.

1002 (transferor, CLI A) calls 1003 (transferee, CLI B) through Asterisk's Dial() bridge, then
transfers B to 600 (Echo). Asserts the transferor's event sequence and that B ends up in the echo
application (RTP echoed back), with B's own dialog unchanged (Asterisk is a B2BUA: B never sees
the REFER, it just gets a new bridge peer).

Observed Asterisk behaviour (test server, res_pjsip_refer): REFER -> 202 Accepted, NOTIFY "100 Trying"
(Subscription-State active), NOTIFY "200 OK" (terminated) once 600 answered; Asterisk then does NOT
send BYE to the transferor, so the core ends our leg itself after kTransferHangupGrace (2 s).
"""
import time
import unittest

import harness as h


class Transfer(h.ItCase):
    def test_blind_transfer_1003_to_echo(self):
        b = self.cli()
        self.registered(b, "1003", "IT_PW_1003", srtp="mandatory")  # 1003 requires SDES-SRTP
        a = self.cli("--log-level", "5")  # SIP trace on stderr: who sent the BYE
        acc_a = self.registered(a)  # 1002

        r = a.run("call %d 1003" % acc_a)
        self.assertEq(a, r["status"], "DG_OK", "call 1003")
        cid_a = r["call_id"]
        inc = b.call_state("incoming", timeout=15)
        cid_b = inc["call_id"]
        self.assertEq(b, b.run("answer %d" % cid_b)["status"], "DG_OK", "answer")
        b.call_state("active")
        a.media("active", call_id=cid_a)
        a.call_state("active", call_id=cid_a)

        self.assertEq(a, a.run("transfer %d 600" % cid_a)["status"], "DG_OK", "transfer")
        seq = []
        while True:
            o = a.ev("call_transfer", timeout=15, call_id=cid_a)
            seq.append((o["transfer_state"], o["sip_status"]))
            if o["transfer_state"] in ("succeeded", "failed"):
                break
        succeeded_at = time.time()
        # Observed with the Asterisk test server: 202 Accepted, NOTIFY 100 Trying, NOTIFY 200 OK.
        self.assertEq(a, seq, [("requested", 0), ("accepted", 202), ("progress", 100), ("succeeded", 200)],
                      "transfer event sequence")

        # Our leg ends exactly once. Asterisk does not BYE the transferor: the core hangs up after
        # its 2 s grace time.
        e = a.call_state("ended", timeout=10, call_id=cid_a)
        self.assertEq(a, e["call_id"], cid_a)
        waited = time.time() - succeeded_at
        self.assertTrue2(a, 1.5 <= waited < 6, "ENDED %.2f s after SUCCEEDED (core BYE after the grace)" % waited)
        sent_bye = h.wait_until(lambda: any("TX" in l and "Request msg BYE/" in l for l in list(a.err)), 5)
        self.assertTrue2(a, sent_bye, "our BYE not in the SIP trace")
        self.assertTrue2(a, not any("RX" in l and "Request msg BYE/" in l for l in list(a.err)), "Asterisk sent BYE")
        time.sleep(1.0)  # anything that would follow ENDED
        ended = a.find_events(lambda o: o.get("event") == "call_state" and o.get("call_state") == "ended")
        self.assertEq(a, len(ended), 1, "exactly one ENDED")
        after = a.find_events(lambda o: o.get("event") == "call_transfer")
        self.assertEq(a, len(after), len(seq), "no transfer event after the final one")

        # The transferee is now talking to the echo application: its call is still up and RTP is
        # echoed back (rx keeps growing).
        self.assertTrue2(b, not b.find_events(lambda o: o.get("call_state") == "ended"), "transferee call ended")
        st = b.run("stats %d" % cid_b)
        self.assertEq(b, st["status"], "DG_OK", "stats")
        rx0 = st["rx_packets"]
        grew = h.wait_until(lambda: b.run("stats %d" % cid_b)["rx_packets"] > rx0 + 50, 8, 0.2)
        self.assertTrue2(b, grew, "no RTP towards the transferee after the transfer")
        self.assertTrue2(b, not b.find_events(lambda o: o.get("event") == "call_transfer"),
                         "the transferee saw no REFER (Asterisk handles it)")
        self.end_call(b, cid_b)


if __name__ == "__main__":
    unittest.main()
