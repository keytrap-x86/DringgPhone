"""Strict typed inputs and public-only DNS checks. Deployment MUST also enforce egress policy."""

import concurrent.futures
import ipaddress
import re
import socket
import unicodedata
import threading

from errors import GatewayError, require

_executor = concurrent.futures.ThreadPoolExecutor(max_workers=4, thread_name_prefix="provider-dns")
_dns_slots = threading.BoundedSemaphore(4)
FCM_TOKEN = re.compile(r"[A-Za-z0-9._:~\-]{1,512}\Z")
ACCOUNT_ID = re.compile(r"acc_[0-9a-f]{32}\Z")


def text(value, maximum: int, *, empty: bool = False) -> str:
    require(isinstance(value, str) and (empty or bool(value)))
    try:
        require(len(value.encode("utf-8")) <= maximum)
    except UnicodeError:
        raise GatewayError(400, "invalid_unicode") from None
    require(not any(ord(c) < 32 or ord(c) == 127 for c in value))
    return value


def display_text(value, maximum: int, *, empty: bool = False) -> str:
    """Text shown to other devices: also refuses Unicode control/format characters and line/paragraph separators."""
    text(value, maximum, empty=empty)
    require(not any(unicodedata.category(c) in ("Cc", "Cf", "Zl", "Zp") for c in value))
    return value


def object_keys(value, allowed: set, required: set = frozenset()) -> dict:
    require(isinstance(value, dict) and required <= value.keys() and value.keys() <= allowed)
    return value


def hostname(value) -> str:
    name = text(value, 253)
    require(name == name.strip() and not any(c in name for c in "/\\@;\"'[]?#%= "))
    try:
        return str(ipaddress.ip_address(name))
    except ValueError:
        pass
    require(":" not in name)
    try:
        name = name.encode("idna").decode("ascii").lower().rstrip(".")
    except UnicodeError:
        raise GatewayError(400, "invalid_host") from None
    require(len(name) <= 253 and "." in name, "invalid_host")
    require(all(re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", label) for label in name.split(".")), "invalid_host")
    return name


def public_ip(value: str) -> str:
    try:
        address = ipaddress.ip_address(value)
    except ValueError:
        raise GatewayError(400, "provider_address_not_public") from None
    require(address.is_global and not address.is_multicast and not address.is_unspecified, "provider_address_not_public")
    if isinstance(address, ipaddress.IPv6Address):
        require(address.ipv4_mapped is None and address.teredo is None, "provider_address_not_public")
        if address.sixtofour is not None:
            public_ip(str(address.sixtofour))
    return str(address)


def resolve_public(host: str, port: int) -> list:
    try:
        return [public_ip(str(ipaddress.ip_address(host)))]
    except ValueError:
        pass
    require(_dns_slots.acquire(blocking=False), "dns_busy", 503)
    future = _executor.submit(socket.getaddrinfo, host, port, socket.AF_UNSPEC, socket.SOCK_STREAM)
    future.add_done_callback(lambda _: _dns_slots.release())
    try:
        records = future.result(timeout=3)
    except (socket.gaierror, concurrent.futures.TimeoutError, OSError):
        raise GatewayError(503, "provider_dns_unavailable") from None
    require(bool(records), "provider_dns_unavailable", 503)
    # Validate EVERY result, not just the first public address. No credentials are sent during this check.
    return sorted({public_ip(record[4][0]) for record in records})


class ProviderValidator:
    def __init__(self, resolver=resolve_public, allowed_ports=(5060, 5061)):
        self.resolve = resolver
        self.allowed_ports = frozenset(allowed_ports)

    def server(self, raw: dict) -> dict:
        object_keys(raw, {"host", "port", "transport"}, {"host"})
        transport = raw.get("transport", "udp")
        require(transport in ("udp", "tcp", "tls"))
        port = raw.get("port", 5061 if transport == "tls" else 5060)
        require(type(port) is int and port in self.allowed_ports, "provider_port_not_allowed")
        host = hostname(raw["host"])
        addresses = self.resolve(host, port)
        require(isinstance(addresses, list) and 0 < len(addresses) <= 16, "provider_dns_unavailable", 503)
        return {"host": host, "port": port, "transport": transport,
                "resolved_addresses": sorted({public_ip(address) for address in addresses})}

    def provider(self, raw: dict) -> dict:
        object_keys(raw, {"host", "port", "transport", "username", "password", "auth_username", "domain", "outbound_proxy", "srtp", "registration_expiry"}, {"host", "username", "password"})
        server = self.server({k: raw[k] for k in ("host", "port", "transport") if k in raw})
        username = text(raw["username"], 128)
        require(re.fullmatch(r"[A-Za-z0-9_.+%\-]{1,128}", username) is not None)
        # SIP URI user escaping is accepted only as complete percent-encoded bytes.
        require(re.search(r"%(?![0-9a-fA-F]{2})", username) is None)
        auth = raw.get("auth_username") or username
        text(auth, 128)
        require(re.fullmatch(r"[A-Za-z0-9_.+%@~\-]{1,128}", auth) is not None)
        password = text(raw["password"], 512)
        require(password == password.strip(" "), "provider_password_edge_whitespace")
        domain = hostname(raw["domain"]) if raw.get("domain") is not None else server["host"]
        proxy = self.server(raw["outbound_proxy"]) if raw.get("outbound_proxy") is not None else None
        require(proxy is None or server["transport"] != "tls" or proxy["transport"] == "tls", "tls_proxy_required")
        srtp = raw.get("srtp", "no")
        require(srtp in ("no", "optional", "mandatory"))
        require(srtp == "no" or server["transport"] == "tls", "srtp_requires_tls")
        expiry = raw.get("registration_expiry", 300)
        require(type(expiry) is int and 60 <= expiry <= 3600)
        return {**server, "username": username, "password": password, "auth_username": auth,
                "domain": domain, "outbound_proxy": proxy, "srtp": srtp, "registration_expiry": expiry}


def public_provider(provider: dict) -> dict:
    safe = {k: v for k, v in provider.items() if k not in ("password", "resolved_addresses")}
    if safe.get("outbound_proxy"):
        safe["outbound_proxy"] = {k: v for k, v in safe["outbound_proxy"].items() if k != "resolved_addresses"}
    return safe
