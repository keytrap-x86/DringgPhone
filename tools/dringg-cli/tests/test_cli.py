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

# The core has no OS trust store on Windows (SYSTEM trust mode is refused there by design): TLS engines
# trust the throwaway test anchor with FILE_ONLY instead (core/tests/tls/test-anchor.pem, no key exists).
WINDOWS = os.name == "nt"
ANCHOR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "..", "core", "tests", "tls", "test-anchor.pem")
TLS = ["--tls", "--tls-trust", "file", "--ca-file", ANCHOR] if WINDOWS else ["--tls"]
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

# SRTP policy (REVIEW-001 R6) and unspecified addresses (a TLS connect to 0.0.0.0 used to abort PJSIP).
c = Cli(exe, ["--null-audio", *TLS])
c.q.get(timeout=15)
for tr in ("udp", "tcp"):
    r = c.cmd("account-add user=u domain=127.0.0.1:1 transport=%s srtp=optional register=0" % tr)
    check(r["status"] == "DG_ERR_INVALID_ARG" and "TLS" in r["error"], "srtp without TLS refused (%s): %r" % (tr, r))
r = c.cmd("account-add user=u domain=127.0.0.1:1 transport=tcp srtp=optional srtp-insecure=1 register=0")
check(r["status"] == "DG_OK", "srtp-insecure=1 accepted: %r" % r)
r = c.cmd("account-add user=u domain=127.0.0.1:1 transport=tls srtp=mandatory register=0")
check(r["status"] == "DG_OK", "srtp over TLS needs no opt-in: %r" % r)
r = c.cmd("account-add user=u domain=127.0.0.1:1 srtp-insecure=2")
check(r["status"] == "CLI_ERROR", "bad srtp-insecure value: %r" % r)
for tr in ("udp", "tcp", "tls"):
    for dom in ("0.0.0.0:5061", "0.0.0.0", "[::]:5061"):
        r = c.cmd("account-add user=u domain=%s transport=%s" % (dom, tr))
        check(r["status"] == "DG_ERR_INVALID_ARG", "unspecified address %s/%s refused: %r" % (dom, tr, r))
r = c.cmd("account-add user=a:b domain=127.0.0.1:1")
check(r["status"] == "DG_ERR_INVALID_ARG", "username with ':' refused: %r" % r)
r = c.cmd("account-add user=u domain=127.0.0.1:1 auth=a\\b")
check(r["status"] == "DG_ERR_INVALID_ARG", "auth with backslash refused: %r" % r)
# PUSH-002: RFC 8599 push parameters are passed to the core and validated there.
r = c.cmd("account-add user=u domain=127.0.0.1:1 register=0 pn-provider=apns pn-param=TEAMID1234.org.example.voip pn-prid=00ff")
check(r["status"] == "DG_OK", "account-add with pn-*: %r" % r)
r = c.cmd("account-add user=u domain=127.0.0.1:1 register=0 pn-provider=apns pn-prid=00ff;x=1")
check(r["status"] == "DG_ERR_INVALID_ARG", "pn-prid with ';' refused: %r" % r)
r = c.cmd("account-add user=u domain=127.0.0.1:1 register=0 pn-param=TEAMID1234.org.example.voip")
check(r["status"] == "DG_ERR_INVALID_ARG", "pn-param without provider/prid refused: %r" % r)
c.send("quit")
c.wait(lambda o: o.get("cmd") == "quit")
check(c.finish() == 0, "exit 0 after validation checks")

# Audio devices (CORE-034) with the null audio device: no sound device is opened.
c = Cli(exe, ["--null-audio"])
c.q.get(timeout=15)
r = c.cmd("devices")
check(r["status"] == "DG_OK" and isinstance(r.get("devices"), list), "devices result: %r" % r)
check(r.get("capture") == -1 and r.get("playback") == -1, "selection starts at default: %r" % r)
devs = r["devices"]
for i, d in enumerate(devs):
    check(d["id"] == i and isinstance(d["name"], str) and isinstance(d["driver"], str), "device shape: %r" % d)
    check(isinstance(d["default_input"], bool) and isinstance(d["default_output"], bool), "default flags: %r" % d)
r = c.cmd("set-devices default default")
check(r["status"] == "DG_OK", "set-devices default default: %r" % r)
r = c.cmd("set-devices 99999 default")
check(r["status"] == "DG_ERR_NOT_FOUND", "set-devices unknown id: %r" % r)
r = c.cmd("set-devices -5 default")
check(r["status"] == "CLI_ERROR", "set-devices negative id is a usage error: %r" % r)
r = c.cmd("set-devices foo default")
check(r["status"] == "CLI_ERROR", "set-devices junk: %r" % r)
r = c.cmd("set-devices default")
check(r["status"] == "CLI_ERROR", "set-devices arity: %r" % r)
cap = next((d for d in devs if d["input_channels"] > 0), None)
play = next((d for d in devs if d["output_channels"] > 0), None)
if cap and play:
    r = c.cmd("set-devices %d %d" % (cap["id"], play["id"]))
    check(r["status"] == "DG_OK", "set-devices real ids: %r" % r)
    r = c.cmd("devices")
    check(r.get("capture") == cap["id"] and r.get("playback") == play["id"], "selection reported: %r" % r)
r = c.cmd("refresh-devices")
check(r["status"] == "DG_OK", "refresh-devices: %r" % r)
r = c.cmd("devices extra")
check(r["status"] == "CLI_ERROR", "devices takes no arguments: %r" % r)
c.send("quit")
c.wait(lambda o: o.get("cmd") == "quit")
check(c.finish() == 0, "exit 0 after device commands")
check(not any('"audio_devices_changed"' in l for l in c.lines), "no devices-changed event when nothing changed")
for l in c.lines:
    try:
        json.loads(l)
    except ValueError:
        check(False, "stdout line not JSON: %r" % l)

# Trust mode (CORE-013) and DNS servers (CORE-014) options.
def fatal_of(args):
    c = Cli(exe, ["--null-audio", *args])
    line = json.loads(c.q.get(timeout=15))
    c.p.stdin.close()
    return line, c.finish()


line, rc = fatal_of(["--tls", "--tls-trust", "file"])
check(line.get("type") == "fatal" and line.get("status") == "DG_ERR_INVALID_ARG" and rc == 2,
      "--tls-trust file without --ca-file refused: %r rc=%r" % (line, rc))
line, rc = fatal_of(["--tls", "--tls-trust", "system"])
if WINDOWS:  # no OS trust store: refused with a clear message, not a silently unverifiable transport
    check(line.get("type") == "fatal" and line.get("status") == "DG_ERR_INVALID_STATE" and rc == 2,
          "--tls-trust system refused on Windows: %r rc=%r" % (line, rc))
else:
    check(line.get("type") == "ready" and rc == 0, "--tls-trust system starts: %r rc=%r" % (line, rc))
line, rc = fatal_of(["--dns-servers", "127.0.0.1:5353,[::1]"])
check(line.get("type") == "ready" and rc == 0, "--dns-servers accepted: %r rc=%r" % (line, rc))
for bad in ("0.0.0.0", "dns.google", ""):
    line, rc = fatal_of(["--dns-servers", bad])
    check(line.get("type") == "fatal" and line.get("status") == "DG_ERR_INVALID_ARG" and "dns_servers" in line.get("error", ""),
          "--dns-servers %r refused: %r" % (bad, line))
c = Cli(exe, ["--tls-trust", "bogus"])
check(c.finish() == 64, "--tls-trust bogus is a usage error")

# App-controlled audio session (CORE-039). Null audio only: no device is ever opened here.
c = Cli(exe, ["--null-audio"])
r = c.cmd("audio-session 1")
check(r["status"] == "DG_ERR_INVALID_STATE", "audio-session without --audio-session app: %r" % r)
c.send("quit")
c.wait(lambda o: o.get("cmd") == "quit")
check(c.finish() == 0, "exit 0 after audio-session (auto)")
c = Cli(exe, ["--null-audio", "--audio-session", "app"])
for arg in ("1", "1", "0", "0"):
    r = c.cmd("audio-session " + arg)
    check(r["status"] == "DG_OK", "audio-session %s (app mode): %r" % (arg, r))
for bad in ("audio-session", "audio-session 2", "audio-session yes", "audio-session 1 1"):
    r = c.cmd(bad)
    check(r["status"] == "CLI_ERROR", "%r is a CLI error: %r" % (bad, r))
c.send("quit")
c.wait(lambda o: o.get("cmd") == "quit")
check(c.finish() == 0, "exit 0 after audio-session (app)")
c = Cli(exe, ["--null-audio", "--audio-session", "bogus"])
check(c.finish() == 64, "--audio-session bogus is a usage error")

# Persistence (CORE-020..022): --db, saved accounts, call history. Temporary database only.
import shutil, tempfile

tmp = tempfile.mkdtemp(prefix="dringg-cli-test-")
try:
    db = os.path.join(tmp, "cli.db")
    c = Cli(exe, ["--null-audio"])
    c.q.get(timeout=15)
    for cmd in ("saved-accounts", "history", "history-clear", "saved-account-put user=a domain=h",
                "saved-account-delete 00000000-0000-4000-8000-000000000000"):
        r = c.cmd(cmd)
        check(r["status"] == "DG_ERR_INVALID_STATE", "%s without --db: %r" % (cmd, r))
    c.send("quit")
    c.wait(lambda o: o.get("cmd") == "quit")
    check(c.finish() == 0, "exit 0 without --db")

    secret = "Cli-Pw-NeverStored-42"
    env3 = dict(os.environ, DG_CLI_DBSECRET=secret)
    c = Cli(exe, ["--null-audio", "--db", db], env3)
    ready = json.loads(c.q.get(timeout=15))
    check(ready.get("type") == "ready", "ready with --db: %r" % ready)
    r = c.cmd("saved-accounts")
    check(r["status"] == "DG_OK" and r["count"] == 0 and r["accounts"] == [], "empty saved accounts: %r" % r)
    r = c.cmd("saved-account-put user=alice domain=pbx.example.com transport=tls srtp=mandatory sort=2 expiry=600")
    check(r["status"] == "DG_OK" and len(r["uuid"]) == 36, "saved-account-put: %r" % r)
    uuid_a = r["uuid"]
    r = c.cmd("saved-account-put user=u domain=127.0.0.1:1 transport=tcp sort=1 uuid=AAAAAAAA-BBBB-4CCC-8DDD-EEEEEEEEEEEE")
    check(r["status"] == "DG_OK" and r["uuid"] == "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee", "put with uuid: %r" % r)
    uuid_b = r["uuid"]
    r = c.cmd("saved-account-put user=bad domain=0.0.0.0")
    check(r["status"] == "DG_ERR_INVALID_ARG", "invalid saved account refused: %r" % r)
    r = c.cmd("saved-account-put user=bad")
    check(r["status"] == "CLI_ERROR", "saved-account-put needs a domain: %r" % r)
    r = c.cmd("saved-account-put user=x domain=h bogus=1")
    check(r["status"] == "CLI_ERROR", "unknown key: %r" % r)
    r = c.cmd("saved-accounts")
    check([a["uuid"] for a in r["accounts"]] == [uuid_b, uuid_a], "ordered by sort_order: %r" % r)
    check(r["accounts"][1]["transport"] == "tls" and r["accounts"][1]["srtp"] == "mandatory" and
          r["accounts"][1]["expiry"] == 600, "saved account fields: %r" % r["accounts"][1])
    check(all("password" not in k for a in r["accounts"] for k in a), "no password field in the output")

    # A call that fails at once is recorded; the saved uuid links it to the account.
    r = c.cmd("account-add user=u domain=127.0.0.1:1 transport=tcp register=0 uuid=%s password-env=DG_CLI_DBSECRET" % uuid_b)
    check(r["status"] == "DG_OK", "account-add with uuid: %r" % r)
    acc = r["account_id"]
    r = c.cmd("call %d 100" % acc)
    check(r["status"] == "DG_OK", "call: %r" % r)
    c.seen(lambda o: o.get("event") == "history_changed", 15)
    r = c.cmd("history")
    check(r["status"] == "DG_OK" and r["count"] == 1 and len(r["entries"]) == 1, "one history row: %r" % r)
    e = r["entries"][0]
    check(e["direction"] == "outgoing" and e["answered"] is False and e["missed"] is False and
          e["end_sip_status"] >= 300 and e["account_uuid"] == uuid_b and e["account_label"] == "u@127.0.0.1:1" and
          e["remote_uri"].startswith("sip:100@"), "history entry: %r" % e)
    r = c.cmd("history 1")
    check(r["status"] == "DG_OK" and r["count"] == 1 and r["entries"] == [], "history past the end: %r" % r)
    r = c.cmd("history abc")
    check(r["status"] == "CLI_ERROR", "history needs a number: %r" % r)
    r = c.cmd("saved-account-delete %s" % uuid_a)
    check(r["status"] == "DG_OK", "saved-account-delete: %r" % r)
    r = c.cmd("saved-account-delete %s" % uuid_a)
    check(r["status"] == "DG_ERR_NOT_FOUND", "second delete: %r" % r)
    r = c.cmd("saved-account-delete nonsense")
    check(r["status"] == "DG_ERR_INVALID_ARG", "bad uuid: %r" % r)
    c.send("quit")
    c.wait(lambda o: o.get("cmd") == "quit")
    check(c.finish() == 0, "exit 0 with --db")
    blob = "\n".join(c.lines + c.err)
    check(secret not in blob, "password leaked to output with --db")
    for name in os.listdir(tmp):
        with open(os.path.join(tmp, name), "rb") as f:
            check(secret.encode() not in f.read(), "password found in %s" % name)

    # Everything is still there after a restart; history-clear empties it and emits an event.
    c = Cli(exe, ["--null-audio", "--db", db])
    c.q.get(timeout=15)
    r = c.cmd("saved-accounts")
    check(r["count"] == 1 and r["accounts"][0]["uuid"] == uuid_b, "saved account persisted: %r" % r)
    r = c.cmd("history")
    check(r["count"] == 1, "history persisted: %r" % r)
    r = c.cmd("history-clear")
    check(r["status"] == "DG_OK", "history-clear: %r" % r)
    c.seen(lambda o: o.get("event") == "history_changed", 5)
    r = c.cmd("history")
    check(r["count"] == 0 and r["entries"] == [], "history cleared: %r" % r)
    c.send("quit")
    c.wait(lambda o: o.get("cmd") == "quit")
    check(c.finish() == 0, "exit 0 after restart")

    # A file that is not a database: fatal DG_ERR_STORAGE, file untouched.
    bad = os.path.join(tmp, "garbage.db")
    junk = b"this is not a database " * 300
    with open(bad, "wb") as f:
        f.write(junk)
    line, rc = fatal_of(["--db", bad])
    check(line.get("type") == "fatal" and line.get("status") == "DG_ERR_STORAGE" and rc == 2,
          "garbage --db refused: %r rc=%r" % (line, rc))
    with open(bad, "rb") as f:
        check(f.read() == junk, "garbage file left untouched")
finally:
    shutil.rmtree(tmp, ignore_errors=True)
# Blind transfer (CORE-030): argument errors are CLI errors, engine errors pass through.
c = Cli(exe, ["--null-audio"])
c.q.get(timeout=15)
for bad in ("transfer", "transfer 1", "transfer abc 600", "transfer -1 600", "transfer 1 600 extra"):
    r = c.cmd(bad)
    check(r["status"] == "CLI_ERROR" and r["status_code"] == -1 and "usage: transfer" in r["error"],
          "%r is a usage error: %r" % (bad, r))
r = c.cmd("transfer 999 600")
check(r["status"] == "DG_ERR_NOT_FOUND" and r["status_code"] == 3, "transfer unknown call: %r" % r)
r = c.cmd("transfer 999 sip:600@127.0.0.1?Replaces=x")
check(r["status"] == "DG_ERR_INVALID_ARG" and r["error"], "transfer hostile destination: %r" % r)
r = c.cmd("account-add user=u domain=127.0.0.1:1 register=0")
check(r["status"] == "DG_OK", "account-add for transfer checks: %r" % r)
r = c.cmd("call %d 100" % r["account_id"])
check(r["status"] == "DG_OK", "black-hole call: %r" % r)
dialling = r["call_id"]
r = c.cmd("transfer %d 600" % dialling)
check(r["status"] == "DG_ERR_INVALID_STATE", "transfer of a dialling call: %r" % r)
# Attended transfer: same argument rules, two call ids.
for bad in ("attended", "attended 1", "attended abc 2", "attended 1 -2", "attended 1 2 extra"):
    r = c.cmd(bad)
    check(r["status"] == "CLI_ERROR" and r["status_code"] == -1 and "usage: attended" in r["error"],
          "%r is a usage error: %r" % (bad, r))
for bad in ("level", "level abc", "level 1 2"):
    r = c.cmd(bad)
    check(r["status"] == "CLI_ERROR" and "usage: level" in r["error"], "%r is a usage error: %r" % (bad, r))
r = c.cmd("level 999")
check(r["status"] == "DG_ERR_NOT_FOUND", "level of an unknown call: %r" % r)
r = c.cmd("attended 999 998")
check(r["status"] == "DG_ERR_NOT_FOUND", "attended transfer of unknown calls: %r" % r)
r = c.cmd("attended %d %d" % (dialling, dialling))
check(r["status"] != "DG_OK" and r["status"] != "CLI_ERROR", "attended transfer of a call to itself: %r" % r)
c.send("quit")
c.wait(lambda o: o.get("cmd") == "quit")
check(c.finish() == 0, "exit 0 after transfer checks")
check(not any('"call_transfer"' in l for l in c.lines), "no transfer event without a transfer")

# Presence: argument errors, the initial/terminal unknown events and the state names. ringing/in_call
# need a real PIDF NOTIFY (tests/integration/test_presence_states.py); the CLI's name table is checked
# against the header here so a new dg_presence_state value cannot print as "unknown" unnoticed.
c = Cli(exe, ["--null-audio"])
c.q.get(timeout=15)
for bad in ("presence", "presence 1", "presence abc 600"):
    r = c.cmd(bad)
    check(r["status"] == "CLI_ERROR" and "usage: presence" in r["error"], "%r is a usage error: %r" % (bad, r))
for bad in ("presence-stop", "presence-stop abc"):
    r = c.cmd(bad)
    check(r["status"] == "CLI_ERROR" and "usage: presence-stop" in r["error"], "%r is a usage error: %r" % (bad, r))
r = c.cmd("presence-stop 999")
check(r["status"] == "DG_ERR_NOT_FOUND", "presence-stop of an unknown id: %r" % r)
r = c.cmd("account-add user=u domain=127.0.0.1:1 register=0")
check(r["status"] == "DG_OK", "account-add for presence checks: %r" % r)
r = c.cmd("presence %d 600" % r["account_id"])
check(r["status"] == "DG_OK" and r.get("presence_id", 0) > 0, "presence subscribe: %r" % r)
pid = r.get("presence_id")


def presence_events(cli, pred):
    """Presence events seen so far (they may precede or follow the command's result), bounded wait."""
    import time
    end = time.time() + 10
    while True:
        found = [o for o in (json.loads(l) for l in list(cli.lines)) if o.get("event") == "presence" and pred(o)]
        if found or time.time() > end:
            return found
        time.sleep(0.05)


initial = presence_events(c, lambda o: o.get("reason") == "Waiting for server presence")
check(initial and initial[0]["presence_id"] == pid and initial[0]["presence_state"] == "unknown" and
      initial[0]["reason"] == "Waiting for server presence", "initial presence: %r" % initial)
r = c.cmd("presence-stop %d" % pid)
check(r["status"] == "DG_OK", "presence-stop: %r" % r)
stopped = presence_events(c, lambda o: o.get("reason") == "Presence monitoring stopped")
check(len(stopped) == 1 and stopped[0]["presence_state"] == "unknown" and stopped[0]["presence_id"] == pid,
      "terminal presence: %r" % stopped)
c.send("quit")
c.wait(lambda o: o.get("cmd") == "quit")
check(c.finish() == 0, "exit 0 after presence checks")
here = os.path.dirname(os.path.abspath(__file__))
with open(os.path.join(here, "..", "..", "..", "core", "include", "dringg", "dringg.h")) as f:
    header = f.read()
with open(os.path.join(here, "..", "main.cpp")) as f:
    main_cpp = f.read()
import re
values = sorted((int(v), n) for n, v in re.findall(r"\bDG_PRESENCE_([A-Z_]+) = (\d+)", header))
names = [n.lower() for _, n in values]
check([v for v, _ in values] == list(range(len(values))), "dg_presence_state values are dense: %r" % values)
table = re.search(r"kPresence\[\] = \{([^}]*)\}", main_cpp)
check(table is not None and re.findall(r'"([a-z_]+)"', table.group(1)) == names,
      "CLI presence names %r match dg_presence_state %r" % (table and table.group(1), names))

print("FAILED %d" % len(fails) if fails else "all cli checks passed")
sys.exit(1 if fails else 0)
