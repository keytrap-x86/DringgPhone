import os, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from cli_driver import Cli

server = os.environ.get("DRINGG_IT_SERVER")
if not server or not os.environ.get("DRINGG_IT_PASSWORD_1002"):
    print("SKIP: DRINGG_IT_SERVER / DRINGG_IT_PASSWORD_1002 not set")
    sys.exit(77)

c = Cli(sys.argv[1], ["--null-audio"])
c.q.get(timeout=15)
r = c.cmd("account-add user=1002 domain=%s:5060 password-env=DRINGG_IT_PASSWORD_1002 transport=udp" % server)
assert r["status"] == "DG_OK", r
acc = r["account_id"]
c.seen(lambda o: o.get("event") == "reg_state" and o.get("reg_state") == "registered", 10)
r = c.cmd("call %d 600" % acc)
assert r["status"] == "DG_OK", r
cid = r["call_id"]
c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "active", 10)
c.seen(lambda o: o.get("event") == "call_media" and o.get("media_state") == "active", 10)
c.cmd("sleep 1500")
st = c.cmd("stats %d" % cid)
assert st["status"] == "DG_OK" and st["rx_packets"] > 0 and st["tx_packets"] > 0, st
c.cmd("hangup %d" % cid)
c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "ended", 10)
c.send("quit")
c.wait(lambda o: o.get("cmd") == "quit")
assert c.finish() == 0
print("live test passed")
