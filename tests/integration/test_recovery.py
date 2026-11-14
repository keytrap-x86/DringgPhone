"""IT for CORE-036 / CORE-011: registration recovers from a registrar outage without user action.

Uses its OWN throwaway registrar -- a SIPp process (core/tests/sipp/registrar_ok.xml) over TCP on a
free loopback port -- so the shared Asterisk container is never stopped. Production timings (no test
hooks): the CLI must report the outage at once (the TCP connection drops) and be registered again
by the core's back-off retries (5 s, 10 s, ... +/-20 %) once the registrar listens again. Skips
when sipp is not installed.
"""
import os
import shutil
import signal
import socket
import subprocess
import tempfile
import time
import unittest

import harness as h

SCENARIO = os.path.join(h.ROOT, "core/tests/sipp/registrar_ok.xml")
SIPP = shutil.which("sipp")


def free_tcp_port():
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind((h.HOST, 0))
        return s.getsockname()[1]


class Registrar:
    """A SIPp registrar over TCP that can be taken down and brought back on the same port."""

    def __init__(self, port, workdir):
        self.port = port
        self.workdir = workdir
        self.p = None

    def start(self):
        self.p = subprocess.Popen(
            [SIPP, "-sf", SCENARIO, "-i", h.HOST, "-p", str(self.port), "-t", "t1", "-m", "1000",
             "-deadcall_wait", "0", "-key", "expires", "300", "-nostdin", "-timeout", "120",
             "-trace_err", "-error_file", os.path.join(self.workdir, "sipp-errors.log")],
            stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, cwd=self.workdir)
        end = time.time() + 5
        while time.time() < end:  # listening?
            try:
                socket.create_connection((h.HOST, self.port), timeout=0.2).close()
                return
            except OSError:
                time.sleep(0.05)
        raise AssertionError("SIPp registrar did not start on port %d" % self.port)

    def stop(self):
        if self.p and self.p.poll() is None:
            self.p.send_signal(signal.SIGKILL)  # the kernel closes the registration connection
            self.p.wait(5)
        self.p = None


@unittest.skipUnless(SIPP, "sipp not installed: throwaway registrar unavailable")
class RegistrarOutage(h.ItCase):
    def test_registrar_down_then_up_reregisters_without_command(self):
        work = tempfile.mkdtemp(prefix="dringg-it-rec-")
        self.addCleanup(shutil.rmtree, work, True)
        reg = Registrar(free_tcp_port(), work)
        self.addCleanup(reg.stop)
        reg.start()

        c = self.cli()
        acc = c.add_account("tester", "IT_PW_1002", domain="%s:%d" % (h.HOST, reg.port), transport="tcp")
        r = c.reg("registered", account_id=acc)
        self.assertEq(c, r["sip_status"], 200)

        down_at = time.time()
        reg.stop()
        f = c.reg("failed", timeout=3, account_id=acc)  # the connection loss is reported at once
        self.assertTrue2(c, time.time() - down_at < 3, "outage not reported promptly")
        self.assertEq(c, f["reason"], "connection to the registrar lost")

        time.sleep(max(0.0, 5.0 - (time.time() - down_at)))  # registrar down ~5 s
        reg.start()
        # No command is sent from here on: the retry policy brings the account back.
        r = c.reg("registered", timeout=25, account_id=acc)
        self.assertEq(c, r["sip_status"], 200)
        self.assertTrue2(c, time.time() - down_at < 35, "recovery took too long")
        retries = c.find_events(lambda o: o.get("event") == "reg_state" and o.get("account_id") == acc
                                and o.get("reg_state") == "in_progress")
        self.assertTrue2(c, len(retries) >= 2, "expected the initial attempt plus automatic retries")


if __name__ == "__main__":
    unittest.main()
