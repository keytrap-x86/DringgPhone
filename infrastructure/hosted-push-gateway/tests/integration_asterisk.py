#!/usr/bin/env python3
"""Isolated actual-Asterisk fixture; run in the test image with --network none.

Creates only ephemeral /run/dringg fixtures. No Firebase/service-account credentials,
external providers, microphone/media, deployment, or distribution signing are used.
The only emitted native diagnostic lines are redacted synthetic-fixture errors.
"""

from __future__ import annotations

from datetime import datetime, timedelta, timezone
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import socket
import ssl
import subprocess
import sys
import threading
import time
from uuid import uuid4

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from config_worker import AsteriskControl, ConfigurationWorker
from crypto import create_private_file
from entrypoint import configuration
from registry import Registry
from renderer import write_generation
from validation import ProviderValidator


class FixtureFailure(RuntimeError):
    pass


def require(value: bool, stage: str) -> None:
    if not value:
        raise FixtureFailure(stage)


def fixture_certificates(directory: Path) -> tuple[Path, Path, Path]:
    from cryptography import x509
    from cryptography.hazmat.primitives import hashes, serialization
    from cryptography.hazmat.primitives.asymmetric import rsa
    from cryptography.x509.oid import NameOID

    now = datetime.now(timezone.utc)
    ca_key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    ca_name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "Ephemeral Dringg integration CA")])
    ca = (x509.CertificateBuilder().subject_name(ca_name).issuer_name(ca_name).public_key(ca_key.public_key())
          .serial_number(x509.random_serial_number()).not_valid_before(now - timedelta(minutes=1))
          .not_valid_after(now + timedelta(days=1)).add_extension(x509.BasicConstraints(ca=True, path_length=0), critical=True)
          .sign(ca_key, hashes.SHA256()))
    key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
    name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "localhost")])
    certificate = (x509.CertificateBuilder().subject_name(name).issuer_name(ca_name).public_key(key.public_key())
                   .serial_number(x509.random_serial_number()).not_valid_before(now - timedelta(minutes=1))
                   .not_valid_after(now + timedelta(days=1))
                   .add_extension(x509.SubjectAlternativeName([x509.DNSName("localhost"), x509.IPAddress(ipaddress.ip_address("127.0.0.1"))]), critical=False)
                   .add_extension(x509.BasicConstraints(ca=False, path_length=None), critical=True)
                   .sign(ca_key, hashes.SHA256()))
    ca_file, certificate_file, key_file = directory / "ca.crt", directory / "server.crt", directory / "server.key"
    create_private_file(str(ca_file), ca.public_bytes(serialization.Encoding.PEM))
    create_private_file(str(certificate_file), certificate.public_bytes(serialization.Encoding.PEM))
    create_private_file(str(key_file), key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()))
    return ca_file, certificate_file, key_file


class SipPhone:
    def __init__(self, ca: Path, username: str, password: str, device_token="Synthetic_FCM.Token:Case-Sensitive"):
        context = ssl.create_default_context(cafile=str(ca))
        context.minimum_version = ssl.TLSVersion.TLSv1_2
        self.socket = context.wrap_socket(socket.create_connection(("127.0.0.1", 5061), timeout=5), server_hostname="localhost")
        self.socket.settimeout(5)
        self.username, self.password = username, password
        self.device_token = device_token
        self.buffer = bytearray()
        self.sequence = 0
        self._stop = threading.Event()
        self._reader = None

    def close(self):
        self.pause_options()
        self.socket.close()

    def start_options(self):
        self._stop.clear()
        self.socket.settimeout(0.2)
        def serve():
            while not self._stop.is_set():
                try:
                    self._response()
                except socket.timeout:
                    continue
                except Exception:
                    break
        self._reader = threading.Thread(target=serve, daemon=True)
        self._reader.start()

    def pause_options(self):
        self._stop.set()
        if self._reader is not None:
            self._reader.join(timeout=1)
            self._reader = None
        self.socket.settimeout(5)

    def _response(self) -> tuple[int, dict[str, str]]:
        while True:
            while b"\r\n\r\n" not in self.buffer:
                data = self.socket.recv(8192)
                require(bool(data), "TLS peer disconnected")
                self.buffer.extend(data)
                require(len(self.buffer) < 32768, "SIP response bound")
            head, _, remainder = self.buffer.partition(b"\r\n\r\n")
            lines = head.decode("utf-8", errors="replace").split("\r\n")
            headers = {}
            for line in lines[1:]:
                key, separator, value = line.partition(":")
                if separator:
                    headers[key.lower()] = value.strip()
            length = int(headers.get("content-length", "0"))
            require(0 <= length <= 16384, "SIP response body bound")
            while len(remainder) < length:
                data = self.socket.recv(8192)
                require(bool(data), "TLS body disconnected")
                remainder += data
            self.buffer = bytearray(remainder[length:])
            if lines[0].startswith("SIP/2.0 "):
                status = int(lines[0].split()[1])
                if status < 200:
                    continue
                return status, headers
            # Answer local qualify OPTIONS while waiting for a REGISTER response.
            require(lines[0].startswith("OPTIONS "), "Unexpected local SIP request")
            if ";tag=" not in headers.get("to", ""):
                headers["to"] += ";tag=fixture-phone"
            response = "SIP/2.0 200 OK\r\n" + "".join(
                f"{name}: {headers[name.lower()]}\r\n" for name in ("Via", "From", "To", "Call-ID", "CSeq")
            ) + "Content-Length: 0\r\n\r\n"
            self.socket.sendall(response.encode())

    def _register(self, call_id: str, authorization: str | None = None, *, expires=300):
        self.sequence += 1
        port = self.socket.getsockname()[1]
        message = (
            "REGISTER sip:localhost:5061 SIP/2.0\r\n"
            f"Via: SIP/2.0/TLS 127.0.0.1:{port};branch=z9hG4bK{uuid4().hex};rport\r\n"
            f"From: <sip:{self.username}@localhost>;tag={call_id[:12]}\r\n"
            f"To: <sip:{self.username}@localhost>\r\n"
            f"Call-ID: {call_id}@localhost\r\nCSeq: {self.sequence} REGISTER\r\nMax-Forwards: 70\r\n"
            f"Contact: <sip:{self.username}@127.0.0.1:{port};transport=TLS;pn-provider=fcm;pn-param=fixture;pn-prid={self.device_token}>\r\n"
            f"Expires: {expires}\r\n"
        )
        if authorization:
            message += "Authorization: " + authorization + "\r\n"
        self.socket.sendall((message + "Content-Length: 0\r\n\r\n").encode())
        return self._response()

    def register(self) -> None:
        call_id = uuid4().hex
        status, headers = self._register(call_id)
        require(status == 401, "REGISTER must challenge")
        challenge = headers.get("www-authenticate", "")
        fields = {match[1].lower(): match[2] if match[2] is not None else match[3] for match in re.finditer(r'(\w+)=(?:"([^"]*)"|([^,\s]+))', challenge)}
        require("realm" in fields and "nonce" in fields, "Digest challenge fields")
        algorithm = fields.get("algorithm", "MD5").upper()
        require(algorithm in ("MD5", "SHA-256"), "Digest algorithm supported by fixture")
        digest = hashlib.md5 if algorithm == "MD5" else hashlib.sha256
        hexdigest = lambda value: digest(value.encode()).hexdigest()
        ha1 = hexdigest(f"{self.username}:{fields['realm']}:{self.password}")
        uri = "sip:localhost:5061"
        ha2 = hexdigest("REGISTER:" + uri)
        cnonce, nc = uuid4().hex, "00000001"
        qop = fields.get("qop")
        if qop:
            require("auth" in qop.split(","), "Digest qop supported by fixture")
            response = hexdigest(f"{ha1}:{fields['nonce']}:{nc}:{cnonce}:auth:{ha2}")
        else:
            response = hexdigest(f"{ha1}:{fields['nonce']}:{ha2}")
        authorization = f'Digest username="{self.username}", realm="{fields["realm"]}", nonce="{fields["nonce"]}", uri="{uri}", response="{response}", algorithm={algorithm}'
        if qop:
            authorization += f', qop=auth, nc={nc}, cnonce="{cnonce}"'
        if "opaque" in fields:
            authorization += f', opaque="{fields["opaque"]}"'
        status, headers = self._register(call_id, authorization)
        require(status == 200, "Authenticated REGISTER must return 200")
        require(self.device_token in headers.get("contact", ""), "Opaque FCM Contact token survives REGISTER")


def agi_probe(endpoint: str) -> int:
    """Called only by the fixture's temporary Local channel; emits AGI protocol, not diagnostics."""
    from call_worker import AgiChannel, ENDPOINT_ID
    if not ENDPOINT_ID.fullmatch(endpoint):
        return 2
    channel = AgiChannel()
    channel.environment()
    outcome = {}
    try:
        contacts = channel.tls_contacts([endpoint], timeout=5)
        outcome["agi_get_full_variable_reads_tls_contact"] = len(contacts) == 1 and contacts[0].endpoint == endpoint
        generated = Path("/run/dringg/generated/current/extensions.conf").read_text()
        pattern = re.search(r"FILTER\(([^,]+),\$\{EXTEN\}\)", generated)
        require(pattern is not None, "Generated destination filter exists")
        allowed = pattern[1]
        candidate = "test-user_ABC.123~+*#"
        _, filtered = channel._command("GET FULL VARIABLE " + channel._quote("${FILTER(" + allowed + "," + candidate + ")}"))
        outcome["native_filter_preserves_allowed_hyphen_destination"] = filtered == candidate
        _, unsafe = channel._command("GET FULL VARIABLE " + channel._quote("${FILTER(" + allowed + ",unsafe@destination)}"))
        outcome["native_filter_removes_disallowed_destination_character"] = unsafe == "unsafedestination"
    except Exception:
        outcome["probe_failed"] = True
    create_private_file("/run/dringg/fixture/agi-probe.json", json.dumps(outcome).encode())
    return 0


def main() -> int:
    os.umask(0o077)
    root = Path("/run/dringg")
    fixture = root / "fixture"
    fixture.mkdir(mode=0o700)
    native_log = fixture / "asterisk.log"
    registry, process, restart_request, phones = None, None, None, []
    device_tokens = ["Synthetic_FCM.Token:Case-Sensitive", "Another_Synthetic_FCM:Token"]
    sensitive = list(device_tokens)
    provider_passwords = []
    password_cases = []
    stage = "fixture bootstrap"
    evidence = {}
    try:
        require(os.getuid() == 100, "Unprivileged Asterisk UID required")
        for name in ("lib", "spool", "asterisk", "log"):
            (root / name).mkdir(mode=0o700)
        ca, certificate, private_key = fixture_certificates(fixture)
        registry = Registry(str(fixture / "registry.sqlite"), os.urandom(32), sip_host="localhost",
                            validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
        accounts = []
        credential_cases = [
            ("semicolon_backslash_internal_space", "synthetic;with\\delimiters and spaces"),
            ("ordinary", "another-synthetic-provider-password"),
            ("literal_backslash", "only\\literal-backslash"),
            ("semicolon_after_backslash", "semi\\;after-backslash"),
            ("double_quote", 'double"quote'),
            ("single_quote", "single'quote"),
            ("trailing_backslash", "ending-backslash\\"),
            ("leading_trailing_space", " leading-and-trailing "),
        ]
        evidence["provider_password_cases"] = {}
        for case, password in credential_cases:
            enrollment = registry.enroll(registry.create_invite())
            principal = registry.authenticate(enrollment["bearer"])
            try:
                provider = {"host": "provider.invalid", "username": "shared-user", "password": password}
                if case == "semicolon_backslash_internal_space":
                    provider["outbound_proxy"] = {"host": "proxy.invalid", "port": 5060, "transport": "udp"}
                account = registry.create_account(principal, {"provider": provider})
            except Exception:
                if case != "leading_trailing_space":
                    raise
                evidence["provider_password_cases"][case] = "rejected_before_render"
                continue
            accounts.append((principal, account))
            provider_passwords.append(password)
            password_cases.append(case)
            sensitive.extend((password, enrollment["bearer"], account["gateway"]["password"]))
        configuration(root / "etc", "8.8.8.8", str(certificate), str(private_key))
        write_generation(registry.render_snapshot(), root / "generated")
        with native_log.open("w") as output:
            process = subprocess.Popen(["asterisk", "-f", "-C", str(root / "etc/asterisk.conf")], stdout=output, stderr=subprocess.STDOUT)
        control_diagnostics = []
        def tracked_run(arguments, **options):
            result = subprocess.run(arguments, **options)
            native = result.stdout or ""
            if arguments[-1] != "core show uptime":
                diagnostic = {
                    "command": arguments[-1], "returncode": result.returncode,
                    "unknown_command": "no such command" in native.lower(),
                    "connect_failed": "unable to connect" in native.lower(),
                    "reload_error": "error reloading" in native.lower(),
                    "unsupported_reload": "does not support reload" in native.lower(),
                    "unsupported_modules": re.findall(r"Module '([a-z0-9_]+\.so)' does not support reload", native),
                }
                if not any(entry == diagnostic for entry in control_diagnostics):
                    control_diagnostics.append(diagnostic)
                if arguments[-1] == "pjsip show contacts":
                    rows = []
                    for line in native.splitlines():
                        if "Contact:" not in line or "dgp_" not in line:
                            continue
                        line = re.sub(r"dgp_[0-9a-f]{32}", "dgp_<fixture>", line)
                        line = re.sub(r"pn-prid=[^;> ]+", "pn-prid=<redacted>", line)
                        rows.append(line[:300])
                    evidence["sanitized_fixture_contact_row_shape"] = rows[:2]
            return result
        control = AsteriskControl(run=tracked_run)
        evidence["control_diagnostics"] = control_diagnostics
        deadline = time.monotonic() + 15
        stage = "Asterisk startup"
        while True:
            try:
                control.command("core show uptime")
                break
            except Exception:
                require(process.poll() is None and time.monotonic() < deadline, "Asterisk startup")
                time.sleep(0.1)

        def cli(command: str) -> str:
            result = subprocess.run(["asterisk", "-C", str(root / "etc/asterisk.conf"), "-rx", command], capture_output=True, text=True, timeout=5)
            require(result.returncode == 0, "Private fixture CLI")
            return result.stdout

        stage = "Asterisk endpoint and registration parsing"
        # The CLI socket exists before the module loader has finished registering PJSIP commands.
        while True:
            endpoints = cli("pjsip show endpoints")
            registrations = cli("pjsip show registrations")
            evidence["parsed_tenant_trunk_count"] = sum("dgt_" + account["id"][4:] in endpoints for _, account in accounts)
            evidence["parsed_device_endpoint_count"] = sum(account["gateway"]["username"] in endpoints for _, account in accounts)
            evidence["parsed_registration_count"] = sum("dgr_" + account["id"][4:] + "_r1" in registrations for _, account in accounts)
            if (all(evidence[key] == len(accounts) for key in ("parsed_tenant_trunk_count", "parsed_device_endpoint_count"))
                    and "no such command" not in registrations.lower()):
                break
            require(process.poll() is None and time.monotonic() < deadline, "Generated PJSIP objects available")
            time.sleep(0.1)
        control.verify_endpoints(registry.render_snapshot())
        evidence["native_endpoint_ack_parser_exact_nonempty_snapshot"] = True
        evidence["native_endpoint_ack_parser_expected_devices"] = len(accounts)
        evidence["native_endpoint_ack_parser_expected_trunks"] = len(accounts)
        for index, (_, account) in enumerate(accounts):
            suffix = account["id"][4:]
            require("dgt_" + suffix in endpoints, "Generated tenant trunk parsed")
            require(account["gateway"]["username"] in endpoints, "Generated device endpoint parsed")
            require("dgr_" + suffix + "_r1" not in registrations, "No upstream registration before device activation")
            auth = cli("pjsip show auth dga_" + suffix)
            field = re.search(r"(?m)^\s*password\s*:\s?(.*)$", auth)
            evidence["provider_auth_password_field_available"] = bool(field)
            evidence["provider_password_exact_value"] = bool(field is not None and field[1] == provider_passwords[index])
            evidence["provider_password_cases"][password_cases[index]] = evidence["provider_password_exact_value"]
            if field is not None and field[1] != provider_passwords[index]:
                evidence["password_equals_doubled_backslashes"] = field[1] == provider_passwords[index].replace("\\", "\\\\")
                evidence["password_equals_raw_escaped_config"] = field[1] == provider_passwords[index].replace("\\", "\\\\").replace(";", "\\;")
                evidence["password_differs_only_in_padding"] = field[1].strip() == provider_passwords[index]
                evidence["password_actual_length"] = len(field[1])
                evidence["password_expected_length"] = len(provider_passwords[index])
            require(field is not None and field[1] == provider_passwords[index], "Provider password delimiters preserve exact value")
        evidence["two_tenants_same_provider_distinct_objects"] = True
        evidence["provider_password_semicolon_backslash_internal_space_preserved"] = True
        evidence["upstream_registrations_gated_before_tls_phone"] = True
        endpoint_detail = cli("pjsip show endpoint dgt_" + accounts[0][1]["id"][4:])
        proxy_field = re.search(r"(?m)^\s*outbound_proxy\s*:\s?(.*)$", endpoint_detail)
        require(proxy_field is not None and proxy_field[1] == "sip:proxy.invalid:5060;transport=udp;lr", "Proxy transport and loose route survive configuration parsing")
        evidence["proxy_transport_and_loose_route_preserved"] = True
        require("[Synopsis]" in cli("core show application Dial"), "Dial application available")
        require("[Synopsis]" in cli("core show application AGI"), "AGI application available")
        require("Running" in cli("module show like res_pjsip_refer.so"), "SIP transfer module loaded")
        evidence["dial_agi_and_sip_transfer_modules_available"] = True

        stage = "TLS phone registration"
        for index, (_, account) in enumerate(accounts[:2]):
            phone = SipPhone(ca, account["gateway"]["username"], account["gateway"]["password"], device_tokens[index])
            phones.append(phone)
            phone.register()
            phone.start_options()
        evidence["two_tls_phone_register_challenge_200"] = True
        evidence["fcm_contact_token_case_preserved"] = True
        persisted_contacts = cli("database show registrar/contact")
        persisted = []
        for line in persisted_contacts.splitlines():
            match = re.match(r"\s*(/registrar/contact/dgp_[0-9a-f]{32};@[0-9a-f]{32})\s*:\s*(\{.*\})\s*$", line)
            if match:
                record = json.loads(match[2])
                persisted.append(record)
        evidence["astdb_full_contact_record_count"] = len(persisted)
        evidence["astdb_full_contact_tls_uri_available"] = bool(persisted) and all(";transport=tls" in record.get("uri", "").lower() for record in persisted)
        evidence["astdb_contact_field_names"] = sorted(persisted[0]) if persisted else []
        aor = cli("pjsip show aor " + accounts[0][1]["gateway"]["username"])
        ids = re.findall(r"dgp_[0-9a-f]{32}@@[0-9a-f]{32}", aor)
        evidence["detailed_aor_contact_identifier_available"] = bool(ids)
        if ids:
            detail = cli("pjsip show contact " + ids[0])
            uri = re.search(r"(?m)^\s*uri\s*:\s?(.*)$", detail)
            evidence["detailed_contact_full_tls_uri_available"] = bool(uri and ";transport=tls" in uri[1].lower())
        stage = "Observed TLS device activation and registration creation"
        worker = ConfigurationWorker(registry, root / "generated", control)
        worker.applied = registry.render_snapshot()["generation"]
        worker.apply_once()
        require(not any(account["activated"] for account in registry.render_snapshot()["accounts"]), "TLS without FCM registration does not activate trunks")
        evidence["tls_without_registered_fcm_token_keeps_trunk_inactive"] = True
        for index, (principal, _) in enumerate(accounts[:2]):
            registry.register_token(principal, device_tokens[index])
        deadline = time.monotonic() + 10
        while True:
            worker.apply_once()
            registrations = cli("pjsip show registrations")
            if all("dgr_" + account["id"][4:] + "_r1" in registrations for _, account in accounts[:2]):
                break
            require(time.monotonic() < deadline, "Observed TLS phones activate only their accounts")
            time.sleep(0.1)
        require(all("dgr_" + account["id"][4:] not in registrations for _, account in accounts[2:]), "Unregistered devices do not activate provider trunks")
        evidence["tls_contact_observation_activates_only_registered_devices"] = True
        registration_detail = cli("pjsip show registration dgr_" + accounts[0][1]["id"][4:] + "_r1")
        proxy_field = re.search(r"(?m)^\s*outbound_proxy\s*:\s?(.*)$", registration_detail)
        server_field = re.search(r"(?m)^\s*server_uri\s*:\s?(.*)$", registration_detail)
        require(proxy_field is not None and proxy_field[1] == "sip:proxy.invalid:5060;transport=udp;lr", "Registration proxy URI preserved")
        require(server_field is not None and server_field[1] == "sip:provider.invalid:5060;transport=udp", "Registration server transport parameter preserved")
        evidence["registration_server_proxy_uri_parameters_preserved"] = True
        initial_pid = process.pid
        initial_transports = cli("pjsip show transports")

        stage = "Fixed reload and retained TLS connections"
        principal, first = accounts[0]
        registry.update_account(principal, first["id"], {"provider": {"host": "provider.invalid", "username": "shared-user", "password": "rotated-synthetic;password\\value"}})
        sensitive.append("rotated-synthetic;password\\value")
        stage = "Fixed reload command"
        worker.apply_once()
        deadline = time.monotonic() + 10
        while True:
            worker.apply_once()
            registrations = cli("pjsip show registrations")
            if "dgr_" + first["id"][4:] + "_r2" in registrations:
                break
            require(time.monotonic() < deadline, "Edited registration revision activated")
            time.sleep(0.1)
        stage = "Static transport preservation after reload"
        require(process.poll() is None and process.pid == initial_pid, "Asterisk retained its process")
        require(cli("pjsip show transports") == initial_transports, "Static transport configuration remains unchanged")
        stage = "Revisioned registration replacement"
        registrations = cli("pjsip show registrations")
        require("dgr_" + first["id"][4:] + "_r2" in registrations, "Revision-two registration parsed")
        require("dgr_" + first["id"][4:] + "_r1" not in registrations, "Old registration revision removed")
        stage = "Existing TLS connection re-registration"
        for phone in phones:
            phone.pause_options()
            phone.register()
            phone.start_options()
        evidence["fixed_reload_retains_process_transports_tls_connections"] = True
        evidence["registration_revision_replaced"] = True
        native = native_log.read_text(errors="replace")
        require(not any(secret in native for secret in sensitive), "Credentials absent from native fixture logs")
        evidence["credentials_absent_from_native_logs"] = True
        evidence["asterisk_version"] = next(line.strip().split(" built ")[0] for line in cli("core show version").splitlines() if line.strip().startswith("Asterisk "))

        stage = "Actual AGI function and destination filter evaluation"
        with (root / "etc/extensions.conf").open("a") as dialplan:
            dialplan.write("\n[fixture-probe]\nexten => s,1,Answer()\n same => n,AGI(/opt/dringg/venv/bin/python3,/opt/dringg/hosted/tests/integration_asterisk.py,--agi-probe," + accounts[0][1]["gateway"]["username"] + ")\n same => n,Hangup()\n")
        control.command("dialplan reload")
        loaded = cli("module load res_clioriginate.so")
        evidence["originate_module_cli_unknown"] = "no such command" in loaded.lower()
        evidence["originate_module_cli_unavailable"] = "unable" in loaded.lower() or "not found" in loaded.lower()
        originated = cli("channel originate Local/s@fixture-probe application Wait 5")
        evidence["originate_cli_unknown"] = "no such command" in originated.lower()
        evidence["originate_cli_unavailable"] = "unable" in originated.lower() or "not found" in originated.lower()
        deadline = time.monotonic() + 10
        probe_file = fixture / "agi-probe.json"
        while not probe_file.exists():
            require(time.monotonic() < deadline, "Actual AGI fixture completed")
            time.sleep(0.1)
        probe = json.loads(probe_file.read_text())
        evidence.update(probe)
        require(all(probe.get(key) is True for key in ("agi_get_full_variable_reads_tls_contact", "native_filter_preserves_allowed_hyphen_destination", "native_filter_removes_disallowed_destination_character")), "Actual AGI contact and filter evaluation")

        stage = "Native idle restart and renewed TLS certificate"
        # A Local channel exercises Asterisk's native active-channel gate without an external SIP call.
        # The idle command itself owns this gate, so the supervisor never does a racy read-then-restart.
        with (root / "etc/extensions.conf").open("a") as dialplan:
            dialplan.write("\n[fixture-restart-hold]\nexten => s,1,Answer()\n same => n,Wait(4)\n same => n,Hangup()\n")
        control.command("dialplan reload")
        old_fingerprint = hashlib.sha256(phones[0].socket.getpeercert(binary_form=True)).hexdigest()
        renewed = fixture / "renewed"
        renewed.mkdir(mode=0o700)
        renewed_ca, renewed_certificate, renewed_key = fixture_certificates(renewed)
        renewed_certificate.replace(certificate)
        renewed_key.replace(private_key)
        stage = "Start synthetic channel before idle restart"
        cli("channel originate Local/s@fixture-restart-hold application Wait 4")
        def active_channels() -> int:
            count = re.search(r"(?m)^(\d+) active channels?\b", cli("core show channels count"))
            require(count is not None, "Native active channel count available")
            return int(count[1])
        require(active_channels() > 0, "Synthetic Local channel active before idle restart")
        stage = "Request native idle restart"
        restart_request = subprocess.Popen(["asterisk", "-C", str(root / "etc/asterisk.conf"), "-rx", "core restart when convenient"],
                                           stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        time.sleep(0.3)
        require(process.poll() is None and process.pid == initial_pid and active_channels() > 0,
                "Idle restart waits while synthetic channel remains active")
        require("Running" in cli("module show like res_clioriginate.so"), "Process has not reexecuted during active channel")
        evidence["native_idle_restart_waits_for_active_local_channel"] = True
        for phone in phones:
            phone.close()
        phones.clear()
        stage = "Wait for native reexec after active channel ends"
        # The deliberately loaded originate module is not in modules.conf; its disappearance proves
        # native reexec, rather than merely observing the old process still accepting CLI commands.
        deadline = time.monotonic() + 20
        while True:
            require(process.poll() is None and process.pid == initial_pid, "Supervisor child handle survives native reexec")
            try:
                ready = cli("pjsip show endpoints")
                modules = cli("module show like res_clioriginate.so")
                if (accounts[0][1]["gateway"]["username"] in ready and "Running" not in modules and
                        "no such command" not in modules.lower()):
                    break
            except FixtureFailure:
                pass
            require(time.monotonic() < deadline, "Asterisk completes idle selfexec and reloads original configuration")
            time.sleep(0.1)
        requested = restart_request.communicate(timeout=5)[0]
        require(restart_request.returncode == 0 and b"no such command" not in requested.lower(), "Native idle restart CLI completes")
        stage = "TLS registration after native idle restart"
        phone = SipPhone(renewed_ca, accounts[0][1]["gateway"]["username"], accounts[0][1]["gateway"]["password"], device_tokens[0])
        phones.append(phone)
        require(hashlib.sha256(phone.socket.getpeercert(binary_form=True)).hexdigest() != old_fingerprint,
                "New TLS certificate loaded after native reexec")
        phone.register()
        phone.start_options()
        require(process.poll() is None and process.pid == initial_pid, "Supervisor retains live Asterisk child after renewed TLS REGISTER")
        evidence["native_idle_restart_same_pid_and_supervisor_handle_alive"] = True
        evidence["native_idle_restart_reloads_same_configuration"] = True
        evidence["native_idle_restart_renewed_tls_register_challenge_200"] = True

        stage = "Fixture log privacy"
        native = native_log.read_text(errors="replace")
        require(not any(secret in native for secret in sensitive), "Credentials absent from native fixture logs")
        evidence["credentials_absent_from_native_logs"] = True
        evidence["asterisk_version"] = next(line.strip().split(" built ")[0] for line in cli("core show version").splitlines() if line.strip().startswith("Asterisk "))
        print(json.dumps({"result": "passed", "evidence": evidence, "not_verified": ["upstream provider authentication", "FCM network delivery", "full provider INVITE-to-device worker call flow", "media", "physical Android device", "deployment"]}, sort_keys=True))
        return 0
    except Exception as error:
        # Fixture values are synthetic, but redact them anyway; never emit complete CLI/config/SIP output.
        errors = []
        if native_log.exists():
            native_lines = native_log.read_text(errors="replace").splitlines()
            selected = [line for line in native_lines if any(term in line.lower() for term in ("agi", "originate", "local/", "python", "traceback", "exception"))]
            for line in (selected or native_lines)[-12:]:
                if not line.strip():
                    continue
                for secret in sensitive:
                    line = line.replace(secret, "<redacted>")
                    line = line.replace(secret.replace("\\", "\\\\").replace(";", "\\;"), "<redacted>")
                errors.append(line[:400])
                if len(errors) == 12:
                    break
        evidence["native_exit_code"] = process.poll() if process is not None else None
        evidence["control_socket_exists"] = (root / "asterisk/asterisk.ctl").exists()
        evidence["failure_type"] = type(error).__name__
        if isinstance(error, FixtureFailure):
            evidence["failed_fixture_check"] = str(error)
        print(json.dumps({"result": "failed", "stage": stage, "evidence": evidence, "native_fixture_errors": errors}, sort_keys=True))
        return 1
    finally:
        if restart_request is not None and restart_request.poll() is None:
            restart_request.kill()
            restart_request.wait(timeout=2)
        for phone in phones:
            phone.close()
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
    if len(sys.argv) == 3 and sys.argv[1] == "--agi-probe":
        raise SystemExit(agi_probe(sys.argv[2]))
    raise SystemExit(main())
