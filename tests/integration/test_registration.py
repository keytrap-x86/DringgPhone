"""IT-001: SIP registration against the real Asterisk server."""
import unittest

import harness as h


class Registration(h.ItCase):
    def _reg_flow(self, transport):
        c = self.cli()
        acc = c.add_account("1002", "IT_PW_1002", transport=transport)
        first = c.reg("in_progress")
        self.assertEq(c, first["account_id"], acc)
        r = c.reg("registered")
        self.assertEq(c, r["sip_status"], 200)
        self.assertTrue2(c, h.wait_until(lambda: h.has_contact("1002")), "no 1002 contact on server\n" + h.contacts())
        return c, acc

    def test_register_udp(self):
        self._reg_flow("udp")

    def test_register_tcp(self):
        self._reg_flow("tcp")   # includes the server-side contact assertion

    def test_wrong_password(self):
        c = self.cli()
        c.add_account("1002", "IT_PW_WRONG")
        r = c.reg("failed")
        self.assertIn2(c, r["sip_status"], (401, 403), "wrong password status")
        self.assertTrue2(c, not c.find_events(lambda o: o.get("reg_state") == "registered"),
                         "must never reach registered with a wrong password")

    def test_unregister_and_reregister(self):
        c, acc = self._reg_flow("udp")
        r = c.run("unregister %d" % acc)
        self.assertEq(c, r["status"], "DG_OK")
        n = c.reg("none")
        self.assertEq(c, n["account_id"], acc)
        self.assertTrue2(c, h.wait_until(lambda: not h.has_contact("1002")),
                         "contact still present after unregister\n" + h.contacts())
        r = c.run("register %d" % acc)
        self.assertEq(c, r["status"], "DG_OK")
        c.reg("registered")
        self.assertTrue2(c, h.wait_until(lambda: h.has_contact("1002")), "no contact after re-register")

    def test_two_accounts_one_engine(self):
        c = self.cli()
        a = c.add_account("1002", "IT_PW_1002")
        b = c.add_account("1003", "IT_PW_1003", srtp="mandatory")
        seen = set()
        while len(seen) < 2:
            r = c.reg("registered")
            self.assertEq(c, r["sip_status"], 200)
            seen.add(r["account_id"])
        self.assertEq(c, seen, {a, b})
        self.assertTrue2(c, h.wait_until(lambda: h.has_contact("1002") and h.has_contact("1003")),
                         h.contacts())


if __name__ == "__main__":
    unittest.main()
