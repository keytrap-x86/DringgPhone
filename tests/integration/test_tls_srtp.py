"""IT-003: TLS certificate verification and SRTP against the real Asterisk server."""
import os
import socket
import struct
import threading
import unittest

import harness as h

TLS_DOMAIN = "localhost:5061"   # server cert SAN: DNS:localhost, IP:127.0.0.1, IP:::1


class StubDns:
    """Minimal UDP DNS server on 127.0.0.1:<ephemeral>: A records from `names`, empty answers for
    other types of known names, NXDOMAIN otherwise. Records (name, qtype) of every query."""

    def __init__(self, names):
        self.names = {k.lower(): v for k, v in names.items()}
        self.queries = []
        self.sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        self.sock.bind(("127.0.0.1", 0))
        self.sock.settimeout(0.2)
        self.port = self.sock.getsockname()[1]
        self._stop = False
        self._t = threading.Thread(target=self._run, daemon=True)

    def __enter__(self):
        self._t.start()
        return self

    def __exit__(self, *exc):
        self._stop = True
        self._t.join(2)
        self.sock.close()

    def _run(self):
        while not self._stop:
            try:
                q, peer = self.sock.recvfrom(1500)
            except socket.timeout:
                continue
            except OSError:
                return
            pos, labels = 12, []
            while pos < len(q) and q[pos]:
                n = q[pos]
                labels.append(q[pos + 1:pos + 1 + n].decode("ascii", "replace"))
                pos += 1 + n
            if pos + 5 > len(q):
                continue
            qtype = struct.unpack("!H", q[pos + 1:pos + 3])[0]
            name = ".".join(labels).lower()
            self.queries.append((name, qtype))
            known = name in self.names
            ans = b""
            if known and qtype == 1:
                ans = struct.pack("!HHHIH", 0xC00C, 1, 1, 60, 4) + socket.inet_aton(self.names[name])
            flags = 0x8180 | (0x0400 if known else 0x0003)
            hdr = q[:2] + struct.pack("!HHHHH", flags, 1, 1 if ans else 0, 0, 0)
            self.sock.sendto(hdr + q[12:pos + 5] + ans, peer)


def reg_outcome(c, timeout=10):
    """Wait for the first terminal registration state and return the event."""
    return c.wait_for_event(lambda o: o.get("event") == "reg_state" and o.get("reg_state") in ("registered", "failed"),
                            timeout)


class TlsVerification(h.ItCase):
    def _try(self, cli_args, domain=TLS_DOMAIN):
        c = self.cli(*cli_args)
        c.add_account("1002", "IT_PW_1002", transport="tls", domain=domain)
        return c, reg_outcome(c)

    def assert_rejected(self, c, ev):
        self.assertEq(c, ev["reg_state"], "failed", "registration must fail")
        self.assertTrue2(c, not c.find_events(lambda o: o.get("reg_state") == "registered"),
                         "SECURITY: reached registered despite failed verification")
        self.assertTrue2(c, "verif" in (ev.get("reason") or "").lower(),
                         "expected a certificate verification error, got %r" % ev.get("reason"))

    def test_tls_registers_with_test_ca(self):
        c, ev = self._try(["--tls", "--ca-file", h.CA_FILE])
        self.assertEq(c, ev["reg_state"], "registered")
        self.assertEq(c, ev["sip_status"], 200)
        self.assertTrue2(c, h.wait_until(lambda: h.has_contact("1002")), "no contact on server")

    def test_tls_registers_by_ip_literal(self):
        c, ev = self._try(["--tls", "--ca-file", h.CA_FILE], domain="127.0.0.1:5061")
        self.assertEq(c, ev["reg_state"], "registered")

    def test_tls_wrong_ca_is_rejected(self):
        other = h.make_throwaway_ca(self.tmpdir())
        self.assertTrue(os.path.exists(other))
        c, ev = self._try(["--tls", "--ca-file", other])
        self.assert_rejected(c, ev)

    def test_tls_no_ca_file_is_rejected(self):
        c, ev = self._try(["--tls"])
        self.assert_rejected(c, ev)

    def test_tls_hostname_mismatch_is_rejected(self):
        # mismatch.test resolves (via a stub DNS server, CORE-014 dns_servers) to 127.0.0.1: the
        # server is reachable and the chain valid under the test CA, but the name is neither a DNS
        # nor an IP SAN of the certificate -> only a hostname check can reject it. (The former
        # "127.1" shorthand is not an IP literal for PJSIP's own resolver and now fails in DNS.)
        with StubDns({"mismatch.test": "127.0.0.1"}) as dns:
            c, ev = self._try(["--tls", "--ca-file", h.CA_FILE, "--dns-servers", "127.0.0.1:%d" % dns.port],
                              domain="mismatch.test:5061")
            self.assert_rejected(c, ev)
            self.assertTrue2(c, ("mismatch.test", 1) in dns.queries, "stub DNS was not asked for mismatch.test")

    def test_tls_insecure_skip_verify_opt_out(self):
        c, ev = self._try(["--tls", "--insecure-skip-verify"])
        self.assertEq(c, ev["reg_state"], "registered")
        self.assertTrue2(c, any("DISABLED" in l for l in c.err), "opt-out not announced on stderr")


class Srtp(h.ItCase):
    def _call(self, user, pw, srtp, transport="udp", cli_args=()):
        c = self.cli(*cli_args)
        domain = TLS_DOMAIN if transport == "tls" else None
        # SDES keys over UDP/TCP signalling need the explicit opt-in (REVIEW-001 R6).
        extra = "" if transport == "tls" else "srtp-insecure=1"
        acc = self.registered(c, user, pw, transport=transport, srtp=srtp, domain=domain, extra=extra)
        r = c.run("call %d 600" % acc)
        self.assertEq(c, r["status"], "DG_OK")
        return c, r["call_id"]

    def _active_with_media(self, c, cid):
        c.call_state("active")
        m = [o for o in c.find_events(lambda o: o.get("event") == "call_media" and o.get("call_id") == cid
                                      and o.get("media_state") == "active")]
        self.assertTrue2(c, m, "no call_media active")
        return m[-1]

    def test_srtp_mandatory_1003(self):
        c, cid = self._call("1003", "IT_PW_1003", "mandatory")
        m = self._active_with_media(c, cid)
        self.assertEq(c, m["srtp_active"], True)
        st = c.stats_after(cid)
        self.assertTrue2(c, st["rx_packets"] > 50 and st["tx_packets"] > 50, "no SRTP flow: %s" % st)
        self.end_call(c, cid)

    def test_srtp_disabled_1003_rejected(self):
        c, cid = self._call("1003", "IT_PW_1003", "disabled")
        e = c.call_state("ended")
        self.assertEq(c, e["sip_status"], 488)   # Not Acceptable Here: server requires SRTP
        self.assertTrue2(c, not c.find_events(lambda o: o.get("call_state") == "active"), "call became active")

    def test_srtp_optional_1002(self):
        c, cid = self._call("1002", "IT_PW_1002", "optional")
        m = self._active_with_media(c, cid)
        # Recorded behaviour: with srtp=optional against an endpoint that accepts SDES
        # (media_encryption_optimistic=yes) the call is established; SRTP use is reported below.
        self.assertIn2(c, m["srtp_active"], (True, False))
        print("\n[IT-003] srtp=optional on 1002 -> srtp_active=%s" % m["srtp_active"])
        st = c.stats_after(cid)
        self.assertTrue2(c, st["rx_packets"] > 50 and st["tx_packets"] > 50, "no media: %s" % st)
        self.end_call(c, cid)

    def test_srtp_without_tls_is_refused_unless_opted_in(self):
        for transport in ("udp", "tcp"):
            c = self.cli()
            r = c.run("account-add user=1003 domain=%s:5060 password-env=IT_PW_1003 transport=%s srtp=mandatory"
                      % (h.HOST, transport))
            self.assertEq(c, r["status"], "DG_ERR_INVALID_ARG")
            self.assertTrue2(c, "TLS" in r["error"], "error should explain the TLS requirement: %r" % r["error"])
            self.assertTrue2(c, not c.find_events(lambda o: o.get("event") == "reg_state"),
                             "no registration events for a refused account")
        c = self.cli()
        r = c.run("account-add user=1003 domain=%s:5060 password-env=IT_PW_1003 srtp=mandatory srtp-insecure=1" % h.HOST)
        self.assertEq(c, r["status"], "DG_OK")
        self.assertTrue2(c, h.wait_until(lambda: any("SRTP keys will be exchanged over unencrypted" in l
                                                     for l in c.err)),
                         "opt-in not announced as a warning on stderr")

    def test_srtp_mandatory_over_tls_1003(self):
        c, cid = self._call("1003", "IT_PW_1003", "mandatory", transport="tls",
                            cli_args=("--tls", "--ca-file", h.CA_FILE))
        m = self._active_with_media(c, cid)
        self.assertEq(c, m["srtp_active"], True)
        st = c.stats_after(cid)
        self.assertTrue2(c, st["rx_packets"] > 50 and st["tx_packets"] > 50, "no media: %s" % st)
        self.end_call(c, cid)


if __name__ == "__main__":
    unittest.main()
