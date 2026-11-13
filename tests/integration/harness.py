"""Integration-test harness: drives the real dringg-cli against the Asterisk test server.

Standard library only. Passwords are read from the test-accounts fixture file and handed to
the CLI exclusively through environment variables; they are never printed.
"""
import json
import os
import queue
import socket
import subprocess
import tempfile
import threading
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
CLI = os.environ.get("DRINGG_CLI") or os.path.join(ROOT, "build/cli/tools/dringg-cli/dringg-cli")
SERVER_DIR = os.path.join(ROOT, "infrastructure/sip-test-server")
CA_FILE = os.path.join(SERVER_DIR, "certs/ca.crt")
CONTAINER = os.environ.get("DRINGG_IT_CONTAINER", "dringg-sip-test-server")
HOST = "127.0.0.1"
EVENT_TIMEOUT = 10.0


def load_accounts():
    pw = {}
    with open(os.path.join(SERVER_DIR, "test-accounts.env")) as f:
        for line in f:
            line = line.strip()
            if line and not line.startswith("#") and "=" in line:
                k, v = line.split("=", 1)
                pw[k] = v
    return pw


def cli_env():
    """Environment for the CLI process; carries test passwords under IT_PW_* names."""
    acc = load_accounts()
    env = dict(os.environ)
    env["IT_PW_1002"] = acc["EXT1002_PASSWORD"]
    env["IT_PW_1003"] = acc["EXT1003_PASSWORD"]
    env["IT_PW_WRONG"] = "definitely-not-the-password"
    return env


def server_reachable():
    try:
        with socket.create_connection((HOST, 5060), timeout=2):
            pass
    except OSError:
        return False
    return os.path.exists(CLI)


def asterisk(cmd, timeout=15):
    """Run an Asterisk CLI command inside the test container and return its stdout."""
    r = subprocess.run(["docker", "exec", CONTAINER, "asterisk", "-rx", cmd],
                       stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=timeout)
    return r.stdout


def wait_until(fn, timeout=10.0, interval=0.1):
    """Poll fn() until it returns truthy (bounded); returns the last value."""
    end = time.time() + timeout
    while True:
        v = fn()
        if v or time.time() >= end:
            return v
        time.sleep(interval)


def contacts():
    return asterisk("pjsip show contacts")


def has_contact(user):
    return any(l.strip().startswith("Contact:") and (" %s/" % user) in l for l in contacts().splitlines())


def make_throwaway_ca(directory):
    """Create an unrelated self-signed CA PEM; return its path."""
    key = os.path.join(directory, "other.key")
    pem = os.path.join(directory, "other-ca.pem")
    subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", key,
                    "-out", pem, "-days", "2", "-subj", "/CN=Unrelated Test CA"],
                   check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    return pem


class Cli:
    """A running dringg-cli process with an event log and cursor-based waiting."""

    def __init__(self, args=(), env=None):
        self.args = ["--null-audio", *args]
        self.p = subprocess.Popen([CLI, *self.args], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                  stderr=subprocess.PIPE, text=True, encoding="utf-8",
                                  env=env or cli_env())
        self.out = []          # raw stdout lines
        self.objs = []         # parsed stdout objects (all types)
        self.err = []
        self.cond = threading.Condition()
        self._t = [threading.Thread(target=self._rd, args=(self.p.stdout, True), daemon=True),
                   threading.Thread(target=self._rd, args=(self.p.stderr, False), daemon=True)]
        for t in self._t:
            t.start()
        self.cursor = 0
        self.accounts = []
        self.wait_for_event(lambda o: o.get("type") == "ready", 15)

    def _rd(self, f, is_out):
        for line in f:
            line = line.rstrip("\n")
            with self.cond:
                if is_out:
                    self.out.append(line)
                    try:
                        self.objs.append(json.loads(line))
                    except ValueError:
                        self.objs.append({"type": "garbage", "raw": line})
                else:
                    self.err.append(line)
                self.cond.notify_all()

    def dump(self, tail_err=60):
        return ("--- CLI args: %s\n--- stdout:\n%s\n--- stderr (last %d):\n%s" %
                (" ".join(self.args), "\n".join(self.out), tail_err, "\n".join(self.err[-tail_err:])))

    def wait_for_event(self, pred, timeout=EVENT_TIMEOUT, consume=True, from_start=False):
        """Block on a condition variable until a stdout object after the cursor matches pred.

        Objects skipped over are skipped for good (cursor semantics) so ordered sequences can
        be asserted; pass from_start=True to search everything seen so far."""
        end = time.time() + timeout
        with self.cond:
            i = 0 if from_start else self.cursor
            while True:
                while i < len(self.objs):
                    o = self.objs[i]
                    i += 1
                    if pred(o):
                        if consume and not from_start:
                            self.cursor = i
                        return o
                left = end - time.time()
                if left <= 0:
                    raise AssertionError("timeout (%.1fs) waiting for event\n%s" % (timeout, self.dump()))
                self.cond.wait(left)

    def find_events(self, pred):
        with self.cond:
            return [o for o in self.objs if pred(o)]

    _nseq = 0

    def run(self, line, timeout=EVENT_TIMEOUT):
        """Send one command; return its result object (matched by seq = input line number).
        Events arriving meanwhile stay available to wait_for_event (cursor is not moved)."""
        name = line.split()[0]
        self._nseq += 1
        seq = self._nseq
        self.p.stdin.write(line + "\n")
        self.p.stdin.flush()
        end = time.time() + timeout
        with self.cond:
            i = 0
            while True:
                while i < len(self.objs):
                    o = self.objs[i]
                    i += 1
                    if o.get("type") == "result" and o.get("cmd") == name and o.get("seq") == seq:
                        return o
                left = end - time.time()
                if left <= 0:
                    raise AssertionError("no result for %r\n%s" % (line, self.dump()))
                self.cond.wait(left)

    # convenience -------------------------------------------------------------------------
    def ev(self, kind, timeout=EVENT_TIMEOUT, **match):
        def pred(o):
            return o.get("type") == "event" and o.get("event") == kind and \
                all(o.get(k) == v for k, v in match.items())
        return self.wait_for_event(pred, timeout)

    def reg(self, state, timeout=EVENT_TIMEOUT, **kw):
        return self.ev("reg_state", timeout, reg_state=state, **kw)

    def call_state(self, state, timeout=EVENT_TIMEOUT, **kw):
        return self.ev("call_state", timeout, call_state=state, **kw)

    def media(self, state, timeout=EVENT_TIMEOUT, **kw):
        return self.ev("call_media", timeout, media_state=state, **kw)

    def add_account(self, user, pw_env, port=5060, transport="udp", srtp=None, domain=None, extra=""):
        cmd = "account-add user=%s domain=%s password-env=%s transport=%s" % (
            user, domain or "%s:%d" % (HOST, port), pw_env, transport)
        if srtp:
            cmd += " srtp=" + srtp
            # SDES over UDP/TCP signalling needs the explicit opt-in (REVIEW-001 R6); tests that
            # exercise the refusal send account-add themselves.
            if transport != "tls" and "srtp-insecure" not in extra:
                cmd += " srtp-insecure=1"
        r = self.run((cmd + " " + extra).strip())
        if r["status"] != "DG_OK":
            raise AssertionError("account-add failed: %s\n%s" % (r, self.dump()))
        self.accounts.append(r["account_id"])
        return r["account_id"]

    def stats_after(self, call_id, min_packets=50, timeout=8.0):
        """Poll stats until rx and tx exceed min_packets (bounded); return last stats."""
        st = None
        end = time.time() + timeout
        while time.time() < end:
            st = self.run("stats %d" % call_id)
            if st["status"] == "DG_OK" and st["rx_packets"] > min_packets and st["tx_packets"] > min_packets:
                break
            time.sleep(0.2)
        return st

    def close(self):
        if self.p.poll() is None:
            for a in self.accounts:       # best effort: leave no contact behind on the server
                try:
                    self.run("unregister %d" % a, 3)
                except Exception:
                    pass
            try:
                self.p.stdin.write("quit\n")
                self.p.stdin.flush()
                self.p.stdin.close()
            except (OSError, ValueError):
                pass
            try:
                self.p.wait(8)
            except subprocess.TimeoutExpired:
                self.p.kill()
                self.p.wait()
        for t in self._t:
            t.join(2)
        for f in (self.p.stdin, self.p.stdout, self.p.stderr):
            try:
                f.close()
            except Exception:
                pass
        return self.p.returncode


class ItCase(unittest.TestCase):
    """Base class: opens CLIs through self.cli(), always terminates them, attaches output."""

    def setUp(self):
        self._clis = []
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        self.addCleanup(self._cleanup_clis)

    def tmpdir(self):
        return self._tmp.name

    def cli(self, *args, **kw):
        c = Cli(args, **kw)
        self._clis.append(c)
        return c

    def _cleanup_clis(self):
        for c in reversed(self._clis):
            try:
                c.close()
            except Exception:  # noqa - cleanup must never mask the test result
                try:
                    c.p.kill()
                except Exception:
                    pass

    def fail_with(self, c, msg):
        self.fail("%s\n%s" % (msg, c.dump()))

    def assertIn2(self, c, a, b, msg=""):
        if a not in b:
            self.fail_with(c, "%s: %r not in %r" % (msg, a, b))

    def assertEq(self, c, a, b, msg=""):
        if a != b:
            self.fail_with(c, "%s: %r != %r" % (msg, a, b))

    def assertTrue2(self, c, cond, msg=""):
        if not cond:
            self.fail_with(c, msg or "assertion failed")

    # common flows ------------------------------------------------------------------------
    def registered(self, c, user="1002", pw="IT_PW_1002", **kw):
        acc = c.add_account(user, pw, **kw)
        r = c.reg("registered")
        self.assertEq(c, r["sip_status"], 200)
        return acc

    def end_call(self, c, call_id):
        c.run("hangup %d" % call_id)
        c.call_state("ended")
