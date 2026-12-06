"""Server-only FCM HTTP v1 sender. No credential, token, payload or response logging.

Contract: https://firebase.google.com/docs/cloud-messaging/send/v1-api
Errors: https://firebase.google.com/docs/cloud-messaging/error-codes
Only urgent incoming-call data is sent; the Android SIP INVITE, not this push, rings.
"""

from __future__ import annotations

import base64
from dataclasses import dataclass, field
from enum import Enum
import json
import math
import os
from pathlib import Path
import re
import stat
import threading
import time
from typing import Callable, Mapping, Protocol
import unicodedata
import urllib.error
import urllib.request
from uuid import UUID


FCM_SCOPE = "https://www.googleapis.com/auth/firebase.messaging"
OAUTH_URL = "https://oauth2.googleapis.com/token"
REQUEST_TIMEOUT = 5.0
MAX_RESPONSE_BYTES = 16 * 1024
TOKEN_PATTERN = re.compile(r"[A-Za-z0-9._:~-]{1,512}\Z", re.ASCII)
PROJECT_PATTERN = re.compile(r"[a-z][a-z0-9-]{4,61}[a-z0-9]\Z", re.ASCII)


class CredentialError(RuntimeError):
    """A deliberately generic error that never includes server credentials."""


@dataclass(frozen=True)
class HttpResponse:
    status: int
    body: bytes = field(repr=False)


class HttpTransport(Protocol):
    def post(self, url: str, headers: Mapping[str, str], body: bytes, *, timeout: float) -> HttpResponse: ...


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class HttpsTransport:
    """TLS verification on, redirects/proxy discovery off, bounded response and socket timeout."""

    def __init__(self) -> None:
        self._opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), _NoRedirect())

    def post(self, url: str, headers: Mapping[str, str], body: bytes, *, timeout: float) -> HttpResponse:
        if not url.startswith("https://") or not 0 < timeout <= REQUEST_TIMEOUT:
            raise ValueError("Invalid HTTP transport configuration")
        request = urllib.request.Request(url, data=body, headers=dict(headers), method="POST")
        try:
            response = self._opener.open(request, timeout=timeout)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            data = response.read(MAX_RESPONSE_BYTES + 1)
            if len(data) > MAX_RESPONSE_BYTES:
                raise ValueError("HTTP response exceeds limit")
            return HttpResponse(response.code, data)


class AccessTokenProvider(Protocol):
    def get_token(self, *, timeout: float = REQUEST_TIMEOUT) -> str: ...
    def invalidate(self, rejected_token: str | None = None) -> None: ...


def _json_bytes(value: object) -> bytes:
    return json.dumps(value, separators=(",", ":"), ensure_ascii=False).encode("utf-8")


def _b64url(value: bytes) -> bytes:
    return base64.urlsafe_b64encode(value).rstrip(b"=")


class ServiceAccountTokenProvider:
    """RS256 OAuth service-account assertion; key file stays on the trusted server.

    One HTTPS exchange per refresh, no automatic network retries. The shared in-memory
    token cache expires early and never persists the access token to disk.
    """

    def __init__(
        self,
        credential_path: str | Path,
        *,
        transport: HttpTransport | None = None,
        clock: Callable[[], float] = time.time,
        monotonic: Callable[[], float] = time.monotonic,
    ) -> None:
        from cryptography.hazmat.primitives import serialization
        from cryptography.hazmat.primitives.asymmetric.rsa import RSAPrivateKey

        try:
            descriptor = os.open(Path(credential_path), os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0))
            with os.fdopen(descriptor, "rb") as source:
                info = os.fstat(source.fileno())
                if not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077 or info.st_uid != os.getuid():
                    raise ValueError()
                raw = source.read(64 * 1024 + 1)
            if len(raw) > 64 * 1024:
                raise ValueError()
            config = json.loads(raw)
            email = config.get("client_email", "")
            if (config.get("type") != "service_account" or config.get("token_uri") != OAUTH_URL or
                    not isinstance(email, str) or len(email) > 254 or
                    not re.fullmatch(r"[A-Za-z0-9._-]+@[A-Za-z0-9.-]+\.gserviceaccount\.com", email)):
                raise ValueError()
            key = serialization.load_pem_private_key(config["private_key"].encode("ascii"), password=None)
            if not isinstance(key, RSAPrivateKey) or key.key_size < 2048:
                raise ValueError()
            key_id = config.get("private_key_id", "")
            if not isinstance(key_id, str) or len(key_id) > 128 or not re.fullmatch(r"[A-Za-z0-9_-]*", key_id):
                raise ValueError()
        except Exception:
            raise CredentialError("FCM service account configuration is unavailable or invalid") from None
        self._key = key
        self._email = email
        self._key_id = key_id
        self._transport = transport or HttpsTransport()
        self._clock = clock
        self._monotonic = monotonic
        self._lock = threading.Lock()
        self._access_token: str | None = None
        self._expires_at = 0.0

    def invalidate(self, rejected_token: str | None = None) -> None:
        with self._lock:
            if rejected_token is None or self._access_token == rejected_token:
                self._access_token = None
                self._expires_at = 0.0

    def get_token(self, *, timeout: float = REQUEST_TIMEOUT) -> str:
        from cryptography.hazmat.primitives import hashes
        from cryptography.hazmat.primitives.asymmetric import padding

        deadline = self._monotonic() + min(REQUEST_TIMEOUT, max(0.0, timeout))
        if timeout <= 0 or not self._lock.acquire(timeout=min(REQUEST_TIMEOUT, timeout)):
            raise CredentialError("FCM authorization is temporarily unavailable")
        try:
            if self._access_token and self._monotonic() < self._expires_at:
                return self._access_token
            try:
                now = int(self._clock())
                header = {"alg": "RS256", "typ": "JWT"}
                if self._key_id:
                    header["kid"] = self._key_id
                claims = {"iss": self._email, "scope": FCM_SCOPE, "aud": OAUTH_URL, "iat": now, "exp": now + 3600}
                signing_input = _b64url(_json_bytes(header)) + b"." + _b64url(_json_bytes(claims))
                assertion = signing_input + b"." + _b64url(self._key.sign(signing_input, padding.PKCS1v15(), hashes.SHA256()))
                # The signed assertion is encoded in the body, never an argv argument or URL.
                body = b"grant_type=urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Ajwt-bearer&assertion=" + assertion
                remaining = deadline - self._monotonic()
                if remaining <= 0:
                    raise ValueError()
                response = self._transport.post(OAUTH_URL, {"Content-Type": "application/x-www-form-urlencoded"}, body, timeout=min(REQUEST_TIMEOUT, remaining))
                data = json.loads(response.body)
                token = data.get("access_token")
                lifetime = data.get("expires_in")
                if (response.status != 200 or not isinstance(token, str) or not 1 <= len(token) <= 8192 or
                        any(ord(character) < 33 or ord(character) > 126 for character in token) or
                        not isinstance(lifetime, int) or isinstance(lifetime, bool) or not 60 < lifetime <= 3600):
                    raise ValueError()
                self._access_token = token
                self._expires_at = self._monotonic() + lifetime - 60
                return token
            except Exception:
                self._access_token = None
                self._expires_at = 0.0
                raise CredentialError("FCM authorization is temporarily unavailable") from None
        finally:
            self._lock.release()


class DeliveryStatus(str, Enum):
    ACCEPTED = "accepted"
    UNREGISTERED = "unregistered"
    EXPIRED = "expired"
    FAILED = "failed"


@dataclass(frozen=True)
class SendResult:
    status: DeliveryStatus
    http_status: int | None = None


def clean_caller(value: str) -> str:
    """Untrusted SIP display fields: drop invisible controls, collapse spacing and bound size."""
    if not isinstance(value, str):
        return ""
    # Bound input work before unicode inspection; values are only display hints in the push.
    bounded = value[:1024]
    safe = "".join(" " if character.isspace() else character for character in bounded
                   if character.isspace() or not unicodedata.category(character).startswith("C"))
    return " ".join(safe.split())[:100].encode("utf-8")[:256].decode("utf-8", errors="ignore")


def canonical_call_token(value: str) -> str:
    try:
        token = str(UUID(value))
    except (ValueError, TypeError, AttributeError):
        raise ValueError("Invalid call identifier") from None
    if value != token:
        raise ValueError("Invalid call identifier")
    return token


class FcmSender:
    def __init__(
        self,
        project_id: str,
        access_tokens: AccessTokenProvider,
        *,
        transport: HttpTransport | None = None,
        clock: Callable[[], float] = time.time,
        monotonic: Callable[[], float] = time.monotonic,
    ) -> None:
        if not PROJECT_PATTERN.fullmatch(project_id):
            raise ValueError("Invalid Firebase project identifier")
        self._url = f"https://fcm.googleapis.com/v1/projects/{project_id}/messages:send"
        self._access_tokens = access_tokens
        self._transport = transport or HttpsTransport()
        self._clock = clock
        self._monotonic = monotonic

    def send(self, device_token: str, call_token: str, caller_name: str, caller_number: str, sent_at: int) -> SendResult:
        if not isinstance(device_token, str) or not TOKEN_PATTERN.fullmatch(device_token):
            raise ValueError("Invalid device registration token")
        token = canonical_call_token(call_token)
        if not isinstance(sent_at, int) or isinstance(sent_at, bool):
            raise ValueError("Invalid call timestamp")
        # A 401 gets one fresh OAuth exchange/retry. Never retry quota/5xx inside the live-call budget.
        deadline = self._monotonic() + REQUEST_TIMEOUT
        for attempt in range(2):
            now = self._clock()
            if sent_at > now + 5 or now >= sent_at + 30:
                return SendResult(DeliveryStatus.EXPIRED)
            try:
                budget = deadline - self._monotonic()
                if budget <= 0:
                    return SendResult(DeliveryStatus.FAILED)
                access_token = self._access_tokens.get_token(timeout=budget)
                remaining = min(30, math.ceil(sent_at + 30 - self._clock()))
                if remaining <= 0:
                    return SendResult(DeliveryStatus.EXPIRED)
                message = {"message": {
                    "token": device_token,
                    "android": {"priority": "HIGH", "ttl": f"{remaining}s"},
                    "data": {"call_token": token, "caller_name": clean_caller(caller_name),
                             "caller_number": clean_caller(caller_number), "ts": str(sent_at)},
                }}
                budget = deadline - self._monotonic()
                if budget <= 0:
                    return SendResult(DeliveryStatus.FAILED)
                response = self._transport.post(
                    self._url, {"Authorization": f"Bearer {access_token}", "Content-Type": "application/json"},
                    _json_bytes(message), timeout=min(REQUEST_TIMEOUT, budget),
                )
            except Exception:
                return SendResult(DeliveryStatus.FAILED)
            if response.status == 200:
                return SendResult(DeliveryStatus.ACCEPTED, 200)
            if response.status == 401 and attempt == 0:
                try:
                    self._access_tokens.invalidate(access_token)
                except TypeError:
                    self._access_tokens.invalidate()
                continue
            # INVALID_ARGUMENT/400 also means malformed requests; it must never revoke a valid rotated token.
            if response.status == 404:
                try:
                    details = json.loads(response.body).get("error", {}).get("details", [])
                    if isinstance(details, list) and any(
                        isinstance(detail, dict) and detail.get("@type") == "type.googleapis.com/google.firebase.fcm.v1.FcmError"
                        and detail.get("errorCode") == "UNREGISTERED" for detail in details
                    ):
                        return SendResult(DeliveryStatus.UNREGISTERED, 404)
                except (ValueError, TypeError, AttributeError):
                    pass
            return SendResult(DeliveryStatus.FAILED, response.status)
        return SendResult(DeliveryStatus.FAILED, 401)
