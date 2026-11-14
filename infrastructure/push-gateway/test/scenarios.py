#!/usr/bin/env python3
"""Push gateway scenarios (a)-(h). Started by run-tests.sh once the test stack is up.

Real SIP everywhere: the provider is an Asterisk (sip-test-server image), the gateway is the image under
test, the "phone" is SIPp over TLS (header checks) or dringg-cli over TLS+SRTP (audio), the "caller" is
the provider itself (channel originate -> Local/1002@callback -> Echo) or SIPp on the host.
Secrets (fixture passwords, phone password) are read from files and never printed.
"""
import base64, datetime, json, os, re, secrets, subprocess, sys, time

HERE = os.path.dirname(os.path.abspath(__file__))
WORK = os.path.join(HERE, "work")
ROOT = os.path.abspath(os.path.join(HERE, "..", "..", ".."))
sys.path.insert(0, os.path.join(ROOT, "tools", "dringg-cli", "tests"))
from cli_driver import Cli  # noqa: E402

GW, PROV, MOCK = "dringg-pgw-test-gateway", "dringg-pgw-test-provider", "dringg-pgw-test-apns-mock"
TEAM, KEYID, BUNDLE = "TEAMID1234", "KEYID12345", "ch.dringg.test"
PNPARAM = "%s.%s.voip" % (TEAM, BUNDLE)
PHONE = "iphone"
PHONE_PASS = open(os.path.join(WORK, "phone.pass")).read().strip()
FIXTURE = {}
for line in open(os.path.join(ROOT, "infrastructure", "sip-test-server", "test-accounts.env")):
    m = re.match(r"^([A-Z0-9_]+)=(.*)$", line.strip())
    if m:
        FIXTURE[m.group(1)] = m.group(2).strip().strip('"')
CLI_EXE = os.environ["DRINGG_CLI"]
SIPP_TLS = ["-t", "l1", "-tls_cert", os.path.join(WORK, "sipp.crt"), "-tls_key", os.path.join(WORK, "sipp.key")]
UUID_RE = re.compile(r"^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

RESULTS = []


def log(msg):
    print("    " + msg, flush=True)


def sh(args, check=False, timeout=120, **kw):
    return subprocess.run(args, capture_output=True, text=True, timeout=timeout, check=check, **kw)


def rx(container, cmd):
    return sh(["docker", "exec", container, "asterisk", "-rx", cmd]).stdout


def active_channels(container):
    m = re.search(r"(\d+) active channels?", rx(container, "core show channels count"))
    return int(m.group(1)) if m else -1


def phone_contacts():
    return [l for l in rx(GW, "pjsip show contacts").splitlines() if re.search(r"Contact:\s+%s/" % PHONE, l)]


def token_suffix():
    return sh(["docker", "exec", GW, "/opt/dringg/scripts/dg-admin", "token-suffix"]).stdout.strip()


def gw_log():
    return subprocess.run(["docker", "logs", GW], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
                          errors="replace").stdout


def wait_until(pred, timeout, step=0.2):
    end = time.time() + timeout
    while time.time() < end:
        v = pred()
        if v:
            return v
        time.sleep(step)
    return pred()


TOKENS = {}   # suffix -> full device token used in this run (for the log-redaction check)


def new_token():
    t = secrets.token_hex(32)
    TOKENS[t[-6:]] = t
    return t


def redact(tok):
    return "..." + tok[-6:]


# ------------------------------------------------------------------ APNs mock log
def pushes():
    """Parse nghttpd -v --hexdump output into a list of requests (headers, body, connection id)."""
    reqs, cur_id, raw, hdrs, dlen = [], None, {}, {}, {}
    try:
        text = open(os.path.join(WORK, "mock", "apns.log"), errors="replace").read()
    except FileNotFoundError:
        return []
    order = []
    for line in text.splitlines():
        m = re.match(r"^\[id=(\d+)\]", line)
        if m:
            cur_id = int(m.group(1))
            if cur_id not in hdrs:
                hdrs[cur_id], raw[cur_id], order = {}, bytearray(), order + [cur_id]
            h = re.search(r"recv \(stream_id=1(?:, sensitive)?\) (:?[a-z0-9-]+): (.*)$", line)
            if h:
                hdrs[cur_id][h.group(1)] = h.group(2)
            d = re.search(r"recv DATA frame <length=(\d+)", line)
            if d:
                dlen[cur_id] = int(d.group(1))
            continue
        hx = re.match(r"^[0-9a-f]{8}  ((?:[0-9a-f]{2}  ?)+)", line)
        if hx and cur_id is not None:
            raw[cur_id].extend(bytes.fromhex(hx.group(1).replace(" ", "")))
    for cid in order:
        h = hdrs[cid]
        if h.get(":method") != "POST":
            continue
        body, i = None, raw[cid].rfind(b'{"caller_name"')
        if i >= 0 and cid in dlen:
            body = bytes(raw[cid][i:i + dlen[cid]]).decode("utf-8", "replace")
        reqs.append({"id": cid, "headers": h, "body": body})
    return reqs


def wait_push(n_before, timeout=10):
    p = wait_until(lambda: len(pushes()) > n_before and pushes()[n_before]["body"] is not None, timeout)
    return pushes()[n_before] if p else None


def verify_jwt(jwt):
    with open(os.path.join(WORK, "mock", "jwt.txt"), "w") as f:
        f.write(jwt + "\n")
    out = sh(["docker", "exec", MOCK, "verify-jwt.sh", "/work/jwt.txt", "/work/apns-pub.pem"]).stdout.splitlines()
    try:
        return json.loads(out[0]), json.loads(out[1]), out[-1] == "SIGNATURE_OK"
    except (IndexError, ValueError):
        return None, None, False


def check_push(p, device_token, problems, name=None, number=None):
    """Validates one recorded push; returns the payload. Appends readable problems to the list."""
    if p is None:
        problems.append("no push recorded")
        return None
    h = p["headers"]
    now = time.time()
    exp = {":path": "/3/device/" + device_token, "apns-topic": BUNDLE + ".voip", "apns-push-type": "voip",
           "apns-priority": "10"}
    for k, v in exp.items():
        if h.get(k) != v:
            problems.append("header %s=%r expected %r" % (k, h.get(k) if k != ":path" else "(other device)", v if k != ":path" else "(stored device)"))
    try:
        e = int(h.get("apns-expiration", "0"))
        if not (now - 5 <= e <= now + 65):
            problems.append("apns-expiration %s not within ~30 s" % e)
    except ValueError:
        problems.append("apns-expiration missing")
    try:
        body = json.loads(p["body"])
    except (TypeError, ValueError):
        problems.append("payload is not JSON")
        return None
    if sorted(body) != ["call_token", "caller_name", "caller_number", "ts"]:
        problems.append("payload keys %s" % sorted(body))
    if not UUID_RE.match(str(body.get("call_token", ""))):
        problems.append("call_token not a UUID")
    if h.get("apns-id") != body.get("call_token"):
        problems.append("apns-id != call_token")
    if not (now - 120 <= body.get("ts", 0) <= now + 5):
        problems.append("ts not recent")
    if name is not None and body.get("caller_name") != name:
        problems.append("caller_name %r != %r" % (body.get("caller_name"), name))
    if number is not None and body.get("caller_number") != number:
        problems.append("caller_number %r != %r" % (body.get("caller_number"), number))
    auth = h.get("authorization", "")
    if not auth.startswith("bearer "):
        problems.append("no bearer authorization")
    else:
        jh, jc, ok = verify_jwt(auth[7:])
        if not ok:
            problems.append("JWT signature does not verify with the test key")
        if jh != {"alg": "ES256", "kid": KEYID}:
            problems.append("JWT header %r" % jh)
        if not jc or jc.get("iss") != TEAM or not (now - 3600 <= jc.get("iat", 0) <= now + 5) or sorted(jc) != ["iat", "iss"]:
            problems.append("JWT claims %r" % jc)
    return body


# ------------------------------------------------------------------ SIPp helpers
class Sipp:
    n = 0

    def __init__(self, target, scenario, extra, tag):
        Sipp.n += 1
        self.tag = "%s-%d" % (tag, Sipp.n)
        self.msg = os.path.join(WORK, "logs", "sipp-%s-messages.log" % self.tag)
        self.err = os.path.join(WORK, "logs", "sipp-%s-errors.log" % self.tag)
        # explicit local SIP port: never 5060 (the shared test server publishes it on 127.0.0.1)
        args = ["sipp", target, "-sf", os.path.join(HERE, "sipp", scenario), "-i", "127.0.0.1", "-m", "1",
                "-p", str(17500 + 2 * (Sipp.n % 200)),
                "-nostdin", "-trace_msg", "-message_file", self.msg, "-trace_err", "-error_file", self.err] + extra
        self.p = subprocess.Popen(args, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    def wait(self, timeout=60):
        try:
            return self.p.wait(timeout)
        except subprocess.TimeoutExpired:
            self.p.kill()
            return -9

    def messages(self):
        try:
            return open(self.msg, errors="replace").read()
        except FileNotFoundError:
            return ""

    def received(self):
        """[(epoch, first line, full text)] of received messages."""
        out = []
        for blk in re.split(r"\n-{20,} ", "\n" + self.messages()):
            m = re.match(r"(\d{4}-\d\d-\d\d)[ T](\d\d:\d\d:\d\d\.\d+)\n(\w+) message received \[\d+\] bytes ?:\n\n(.*)", blk, re.S)
            if m:
                t = datetime.datetime.strptime(m.group(1) + " " + m.group(2), "%Y-%m-%d %H:%M:%S.%f").timestamp()
                body = m.group(4).split("\n-----------------------------------------------")[0]
                out.append((t, body.splitlines()[0] if body else "", body))
        return out

    def invites(self):
        return [(t, txt) for t, first, txt in self.received() if first.startswith("INVITE ")]


def sipp_phone(token, hold_ms, transport="tls", port=15061, timeout="40s"):
    extra = (SIPP_TLS if transport == "tls" else ["-t", "u1"]) + [
        "-oocsf", os.path.join(HERE, "sipp", "phone_ooc.xml"), "-s", PHONE, "-au", PHONE, "-ap", PHONE_PASS,
        "-key", "pnparam", PNPARAM, "-key", "pnprid", token, "-d", str(hold_ms), "-timeout", timeout,
        "-timeout_error", "-mp", "17000"]
    return Sipp("127.0.0.1:%d" % port, "phone_main.xml", extra, "phone-" + transport)


def sipp_caller(scenario, tag):
    return Sipp("127.0.0.1:25060", scenario, ["-t", "u1", "-s", "1002", "-au", "1001", "-ap", FIXTURE["EXT1001_PASSWORD"],
                "-key", "caller", "1001", "-mp", "17100", "-timeout", "40s", "-timeout_error"], tag)


def originate():
    """Provider-side call to the gateway's account 1002, caller ID "Test Callback" <603>; answered leg runs Echo."""
    out = rx(PROV, "channel originate Local/1002@callback extension 600@default")
    return time.time(), out


def hangup_provider():
    rx(PROV, "channel request hangup all")


def no_phone_contact():
    return wait_until(lambda: not phone_contacts(), 10)


def cli_phone():
    env = dict(os.environ, DG_PHONE_PASS=PHONE_PASS)
    c = Cli(CLI_EXE, ["--null-audio", "--tls", "--ca-file", os.path.join(WORK, "certs", "ca", "ca.crt"),
                      "--tls-trust", "file", "--log-level", "3"], env=env)
    c.q.get(timeout=15)
    return c


def cli_register(c):
    r = c.cmd("account-add user=%s domain=127.0.0.1:15061 transport=tls srtp=mandatory expiry=300 password-env=DG_PHONE_PASS" % PHONE)
    assert r["status"] == "DG_OK", r
    acc = r["account_id"]
    c.seen(lambda o: o.get("event") == "reg_state" and o.get("reg_state") == "registered", 15)
    return acc


def cli_register_push(c, tok):
    """PUSH-002: register through the core with RFC 8599 pn-* parameters (dg_account_config.push_*)."""
    r = c.cmd("account-add user=%s domain=127.0.0.1:15061 transport=tls srtp=mandatory expiry=300 password-env=DG_PHONE_PASS "
              "pn-provider=apns pn-param=%s pn-prid=%s" % (PHONE, PNPARAM, tok))
    assert r["status"] == "DG_OK", r
    acc = r["account_id"]
    c.seen(lambda o: o.get("event") == "reg_state" and o.get("reg_state") == "registered" and o.get("account_id") == acc, 15)
    return acc


def cli_close(c, acc):
    try:
        c.cmd("account-remove %d" % acc)
        time.sleep(0.5)
        c.send("quit")
        c.finish(15)
    except Exception as e:  # noqa: BLE001
        log("cli close: %s" % e)
        c.p.kill()


def gw_invite_tokens_since(mark):
    """X-Dringg-Call-Token values of INVITEs the gateway sent (LOG_SIP_DEBUG=1 output) after a log mark."""
    text = gw_log()
    text = text[text.find(mark):] if mark in text else text
    return re.findall(r"X-Dringg-Call-Token: ([0-9a-f-]{36})", text)


def gw_mark(name):
    m = "TEST-MARK-%s-%s" % (name, secrets.token_hex(4))
    sh(["docker", "exec", GW, "sh", "-c", "echo %s >> /proc/1/fd/1" % m])
    return m


# ------------------------------------------------------------------ scenarios
def scenario(key, title):
    def deco(fn):
        fn.key, fn.title = key, title
        return fn
    return deco


@scenario("a", "phone asleep -> push (headers, payload, JWT) -> SIPp phone registers after 3 s -> INVITE with matching token -> answer -> BYE")
def s_a(ev):
    problems = []
    tok = new_token()
    reg = sipp_phone(tok, 500)                       # app was used earlier: token stored, then it slept
    if reg.wait() != 0:
        return ["initial registration failed"]
    if not wait_until(lambda: token_suffix() == tok[-6:], 5):
        return ["device token not stored after REGISTER with pn-prid"]
    ev.append("token stored from RFC 8599 contact params: %s" % redact(tok))
    if not no_phone_contact():
        return ["phone contact still present after unregister"]
    n0 = len(pushes())
    t0, _ = originate()
    p = wait_push(n0, 10)
    body = check_push(p, tok, problems, name="Test Callback", number="603")
    if body is None:
        return problems
    ev.append("push after %.2f s: path=/3/device/%s topic=%s push-type=%s priority=%s apns-id=%s payload=%s" % (
        time.time() - t0, redact(tok), p["headers"].get("apns-topic"), p["headers"].get("apns-push-type"),
        p["headers"].get("apns-priority"), p["headers"].get("apns-id"), p["body"]))
    ev.append("JWT verifies against the test public key; header {alg: ES256, kid: %s}, claims {iss: %s, iat}" % (KEYID, TEAM))
    time.sleep(3)
    ph = sipp_phone(tok, 6000)
    t_reg = time.time()
    rc = ph.wait()
    invs = ph.invites()
    if not invs:
        problems.append("phone got no INVITE (sipp rc=%s)" % rc)
    else:
        t_inv, txt = invs[0]
        m = re.search(r"X-Dringg-Call-Token: (\S+)", txt)
        got = m.group(1) if m else None
        if got != body["call_token"]:
            problems.append("X-Dringg-Call-Token %r != push call_token %r" % (got, body["call_token"]))
        ev.append("INVITE reached the phone %.2f s after it started registering; X-Dringg-Call-Token=%s (== push call_token)" % (t_inv - t_reg, got))
        ev.append("INVITE offer: %s" % ", ".join(l for l in txt.splitlines() if l.startswith(("m=audio", "a=crypto")))[:160])
    if rc != 0:
        problems.append("sipp phone rc=%s" % rc)
    msgs = [first for _, first, _ in ph.received()]
    if "SIP/2.0 200 OK" not in msgs or not any(f.startswith("ACK ") for f in msgs):
        problems.append("call not answered/ACKed: %s" % msgs)
    ev.append("phone received: %s" % re.sub(r"pn-prid=[0-9a-f]+([0-9a-f]{6})", r"pn-prid=...\1", " | ".join(msgs)))
    if not wait_until(lambda: active_channels(GW) == 0, 10):
        problems.append("gateway channels left: %d" % active_channels(GW))
    hangup_provider()
    return problems


@scenario("a2", "phone asleep -> push -> dringg-cli registers after 3 s (TLS) -> answers -> SRTP audio both ways via provider echo -> hangup")
def s_a2(ev):
    problems = []
    tok_suffix = token_suffix()
    if not tok_suffix:
        return ["no stored token (run scenario a first)"]
    if not no_phone_contact():
        return ["phone contact present before the call"]
    mark = gw_mark("a2")
    n0 = len(pushes())
    t0, _ = originate()
    p = wait_push(n0, 10)
    if p is None:
        return ["no push"]
    body = json.loads(p["body"])
    ev.append("push recorded %.2f s after the call, call_token=%s, device ...%s" % (time.time() - t0, body["call_token"], tok_suffix))
    time.sleep(3)
    c = cli_phone()
    acc = None
    try:
        acc = cli_register(c)
        inc = c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "incoming", 10)
        cid = inc["call_id"]
        ev.append("dringg-cli incoming call %.2f s after the push: remote_uri=%s" % (time.time() - t0, inc.get("remote_uri")))
        r = c.cmd("answer %d" % cid)
        assert r["status"] == "DG_OK", r
        c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "active" and o.get("call_id") == cid, 10)
        med = c.seen(lambda o: o.get("event") == "call_media" and o.get("call_id") == cid and o.get("media_state") == "active", 10)
        c.cmd("sleep 3000", timeout=10)
        st = c.cmd("stats %d" % cid)
        ev.append("phone media: codec=%s srtp_active=%s stats rx_packets=%s tx_packets=%s rx_lost=%s" % (
            med.get("codec"), med.get("srtp_active"), st.get("rx_packets"), st.get("tx_packets"), st.get("rx_lost")))
        if not med.get("srtp_active"):
            problems.append("SRTP not active on the phone leg")
        if not (st.get("rx_packets", 0) > 50 and st.get("tx_packets", 0) > 50):
            problems.append("no audio both ways: %r" % st)
        c.cmd("hangup %d" % cid)
        c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "ended" and o.get("call_id") == cid, 10)
    except (AssertionError, TimeoutError) as e:
        problems.append("cli: %s" % str(e)[:300])
    finally:
        if acc is not None:
            cli_close(c, acc)
        else:
            c.p.kill()
    toks = gw_invite_tokens_since(mark)
    if body["call_token"] not in toks:
        problems.append("gateway INVITE to the phone did not carry the push call token (seen %s)" % toks)
    else:
        ev.append("gateway SIP log: INVITE to the phone carried X-Dringg-Call-Token=%s" % body["call_token"])
    if not wait_until(lambda: active_channels(GW) == 0 and active_channels(PROV) == 0, 10):
        problems.append("channels left: gateway %d provider %d" % (active_channels(GW), active_channels(PROV)))
    else:
        ev.append("after hangup: gateway and provider have 0 active channels")
    return problems


@scenario("p", "PUSH-002: dringg-cli registers WITH pn-* through the core -> token stored; asleep -> push -> core reports push_token == push call_token; registered -> same")
def s_p(ev):
    problems = []
    tok = new_token()
    # 1. The app registers once through the core (Contact carries pn-provider/pn-param/pn-prid), then "sleeps".
    c = cli_phone()
    acc = None
    try:
        acc = cli_register_push(c, tok)
        if not wait_until(lambda: token_suffix() == tok[-6:], 5):
            problems.append("gateway did not store the device token from the core's REGISTER")
        else:
            ev.append("gateway stored the device token from the core's REGISTER Contact (pn-prid %s)" % redact(tok))
        contact = phone_contacts()
        if contact and "pn-prid" in contact[0]:
            ev.append("gateway contact shows the pn-* URI parameters")
        c.cmd("account-remove %d" % acc)
        acc = None
    except (AssertionError, TimeoutError) as e:
        problems.append("cli register: %s" % str(e)[:300])
    finally:
        if acc is not None:
            cli_close(c, acc)
        else:
            try:
                c.send("quit"); c.finish(15)
            except Exception:  # noqa: BLE001
                c.p.kill()
    if problems:
        return problems
    if not no_phone_contact():
        return ["phone contact still present after account-remove"]
    # 2. Asleep: the call produces a push; the woken "app" registers (pn-* again) and gets the INVITE.
    n0 = len(pushes())
    t0, _ = originate()
    p = wait_push(n0, 10)
    body = check_push(p, tok, problems, name="Test Callback", number="603")
    if body is None:
        hangup_provider()
        return problems
    ev.append("push %.2f s after the call: call_token=%s to /3/device/%s" % (time.time() - t0, body["call_token"], redact(tok)))
    time.sleep(2)
    c = cli_phone()
    acc = None
    try:
        acc = cli_register_push(c, tok)
        inc = c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "incoming", 10)
        got = inc.get("push_token")
        ev.append("core incoming call %.2f s after the push: push_token=%s" % (time.time() - t0, got))
        if got != body["call_token"]:
            problems.append("core push_token %r != push call_token %r" % (got, body["call_token"]))
        c.cmd("hangup %d" % inc["call_id"])
        c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "ended" and o.get("call_id") == inc["call_id"], 10)
        # 3. Registered (foreground): rung at once; the push still goes out with the same token.
        hangup_provider()
        wait_until(lambda: active_channels(GW) == 0 and active_channels(PROV) == 0, 10)
        n1 = len(pushes())
        originate()
        inc2 = c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "incoming" and o.get("call_id") != inc["call_id"], 10)
        p2 = wait_push(n1, 5)
        body2 = check_push(p2, tok, problems)
        got2 = inc2.get("push_token")
        ev.append("registered: incoming push_token=%s, push call_token=%s" % (got2, body2 and body2["call_token"]))
        if not body2 or got2 != body2["call_token"]:
            problems.append("registered case: push_token %r != push call_token %r" % (got2, body2 and body2["call_token"]))
        c.cmd("hangup %d" % inc2["call_id"])
        c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "ended" and o.get("call_id") == inc2["call_id"], 10)
    except (AssertionError, TimeoutError) as e:
        problems.append("cli: %s" % str(e)[:300])
    finally:
        if acc is not None:
            cli_close(c, acc)
        else:
            c.p.kill()
    hangup_provider()
    if not wait_until(lambda: active_channels(GW) == 0 and active_channels(PROV) == 0, 10):
        problems.append("channels left: gateway %d provider %d" % (active_channels(GW), active_channels(PROV)))
    return problems


@scenario("d", "phone already registered -> rung at once (no push wait), push still sent with the same call token")
def s_d(ev):
    problems = []
    tok = new_token()
    ph = sipp_phone(tok, 8000)
    if not wait_until(lambda: phone_contacts(), 5):
        return ["phone did not register"]
    time.sleep(0.5)
    n0 = len(pushes())
    t0, _ = originate()
    rc = ph.wait()
    p = wait_push(n0, 5)
    body = check_push(p, tok, problems, name="Test Callback", number="603")
    invs = ph.invites()
    if not invs:
        return problems + ["registered phone got no INVITE (rc=%s)" % rc]
    t_inv, txt = invs[0]
    m = re.search(r"X-Dringg-Call-Token: (\S+)", txt)
    got = m.group(1) if m else None
    delay = t_inv - t0
    ev.append("INVITE reached the registered phone %.3f s after the call was placed (push wait not applied)" % delay)
    if delay > 2.0:
        problems.append("INVITE took %.2f s" % delay)
    if body:
        ev.append("push also sent: call_token=%s, INVITE X-Dringg-Call-Token=%s" % (body["call_token"], got))
        if got != body["call_token"]:
            problems.append("token mismatch between push and INVITE")
    if rc != 0:
        problems.append("sipp phone rc=%s" % rc)
    if not wait_until(lambda: active_channels(GW) == 0, 10):
        problems.append("gateway channels left")
    hangup_provider()
    return problems


@scenario("e", "outgoing call from the phone (dringg-cli, TLS+SRTP) -> trunk -> provider echo 600 with audio")
def s_e(ev):
    problems = []
    mark = gw_mark("e")
    c = cli_phone()
    acc = None
    try:
        acc = cli_register(c)
        r = c.cmd("call %d 600" % acc)
        assert r["status"] == "DG_OK", r
        cid = r["call_id"]
        c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "active" and o.get("call_id") == cid, 15)
        med = c.seen(lambda o: o.get("event") == "call_media" and o.get("call_id") == cid and o.get("media_state") == "active", 10)
        prov = wait_until(lambda: [l for l in rx(PROV, "core show channels concise").splitlines()
                                   if l.startswith("PJSIP/1002-") and "!Echo!" in l], 3)
        ev.append("provider channel: %s" % (prov[0].split("!")[:7] if prov else "none"))
        if not prov or "!600!" not in prov[0] or "Echo" not in prov[0]:
            problems.append("provider has no call from account 1002 to 600/Echo")
        c.cmd("sleep 3000", timeout=10)
        st = c.cmd("stats %d" % cid)
        ev.append("phone media: codec=%s srtp_active=%s rx_packets=%s tx_packets=%s" % (
            med.get("codec"), med.get("srtp_active"), st.get("rx_packets"), st.get("tx_packets")))
        if not med.get("srtp_active") or not (st.get("rx_packets", 0) > 50 and st.get("tx_packets", 0) > 50):
            problems.append("audio/SRTP check failed: %r" % st)
        c.cmd("hangup %d" % cid)
        c.seen(lambda o: o.get("event") == "call_state" and o.get("call_state") == "ended", 10)
    except (AssertionError, TimeoutError) as e:
        problems.append("cli: %s" % str(e)[:300])
    finally:
        if acc is not None:
            cli_close(c, acc)
        else:
            c.p.kill()
    text = gw_log()
    text = text[text.find(mark):]
    m = re.search(r"INVITE sip:600@172\.30\.231\.10:5060 SIP/2\.0.*?\nFrom: ([^\n]*)", text, re.S)
    ev.append("gateway -> provider INVITE From: %s" % (m.group(1).split(";tag")[0] if m else "not found"))
    if not m or '"Gateway Test" <sip:1002@' not in m.group(1):
        problems.append("outbound caller ID from config not used")
    if not wait_until(lambda: active_channels(GW) == 0, 10):
        problems.append("gateway channels left")
    return problems


@scenario("c", "caller cancels while the gateway waits for the phone -> 487, nothing left behind, no late INVITE")
def s_c(ev):
    problems = []
    if not no_phone_contact():
        return ["phone contact present"]
    n0 = len(pushes())
    caller = sipp_caller("caller_cancel.xml", "caller-cancel")
    rc = caller.wait(40)
    got = [f for _, f, _ in caller.received()]
    ev.append("caller (SIPp via provider) received: %s; rc=%s" % (" | ".join(got), rc))
    if rc != 0:
        problems.append("caller scenario failed rc=%s" % rc)
    p = wait_push(n0, 3)
    ev.append("push for the cancelled call: %s" % ("recorded" if p else "none"))
    if not wait_until(lambda: active_channels(GW) == 0 and active_channels(PROV) == 0, 5):
        problems.append("channels left: gateway %d provider %d" % (active_channels(GW), active_channels(PROV)))
    else:
        ev.append("1 s after CANCEL: gateway 0 and provider 0 active channels")
    # The woken phone registers afterwards: it must NOT receive an INVITE for the cancelled call.
    ph = sipp_phone(new_token(), 4000)
    ph.wait()
    if ph.invites():
        problems.append("phone got a late INVITE after CANCEL")
    else:
        ev.append("phone registering after the CANCEL received no INVITE")
    return problems


@scenario("b", "phone never registers -> caller gets 480 after the push wait (15 s), no leaked channels")
def s_b(ev):
    problems = []
    if not no_phone_contact():
        return ["phone contact present"]
    n0 = len(pushes())
    t0 = time.time()
    caller = sipp_caller("caller_480.xml", "caller-480")
    rc = caller.wait(45)
    recv = caller.received()
    final = [(t, f) for t, f, _ in recv if f.startswith("SIP/2.0 480")]
    ev.append("caller received: %s; rc=%s" % (" | ".join(f for _, f, _ in recv), rc))
    if rc != 0 or not final:
        problems.append("no 480 at the caller")
    else:
        ring = [t for t, f, _ in recv if f.startswith("SIP/2.0 180")]
        ev.append("480 arrived %.1f s after the 180 Ringing (configured wait 15 s)" % (final[0][0] - ring[0] if ring else final[0][0] - t0))
    if wait_push(n0, 1) is None:
        problems.append("no push was sent")
    if not wait_until(lambda: active_channels(GW) == 0 and active_channels(PROV) == 0, 5):
        problems.append("channels left: gateway %d provider %d" % (active_channels(GW), active_channels(PROV)))
    else:
        ev.append("after 480: gateway 0 and provider 0 active channels")
    return problems


@scenario("h", "gateway container recreated (now with LOG_SIP_DEBUG=0) -> stored device token kept -> next call pushes to it; logs and container env carry no secrets")
def s_h(ev):
    problems = []
    before = token_suffix()
    if not before:
        return ["no token before restart"]
    envf = os.path.join(WORK, "gateway.env")
    txt = open(envf).read()
    open(envf, "w").write(txt.replace("LOG_SIP_DEBUG=1", "LOG_SIP_DEBUG=0"))
    r = sh(["docker", "compose", "-f", os.path.join(HERE, "docker-compose.yml"), "up", "-d", "--force-recreate", "gateway"], timeout=180)
    if r.returncode != 0:
        return ["recreate failed: %s" % r.stderr[-300:]]
    ok = wait_until(lambda: "Registered" in rx(GW, "pjsip show registrations"), 60, 1)
    if not ok:
        return ["gateway did not re-register after recreate"]
    after = token_suffix()
    ev.append("token before recreate ...%s, after ...%s (container id changed: %s)" % (
        before, after, sh(["docker", "inspect", "-f", "{{.Created}}", GW]).stdout.strip()))
    if after != before:
        problems.append("token lost")
    n0 = len(pushes())
    originate()
    p = wait_push(n0, 10)
    if not p or not p["headers"].get(":path", "").endswith(before):
        problems.append("no push to the stored token after restart")
    else:
        ev.append("push after restart went to /3/device/...%s" % before)
    time.sleep(1)
    hangup_provider()
    if not wait_until(lambda: active_channels(GW) == 0, 10):
        problems.append("gateway channels left after provider hangup")
    # Secrets check on the new container (production logging): log and environment.
    logs = gw_log()
    env = sh(["docker", "inspect", "-f", "{{json .Config.Env}}", GW]).stdout
    secrets_ = {"device token": TOKENS.get(before, ""), "phone password": PHONE_PASS,
                "provider password": FIXTURE["EXT1002_PASSWORD"]}
    leaks = [k for k, v in secrets_.items() if v and (v in logs or v in env)]
    if "bearer" in logs or "eyJ" in logs:
        leaks.append("APNs JWT")
    if leaks:
        problems.append("secret(s) found in log/env: %s" % leaks)
    else:
        ev.append("container log (%d lines) and container environment contain no device token, phone/provider password or JWT; token shown as %s" % (
            len(logs.splitlines()), re.findall(r"device token: (\S+)", logs)[:1]))
    return problems


@scenario("f", "repeated wrong phone password -> source banned (res_pjsip_acl), lifted by dg-admin unban")
def s_f(ev):
    problems = []
    codes = []
    for i in range(6):
        s = Sipp("127.0.0.1:15061", os.path.join("..", "..", "..", "sip-test-server", "sipp", "register_rejected.xml"),
                 SIPP_TLS + ["-s", PHONE, "-au", PHONE, "-ap", "wrong-password-%d" % i, "-timeout", "6s", "-timeout_error"], "badpw")
        rc = s.wait(20)
        codes.append("%s:%s" % (rc, ",".join(f.split(" ")[1] for _, f, _ in s.received() if f.startswith("SIP/2.0"))))
    ev.append("6 REGISTERs with wrong passwords -> sipp rc:responses %s" % codes)
    log_ = gw_log()
    m = re.search(r"BAN (\S+) for (\d+)s after (\d+) authentication failures", log_)
    if not m:
        problems.append("no ban logged")
    else:
        ev.append("gateway log: %s" % m.group(0))
    status = sh(["docker", "exec", GW, "/opt/dringg/scripts/dg-admin", "status"]).stdout
    ev.append("dg-admin bans: %s" % status.split("== bans")[1].split("==")[0].strip().replace("\n", "; "))
    time.sleep(1)
    good = sipp_phone(new_token(), 100, timeout="6s")
    rc = good.wait(20)
    got = [f for _, f, _ in good.received()]
    ev.append("correct password while banned: sipp rc=%s, responses=%s" % (rc, got or "none"))
    if rc == 0:
        problems.append("correct password still accepted while banned")
    sh(["docker", "exec", GW, "/opt/dringg/scripts/dg-admin", "unban"])
    time.sleep(7)
    good = sipp_phone(new_token(), 100, timeout="10s")
    rc = good.wait(20)
    ev.append("after dg-admin unban: correct password -> sipp rc=%s" % rc)
    if rc != 0:
        problems.append("still blocked after unban")
    return problems


@scenario("g", "phone side without TLS refused: no plain UDP/TCP service on the published port; a UDP registration reaching the internal trunk port is never rung, stores no token, cannot call out")
def s_g(ev):
    problems = []
    before = token_suffix()
    for t in ("u1", "t1"):
        s = Sipp("127.0.0.1:15061", os.path.join("..", "..", "..", "sip-test-server", "sipp", "register.xml"),
                 ["-t", t, "-s", PHONE, "-au", PHONE, "-ap", PHONE_PASS, "-timeout", "6s", "-timeout_error",
                  "-max_reconnect", "0"], "plain-" + t)
        rc = s.wait(20)
        got = [f for _, f, _ in s.received()]
        ev.append("plain %s REGISTER to the TLS port 15061 -> sipp rc=%s, SIP responses=%s" % ("UDP" if t == "u1" else "TCP", rc, got or "none"))
        if rc == 0 or got:
            problems.append("plain %s got a SIP answer" % t)
    # Test-only published trunk port: a registration over UDP with valid credentials and pn params.
    mark = gw_mark("g")
    udp_tok = new_token()
    ph = sipp_phone(udp_tok, 22000, transport="udp", port=15080, timeout="40s")
    reg = wait_until(lambda: phone_contacts(), 5)
    ev.append("UDP REGISTER via the internal trunk transport: %s" % ("registered by Asterisk (contact %s)" % reg[0].split()[1].split(";")[0] if reg else "not registered"))
    time.sleep(1)
    if token_suffix() != before:
        problems.append("token from a non-TLS contact was stored")
    else:
        ev.append("stored token unchanged (...%s); the UDP contact's pn-prid was ignored" % before)
    n0 = len(pushes())
    caller = sipp_caller("caller_480.xml", "caller-g")
    time.sleep(2)
    state = phone_contacts()
    crc = caller.wait(45)
    ph.wait(40)
    if ph.invites():
        problems.append("the UDP contact was rung")
    else:
        ev.append("incoming call while only a UDP contact exists: UDP phone got no INVITE; caller rc=%s (%s)" % (
            crc, [f for _, f, _ in caller.received() if f.startswith("SIP/2.0 4")]))
    # Two independent guards can keep the UDP contact from being rung: the dialplan's TLS filter (logs
    # "Phone contact is not TLS") and the qualify OPTIONS (an unanswered contact is Unavailable and not
    # returned by PJSIP_DIAL_CONTACTS). Report which one acted.
    text = gw_log()
    filtered = "Phone contact is not TLS" in text[text.find(mark):]
    unavail = bool(state) and "Unavail" in state[0]
    ev.append("guard that acted: %s; contact state during the call: %s" % (
        "dialplan TLS filter" if filtered else "qualify (contact Unavailable)" if unavail else "none?",
        " ".join(state[0].split()[2:4]) if state else "no contact"))
    if not (filtered or unavail):
        problems.append("neither the TLS filter nor qualify explains why the contact was not rung")
    if wait_push(n0, 1) is None:
        problems.append("no push for that call")
    # Outgoing call over UDP must be refused.
    out = Sipp("127.0.0.1:15080", "invite_expect_403.xml", ["-t", "u1", "-s", "600", "-au", PHONE, "-ap", PHONE_PASS,
               "-key", "caller", PHONE, "-mp", "17200", "-timeout", "10s", "-timeout_error"], "udp-out")
    rc = out.wait(20)
    ev.append("outgoing INVITE from the phone over UDP -> %s (rc=%s)" % ([f for _, f, _ in out.received() if f.startswith("SIP/2.0 4")], rc))
    if rc != 0:
        problems.append("outgoing non-TLS call not refused with 403")
    no_phone_contact()
    return problems


ALL = [s_a, s_a2, s_p, s_d, s_e, s_c, s_b, s_h, s_f, s_g]


def main():
    wanted = sys.argv[1:]
    failed = 0
    for fn in ALL:
        if wanted and fn.key not in wanted:
            continue
        print("[%s] %s" % (fn.key, fn.title), flush=True)
        ev = []
        t = time.time()
        try:
            problems = fn(ev)
        except Exception as e:  # noqa: BLE001
            problems = ["exception: %r" % e]
        for e in ev:
            log(e)
        status = "PASS" if not problems else "FAIL"
        if problems:
            failed += 1
            for p in problems:
                log("PROBLEM: " + p)
        print("  %s %s (%.1f s)" % (status, fn.key, time.time() - t), flush=True)
        RESULTS.append({"scenario": fn.key, "status": status, "evidence": ev, "problems": problems})
    with open(os.path.join(WORK, "logs", "results.json"), "w") as f:
        json.dump(RESULTS, f, indent=1)
    print("%d scenario(s) failed" % failed if failed else "ALL SCENARIOS PASSED")
    return failed


if __name__ == "__main__":
    sys.exit(main())
