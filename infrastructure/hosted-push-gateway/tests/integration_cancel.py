#!/usr/bin/env python3
"""Network-none native AGI/Dial/CANCEL fixture. No server credentials or Firebase network requests.

The only adapter is a test sender that accepts synthetic targets locally. The production IncomingCallWorker,
AgiChannel, generated endpoint/dialplan and Asterisk SIP stack remain in the call path. Emit booleans/enums only.
"""

from __future__ import annotations

import json
import os
from pathlib import Path
import re
import signal
import socket
import subprocess
import sys
import threading
import time

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from call_worker import ACCOUNT_ID, AgiChannel, IncomingCallWorker
from config_worker import AsteriskControl
from crypto import create_private_file, load_key
from entrypoint import configuration
from push_sender import DeliveryStatus, SendResult, canonical_call_token
from registry import Registry
from renderer import write_generation
from tests.integration_asterisk import SipPhone, fixture_certificates
from validation import ProviderValidator


ROOT = Path("/run/dringg")
FIXTURE = ROOT / "fixture"


class FixtureFailure(RuntimeError):
    pass


def require(condition):
    if not condition:
        raise FixtureFailure()


def agi(account):
    if not ACCOUNT_ID.fullmatch(account):
        return 2
    channel = AgiChannel()
    signal.signal(signal.SIGHUP, channel.caller_hung_up)
    registry = None
    sent = []
    class LocalSender:
        def send(self, *arguments):
            sent.append(True)
            return SendResult(DeliveryStatus.ACCEPTED)
    result = {"completed": False}
    try:
        environment = channel.environment()
        registry = Registry(str(FIXTURE / "registry.sqlite"), load_key(str(FIXTURE / "storage.key")), sip_host="localhost")
        outcome = IncomingCallWorker(registry, LocalSender(), channel).run(
            account, environment.get("agi_calleridname", ""), environment.get("agi_callerid", ""))
        result = {"completed": True, "state": outcome.state, "synthetic_sender_called": bool(sent)}
        return 0
    except Exception:
        return 1
    finally:
        create_private_file(str(FIXTURE / "agi-result.json"), json.dumps(result).encode())
        if registry is not None:
            registry.close()


class RingingPhone(SipPhone):
    def __init__(self, *arguments):
        super().__init__(*arguments)
        self.invite_seen = threading.Event()
        self.cancel_seen = threading.Event()
        self.ack_seen = threading.Event()
        self.failure = threading.Event()
        self.metadata = {}
        self.invite = None

    def message(self):
        while b"\r\n\r\n" not in self.buffer:
            data = self.socket.recv(8192)
            require(bool(data))
            self.buffer.extend(data)
            require(len(self.buffer) <= 32768)
        head, _, remainder = self.buffer.partition(b"\r\n\r\n")
        lines = head.decode("utf-8", errors="replace").split("\r\n")
        headers = {}
        for line in lines[1:]:
            name, separator, value = line.partition(":")
            if separator:
                headers[name.lower()] = value.strip()
        length = int(headers.get("content-length", "0"))
        require(0 <= length <= 16384)
        while len(remainder) < length:
            data = self.socket.recv(8192)
            require(bool(data))
            remainder += data
        self.buffer = bytearray(remainder[length:])
        return lines[0], headers

    def respond(self, headers, status, reason):
        copied = dict(headers)
        if ";tag=" not in copied.get("to", ""):
            copied["to"] += ";tag=fixture-cancel-phone"
        response = f"SIP/2.0 {status} {reason}\r\n" + "".join(
            f"{name}: {copied[name.lower()]}\r\n" for name in ("Via", "From", "To", "Call-ID", "CSeq"))
        self.socket.sendall((response + "Content-Length: 0\r\n\r\n").encode())

    def serve(self):
        self.socket.settimeout(0.2)
        def read():
            while not self._stop.is_set():
                try:
                    first, headers = self.message()
                    if first.startswith("OPTIONS "):
                        self.respond(headers, 200, "OK")
                    elif first.startswith("INVITE "):
                        if self.invite is None:
                            self.invite = headers
                            canonical_call_token(headers.get("x-dringg-call-token", ""))
                            self.metadata["trusted_call_token_header_present"] = True
                        require(headers["call-id"] == self.invite["call-id"])
                        self.respond(headers, 100, "Trying")
                        self.respond(headers, 180, "Ringing")
                        self.invite_seen.set()
                    elif first.startswith("CANCEL "):
                        require(self.invite is not None)
                        require(headers["call-id"] == self.invite["call-id"])
                        require(headers["cseq"].split()[0] == self.invite["cseq"].split()[0])
                        require(headers["cseq"].split()[1] == "CANCEL")
                        require(headers["via"] == self.invite["via"])
                        self.metadata["cancel_matches_invite_transaction"] = True
                        self.respond(headers, 200, "OK")
                        self.respond(self.invite, 487, "Request Terminated")
                        self.metadata["cancel_200_and_invite_487_sent"] = True
                        self.cancel_seen.set()
                    elif first.startswith("ACK "):
                        require(self.invite is not None and self.cancel_seen.is_set())
                        require(headers["call-id"] == self.invite["call-id"])
                        require(headers["cseq"].split()[0] == self.invite["cseq"].split()[0])
                        self.ack_seen.set()
                    else:
                        raise FixtureFailure()
                except socket.timeout:
                    continue
                except Exception:
                    if not self._stop.is_set():
                        self.failure.set()
                    break
        self._reader = threading.Thread(target=read, daemon=True)
        self._reader.start()


def main():
    os.umask(0o077)
    registry = native = origin = phone = None
    stage = "bootstrap"
    evidence = {"network_none_required": True, "real_firebase_sender_used": False, "external_provider_used": False}
    try:
        require(os.getuid() == 100)
        for name in ("fixture", "lib", "spool", "asterisk", "log"):
            (ROOT / name).mkdir(mode=0o700)
        key = os.urandom(32)
        create_private_file(str(FIXTURE / "storage.key"), key)
        ca, certificate, private_key = fixture_certificates(FIXTURE)
        registry = Registry(str(FIXTURE / "registry.sqlite"), key, sip_host="localhost",
                            validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
        principal = registry.authenticate(registry.enroll(registry.create_invite())["bearer"])
        account = registry.create_account(principal, {"provider": {"host": "provider.invalid", "username": "fixture",
                                                                 "password": "synthetic-provider-secret"}})
        registry.register_token(principal, "Synthetic_CANCEL_Fixture:Token")
        configuration(ROOT / "etc", "8.8.8.8", str(certificate), str(private_key))
        snapshot = registry.render_snapshot()
        write_generation(snapshot, ROOT / "generated")
        dialplan = ROOT / "generated/current/extensions.conf"
        contents = dialplan.read_text()
        production = "AGI(/opt/dringg/hosted/call_worker.py," + account["id"] + ")"
        adapter = "AGI(/opt/dringg/venv/bin/python3,/opt/dringg/hosted/tests/integration_cancel.py,--agi," + account["id"] + ")"
        require(contents.count(production) == 1)
        dialplan.write_text(contents.replace(production, adapter))
        native = subprocess.Popen(["asterisk", "-f", "-C", str(ROOT / "etc/asterisk.conf")],
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        control = AsteriskControl()
        deadline = time.monotonic() + 15
        stage = "native_startup"
        while True:
            try:
                control.command("core show uptime")
                control.verify_endpoints(snapshot)
                break
            except Exception:
                require(native.poll() is None and time.monotonic() < deadline)
                time.sleep(0.1)
        def cli(command):
            result = subprocess.run(["asterisk", "-C", str(ROOT / "etc/asterisk.conf"), "-rx", command],
                                    stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=5, check=False)
            require(result.returncode == 0 and len(result.stdout) <= 65536 and b"No such command" not in result.stdout)
            return result.stdout.decode("utf-8", errors="replace")
        stage = "tls_phone_register"
        phone = RingingPhone(ca, account["gateway"]["username"], account["gateway"]["password"])
        phone.register()
        phone.serve()
        evidence["phone_tls_register_challenge_200"] = True
        require(account["gateway"]["username"] in control.tls_contacts())
        stage = "actual_agi_and_dial"
        cli("module load res_clioriginate.so")
        context = "dgh_in_" + account["id"][4:]
        origin = subprocess.Popen(["asterisk", "-C", str(ROOT / "etc/asterisk.conf"), "-rx",
                                   "channel originate Local/s@" + context + "/n application Wait 60"],
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        require(phone.invite_seen.wait(10) and not phone.failure.is_set())
        evidence["production_worker_real_agi_dial_invite_received"] = True
        local_pattern = re.compile(r"Local/s@" + context + r"-[0-9a-f]+;[12]\Z")
        phone_pattern = re.compile(r"PJSIP/" + account["gateway"]["username"] + r"-[0-9a-f]+\Z")
        def channels():
            return [line.split("!") for line in cli("core show channels concise").splitlines() if "!" in line]
        stage = "native_180_receipt"
        deadline = time.monotonic() + 5
        while True:
            rows = channels()
            if any(phone_pattern.fullmatch(row[0]) and len(row) > 4 and row[4] == "Ringing" for row in rows):
                break
            require(time.monotonic() < deadline and not phone.failure.is_set())
            time.sleep(0.1)
        evidence["asterisk_received_phone_180"] = True
        stage = "local_caller_cancel"
        locals_ = [row[0] for row in rows if local_pattern.fullmatch(row[0])]
        require(bool(locals_))
        for channel in locals_:
            cli("channel request hangup " + channel)
        require(phone.cancel_seen.wait(5) and not phone.failure.is_set())
        evidence["local_hangup_emits_matching_sip_cancel"] = True
        require(phone.ack_seen.wait(5) and not phone.failure.is_set())
        evidence["asterisk_received_487_and_sent_ack"] = True
        stage = "native_channel_and_worker_cleanup"
        deadline = time.monotonic() + 5
        result_path = FIXTURE / "agi-result.json"
        while True:
            rows = channels()
            if (not any(local_pattern.fullmatch(row[0]) or phone_pattern.fullmatch(row[0]) for row in rows)
                    and result_path.is_file()):
                break
            require(time.monotonic() < deadline)
            time.sleep(0.1)
        outcome = json.loads(result_path.read_text())
        require(outcome.get("completed") is True and outcome.get("state") == "cancelled" and outcome.get("synthetic_sender_called") is True)
        evidence.update(phone.metadata)
        evidence["worker_terminal_state_cancelled"] = True
        evidence["fixture_local_and_phone_channels_cleared"] = True
        print(json.dumps({"result": "passed", "evidence": evidence,
                          "not_verified": ["Android CANCEL receipt or event callback", "Firebase network delivery", "external provider", "answered audio"]}, sort_keys=True))
        return 0
    except Exception:
        print(json.dumps({"result": "failed", "failure_phase": stage, "evidence": evidence}, sort_keys=True))
        return 1
    finally:
        if phone is not None:
            phone.close()
        for process in (origin, native):
            if process is not None and process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=2)
        if registry is not None:
            registry.close()


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--agi":
        raise SystemExit(agi(sys.argv[2]))
    raise SystemExit(main())
