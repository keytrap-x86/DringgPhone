import json, os, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from cli_driver import Cli

exe = sys.argv[1]
fails = []


def check(cond, msg):
    if not cond:
        fails.append(msg)
        print("FAIL:", msg)


env = dict(os.environ)
env.pop("DG_CLI_NOPE", None)
c = Cli(exe, ["--null-audio"], env)
ready = json.loads(c.q.get(timeout=15))
check(ready.get("type") == "ready" and ready.get("abi") == 1 and ready.get("version"), "ready line: %r" % ready)

r = c.cmd("account-add user=1001 domain=127.0.0.1:1 password-env=DG_CLI_NOPE")
check(r["status"] == "DG_ERR_INVALID_ARG" and r["status_code"] == 1 and "DG_CLI_NOPE" in r["error"], "missing env: %r" % r)
check(r["seq"] == 1, "seq 1-based")
r = c.cmd("frobnicate 1 2")
check(r["status"] == "CLI_ERROR" and r["status_code"] == -1 and r["error"], "unknown cmd: %r" % r)
r = c.cmd("hangup 999")
check(r["status"] == "DG_ERR_NOT_FOUND" and r["status_code"] == 3, "hangup 999: %r" % r)
r = c.cmd("hangup abc")
check(r["status"] == "CLI_ERROR", "malformed arg: %r" % r)
r = c.cmd("sleep 10")
check(r["status"] == "DG_OK", "sleep")
c.send("quit")
q = c.wait(lambda o: o.get("cmd") == "quit")
check(q["status"] == "DG_OK", "quit result: %r" % q)
check(c.finish() == 0, "exit code 0 on quit")
for l in c.lines:
    try:
        json.loads(l)
    except ValueError:
        check(False, "stdout line not JSON: %r" % l)

# EOF behaves like quit
c = Cli(exe, ["--null-audio"])
c.p.stdin.close()
check(c.finish() == 0, "exit 0 on EOF")
check(any('"cmd":"quit"' in l for l in c.lines), "EOF prints quit result")

# Password must never be printed (stdout/stderr) even at trace level.
secret = "S3cr3t-Pw-9f8e7d6c5b4a"
env2 = dict(os.environ, DG_CLI_SECRET=secret)
c = Cli(exe, ["--null-audio", "--log-level", "5"], env2)
c.q.get(timeout=15)
r = c.cmd("account-add user=u1 domain=127.0.0.1:1 transport=tcp expiry=60 password-env=DG_CLI_SECRET")
check(r["status"] == "DG_OK" and r.get("account_id", 0) > 0, "account-add: %r" % r)
r = c.cmd("sleep 1500")
c.send("quit")
c.wait(lambda o: o.get("cmd") == "quit")
check(c.finish() == 0, "exit 0")
blob = "\n".join(c.lines + c.err)
check(secret not in blob, "password leaked to output")
check(len(c.err) > 0, "log lines expected on stderr at level 5")
for l in c.lines:
    try:
        json.loads(l)
    except ValueError:
        check(False, "stdout line not JSON: %r" % l)

print("FAILED %d" % len(fails) if fails else "all cli checks passed")
sys.exit(1 if fails else 0)
