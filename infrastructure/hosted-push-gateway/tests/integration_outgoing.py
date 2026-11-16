#!/usr/bin/env python3
"""Actual generated outbound dialplan with a TLS phone and loopback-only SIP provider.

Run as UID100 in the existing test image with --network none and an ephemeral /run/dringg.
All credentials/addresses are synthetic. Native/SIP output stays in memory; emit bounded booleans/enums only.
No production config, account, Firebase request or media device is used.
"""

from __future__ import annotations

import base64
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import subprocess
import sys
import threading
import time
from uuid import uuid4

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from config_worker import AsteriskControl, ConfigurationWorker
from entrypoint import configuration
from registry import Registry
from renderer import write_generation
from tests.integration_asterisk import SipPhone, fixture_certificates
from validation import ProviderValidator

ROOT = Path("/run/dringg")
PROVIDER_USER = "synthetic-provider-user"
AUTH_USER = "synthetic-auth-user"
PROVIDER_DOMAIN = "provider.example.test"
PROVIDER_PASSWORD = "synthetic;provider\\password with space"
REALM = "synthetic-provider-realm"
NONCE = "f" * 32


class FixtureFailure(RuntimeError):
    pass


def require(value):
    if not value:
        raise FixtureFailure()


def parse_message(raw):
    head, separator, body = raw.partition(b"\r\n\r\n")
    require(separator and len(raw) <= 65536)
    lines = head.decode("utf-8", "strict").split("\r\n")
    headers = {}
    for line in lines[1:]:
        name, separator, value = line.partition(":")
        require(bool(separator))
        headers[name.lower()] = value.strip()
    require(len(body) == int(headers.get("content-length", "0")))
    return lines[0], headers, body


def digest_fields(value):
    require(value.startswith("Digest "))
    return {match[1].lower(): match[2] if match[2] is not None else match[3]
            for match in re.finditer(r'(\w+)=(?:"([^"]*)"|([^,\s]+))', value[7:])}


def digest_response(method, uri, username, password, challenge):
    fields = digest_fields(challenge)
    require(fields.get("algorithm", "MD5").upper() == "MD5")
    md5 = lambda value: hashlib.md5(value.encode()).hexdigest()
    ha1, ha2 = md5(username + ":" + fields["realm"] + ":" + password), md5(method + ":" + uri)
    cnonce, nc = uuid4().hex, "00000001"
    qop = fields.get("qop")
    if qop:
        require("auth" in qop.split(","))
        response = md5(ha1 + ":" + fields["nonce"] + ":" + nc + ":" + cnonce + ":auth:" + ha2)
    else:
        response = md5(ha1 + ":" + fields["nonce"] + ":" + ha2)
    result = f'Digest username="{username}", realm="{fields["realm"]}", nonce="{fields["nonce"]}", uri="{uri}", response="{response}", algorithm=MD5'
    if qop:
        result += f', qop=auth, nc={nc}, cnonce="{cnonce}"'
    if "opaque" in fields:
        result += f', opaque="{fields["opaque"]}"'
    return result


def verify_digest(method, uri, value):
    fields = digest_fields(value)
    require(fields.get("username") == AUTH_USER and fields.get("realm") == REALM
            and fields.get("nonce") == NONCE and fields.get("uri") == uri)
    require(fields.get("algorithm", "MD5").upper() == "MD5")
    md5 = lambda text: hashlib.md5(text.encode()).hexdigest()
    ha1 = md5(AUTH_USER + ":" + REALM + ":" + PROVIDER_PASSWORD)
    ha2 = md5(method + ":" + uri)
    if fields.get("qop"):
        require(fields["qop"] == "auth")
        expected = md5(ha1 + ":" + NONCE + ":" + fields["nc"] + ":" + fields["cnonce"] + ":auth:" + ha2)
    else:
        expected = md5(ha1 + ":" + NONCE + ":" + ha2)
    require(fields.get("response") == expected)


def response(headers, status, reason, extra=()):
    copied = dict(headers)
    if ";tag=" not in copied.get("to", ""):
        copied["to"] += ";tag=synthetic-provider"
    return (f"SIP/2.0 {status} {reason}\r\n" + "".join(
        f"{name}: {copied[name.lower()]}\r\n" for name in ("Via", "From", "To", "Call-ID", "CSeq"))
        + "".join(name + ": " + value + "\r\n" for name, value in extra)
        + "Content-Length: 0\r\n\r\n").encode()


class Provider:
    def __init__(self):
        self.socket = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        self.socket.bind(("127.0.0.1", 5060))
        self.socket.settimeout(0.1)
        self.stop = threading.Event()
        self.registered = threading.Event()
        self.failure = threading.Event()
        self.records = {}
        self.registration = {}
        self.thread = threading.Thread(target=self.run, daemon=True)
        self.thread.start()

    def run(self):
        while not self.stop.is_set():
            try:
                raw, peer = self.socket.recvfrom(65536)
                first, headers, body = parse_message(raw)
                method, uri, version = first.split()
                require(version == "SIP/2.0")
                if method == "OPTIONS":
                    self.socket.sendto(response(headers, 200, "OK"), peer)
                    continue
                if method in ("REGISTER", "INVITE"):
                    if "authorization" not in headers:
                        self.socket.sendto(response(headers, 401, "Unauthorized", [
                            ("WWW-Authenticate", f'Digest realm="{REALM}", nonce="{NONCE}", algorithm=MD5, qop="auth"')]), peer)
                        continue
                    verify_digest(method, uri, headers["authorization"])
                    if method == "REGISTER":
                        self.registration = {
                            "digest_auth_uses_separate_auth_username": True,
                            "client_uri_uses_provider_username_and_domain": f"<sip:{PROVIDER_USER}@{PROVIDER_DOMAIN}>" in headers["to"],
                            "from_uri_uses_provider_username_and_domain": f"<sip:{PROVIDER_USER}@{PROVIDER_DOMAIN}>" in headers["from"],
                        }
                        self.socket.sendto(response(headers, 200, "OK", [
                            ("Contact", headers["contact"]), ("Expires", headers.get("expires", "300"))]), peer)
                        self.registered.set()
                        continue
                    record = self.records.setdefault(headers["call-id"], {
                        "invite": headers, "uri": uri, "cancelled": threading.Event(), "acked": threading.Event(),
                        "digest_auth_correct": True, "sdp_received": bool(body),
                        "from_identity_correct": f"<sip:{PROVIDER_USER}@{PROVIDER_DOMAIN}>" in headers["from"],
                    })
                    require(record["invite"]["cseq"] == headers["cseq"] and record["uri"] == uri)
                    self.socket.sendto(response(headers, 100, "Trying"), peer)
                    self.socket.sendto(response(headers, 180, "Ringing"), peer)
                elif method == "CANCEL":
                    record = self.records[headers["call-id"]]
                    invite = record["invite"]
                    require(uri == record["uri"] and headers["via"] == invite["via"]
                            and headers["cseq"].split()[0] == invite["cseq"].split()[0])
                    self.socket.sendto(response(headers, 200, "OK"), peer)
                    self.socket.sendto(response(invite, 487, "Request Terminated"), peer)
                    record["cancelled"].set()
                elif method == "ACK":
                    record = self.records.get(headers["call-id"])
                    if record is not None and record["cancelled"].is_set():
                        require(uri == record["uri"] and headers["cseq"].split()[0] == record["invite"]["cseq"].split()[0])
                        record["acked"].set()
                else:
                    raise FixtureFailure()
            except socket.timeout:
                continue
            except Exception:
                if not self.stop.is_set():
                    self.failure.set()

    def close(self):
        self.stop.set()
        self.socket.close()
        self.thread.join(1)


class Caller(SipPhone):
    def message(self):
        while True:
            while b"\r\n\r\n" not in self.buffer:
                data = self.socket.recv(8192)
                require(bool(data))
                self.buffer.extend(data)
                require(len(self.buffer) <= 65536)
            head, _, rest = self.buffer.partition(b"\r\n\r\n")
            length = re.search(br"(?im)^Content-Length:\s*([0-9]+)", head)
            require(length is not None and int(length[1]) <= 32768)
            count = int(length[1])
            while len(rest) < count:
                data = self.socket.recv(8192)
                require(bool(data))
                rest += data
            first, headers, body = parse_message(bytes(head) + b"\r\n\r\n" + bytes(rest[:count]))
            self.buffer = bytearray(rest[count:])
            if first.startswith("OPTIONS "):
                self.socket.sendall(response(headers, 200, "OK"))
                continue
            require(first.startswith("SIP/2.0 "))
            return int(first.split()[1]), headers

    def call(self, uri, evidence):
        call_id, tag = uuid4().hex + "@localhost", uuid4().hex
        port = self.socket.getsockname()[1]
        target = "<" + uri + ">"
        from_value = f"<sip:{self.username}@localhost>;tag={tag}"
        sdp = ("v=0\r\no=fixture 1 1 IN IP4 127.0.0.1\r\ns=fixture\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\n"
               "m=audio 24000 RTP/SAVP 0\r\na=rtpmap:0 PCMU/8000\r\na=crypto:1 AES_CM_128_HMAC_SHA1_80 inline:"
               + base64.b64encode(os.urandom(30)).decode() + "\r\na=sendrecv\r\n").encode()
        def send(method, sequence, branch, authorization=None, to=None):
            body = sdp if method == "INVITE" else b""
            message = (f"{method} {uri} SIP/2.0\r\nVia: SIP/2.0/TLS 127.0.0.1:{port};branch={branch};rport\r\n"
                       f"From: {from_value}\r\nTo: {to or target}\r\nCall-ID: {call_id}\r\nCSeq: {sequence} {method}\r\nMax-Forwards: 70\r\n"
                       f"Contact: <sip:{self.username}@127.0.0.1:{port};transport=TLS>\r\n")
            if authorization:
                message += "Authorization: " + authorization + "\r\n"
            if body:
                message += "Content-Type: application/sdp\r\n"
            self.socket.sendall(message.encode() + f"Content-Length: {len(body)}\r\n\r\n".encode() + body)
        self.sequence += 1
        branch = "z9hG4bK" + uuid4().hex
        send("INVITE", self.sequence, branch)
        while True:
            status, headers = self.message()
            if status >= 200:
                break
        evidence["phone_initial_status"] = status
        require(status == 401)
        send("ACK", self.sequence, branch, to=headers["to"])
        authorization = digest_response("INVITE", uri, self.username, self.password, headers["www-authenticate"])
        self.sequence += 1
        branch = "z9hG4bK" + uuid4().hex
        send("INVITE", self.sequence, branch, authorization)
        while True:
            status, headers = self.message()
            evidence["phone_call_status"] = status
            if status >= 180:
                break
        require(status == 180)
        evidence["phone_received_180"] = True
        send("CANCEL", self.sequence, branch)
        statuses = set()
        while not {"200 CANCEL", "487 INVITE"} <= statuses:
            status, headers = self.message()
            statuses.add(str(status) + " " + headers["cseq"].split()[1])
            require(status in (100, 180, 200, 487))
            if status == 487:
                send("ACK", self.sequence, branch, to=headers["to"])
        evidence["phone_received_cancel_200_invite_487"] = True


def main():
    os.umask(0o077)
    registry = native = provider = phone = None
    stage = "bootstrap"
    evidence = {"network_none_required": True, "external_provider_used": False, "real_firebase_used": False}
    try:
        require(os.getuid() == 100)
        for name in ("fixture", "lib", "spool", "asterisk", "log"):
            (ROOT / name).mkdir(mode=0o700)
        fixture = ROOT / "fixture"
        ca, certificate, private_key = fixture_certificates(fixture)
        provider = Provider()
        registry = Registry(str(fixture / "registry.sqlite"), os.urandom(32), sip_host="localhost",
                            validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
        principal = registry.authenticate(registry.enroll(registry.create_invite())["bearer"])
        account = registry.create_account(principal, {"provider": {"host": "127.0.0.1", "domain": PROVIDER_DOMAIN,
            "username": PROVIDER_USER, "auth_username": AUTH_USER, "password": PROVIDER_PASSWORD}})
        configuration(ROOT / "etc", "8.8.8.8", str(certificate), str(private_key))
        snapshot = registry.render_snapshot()
        write_generation(snapshot, ROOT / "generated")
        native = subprocess.Popen(["asterisk", "-f", "-C", str(ROOT / "etc/asterisk.conf")],
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        control = AsteriskControl()
        def wait(predicate, action=lambda: None, seconds=15):
            deadline = time.monotonic() + seconds
            while not predicate():
                require(native.poll() is None and not provider.failure.is_set() and time.monotonic() < deadline)
                action()
                time.sleep(0.05)
        def ready():
            try:
                control.command("pjsip show registrations")
                control.verify_endpoints(snapshot)
                return True
            except Exception:
                return False
        stage = "native_startup"
        wait(ready)
        stage = "tls_phone_register"
        phone = Caller(ca, account["gateway"]["username"], account["gateway"]["password"])
        phone.register()
        evidence["phone_tls_register_challenge_200"] = True
        registry.register_token(principal, "Synthetic_OUTGOING:TokenNeverSent")
        worker = ConfigurationWorker(registry, ROOT / "generated", control)
        worker.applied = snapshot["generation"]
        stage = "provider_register_digest"
        wait(lambda: registry.account_status(principal, account["id"])["provider_status"] == "registered", worker.apply_once)
        require(provider.registered.is_set() and all(provider.registration.values()))
        evidence["provider_registration"] = dict(provider.registration)
        evidence["provider_register_401_digest_200"] = True
        def no_channels():
            raw = subprocess.run(["asterisk", "-C", str(ROOT / "etc/asterisk.conf"), "-rx", "core show channels count"],
                                 capture_output=True, text=True, timeout=5, check=False)
            require(raw.returncode == 0 and len(raw.stdout) < 65536)
            return re.search(r"(?m)^0 active channels?", raw.stdout) is not None
        cases = [
            ("numeric", "12345", "localhost:5061"),
            ("configured_provider_username", PROVIDER_USER, "localhost:5061"),
            ("provider_domain_uri", "desk-user_7", PROVIDER_DOMAIN),
            ("different_domain_uri", "desk-user_7", "different.example.test"),
        ]
        evidence["cases"] = {}
        for name, user, host in cases:
            stage = "outgoing_" + name
            case = evidence["cases"][name] = {}
            previous = set(provider.records)
            phone.call("sip:" + user + "@" + host + ";transport=tls", case)
            created = set(provider.records) - previous
            require(len(created) == 1 and not provider.failure.is_set())
            record = provider.records[created.pop()]
            require(record["cancelled"].wait(5) and record["acked"].wait(5))
            expected = "sip:" + user + "@127.0.0.1:5060;transport=udp"
            case.update({"provider_digest_auth_correct": record["digest_auth_correct"],
                         "provider_from_identity_correct": record["from_identity_correct"],
                         "provider_target_uses_aor_host_and_original_user": record["uri"] == expected,
                         "provider_received_sdp": record["sdp_received"],
                         "provider_received_matching_cancel_and_ack": True})
            require(all(value for key, value in case.items() if key not in ("phone_initial_status", "phone_call_status")))
            wait(no_channels, seconds=5)
            case["native_channels_cleared"] = True
        evidence["foreign_contact_domain_is_replaced_by_configured_provider_aor"] = True
        print(json.dumps({"result": "passed", "evidence": evidence,
                          "not_verified": ["external provider acceptance", "answered media", "Android contact URI mapping", "provider presence"]}, sort_keys=True))
        return 0
    except Exception:
        if provider is not None:
            evidence["synthetic_provider_failed"] = provider.failure.is_set()
            evidence["synthetic_provider_invite_count"] = len(provider.records)
            evidence["synthetic_provider_register_seen"] = provider.registered.is_set()
        print(json.dumps({"result": "failed", "failure_phase": stage, "evidence": evidence}, sort_keys=True))
        return 1
    finally:
        if phone is not None:
            phone.close()
        if native is not None:
            native.terminate()
            try:
                native.wait(5)
            except subprocess.TimeoutExpired:
                native.kill()
                native.wait(2)
        if provider is not None:
            provider.close()
        if registry is not None:
            registry.close()


if __name__ == "__main__":
    raise SystemExit(main())
