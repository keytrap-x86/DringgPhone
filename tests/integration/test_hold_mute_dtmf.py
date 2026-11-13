"""IT-004: hold / resume / mute / DTMF against the real Asterisk server."""
import datetime
import re
import subprocess
import time
import unittest

import harness as h


class HoldMuteDtmf(h.ItCase):
    def start_call(self, dest, *cli_args):
        c = self.cli(*cli_args)
        acc = self.registered(c)
        cid = c.run("call %d %s" % (acc, dest))["call_id"]
        c.call_state("active")
        return c, cid

    def rx_tx(self, c, cid):
        st = c.run("stats %d" % cid)
        self.assertEq(c, st["status"], "DG_OK")
        return st["rx_packets"], st["tx_packets"]

    def wait_stream_recreated(self, c, cid, before_rx):
        """A re-INVITE recreates the media stream, which restarts the RTP counters."""
        return h.wait_until(lambda: self.rx_tx(c, cid)[0] < before_rx, 5, 0.1)

    def test_hold_resume(self):
        c, cid = self.start_call("600", "--log-level", "5")
        c.stats_after(cid)
        rx0, _ = self.rx_tx(c, cid)
        self.assertTrue2(c, rx0 > 50, "no media before hold")

        self.assertEq(c, c.run("hold %d" % cid)["status"], "DG_OK")
        m = c.media("local_hold")
        self.assertEq(c, m["call_id"], cid)
        # Observed: local hold = re-INVITE with a=sendonly on the audio stream; the call stays
        # up (no call_state change) and the media stream is recreated, so the RTP counters
        # restart from ~0 instead of freezing. RTP is NOT stopped: sendonly allows sending,
        # and the core keeps emitting (silence) packets, so counters grow again afterwards.
        self.assertTrue2(c, self.wait_stream_recreated(c, cid, rx0), "stream not recreated after hold")
        self.assertTrue2(c, any("a=sendonly" in l for l in c.err), "no a=sendonly offer in SIP trace")
        self.assertTrue2(c, not c.find_events(lambda o: o.get("call_state") == "ended"), "call ended on hold")

        self.assertEq(c, c.run("resume %d" % cid)["status"], "DG_OK")
        m = c.media("active")
        self.assertEq(c, m["call_id"], cid)
        r1, t1 = self.rx_tx(c, cid)
        r2 = h.wait_until(lambda: self.rx_tx(c, cid)[0] > r1 + 25, 5)
        self.assertTrue2(c, r2, "rx did not grow after resume (rx=%d)" % r1)
        self.end_call(c, cid)

    def test_mute_unmute_keep_call_active(self):
        c, cid = self.start_call("600")
        self.assertEq(c, c.run("mute %d" % cid)["status"], "DG_OK")
        r1, _ = self.rx_tx(c, cid)
        self.assertTrue2(c, h.wait_until(lambda: self.rx_tx(c, cid)[0] > r1 + 25, 5), "rx stopped while muted")
        self.assertEq(c, c.run("unmute %d" % cid)["status"], "DG_OK")
        r1, _ = self.rx_tx(c, cid)
        self.assertTrue2(c, h.wait_until(lambda: self.rx_tx(c, cid)[0] > r1 + 25, 5), "rx stopped after unmute")
        states = [o["call_state"] for o in c.find_events(lambda o: o.get("event") == "call_state")]
        self.assertEq(c, states[-1], "active", "call state sequence %s" % states)
        self.assertTrue2(c, "ended" not in states, "call ended")
        self.assertTrue2(c, not c.find_events(lambda o: o.get("media_state") in ("local_hold", "error")),
                         "mute must not change media state")
        self.end_call(c, cid)

    def test_dtmf_from_server_606(self):
        c = self.cli()
        acc = self.registered(c)
        cid = c.run("call %d 606" % acc)["call_id"]
        digits = []
        while len(digits) < 5:
            o = c.ev("dtmf", timeout=10)
            self.assertEq(c, o["call_id"], cid)
            digits.append(o["digit"])
        self.assertEq(c, digits, ["1", "2", "3", "4", "#"])
        self.end_call(c, cid)

    def test_dtmf_send_42_observed_on_server(self):
        c, cid = self.start_call("600")
        h.asterisk("rtp set debug on")
        since = datetime.datetime.utcnow().strftime("%Y-%m-%dT%H:%M:%SZ")
        try:
            r = c.run("dtmf %d 42" % cid)
            self.assertEq(c, r["status"], "DG_OK")
            # Echo() reflects the digits, so the CLI also sees them as dtmf events.
            got = [c.ev("dtmf", timeout=8)["digit"] for _ in range(2)]
            self.assertEq(c, got, ["4", "2"], "echoed DTMF")
            # Server side: RFC 4733 events seen by RTP debug (start packets have mark 1),
            # grouped by sender so that concurrent suites cannot interleave with ours.
            def events():
                out = subprocess.run(["docker", "logs", "--since", since, h.CONTAINER],
                                     stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True).stdout
                per = {}
                for m in re.finditer(r"Got\s+RTP RFC2833 from\s+(\S+) .*?mark 1, event (\d+)", out):
                    per.setdefault(m.group(1), []).append(int(m.group(2)))
                return per
            ok = h.wait_until(lambda: any(any(v[i:i + 2] == [4, 2] for i in range(len(v)))
                                          for v in events().values()), 8, 0.5)
            self.assertTrue2(c, ok, "server did not log RFC2833 events 4,2: %s" % events())
        finally:
            h.asterisk("rtp set debug off")
        self.end_call(c, cid)


if __name__ == "__main__":
    unittest.main()
