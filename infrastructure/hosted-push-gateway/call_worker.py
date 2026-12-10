#!/usr/bin/env python3
"""Trusted local Asterisk AGI adapter and testable incoming-call controller.

Only the generated acc_<hex> identifier is accepted on argv. SIP caller fields
arrive on AGI stdin. Raw Contact URIs are inspected for TLS but never executed,
dialled, printed or put into shell arguments. Deployment/real Asterisk execution
is a separate verification gate; this source alone is not a running gateway.
"""

from __future__ import annotations

from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass, field
import hashlib
import os
import re
import select
import signal
import sys
import time
from typing import Callable, Protocol, TextIO
from urllib.parse import unquote_to_bytes

from push_sender import DeliveryStatus, FcmSender, ServiceAccountTokenProvider, canonical_call_token, clean_caller


ACCOUNT_ID = re.compile(r"acc_[0-9a-f]{32}\Z", re.ASCII)
ENDPOINT_ID = re.compile(r"dgp_[0-9a-f]{32}\Z", re.ASCII)
INSTALLATION_ID = re.compile(r"ins_[0-9a-f]{32}\Z", re.ASCII)
MAX_DEVICES = 8
WAKE_SECONDS = 15
RING_SECONDS = 45


class CallerCancelled(RuntimeError):
    pass


class AgiError(RuntimeError):
    """Fixed diagnostic only; AGI responses may contain registration tokens."""


@dataclass(frozen=True)
class Contact:
    endpoint: str
    revision: str


@dataclass(frozen=True)
class CallResult:
    state: str
    call_token: str = field(repr=False)


class CallRegistry(Protocol):
    def master_endpoint(self, account_id: str) -> str | None: ...
    def master_mode(self, account_id: str) -> str | None: ...
    def account_call_enabled(self, account_id: str) -> bool: ...
    def push_target_allowed(self, account_id: str, installation_id: str, endpoint: str, expected_token: str) -> bool: ...
    def push_targets(self, account_id: str) -> list[dict]: ...
    def account_device_endpoints(self, account_id: str) -> list[str]: ...
    def create_call(self, account_id: str, caller_name: str, caller_number: str, ttl_seconds=60, call_token=None) -> dict: ...
    def get_call(self, call_token: str) -> dict | None: ...
    def end_call(self, call_token: str, reason="cancelled") -> bool: ...
    def remove_push_token(self, installation_id: str, expected_token: str) -> bool: ...


class CallChannel(Protocol):
    def cancelled(self) -> bool: ...
    def indicate_ringing(self) -> None: ...
    def tls_contacts(self, endpoints: list[str], *, timeout: float) -> list[Contact]: ...
    def wait(self, seconds: float) -> None: ...
    def dial(self, endpoints: list[str], call_token: str, ring_seconds: int) -> str: ...
    def hangup(self) -> None: ...
    def decline_direct_master(self) -> None: ...


def checked_endpoints(values: list[str]) -> list[str]:
    if len(values) > MAX_DEVICES or any(not isinstance(value, str) or not ENDPOINT_ID.fullmatch(value) for value in values):
        raise ValueError("Invalid generated device endpoint")
    return sorted(set(values))


def recovered_caller_name(raw_from: bytes, current_name: str, presentation: str) -> str | None:
    """Recover a legacy display only when it is exactly Asterisk's damaged, public caller identity.

    Asterisk 20 replaces invalid UTF-8 before AGI and truncates its caller-name buffer to 79 bytes. Avoid
    truncation emulation, identity overrides and presentation restrictions. Never change the number or URI.
    """
    if (not isinstance(raw_from, bytes) or len(raw_from) > 4096 or not isinstance(current_name, str)
            or not isinstance(presentation, str) or "\ufffd" not in current_name or not re.fullmatch(r"[0-9]{1,3}", presentation)):
        return None
    if int(presentation) > 127 or int(presentation) & 0x60:
        return None
    if any(value in raw_from for value in (b"\r", b"\n", b"\x00", b"\\")):
        return None
    quoted = re.fullmatch(rb'[ \t]*"([^"\r\n\x00]*)"[ \t]*<([^<>"\r\n\x00]+)>[ \t]*(?:;[^\r\n\x00]*)?', raw_from)
    unquoted = None if quoted else re.fullmatch(rb'[ \t]*([^<>"\r\n\x00]+?)[ \t]*<([^<>"\r\n\x00]+)>[ \t]*(?:;[^\r\n\x00]*)?', raw_from)
    parsed = quoted or unquoted
    if parsed is None:
        return None
    display, uri = parsed[1], parsed[2].strip()
    if not quoted:
        display = display.strip(b" \t")
    if not display or not uri.lower().startswith((b"sip:", b"sips:")) or b"@" not in uri:
        return None
    # Anonymous From identities remain anonymous even if a peer sends a misleading display or presentation value.
    address = uri.split(b":", 1)[1]
    user, host = address.rsplit(b"@", 1)
    user = unquote_to_bytes(user.split(b":", 1)[0]).lower()
    host = host.split(b";", 1)[0].split(b"?", 1)[0].split(b":", 1)[0].lower()
    if user in (b"anonymous", b"restricted", b"unavailable") or host == b"anonymous.invalid":
        return None
    try:
        display.decode("utf-8", errors="strict")
        return None  # Valid UTF-8, including an already-replaced U+FFFD, must not be guessed or rewritten.
    except UnicodeDecodeError:
        pass
    lossy = display.decode("utf-8", errors="replace")
    if len(lossy.encode("utf-8")) > 79 or lossy != current_name:
        return None
    # A wholly valid UTF-8 display was already preserved above. Otherwise use one legacy encoding for the display.
    restored = clean_caller(display.decode("cp1252", errors="replace"))
    return restored if restored and restored != current_name else None


class IncomingCallWorker:
    def __init__(self, registry: CallRegistry, sender: FcmSender, channel: CallChannel, *, monotonic: Callable[[], float] = time.monotonic):
        self.registry, self.sender, self.channel = registry, sender, channel
        self.monotonic = monotonic

    def _can_send_push(self, call_token: str, account_id: str, installation_id: str, endpoint: str, expected_token: str) -> bool:
        can_send = getattr(self.registry, "can_send_push", None)
        if can_send is not None:
            return can_send(call_token, account_id, installation_id, endpoint, expected_token)
        pending = self.registry.get_call(call_token)
        return (
            pending is not None
            and pending["state"] == "pending"
            and self.registry.master_endpoint(account_id) == endpoint
            and self.registry.push_target_allowed(account_id, installation_id, endpoint, expected_token)
        )

    def _push(self, target: dict, call: dict) -> None:
        # Registry is trusted, but enforce its narrow shape before handing values to any native adapter.
        if (target.get("provider") != "fcm" or not INSTALLATION_ID.fullmatch(target.get("installation_id", "")) or
                not ENDPOINT_ID.fullmatch(target.get("gateway_username", ""))):
            return
        try:
            if not self._can_send_push(
                call["call_token"],
                call["account_id"],
                target["installation_id"],
                target["gateway_username"],
                target["token"],
            ):
                return
            result = self.sender.send(target["token"], call["call_token"], call["caller_name"], call["caller_number"], call["created_at"])
            if result.status == DeliveryStatus.UNREGISTERED:
                self.registry.remove_push_token(target["installation_id"], target["token"])
        except Exception:
            # Native/API error objects can contain caller-controlled values or tokens. Never log/return them.
            return

    def run(self, account_id: str, caller_name: str, caller_number: str, *, call_token: str | None = None) -> CallResult:
        if not isinstance(account_id, str) or not ACCOUNT_ID.fullmatch(account_id):
            raise ValueError("Invalid generated account identifier")
        poll_state = getattr(self.registry, "call_poll_state", None)
        if poll_state is not None:
            snapshot = poll_state(account_id, call_token, include_push_target=False)
            if not snapshot["enabled"]:
                self.channel.hangup()
                return CallResult("disabled", call_token or "")
            if snapshot["master_mode"] == "direct":
                # Its SIP provider handles the direct registered device. Never wake or dial a hosted phone instead.
                self.channel.decline_direct_master()
                return CallResult("direct-master", call_token or "")
            if call_token is not None:
                canonical_call_token(call_token)
                old = snapshot["call"]
                if old is not None:
                    if old["account_id"] != account_id:
                        raise ValueError("Call identifier belongs to another account")
                    return CallResult("duplicate", call_token)
            checked_endpoints(snapshot["endpoints"])
        else:
            if not self.registry.account_call_enabled(account_id):
                self.channel.hangup()
                return CallResult("disabled", call_token or "")
            if self.registry.master_mode(account_id) == "direct":
                # Its SIP provider handles the direct registered device. Never wake or dial a hosted phone instead.
                self.channel.decline_direct_master()
                return CallResult("direct-master", call_token or "")
            if call_token is not None:
                canonical_call_token(call_token)
                old = self.registry.get_call(call_token)
                if old is not None:
                    if old["account_id"] != account_id:
                        raise ValueError("Call identifier belongs to another account")
                    return CallResult("duplicate", call_token)
            endpoints = checked_endpoints(self.registry.account_device_endpoints(account_id))
            targets = self.registry.push_targets(account_id)
            if len(targets) > MAX_DEVICES:
                raise ValueError("Device fanout exceeds limit")
            if any(not isinstance(target, dict) or target.get("gateway_username") not in endpoints for target in targets):
                raise ValueError("Unexpected push device endpoint")
        # create_call checks desired availability again inside the registry transaction.
        call = self.registry.create_call(account_id, clean_caller(caller_name), clean_caller(caller_number), ttl_seconds=60, call_token=call_token)
        token = canonical_call_token(call["call_token"])
        state = "failed"
        direct_master = False
        call_ended = False
        try:
            if self.channel.cancelled():
                state = "cancelled"
                return CallResult(state, token)
            self.channel.indicate_ringing()
            deadline = self.monotonic() + WAKE_SECONDS
            attempted: set[tuple[tuple[str, str], ...]] = set()
            # Exactly one current master gets a push/dial. Selection is refreshed while waiting for a wake-up,
            # so a computer connecting during that wait supersedes the sleeping phone before a SIP leg starts.
            pool = ThreadPoolExecutor(max_workers=1, thread_name_prefix="call-push")
            try:
                pushed = set()
                while self.monotonic() < deadline:
                    if self.channel.cancelled():
                        state = "cancelled"
                        break
                    if poll_state is not None:
                        snapshot = poll_state(account_id, token, pushed_installations=pushed, include_push_target=True)
                        if not snapshot["enabled"]:
                            state = "cancelled"
                            break
                        if snapshot["master_mode"] == "direct":
                            state = "ended"
                            direct_master = True
                            break
                        pending = snapshot["call"]
                        if pending is None or pending["state"] != "pending":
                            state = "expired" if pending is None else pending["state"]
                            break
                        winner = snapshot["master_endpoint"]
                        eligible = set(checked_endpoints(snapshot["endpoints"]))
                        selected = [winner] if winner in eligible else []
                        target = snapshot["push_target"]
                        if target is not None:
                            if not isinstance(target, dict) or target.get("gateway_username") not in eligible:
                                raise ValueError("Unexpected push device endpoint")
                            if target.get("gateway_username") in selected and target.get("installation_id") not in pushed:
                                pushed.add(target["installation_id"])
                                pool.submit(self._push, target, call)
                    else:
                        if not self.registry.account_call_enabled(account_id):
                            state = "cancelled"
                            break
                        if self.registry.master_mode(account_id) == "direct":
                            state = "ended"
                            direct_master = True
                            break
                        pending = self.registry.get_call(token)
                        if pending is None or pending["state"] != "pending":
                            state = "expired" if pending is None else pending["state"]
                            break
                        winner = self.registry.master_endpoint(account_id)
                        eligible = set(checked_endpoints(self.registry.account_device_endpoints(account_id)))
                        selected = [winner] if winner in eligible else []
                        for target in self.registry.push_targets(account_id):
                            if target.get("gateway_username") in selected and target.get("installation_id") not in pushed:
                                pushed.add(target["installation_id"])
                                pool.submit(self._push, target, call)
                    contacts = self.channel.tls_contacts(selected, timeout=min(5.0, deadline - self.monotonic())) if selected else []
                    # Never accept an adapter result outside the account's immutable generated endpoint set.
                    if any(contact.endpoint not in eligible for contact in contacts):
                        raise AgiError("Unexpected device endpoint")
                    signature = tuple(sorted((contact.endpoint, contact.revision) for contact in contacts))
                    if contacts and signature not in attempted:
                        # A pause/revocation can commit while native TLS contact discovery is in flight.
                        if poll_state is not None:
                            recheck = poll_state(account_id, include_push_target=False)
                            if not recheck["enabled"]:
                                state = "cancelled"
                                break
                            if recheck["master_mode"] == "direct":
                                state = "ended"
                                direct_master = True
                                break
                            eligible = set(checked_endpoints(recheck["endpoints"]))
                            winner = recheck["master_endpoint"]
                            contacts = [contact for contact in contacts if contact.endpoint in eligible and contact.endpoint == winner]
                        else:
                            eligible = set(checked_endpoints(self.registry.account_device_endpoints(account_id)))
                            winner = self.registry.master_endpoint(account_id)
                            contacts = [contact for contact in contacts if contact.endpoint in eligible and contact.endpoint == winner]
                            if not self.registry.account_call_enabled(account_id):
                                state = "cancelled"
                                break
                            if self.registry.master_mode(account_id) == "direct":
                                state = "ended"
                                direct_master = True
                                break
                        if not contacts:
                            self.channel.wait(min(0.25, max(0.0, deadline - self.monotonic())))
                            continue
                        attempted.add(tuple(sorted((contact.endpoint, contact.revision) for contact in contacts)))
                        outcome = self.channel.dial(sorted({contact.endpoint for contact in contacts}), token, RING_SECONDS)
                        if outcome not in ("CHANUNAVAIL", "CONGESTION"):
                            state = "answered" if outcome == "ANSWER" else "cancelled" if outcome == "CANCEL" else "ended"
                            break
                    self.channel.wait(min(0.25, max(0.0, deadline - self.monotonic())))
                else:
                    state = "expired"
            except CallerCancelled:
                state = "cancelled"
            finally:
                # Mark before waiting for remaining network tasks so cancellation is visible immediately.
                self.registry.end_call(token, state)
                call_ended = True
                pool.shutdown(wait=True, cancel_futures=True)
        except CallerCancelled:
            state = "cancelled"
        except Exception:
            state = "failed"
        finally:
            if not call_ended:
                self.registry.end_call(token, state)
            if state not in ("answered", "cancelled"):
                try:
                    if direct_master:
                        self.channel.decline_direct_master()
                    else:
                        self.channel.hangup()
                except (CallerCancelled, AgiError):
                    pass
        return CallResult(state, token)


class AgiChannel:
    """AGI wire protocol. Ordinary commands time out after at most five seconds.

    Dial intentionally follows the lifetime of the bridged phone conversation;
    SIGHUP/EOF interrupt it when the caller hangs up. No shell is invoked.
    """

    def __init__(self, *, input_fd: int = 0, output: TextIO | None = None, monotonic: Callable[[], float] = time.monotonic):
        self._fd = input_fd
        self._output = output or sys.stdout
        self._monotonic = monotonic
        self._buffer = bytearray()
        self._cancelled = False

    def caller_hung_up(self, signum=None, frame=None) -> None:
        self._cancelled = True

    def cancelled(self) -> bool:
        return self._cancelled

    def _read_line_bytes(self, timeout: float | None = 5.0) -> bytes:
        deadline = None if timeout is None else self._monotonic() + min(5.0, max(0.0, timeout))
        while True:
            if self._cancelled:
                raise CallerCancelled()
            if b"\n" in self._buffer:
                line, _, remaining = self._buffer.partition(b"\n")
                self._buffer = bytearray(remaining)
                if len(line) > 4096:
                    raise AgiError("AGI response exceeds limit")
                return bytes(line.rstrip(b"\r"))
            if len(self._buffer) > 4096:
                raise AgiError("AGI response exceeds limit")
            remaining = 0.25 if deadline is None else min(0.25, deadline - self._monotonic())
            if remaining <= 0:
                raise AgiError("AGI command timed out")
            ready, _, _ = select.select([self._fd], [], [], remaining)
            if not ready:
                continue
            chunk = os.read(self._fd, 4096)
            if not chunk:
                self._cancelled = True
                raise CallerCancelled()
            self._buffer.extend(chunk)

    def _read_line(self, timeout: float | None = 5.0) -> str:
        return self._read_line_bytes(timeout).decode("utf-8", errors="replace")

    def environment(self) -> dict[str, str]:
        result = {}
        for _ in range(64):
            line = self._read_line()
            if not line:
                return result
            key, separator, value = line.partition(": ")
            if not separator or not re.fullmatch(r"agi_[a-z0-9_]+", key):
                raise AgiError("Invalid AGI environment")
            result[key] = value
        raise AgiError("AGI environment exceeds limit")

    @staticmethod
    def _quote(value: str) -> str:
        if any(character in value for character in "\r\n\x00"):
            raise AgiError("Invalid AGI argument")
        return '"' + value.replace("\\", "\\\\").replace('"', '\\"') + '"'

    def _command_bytes(self, command: str, *, timeout: float | None = 5.0) -> tuple[int, bytes]:
        if self._cancelled:
            raise CallerCancelled()
        try:
            self._output.write(command + "\n")
            self._output.flush()
        except BrokenPipeError:
            self._cancelled = True
            raise CallerCancelled() from None
        response = self._read_line_bytes(timeout)
        match = re.fullmatch(rb"200 result=(-?\d+)(?: \((.*)\))?(?: endpos=\d+)?", response)
        if not match:
            if response.startswith(b"511 "):
                self._cancelled = True
                raise CallerCancelled()
            raise AgiError("AGI command failed")
        result = int(match[1])
        if result == -1:
            self._cancelled = True
            raise CallerCancelled()
        if result < -1:
            raise AgiError("AGI application is unavailable")
        return result, match[2] or b""

    def _command(self, command: str, *, timeout: float | None = 5.0) -> tuple[int, str]:
        result, value = self._command_bytes(command, timeout=timeout)
        return result, value.decode("utf-8", errors="replace")

    def recover_caller_name(self, environment: dict[str, str]) -> None:
        current = environment.get("agi_calleridname", "")
        presentation = environment.get("agi_callingpres", "")
        if (not isinstance(current, str) or not isinstance(presentation, str) or "\ufffd" not in current
                or not re.fullmatch(r"[0-9]{1,3}", presentation) or int(presentation) > 127 or int(presentation) & 0x60):
            return
        # Fixed local read, preserving bytes before Unicode decoding; timeout/malformed protocol errors propagate.
        result, raw_from = self._command_bytes('GET FULL VARIABLE "${PJSIP_HEADER(read,From)}"')
        restored = recovered_caller_name(raw_from, current, presentation) if result == 1 else None
        if restored is not None:
            result, _ = self._command('SET VARIABLE "CALLERID(name)" ' + self._quote(restored))
            if result != 1:
                raise AgiError("Caller display update failed")
            environment["agi_calleridname"] = restored

    def indicate_ringing(self) -> None:
        self._command('EXEC Ringing ""')

    def tls_contacts(self, endpoints: list[str], *, timeout: float) -> list[Contact]:
        endpoints = checked_endpoints(endpoints)
        deadline = self._monotonic() + max(0.0, timeout)
        eligible = []
        for endpoint in endpoints:
            remaining = deadline - self._monotonic()
            if remaining <= 0:
                break
            # GET FULL VARIABLE explicitly evaluates dialplan functions (GET VARIABLE is for channel variables).
            _, raw = self._command(f'GET FULL VARIABLE "${{PJSIP_DIAL_CONTACTS({endpoint})}}"', timeout=min(5.0, remaining))
            if not raw or any(character in raw for character in "\r\n\x00"):
                continue
            # AOR max_contacts=1; multiple contacts or an unexpected endpoint fail closed.
            prefix = f"PJSIP/{endpoint}/"
            if "&" in raw or not raw.startswith(prefix):
                continue
            uri = raw[len(prefix):]
            transport = re.findall(r";transport=([^;?&>]*)", uri, re.IGNORECASE)
            if ((uri.lower().startswith("sips:") and not transport) or
                    uri.lower().startswith(("sip:", "sips:")) and len(transport) == 1 and transport[0].lower() == "tls"):
                eligible.append(Contact(endpoint, hashlib.sha256(raw.encode()).hexdigest()))
        return eligible

    def wait(self, seconds: float) -> None:
        self._command(f"WAIT FOR DIGIT {min(250, max(1, int(seconds * 1000)))}", timeout=min(5.0, seconds + 1))

    def dial(self, endpoints: list[str], call_token: str, ring_seconds: int) -> str:
        endpoints = checked_endpoints(endpoints)
        if not endpoints or type(ring_seconds) is not int or not 1 <= ring_seconds <= RING_SECONDS:
            raise AgiError("Invalid dial request")
        token = canonical_call_token(call_token)
        destination = "&".join(f"PJSIP/{endpoint}" for endpoint in endpoints)
        arguments = f"{destination},{ring_seconds},b(dringg-hosted-call-token^s^1({token}))"
        self._command("EXEC Dial " + self._quote(arguments), timeout=None)
        _, outcome = self._command('GET VARIABLE "DIALSTATUS"')
        return outcome if outcome in {"ANSWER", "BUSY", "NOANSWER", "CANCEL", "CHANUNAVAIL", "CONGESTION"} else "FAILED"

    def hangup(self) -> None:
        self._command("HANGUP")

    def decline_direct_master(self) -> None:
        # Cause19 maps to SIP480, a branch-local refusal, rather than a global6xx that may cancel a provider's fork.
        # https://docs.asterisk.org/Configuration/Miscellaneous/Hangup-Cause-Mappings/
        try:
            self._command('EXEC Hangup "19"')
        except CallerCancelled:
            pass  # Successful Hangup ends AGI with result=-1/EOF.


def main(argv: list[str] | None = None) -> int:
    arguments = sys.argv[1:] if argv is None else argv
    if len(arguments) != 1 or not ACCOUNT_ID.fullmatch(arguments[0]):
        return 2
    os.umask(0o077)
    channel = AgiChannel()
    signal.signal(signal.SIGHUP, channel.caller_hung_up)
    registry = None
    try:
        environment = channel.environment()
        channel.recover_caller_name(environment)
        from crypto import load_key
        from registry import Registry

        registry = Registry(os.environ["DG_GATEWAY_DATABASE"], load_key(os.environ["DG_GATEWAY_KEY_FILE"]),
                            sip_host=os.environ["DG_GATEWAY_SIP_HOST"], sip_port=int(os.environ.get("DG_GATEWAY_SIP_PORT", "5061")))
        tokens = ServiceAccountTokenProvider(os.environ["DG_FCM_SERVICE_ACCOUNT_FILE"])
        sender = FcmSender(os.environ["DG_FIREBASE_PROJECT_ID"], tokens)
        result = IncomingCallWorker(registry, sender, channel).run(arguments[0], environment.get("agi_calleridname", ""), environment.get("agi_callerid", ""))
        return 0 if result.state in ("answered", "ended", "cancelled", "disabled", "direct-master") else 1
    except CallerCancelled:
        return 0
    except Exception:
        # stdout is AGI protocol only. Never print exception text or a traceback with local credentials.
        try:
            channel.hangup()
        except Exception:
            pass
        print("Incoming call worker unavailable", file=sys.stderr)
        return 1
    finally:
        if registry is not None:
            registry.close()


if __name__ == "__main__":
    raise SystemExit(main())
