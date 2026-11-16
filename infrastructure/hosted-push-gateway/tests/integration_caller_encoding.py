#!/usr/bin/env python3
"""Network-none Asterisk20 caller-byte regression. No live provider/Firebase/phone data or media devices.

Only the fixture's generated trunk ACL is changed to loopback. Production IncomingCallWorker/AgiChannel, generated
phone TLS endpoint and Asterisk caller-ID path remain real. Raw AGI/SIP bytes stay in memory; emit booleans only.
"""

import json
import os
from pathlib import Path
import queue
import re
import signal
import socket
import subprocess
import sys
import threading
import time
from uuid import uuid4

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from call_worker import ACCOUNT_ID, AgiChannel, IncomingCallWorker
from config_worker import AsteriskControl, ConfigurationWorker
from crypto import create_private_file, load_key
from entrypoint import configuration
from push_sender import DeliveryStatus, SendResult
from registry import Registry
from renderer import write_generation as production_write
from tests.integration_asterisk import fixture_certificates
from tests.integration_cancel import RingingPhone
from validation import ProviderValidator
import config_worker

ROOT = Path("/run/dringg")
FIXTURE = ROOT / "fixture"


def require(value):
    if not value:
        raise RuntimeError("Synthetic caller encoding condition failed")


def agi(account):
    require(ACCOUNT_ID.fullmatch(account) is not None)
    case = json.loads((FIXTURE / "case.json").read_text())
    class Probe(AgiChannel):
        def __init__(self):
            super().__init__()
            self.raw_name = b""
            self.raw_from = None
            self.sets = 0
        def _read_line_bytes(self, timeout=5):
            line = super()._read_line_bytes(timeout)
            if line.startswith(b"agi_calleridname: "):
                self.raw_name = line[len(b"agi_calleridname: "):]
            return line
        def _command_bytes(self, command, **options):
            result = super()._command_bytes(command, **options)
            if command == 'GET FULL VARIABLE "${PJSIP_HEADER(read,From)}"':
                self.raw_from = result[1]
            if command.startswith('SET VARIABLE "CALLERID(name)" '):
                self.sets += 1
            return result
    class Sender:
        def send(self, *arguments):
            return SendResult(DeliveryStatus.ACCEPTED)
    channel = Probe()
    signal.signal(signal.SIGHUP, channel.caller_hung_up)
    registry = None
    evidence = {"completed": False}
    try:
        environment = channel.environment()
        before_number = channel._command_bytes('GET FULL VARIABLE "${CALLERID(num)}"')[1]
        before_pres = channel._command_bytes('GET FULL VARIABLE "${CALLERID(pres)}"')[1]
        before = environment["agi_calleridname"]
        if case["repair"]:
            channel.recover_caller_name(environment)
        if channel.raw_from is None:
            channel._command_bytes('GET FULL VARIABLE "${PJSIP_HEADER(read,From)}"')
        after_number = channel._command_bytes('GET FULL VARIABLE "${CALLERID(num)}"')[1]
        after_pres = channel._command_bytes('GET FULL VARIABLE "${CALLERID(pres)}"')[1]
        try:
            channel.raw_from.decode("utf-8", "strict")
            raw_valid = True
        except UnicodeDecodeError:
            raw_valid = False
        evidence = {
            "case": case["name"],
            "raw_agi_name_contains_replacement_utf8": b"\xef\xbf\xbd" in channel.raw_name,
            "raw_from_header_valid_utf8": raw_valid,
            "raw_from_legacy_e8_preserved": b"\xe8" in channel.raw_from,
            "raw_from_contains_case_display": bytes.fromhex(case["display_hex"]) in channel.raw_from,
            "agi_name_before_contains_replacement": "\ufffd" in before,
            "name_after_matches_expected": environment["agi_calleridname"] == case["expected"],
            "fixed_name_sets": channel.sets,
            "number_and_presentation_unchanged": before_number == after_number and before_pres == after_pres,
        }
        registry = Registry(str(FIXTURE / "registry.sqlite"), load_key(str(FIXTURE / "storage.key")), sip_host="localhost")
        outcome = IncomingCallWorker(registry, Sender(), channel).run(account, environment["agi_calleridname"], environment["agi_callerid"])
        stored = registry.get_call(outcome.call_token)
        evidence.update(completed=True, worker_cancelled=outcome.state == "cancelled",
                        stored_name_matches_expected=stored["caller_name"] == case["expected"])
        return 0
    finally:
        create_private_file(str(FIXTURE / "agi-result.json"), json.dumps(evidence).encode())
        if registry is not None:
            registry.close()


class RawPhone(RingingPhone):
    raw_from = None
    def message(self):
        # RingingPhone's ordinary parser uses replacement for protocol strings. Capture original bytes first.
        while b"\r\n\r\n" not in self.buffer:
            data = self.socket.recv(8192)
            require(bool(data));self.buffer.extend(data)
        if bytes(self.buffer).startswith(b"INVITE "):
            match = re.search(br"(?im)^From:\s*([^\r\n]*)", bytes(self.buffer))
            require(match is not None)
            self.raw_from = match[1]
        return super().message()


class Provider:
    def __init__(self):
        self.socket = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        self.socket.bind(("127.0.0.1", 5060));self.socket.settimeout(0.1)
        self.stopped = threading.Event();self.registered = threading.Event()
        self.responses = queue.Queue();self.peer = None;self.target = None
        self.last_status = None
        self.thread = threading.Thread(target=self.serve, daemon=True);self.thread.start()

    def serve(self):
        while not self.stopped.is_set():
            try:
                raw, peer = self.socket.recvfrom(65536)
                if raw.startswith(b"SIP/2.0 "):
                    self.responses.put(raw);continue
                head = raw.split(b"\r\n\r\n", 1)[0]
                fields = {}
                for line in head.split(b"\r\n")[1:]:
                    name, separator, value = line.partition(b":")
                    if separator:fields[name.lower()] = value.strip()
                if raw.startswith(b"REGISTER "):
                    self.peer = peer
                    self.target = re.search(br"<([^>]+)>", fields[b"contact"])[1]
                    if b";tag=" not in fields[b"to"]:
                        fields[b"to"] += b";tag=synthetic-registrar"
                    response = b"SIP/2.0 200 OK\r\n" + b"".join(name + b": " + fields[name.lower()] + b"\r\n" for name in (b"Via", b"From", b"To", b"Call-ID", b"CSeq"))
                    response += b"Contact: " + fields[b"contact"] + b"\r\nExpires: 300\r\nContent-Length: 0\r\n\r\n"
                    self.socket.sendto(response, peer);self.registered.set()
            except socket.timeout:continue
            except OSError:return

    def incoming(self, display):
        require(self.registered.is_set())
        call_id, branch = uuid4().hex, b"z9hG4bK" + uuid4().hex.encode()
        from_value = b'"' + display + b'" <sip:12345@provider.example.test>;tag=synthetic'
        to = b"<" + self.target + b">"
        body = b"v=0\r\no=fixture 1 1 IN IP4 127.0.0.1\r\ns=fixture\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio 24002 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\na=sendrecv\r\n"
        def send(method, to_header=to):
            payload = body if method == b"INVITE" else b""
            raw = method + b" " + self.target + b" SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1:5060;branch=" + branch + b";rport\r\n"
            raw += b"From: " + from_value + b"\r\nTo: " + to_header + b"\r\nCall-ID: " + call_id.encode() + b"\r\nCSeq: 1 " + method + b"\r\nMax-Forwards: 70\r\nContact: <sip:12345@127.0.0.1:5060>\r\n"
            if payload:raw += b"Content-Type: application/sdp\r\n"
            self.socket.sendto(raw + b"Content-Length: " + str(len(payload)).encode() + b"\r\n\r\n" + payload, self.peer)
        send(b"INVITE")
        return call_id.encode(), send

    def wait_status(self, call_id, expected):
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            raw = self.responses.get(timeout=max(0.1, deadline-time.monotonic()))
            if b"Call-ID: " + call_id + b"\r\n" not in raw:continue
            status = int(raw.split(b" ", 2)[1])
            self.last_status = status
            if status == expected:return raw
            if expected == 487 and status == 200 and re.search(br"(?im)^CSeq:\s*1 CANCEL\r?$", raw):continue
            require(status < 200)
        raise RuntimeError("Synthetic SIP response unavailable")

    def close(self):
        self.stopped.set();self.socket.close();self.thread.join(1)


def main():
    os.umask(0o077)
    registry = native = provider = phone = None
    stage = "bootstrap";evidence = {};startup = {}
    try:
        require(os.getuid()==100)
        for name in ("fixture","lib","spool","asterisk","log"):(ROOT/name).mkdir(mode=0o700)
        key=os.urandom(32);create_private_file(str(FIXTURE/"storage.key"),key)
        ca,cert,private_key=fixture_certificates(FIXTURE)
        provider=Provider()
        registry=Registry(str(FIXTURE/"registry.sqlite"),key,sip_host="localhost",validator=ProviderValidator(resolver=lambda host,port:["8.8.8.8"]))
        principal=registry.authenticate(registry.enroll(registry.create_invite())["bearer"])
        account=registry.create_account(principal,{"provider":{"host":"127.0.0.1","username":"fixture","password":"synthetic-only"}})
        registry.register_token(principal,"Synthetic_Encoding:TokenNeverSent")
        configuration(ROOT/"etc","8.8.8.8",str(cert),str(private_key))
        def write(snapshot,directory,**options):
            # Private fixture only: allow a loopback provider; production validator/renderer stay unchanged.
            callback=options.pop("reload_callback",None)
            result=production_write(snapshot,directory,**options)
            path=ROOT/"generated/current/pjsip.conf";text=path.read_text();require(text.count("permit=8.8.8.8/32")==1)
            path.write_text(text.replace("permit=8.8.8.8/32","permit=127.0.0.1/32"))
            path=ROOT/"generated/current/extensions.conf";text=path.read_text()
            original="AGI(/opt/dringg/hosted/call_worker.py,"+account["id"]+")"
            adapter="AGI(/opt/dringg/venv/bin/python3,/opt/dringg/hosted/tests/integration_caller_encoding.py,--agi,"+account["id"]+")"
            require(text.count(original)==1);path.write_text(text.replace(original,adapter))
            if callback:callback()
            return result
        config_worker.write_generation=write
        snapshot=registry.render_snapshot();write(snapshot,ROOT/"generated")
        native=subprocess.Popen(["asterisk","-f","-C",str(ROOT/"etc/asterisk.conf")],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
        control=AsteriskControl()
        def wait(predicate,action=lambda:None,seconds=15):
            deadline=time.monotonic()+seconds
            while not predicate():
                require(native.poll() is None and time.monotonic()<deadline);action();time.sleep(0.25)
        def ready():
            try:control.verify_endpoints(snapshot);control.registrations();return True
            except Exception:return False
        stage="native_ready";started=time.monotonic();wait(ready,seconds=45)
        startup={"ready_seconds":round(time.monotonic()-started,3),"wait_budget_seconds":45,
                 "poll_seconds":0.25,"process_alive":native.poll() is None}
        phone=RawPhone(ca,account["gateway"]["username"],account["gateway"]["password"]);phone.register();phone.serve()
        worker=ConfigurationWorker(registry,ROOT/"generated",control);worker.applied=snapshot["generation"]
        stage="provider_register";wait(lambda:registry.account_status(principal,account["id"])["provider_status"]=="registered",worker.apply_once)
        cases=[("before_fix_latin1",b"Eug\xe8ne","Eugène",False),
               ("fixed_latin1",b"Eug\xe8ne","Eugène",True),
               ("valid_utf8","Eugène".encode(),"Eugène",True),
               ("cp1252_quotes",b"Eug\xe8ne \x93mobile\x94","Eugène “mobile”",True)]
        for name,display,expected,repair in cases:
            stage=name;phone.raw_from=None;phone.invite=None;phone.invite_seen.clear();phone.cancel_seen.clear();phone.ack_seen.clear();phone.metadata={}
            result_path=FIXTURE/"agi-result.json";result_path.unlink(missing_ok=True)
            (FIXTURE/"case.json").write_text(json.dumps({"name":name,"expected":expected,"repair":repair,"display_hex":display.hex()}))
            call_id,send=provider.incoming(display)
            stage=name+":caller_180"
            provider.wait_status(call_id,180)
            stage=name+":phone_invite"
            require(phone.invite_seen.wait(5) and not phone.failure.is_set() and phone.raw_from is not None)
            wire=phone.raw_from
            stage=name+":caller_cancel"
            send(b"CANCEL");response=provider.wait_status(call_id,487)
            to=re.search(br"(?im)^To:\s*([^\r\n]*)",response)[1];send(b"ACK",to)
            require(phone.cancel_seen.wait(5) and phone.ack_seen.wait(5))
            stage=name+":agi_result"
            wait(result_path.is_file,seconds=5)
            case=json.loads(result_path.read_text())
            require(case["case"]==name)
            case.update(phone_from_has_expected_utf8=expected.encode() in wire,phone_from_has_replacement_utf8=b"\xef\xbf\xbd" in wire)
            require(case["completed"] and case["worker_cancelled"] and case["number_and_presentation_unchanged"]
                    and case["raw_from_contains_case_display"])
            require(case["raw_from_header_valid_utf8"] == (name=="valid_utf8")
                    and case["raw_from_legacy_e8_preserved"] == (name!="valid_utf8"))
            if not repair:
                require(case["raw_agi_name_contains_replacement_utf8"] and case["raw_from_legacy_e8_preserved"]
                        and not case["raw_from_header_valid_utf8"] and case["phone_from_has_replacement_utf8"]
                        and not case["phone_from_has_expected_utf8"] and case["fixed_name_sets"]==0)
            else:
                require(case["name_after_matches_expected"] and case["stored_name_matches_expected"]
                        and case["phone_from_has_expected_utf8"] and not case["phone_from_has_replacement_utf8"])
                require(case["fixed_name_sets"]==(0 if name=="valid_utf8" else 1))
            evidence[name]=case
            def clear():
                value=subprocess.run(["asterisk","-C",str(ROOT/"etc/asterisk.conf"),"-rx","core show channels count"],capture_output=True,text=True,timeout=5,check=False)
                return value.returncode==0 and re.search(r"(?m)^0 active channels?",value.stdout) is not None
            stage=name+":channels_cleared";wait(clear,seconds=5)
            case["native_channels_cleared"]=True
        print(json.dumps({"result":"passed","evidence":evidence,"native_startup":startup,"external_provider_used":False,"real_firebase_used":False,"not_verified":["real provider call","Android UI","answered media"]},sort_keys=True));return 0
    except Exception:
        if provider is not None:evidence["last_synthetic_provider_status"]=provider.last_status
        if phone is not None:evidence["synthetic_phone_failed"]=phone.failure.is_set()
        path=FIXTURE/"agi-result.json"
        if path.is_file():
            try:evidence["last_agi_result"]=json.loads(path.read_text())
            except Exception:pass
        print(json.dumps({"result":"failed","failure_phase":stage,"evidence":evidence},sort_keys=True));return 1
    finally:
        if phone is not None:phone.close()
        if native is not None:
            native.terminate()
            try:native.wait(5)
            except subprocess.TimeoutExpired:native.kill();native.wait(2)
        if provider is not None:provider.close()
        if registry is not None:registry.close()


if __name__=="__main__":
    raise SystemExit(agi(sys.argv[2]) if len(sys.argv)==3 and sys.argv[1]=="--agi" else main())
