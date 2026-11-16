#!/usr/bin/env python3
"""Actual Asterisk Offline proof in a network-none container, with a loopback synthetic registrar only.

No provider, Firebase, deployment or phone data is used. The fixture resolver intentionally maps a loopback
registrar to a synthetic public ACL result; production validation is unchanged. Never print native/SIP bodies.
"""

import json
import os
from pathlib import Path
import re
import socket
import subprocess
import sys
import threading
import time

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from config_worker import AsteriskControl, ConfigurationWorker
from entrypoint import configuration
from registry import Registry
from renderer import write_generation
from tests.integration_asterisk import SipPhone, fixture_certificates
from validation import ProviderValidator


class Registrar:
    def __init__(self):
        self.socket = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        self.socket.bind(("127.0.0.1", 5060))
        self.socket.settimeout(0.2)
        self.stop = threading.Event()
        self.registered = threading.Event()
        self.zero_expiry_ack = threading.Event()
        self.positive_count = 0
        self.thread = threading.Thread(target=self.run, daemon=True)
        self.thread.start()

    def run(self):
        while not self.stop.is_set():
            try:
                raw, peer = self.socket.recvfrom(65536)
            except socket.timeout:
                continue
            except OSError:
                return
            text = raw.decode("utf-8", "replace")
            if not text.startswith("REGISTER "):
                continue
            headers = {}
            for line in text.split("\r\n")[1:]:
                if ":" in line:
                    name, value = line.split(":", 1)
                    headers[name.lower()] = value.strip()
            try:
                expiry = int(headers["expires"])
                response = "\r\n".join([
                    "SIP/2.0 200 OK", "Via: " + headers["via"], "From: " + headers["from"],
                    "To: " + headers["to"] + ";tag=synthetic-registrar", "Call-ID: " + headers["call-id"],
                    "CSeq: " + headers["cseq"], "Contact: " + headers["contact"],
                    "Expires: " + str(expiry), "Content-Length: 0", "", "",
                ]).encode()
            except (ValueError, KeyError):
                continue
            self.socket.sendto(response, peer)
            if expiry == 0:
                self.zero_expiry_ack.set()
            else:
                self.positive_count += 1
                self.registered.set()

    def close(self):
        self.stop.set()
        self.socket.close()
        self.thread.join(1)


def main():
    os.umask(0o077)
    root = Path("/run/dringg")
    fixture = root / "fixture-offline"
    fixture.mkdir(mode=0o700)
    registry, native, registrar, phone = None, None, None, None
    stage = "bootstrap"
    evidence = {}
    def require(value):
        if not value:
            raise RuntimeError("fixture condition failed")
    def wait(predicate, action=lambda: None):
        deadline = time.monotonic() + 15
        while not predicate():
            require(native.poll() is None and time.monotonic() < deadline)
            action()
            time.sleep(0.05)
    try:
        require(os.getuid() == 100)
        for directory in ("lib", "spool", "asterisk", "log"):
            (root / directory).mkdir(mode=0o700)
        ca, certificate, private_key = fixture_certificates(fixture)
        registrar = Registrar()
        registry = Registry(str(fixture / "registry.sqlite"), os.urandom(32), sip_host="localhost",
                            validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
        enrolled = registry.enroll(registry.create_invite())
        principal = registry.authenticate(enrolled["bearer"])
        account = registry.create_account(principal, {"provider": {
            "host": "127.0.0.1", "username": "synthetic-user", "password": "synthetic-provider-only"}})
        configuration(root / "etc", "8.8.8.8", str(certificate), str(private_key))
        write_generation(registry.render_snapshot(), root / "generated")
        log = fixture / "native.log"
        with log.open("w") as output:
            native = subprocess.Popen(["asterisk", "-f", "-C", str(root / "etc/asterisk.conf")],
                                      stdout=output, stderr=subprocess.STDOUT)
        control = AsteriskControl()
        stage = "native_ready"
        def ready():
            try:
                control.command("pjsip show registrations")
                rows = control.command("pjsip show endpoints")
                ids = set(re.findall(r"(?m)^\s*Endpoint:\s+((?:dgp|dgt)_[0-9a-f]{32})(?:/|\s|$)", rows))
                evidence["native_endpoint_count"] = len(ids)
                evidence["expected_phone_present"] = account["gateway"]["username"] in ids
                evidence["expected_trunk_present"] = "dgt_" + account["id"][4:] in ids
                control.verify_endpoints(registry.render_snapshot())
                evidence.pop("ready_failure_type", None)
                evidence.pop("ready_failure_reason", None)
                return True
            except Exception as error:
                evidence["ready_failure_type"] = type(error).__name__
                evidence["ready_failure_reason"] = str(error) if str(error) in {
                    "Asterisk configuration is not ready", "Asterisk control unavailable"} else "unclassified"
                return False
        wait(ready)
        stage = "phone_tls_register"
        def phone_ready():
            nonlocal phone
            try:
                phone = SipPhone(ca, account["gateway"]["username"], account["gateway"]["password"])
                phone.register()
                return True
            except Exception:
                if phone is not None:
                    phone.close()
                    phone = None
                return False
        wait(phone_ready)
        registry.register_token(principal, "SyntheticOfflineFCM:NeverSent")
        worker = ConfigurationWorker(registry, root / "generated", control)
        worker.applied = registry.render_snapshot()["generation"]
        stage = "actual_register_200"
        wait(lambda: registry.account_status(principal, account["id"])["provider_status"] == "registered", worker.apply_once)
        require(registrar.registered.is_set())
        evidence["synthetic_provider_register_200_observed"] = True
        stage = "pause_and_unregister"
        registry.set_account_enabled(principal, account["id"], False)
        require(registry.account_status(principal, account["id"])["provider_status"] == "pending")
        require(not registry.account_call_enabled(account["id"]))
        require(registry.push_targets(account["id"]) == [])
        wait(lambda: registry.account_status(principal, account["id"])["provider_status"] == "disabled", worker.apply_once)
        require(registrar.zero_expiry_ack.is_set())
        require(not any(key[0] == account["id"] for key in control.registrations()))
        control.verify_endpoints(registry.render_snapshot())
        evidence["native_expires_zero_and_synthetic_200_ack"] = True
        evidence["disabled_after_native_registration_object_removal"] = True
        evidence["paused_gateway_rejects_new_call_and_push_targets"] = True
        stage = "retained_phone_credentials"
        phone.register()
        require(registry.get_account(principal, account["id"])["gateway"] == account["gateway"])
        evidence["phone_identity_and_tls_connection_retained"] = True
        stage = "resume"
        before = registrar.positive_count
        registry.set_account_enabled(principal, account["id"], True)
        wait(lambda: registry.account_status(principal, account["id"])["provider_status"] == "registered", worker.apply_once)
        require(registrar.positive_count > before)
        evidence["explicit_resume_registers_new_revision"] = True
        require("synthetic-provider-only" not in log.read_text(errors="replace"))
        evidence["provider_password_absent_from_native_log"] = True
        print(json.dumps({"result": "passed", "evidence": evidence,
                          "not_verified": ["real PBX deregistration", "FCM delivery", "media", "deployment"]}, sort_keys=True))
        return 0
    except Exception:
        if native is not None:
            evidence["native_exit_code"] = native.poll()
        if "log" in locals() and log.exists():
            lines = log.read_text(errors="replace")
            evidence["native_error_modules"] = sorted(set(re.findall(r"(?:Error loading module|Unable to load module) ['\"]?([a-zA-Z0-9_]+\.so)", lines)))
            evidence["native_error_categories"] = {word: lines.lower().count(word) for word in
                                                    ("permission denied", "could not create", "could not load", "error parsing", "unable to load", "failed")}
        print(json.dumps({"result": "failed", "stage": stage, "evidence": evidence}, sort_keys=True))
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
                native.wait(5)
        if registrar is not None:
            registrar.close()
        if registry is not None:
            registry.close()


if __name__ == "__main__":
    raise SystemExit(main())
