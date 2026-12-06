"""Bounded device-key enrollment, without a person account, email or SIP credentials.

This module is a trusted Registry extension. Its tables share Registry's transaction/FK boundary; HTTP callers
receive only challenges and installation metadata. Key possession is not app attestation or account recovery.
"""

import base64
import hashlib
import ipaddress
import re
import secrets
from dataclasses import dataclass

from cryptography.exceptions import InvalidSignature, UnsupportedAlgorithm
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec

from errors import GatewayError, require
from registry import _id
from validation import object_keys, text

ORIGIN = "https://phone.dringg.com"
DOMAIN = "DRINGGPHONE-DEVICE-ENROLLMENT-V1"
MAX_BODY = 2048


def _encode(value):
    return base64.urlsafe_b64encode(value).decode("ascii").rstrip("=")


def _decode(value, maximum, *, length=None):
    require(isinstance(value, str) and 0 < len(value) <= maximum and
            re.fullmatch(r"[A-Za-z0-9_-]+", value) is not None)
    try:
        raw = base64.b64decode(value + "=" * (-len(value) % 4), altchars=b"-_", validate=True)
    except ValueError:
        raise GatewayError(400, "invalid_request") from None
    require(_encode(raw) == value and (length is None or len(raw) == length))
    return raw


def signing_payload(challenge_id, nonce, key_fingerprint, client_nonce, bearer_hash):
    """Exact UTF-8 payload, including its final LF. ECDSA uses SHA-256 and ASN.1 DER signatures."""
    return ("\n".join((DOMAIN, ORIGIN, challenge_id, nonce, key_fingerprint, client_nonce, bearer_hash)) + "\n").encode("ascii")


@dataclass(frozen=True)
class EnrollmentLimits:
    ttl: int = 120
    retry_ttl: int = 300
    challenges: int = 128
    challenges_per_peer: int = 2
    begin_per_peer: int = 5
    begin_global: int = 60
    complete_per_peer: int = 20
    complete_global: int = 240
    rate_buckets: int = 4096
    proof_attempts: int = 5

class DeviceEnrollment:
    def __init__(self, registry, *, limits=EnrollmentLimits()):
        self.registry, self.limits = registry, limits
        with registry._transaction():
            db = registry._db
            db.execute("CREATE TABLE IF NOT EXISTS enrollment_schema(version INTEGER PRIMARY KEY CHECK(version=1))")
            db.execute("INSERT OR IGNORE INTO enrollment_schema VALUES(1)")
            db.execute("""CREATE TABLE IF NOT EXISTS enrollment_keys(
                fingerprint BLOB PRIMARY KEY, public_key BLOB NOT NULL,
                installation TEXT NOT NULL UNIQUE REFERENCES installations(id) ON DELETE CASCADE)""")
            db.execute("""CREATE TABLE IF NOT EXISTS enrollment_challenges(
                id TEXT PRIMARY KEY, nonce TEXT NOT NULL, fingerprint BLOB NOT NULL, public_key BLOB NOT NULL,
                client_nonce TEXT NOT NULL, bearer_hash BLOB NOT NULL, name TEXT NOT NULL, peer BLOB NOT NULL,
                created INTEGER NOT NULL, expires INTEGER NOT NULL, attempts INTEGER NOT NULL DEFAULT 0,
                signature_hash BLOB, completed INTEGER,
                installation TEXT REFERENCES installations(id) ON DELETE CASCADE)""")
            db.execute("CREATE INDEX IF NOT EXISTS enrollment_challenges_peer ON enrollment_challenges(peer,expires)")
            db.execute("""CREATE TABLE IF NOT EXISTS enrollment_rates(
                bucket BLOB PRIMARY KEY, count INTEGER NOT NULL, expires INTEGER NOT NULL)""")
            db.execute("CREATE INDEX IF NOT EXISTS enrollment_rates_expires ON enrollment_rates(expires)")

    @staticmethod
    def _peer(peer):
        require(isinstance(peer, str) and 0 < len(peer) <= 128)
        if peer == "local":
            normalized = peer
        else:
            try:
                address = ipaddress.ip_address(peer)
                normalized = str(ipaddress.ip_network((address, 64), strict=False)) if address.version == 6 else str(address)
            except ValueError:
                raise GatewayError(400, "invalid_peer") from None
        return hashlib.sha256((DOMAIN + "\npeer\n" + normalized).encode()).digest()

    def _cleanup(self, now):
        db = self.registry._db
        db.execute("DELETE FROM enrollment_challenges WHERE (completed IS NULL AND expires<=?) OR completed<=?",
                   (now, now - self.limits.retry_ttl))
        db.execute("DELETE FROM enrollment_rates WHERE expires<=?", (now,))

    def _rate(self, label, peer, limit, window, now):
        start = now // window * window
        bucket = hashlib.sha256(label.encode() + peer + str(start).encode()).digest()
        row = self.registry._db.execute("SELECT count FROM enrollment_rates WHERE bucket=?", (bucket,)).fetchone()
        if row is not None and row[0] >= limit:
            raise GatewayError(429, "rate_limited", retry_after=max(1, start + window - now))
        if row is None:
            if self.registry._db.execute("SELECT COUNT(*) FROM enrollment_rates").fetchone()[0] >= self.limits.rate_buckets:
                earliest = self.registry._db.execute("SELECT MIN(expires) FROM enrollment_rates").fetchone()[0]
                raise GatewayError(429, "rate_limited", retry_after=max(1, earliest - now))
            self.registry._db.execute("INSERT INTO enrollment_rates VALUES(?,1,?)", (bucket, start + window))
        else:
            self.registry._db.execute("UPDATE enrollment_rates SET count=count+1 WHERE bucket=?", (bucket,))

    def begin(self, body, *, peer="local"):
        object_keys(body, {"public_key", "client_nonce", "bearer_hash", "installation_name"},
                    {"public_key", "client_nonce", "bearer_hash", "installation_name"})
        encoded = _decode(body["public_key"], 172)
        require(len(encoded) <= 128, "invalid_enrollment_key")
        try:
            key = serialization.load_der_public_key(encoded)
            require(isinstance(key, ec.EllipticCurvePublicKey) and isinstance(key.curve, ec.SECP256R1), "invalid_enrollment_key")
            canonical = key.public_bytes(serialization.Encoding.DER, serialization.PublicFormat.SubjectPublicKeyInfo)
            require(canonical == encoded, "invalid_enrollment_key")
        except (ValueError, TypeError, UnsupportedAlgorithm):
            raise GatewayError(400, "invalid_enrollment_key") from None
        _decode(body["client_nonce"], 43, length=32)
        bearer_hash = body["bearer_hash"]
        require(isinstance(bearer_hash, str) and re.fullmatch(r"[0-9a-f]{64}", bearer_hash) is not None)
        name = text(body["installation_name"], 80)
        fingerprint, peer_hash = hashlib.sha256(canonical).digest(), self._peer(peer)
        error, result = None, None
        with self.registry._transaction():
            now, db = int(self.registry.clock()), self.registry._db
            self._cleanup(now)
            self._rate("begin-peer", peer_hash, self.limits.begin_per_peer, 600, now)
            self._rate("begin-global", b"", self.limits.begin_global, 60, now)
            # A lost begin response must not consume the second pending slot on an identical retry.
            old = db.execute("""SELECT id,nonce,expires FROM enrollment_challenges WHERE fingerprint=? AND
                client_nonce=? AND bearer_hash=? AND name=? AND peer=? AND completed IS NULL AND expires>?""",
                (fingerprint, body["client_nonce"], bytes.fromhex(bearer_hash), name, peer_hash, now)).fetchone()
            if old:
                result = {"challenge_id": old["id"], "nonce": old["nonce"], "expires_at": old["expires"]}
            elif db.execute("SELECT COUNT(*) FROM enrollment_challenges").fetchone()[0] >= self.limits.challenges:
                error = GatewayError(503, "enrollment_capacity")
            elif db.execute("SELECT COUNT(*) FROM enrollment_challenges WHERE peer=? AND completed IS NULL", (peer_hash,)).fetchone()[0] >= self.limits.challenges_per_peer:
                earliest = db.execute("SELECT MIN(expires) FROM enrollment_challenges WHERE peer=? AND completed IS NULL", (peer_hash,)).fetchone()[0]
                error = GatewayError(429, "rate_limited", retry_after=max(1, earliest - now))
            else:
                challenge, nonce = _id("dge_"), _encode(secrets.token_bytes(32))
                expires = now + self.limits.ttl
                db.execute("""INSERT INTO enrollment_challenges
                    (id,nonce,fingerprint,public_key,client_nonce,bearer_hash,name,peer,created,expires)
                    VALUES(?,?,?,?,?,?,?,?,?,?)""", (challenge, nonce, fingerprint, canonical, body["client_nonce"],
                                                   bytes.fromhex(bearer_hash), name, peer_hash, now, expires))
                result = {"challenge_id": challenge, "nonce": nonce, "expires_at": expires}
        if error is not None:
            raise error
        return result

    def complete(self, body, *, peer="local"):
        object_keys(body, {"challenge_id", "signature"}, {"challenge_id", "signature"})
        require(isinstance(body["challenge_id"], str) and re.fullmatch(r"dge_[0-9a-f]{32}", body["challenge_id"]) is not None)
        signature = _decode(body["signature"], 108)
        require(8 <= len(signature) <= 72, "invalid_enrollment_proof", 401)
        peer_hash, proof_hash = self._peer(peer), hashlib.sha256(signature).digest()
        error, result = None, None
        with self.registry._transaction():
            now, db = int(self.registry.clock()), self.registry._db
            self._cleanup(now)
            self._rate("complete-peer", peer_hash, self.limits.complete_per_peer, 600, now)
            self._rate("complete-global", b"", self.limits.complete_global, 60, now)
            row = db.execute("SELECT * FROM enrollment_challenges WHERE id=?", (body["challenge_id"],)).fetchone()
            if row is None or row["peer"] != peer_hash:
                error = GatewayError(401, "invalid_enrollment_challenge")
            elif row["completed"] is not None:
                # Only the identical proof may recover response metadata; never return an installation bearer.
                existing = db.execute("SELECT id,tenant FROM installations WHERE id=?", (row["installation"],)).fetchone()
                if existing is not None and row["signature_hash"] == proof_hash:
                    result = {"installation_id": existing["id"], "tenant_id": existing["tenant"]}
                else:
                    error = GatewayError(401, "invalid_enrollment_challenge")
            elif row["expires"] <= now or row["attempts"] >= self.limits.proof_attempts:
                error = GatewayError(401, "invalid_enrollment_challenge")
            else:
                db.execute("UPDATE enrollment_challenges SET attempts=attempts+1 WHERE id=?", (row["id"],))
                try:
                    key = serialization.load_der_public_key(row["public_key"])
                    key.verify(signature, signing_payload(row["id"], row["nonce"], row["fingerprint"].hex(),
                               row["client_nonce"], row["bearer_hash"].hex()), ec.ECDSA(hashes.SHA256()))
                except (InvalidSignature, ValueError, TypeError):
                    error = GatewayError(401, "invalid_enrollment_proof")
                if error is None:
                    # Revocation is authoritative even for a fresh proof. Do not turn a logged-out bearer back on.
                    if db.execute("SELECT 1 FROM revocations WHERE bearer_hash=? AND expires>?",
                                  (row["bearer_hash"], now)).fetchone() is not None:
                        error = GatewayError(403, "enrollment_revoked")
                    else:
                        existing = db.execute("""SELECT i.id,i.tenant,i.bearer_hash FROM enrollment_keys k
                            JOIN installations i ON i.id=k.installation WHERE k.fingerprint=?""", (row["fingerprint"],)).fetchone()
                        if existing is not None:
                            if existing["bearer_hash"] != row["bearer_hash"]:
                                error = GatewayError(409, "enrollment_conflict")
                            else:
                                installation, tenant = existing["id"], existing["tenant"]
                        elif db.execute("SELECT 1 FROM installations WHERE bearer_hash=?", (row["bearer_hash"],)).fetchone() is not None:
                            error = GatewayError(409, "enrollment_conflict")
                        elif db.execute("SELECT COUNT(*) FROM tenants").fetchone()[0] >= self.registry.limits.tenants:
                            error = GatewayError(503, "enrollment_capacity")
                        else:
                            tenant, installation = _id("ten_"), _id("ins_")
                            db.execute("INSERT INTO tenants VALUES(?,?)", (tenant, now))
                            db.execute("INSERT INTO installations VALUES(?,?,?,?,?)", (installation, tenant, row["bearer_hash"], row["name"], now))
                            db.execute("INSERT INTO enrollment_keys VALUES(?,?,?)", (row["fingerprint"], row["public_key"], installation))
                            # No device SIP object/account exists until the normal authenticated provisioning APIs run.
                    if error is None:
                        db.execute("UPDATE enrollment_challenges SET completed=?,signature_hash=?,installation=? WHERE id=?",
                                   (now, proof_hash, installation, row["id"]))
                        result = {"installation_id": installation, "tenant_id": tenant}
        if error is not None:
            raise error
        return result
