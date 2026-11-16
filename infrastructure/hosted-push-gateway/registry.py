"""Tenant-owned enrollment, encrypted SIP configuration and device registry.

Methods taking Principal are the public API boundary. Methods without Principal are trusted local worker APIs,
never public routes. The registry is not an indication that an upstream SIP registration has succeeded.
"""

import contextlib
import hashlib
import os
import re
import secrets
import sqlite3
import stat
import threading
import time
import uuid
from dataclasses import dataclass
from pathlib import Path

from crypto import Vault
from errors import GatewayError, require
from validation import ACCOUNT_ID, FCM_TOKEN, ProviderValidator, object_keys, public_provider, text


@dataclass(frozen=True)
class Principal:
    tenant_id: str
    installation_id: str


@dataclass(frozen=True)
class Limits:
    tenants: int = 50
    accounts_per_tenant: int = 3
    devices_per_tenant: int = 3
    pending_calls_per_account: int = 2


def _id(prefix: str) -> str:
    return prefix + secrets.token_hex(16)


def _hash(value: str) -> bytes:
    return hashlib.sha256(value.encode()).digest()


class Registry:
    def __init__(self, database: str, key: bytes, *, sip_host: str, sip_port: int = 5061,
                 validator=None, clock=time.time, limits=Limits()):
        require(bool(re.fullmatch(r"[a-zA-Z0-9.-]{1,253}", sip_host)), "invalid_gateway_host")
        require(type(sip_port) is int and 1 <= sip_port <= 65535, "invalid_gateway_port")
        self.sip_host, self.sip_port = sip_host, sip_port
        self.validator = validator or ProviderValidator()
        self.clock, self.limits = clock, limits
        self.vault = Vault(key)
        self._lock = threading.RLock()
        path = Path(database)
        path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        if path.exists() or path.is_symlink():
            info = os.stat(path, follow_symlinks=False)
            if not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077 or info.st_uid != os.getuid():
                raise ValueError("database must be a private regular file owned by this user")
        else:
            fd = os.open(path, os.O_RDWR | os.O_CREAT | os.O_EXCL, 0o600)
            os.close(fd)
        self._db = sqlite3.connect(database, timeout=5, check_same_thread=False, isolation_level=None)
        self._db.row_factory = sqlite3.Row
        self._db.execute("PRAGMA foreign_keys=ON")
        self._db.execute("PRAGMA journal_mode=WAL")
        self._db.execute("PRAGMA synchronous=FULL")
        if self._db.execute("PRAGMA user_version").fetchone()[0] not in (0, 1, 2, 3, 4, 5):
            self._db.close()
            raise ValueError("unsupported registry schema version")
        self._db.executescript("""
            CREATE TABLE IF NOT EXISTS tenants(id TEXT PRIMARY KEY, created INTEGER NOT NULL);
            CREATE TABLE IF NOT EXISTS invites(hash BLOB PRIMARY KEY, tenant TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
                expires INTEGER NOT NULL, consumed INTEGER);
            CREATE TABLE IF NOT EXISTS installations(id TEXT PRIMARY KEY, tenant TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
                bearer_hash BLOB NOT NULL UNIQUE, name TEXT NOT NULL, created INTEGER NOT NULL);
            CREATE TABLE IF NOT EXISTS accounts(id TEXT PRIMARY KEY, tenant TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
                label TEXT NOT NULL, revision INTEGER NOT NULL, config BLOB NOT NULL, status TEXT NOT NULL DEFAULT 'pending', client_account_id TEXT,
                activated INTEGER NOT NULL DEFAULT 0 CHECK(activated IN (0,1)),
                desired_enabled INTEGER NOT NULL DEFAULT 1 CHECK(desired_enabled IN (0,1)), observed_at INTEGER);
            CREATE TABLE IF NOT EXISTS devices(account TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
                installation TEXT NOT NULL REFERENCES installations(id) ON DELETE CASCADE, endpoint TEXT NOT NULL UNIQUE,
                revision INTEGER NOT NULL, secret BLOB NOT NULL, PRIMARY KEY(account,installation));
            CREATE TABLE IF NOT EXISTS tokens(installation TEXT PRIMARY KEY REFERENCES installations(id) ON DELETE CASCADE,
                hash BLOB NOT NULL UNIQUE, revision INTEGER NOT NULL, secret BLOB NOT NULL);
            CREATE TABLE IF NOT EXISTS calls(token TEXT PRIMARY KEY, account TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
                state TEXT NOT NULL, caller_name TEXT NOT NULL, caller_number TEXT NOT NULL, created INTEGER NOT NULL, expires INTEGER NOT NULL);
            CREATE TABLE IF NOT EXISTS metadata(key TEXT PRIMARY KEY, value INTEGER NOT NULL);
            CREATE TABLE IF NOT EXISTS vault_check(id INTEGER PRIMARY KEY CHECK(id=1), value BLOB NOT NULL);
            CREATE TABLE IF NOT EXISTS revocations(bearer_hash BLOB PRIMARY KEY, expires INTEGER NOT NULL);
            INSERT OR IGNORE INTO metadata(key,value) VALUES('generation',0);
            INSERT OR IGNORE INTO metadata(key,value) VALUES('applied_generation',-1);
        """)
        if "client_account_id" not in {row[1] for row in self._db.execute("PRAGMA table_info(accounts)")}:
            self._db.execute("ALTER TABLE accounts ADD COLUMN client_account_id TEXT")
        if "activated" not in {row[1] for row in self._db.execute("PRAGMA table_info(accounts)")}:
            self._db.execute("ALTER TABLE accounts ADD COLUMN activated INTEGER NOT NULL DEFAULT 0 CHECK(activated IN (0,1))")
        if "desired_enabled" not in {row[1] for row in self._db.execute("PRAGMA table_info(accounts)")}:
            self._db.execute("ALTER TABLE accounts ADD COLUMN desired_enabled INTEGER NOT NULL DEFAULT 1 CHECK(desired_enabled IN (0,1))")
        if "observed_at" not in {row[1] for row in self._db.execute("PRAGMA table_info(accounts)")}:
            self._db.execute("ALTER TABLE accounts ADD COLUMN observed_at INTEGER")
        self._db.execute("CREATE UNIQUE INDEX IF NOT EXISTS accounts_client_key ON accounts(tenant,client_account_id)")
        self._db.execute("PRAGMA user_version=5")
        try:
            with self._transaction():
                check = self._db.execute("SELECT value FROM vault_check WHERE id=1").fetchone()
                if check is None:
                    encrypted = self.vault.seal({"format": 1}, "system", "vault", "key-check", 1)
                    self._db.execute("INSERT INTO vault_check VALUES(1,?)", (encrypted,))
                else:
                    require(self.vault.open(check[0], "system", "vault", "key-check", 1) == {"format": 1}, "invalid_storage_key", 503)
        except Exception:
            self._db.close()
            raise ValueError("registry cannot be opened with this storage key") from None

    def close(self):
        with self._lock:
            self._db.close()

    @contextlib.contextmanager
    def _transaction(self):
        with self._lock:
            self._db.execute("BEGIN IMMEDIATE")
            try:
                yield
                self._db.execute("COMMIT")
            except BaseException:
                self._db.execute("ROLLBACK")
                raise

    def _changed(self):
        self._db.execute("UPDATE metadata SET value=value+1 WHERE key='generation'")

    def reset_configuration_applied(self):
        """Supervisor-only boot invalidation, before starting Asterisk or exposing the HTTP API.

        Opening a Registry must not reset this shared acknowledgement: API and AGI processes also open it.
        """
        with self._transaction():
            self._db.execute("UPDATE metadata SET value=-1 WHERE key='applied_generation'")

    def mark_configuration_applied(self, generation: int):
        """Trusted worker only, after native reload and generated endpoint verification succeed."""
        require(type(generation) is int and generation >= 0)
        with self._transaction():
            current = self._db.execute("SELECT value FROM metadata WHERE key='generation'").fetchone()[0]
            require(generation <= current, "invalid_configuration_generation", 503)
            self._db.execute("UPDATE metadata SET value=MAX(value,?) WHERE key='applied_generation'", (generation,))

    def configuration_applied(self, generation: int) -> bool:
        require(type(generation) is int and generation >= 0)
        with self._lock:
            return self._db.execute("SELECT value FROM metadata WHERE key='applied_generation'").fetchone()[0] >= generation

    def configuration_generation(self) -> int:
        """Safe generation receipt for mutation/revocation acknowledgement; never decrypt a render snapshot."""
        with self._lock:
            return self._db.execute("SELECT value FROM metadata WHERE key='generation'").fetchone()[0]

    def wait_for_configuration(self, generation: int, timeout: float) -> bool:
        """Bounded cross-process acknowledgement wait. Never hold a registry lock while waiting."""
        deadline = time.monotonic() + max(0.0, timeout)
        while True:
            if self.configuration_applied(generation):
                return True
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                return False
            time.sleep(min(0.025, remaining))

    def account_configuration_view(self, principal: Principal, account=None):
        """Owner-scoped credentials and native readiness, atomic across API/worker database connections."""
        with self._transaction():
            result = self.list_accounts(principal) if account is None else self.get_account(principal, account)
            generation = self._db.execute("SELECT value FROM metadata WHERE key='generation'").fetchone()[0]
            applied = self._db.execute("SELECT value FROM metadata WHERE key='applied_generation'").fetchone()[0]
            return generation, result, applied >= generation

    def _principal(self, principal: Principal):
        row = self._db.execute("SELECT 1 FROM installations WHERE id=? AND tenant=?", (principal.installation_id, principal.tenant_id)).fetchone()
        require(row is not None, "unauthorized", 401)

    def authenticate(self, bearer: str) -> Principal:
        require(isinstance(bearer, str) and re.fullmatch(r"dpi_[A-Za-z0-9_-]{43}", bearer) is not None, "unauthorized", 401)
        with self._lock:
            row = self._db.execute("SELECT id,tenant FROM installations WHERE bearer_hash=?", (_hash(bearer),)).fetchone()
            require(row is not None, "unauthorized", 401)
            return Principal(row["tenant"], row["id"])

    def create_invite(self, *, tenant_id=None, ttl_seconds=3600) -> str:
        """Offline administrator API only. An existing tenant ID explicitly pairs another device."""
        require(type(ttl_seconds) is int and 60 <= ttl_seconds <= 86400)
        with self._transaction():
            if tenant_id is None:
                self._db.execute("DELETE FROM tenants WHERE NOT EXISTS(SELECT 1 FROM installations i WHERE i.tenant=tenants.id) AND NOT EXISTS(SELECT 1 FROM invites v WHERE v.tenant=tenants.id AND v.consumed IS NULL AND v.expires>?)", (int(self.clock()),))
                require(self._db.execute("SELECT COUNT(*) FROM tenants").fetchone()[0] < self.limits.tenants, "tenant_limit", 409)
                tenant_id = _id("ten_")
                self._db.execute("INSERT INTO tenants VALUES(?,?)", (tenant_id, int(self.clock())))
            else:
                require(self._db.execute("SELECT 1 FROM tenants WHERE id=?", (tenant_id,)).fetchone() is not None, "not_found", 404)
            invite = "dgi_" + secrets.token_urlsafe(32)
            self._db.execute("INSERT INTO invites VALUES(?,?,?,NULL)", (_hash(invite), tenant_id, int(self.clock()) + ttl_seconds))
            return invite

    def _device(self, account: str, installation: str, tenant: str):
        endpoint = _id("dgp_")
        secret = self.vault.seal({"password": secrets.token_urlsafe(32)}, tenant, account + "/" + installation, "device-sip", 1)
        self._db.execute("INSERT INTO devices VALUES(?,?,?,?,?)", (account, installation, endpoint, 1, secret))

    def enroll(self, invite: str, installation_name: str = "Android") -> dict:
        require(isinstance(invite, str) and re.fullmatch(r"dgi_[A-Za-z0-9_-]{43}", invite) is not None, "invalid_invite", 401)
        text(installation_name, 80)
        with self._transaction():
            now = int(self.clock())
            row = self._db.execute("SELECT tenant FROM invites WHERE hash=? AND consumed IS NULL AND expires>?", (_hash(invite), now)).fetchone()
            require(row is not None, "invalid_invite", 401)
            tenant = row["tenant"]
            count = self._db.execute("SELECT COUNT(*) FROM installations WHERE tenant=?", (tenant,)).fetchone()[0]
            require(count < self.limits.devices_per_tenant, "device_limit", 409)
            installation, bearer = _id("ins_"), "dpi_" + secrets.token_urlsafe(32)
            self._db.execute("INSERT INTO installations VALUES(?,?,?,?,?)", (installation, tenant, _hash(bearer), installation_name, now))
            self._db.execute("UPDATE invites SET consumed=? WHERE hash=?", (now, _hash(invite)))
            for account in self._db.execute("SELECT id FROM accounts WHERE tenant=?", (tenant,)).fetchall():
                self._device(account["id"], installation, tenant)
            self._changed()
            return {"installation_id": installation, "tenant_id": tenant, "bearer": bearer}

    def _account(self, principal: Principal, account: str):
        self._principal(principal)
        require(isinstance(account, str) and ACCOUNT_ID.fullmatch(account) is not None, "not_found", 404)
        row = self._db.execute("SELECT * FROM accounts WHERE id=? AND tenant=?", (account, principal.tenant_id)).fetchone()
        require(row is not None, "not_found", 404)
        return row

    def _provider(self, row):
        return self.vault.open(row["config"], row["tenant"], row["id"], "provider", row["revision"])

    def _public_account(self, row, installation: str):
        device = self._db.execute("SELECT * FROM devices WHERE account=? AND installation=?", (row["id"], installation)).fetchone()
        require(device is not None, "not_found", 404)
        secret = self.vault.open(device["secret"], row["tenant"], row["id"] + "/" + installation, "device-sip", device["revision"])
        return {"id": row["id"], "client_account_id": row["client_account_id"], "revision": row["revision"], "label": row["label"],
                "provider": public_provider(self._provider(row)), "status": row["status"],
                "gateway": {"host": self.sip_host, "port": self.sip_port, "transport": "tls", "srtp": "mandatory",
                            "username": device["endpoint"], "password": secret["password"]}}

    @staticmethod
    def _provider_identity(provider: dict) -> dict:
        # Resolver results can legitimately change between an initial request and its retry.
        return {k: Registry._provider_identity(v) if isinstance(v, dict) else v
                for k, v in provider.items() if k != "resolved_addresses"}

    def create_account(self, principal: Principal, raw: dict, *, with_created=False):
        object_keys(raw, {"label", "provider", "client_account_id"}, {"provider"})
        client_key = raw.get("client_account_id")
        if client_key is not None:
            require(isinstance(client_key, str) and len(client_key) == 36)
            try:
                normalized = str(uuid.UUID(client_key))
            except ValueError:
                raise GatewayError(400, "invalid_client_account_id") from None
            require(normalized == client_key.lower(), "invalid_client_account_id")
            client_key = normalized
        # Reject unauthenticated/stale principals before DNS or other potentially costly work.
        with self._lock:
            self._principal(principal)
        provider = self.validator.provider(raw["provider"])
        label = text(raw.get("label", ""), 80, empty=True)
        with self._transaction():
            self._principal(principal)
            if client_key is not None:
                existing = self._db.execute("SELECT * FROM accounts WHERE tenant=? AND client_account_id=?", (principal.tenant_id, client_key)).fetchone()
                if existing is not None:
                    require(self._provider_identity(self._provider(existing)) == self._provider_identity(provider), "idempotency_conflict", 409)
                    result = self._public_account(existing, principal.installation_id)
                    return (result, False) if with_created else result
            count = self._db.execute("SELECT COUNT(*) FROM accounts WHERE tenant=?", (principal.tenant_id,)).fetchone()[0]
            require(count < self.limits.accounts_per_tenant, "account_limit", 409)
            account = _id("acc_")
            secret = self.vault.seal(provider, principal.tenant_id, account, "provider", 1)
            self._db.execute("INSERT INTO accounts(id,tenant,label,revision,config,status,client_account_id) VALUES(?,?,?,?,?,'pending',?)", (account, principal.tenant_id, label, 1, secret, client_key))
            for installation in self._db.execute("SELECT id FROM installations WHERE tenant=?", (principal.tenant_id,)).fetchall():
                self._device(account, installation["id"], principal.tenant_id)
            self._changed()
            result = self._public_account(self._account(principal, account), principal.installation_id)
            return (result, True) if with_created else result

    def list_accounts(self, principal: Principal) -> list:
        with self._lock:
            self._principal(principal)
            rows = self._db.execute("SELECT * FROM accounts WHERE tenant=? ORDER BY id", (principal.tenant_id,)).fetchall()
            return [self._public_account(row, principal.installation_id) for row in rows]

    def get_account(self, principal: Principal, account: str) -> dict:
        with self._lock:
            return self._public_account(self._account(principal, account), principal.installation_id)

    def update_account(self, principal: Principal, account: str, raw: dict) -> dict:
        object_keys(raw, {"label", "provider"}, {"provider"})
        with self._lock:
            self._account(principal, account)
        provider = self.validator.provider(raw["provider"])
        if "label" in raw:
            text(raw["label"], 80, empty=True)
        with self._transaction():
            row = self._account(principal, account)
            revision = row["revision"] + 1
            secret = self.vault.seal(provider, principal.tenant_id, account, "provider", revision)
            self._db.execute("UPDATE accounts SET revision=?,config=?,label=?,status='pending',activated=0,observed_at=NULL WHERE id=? AND tenant=?",
                             (revision, secret, raw.get("label", row["label"]), account, principal.tenant_id))
            self._changed()
            return self._public_account(self._account(principal, account), principal.installation_id)

    def _account_status(self, row) -> dict:
        generation = self._db.execute("SELECT value FROM metadata WHERE key='generation'").fetchone()[0]
        applied = self._db.execute("SELECT value FROM metadata WHERE key='applied_generation'").fetchone()[0]
        return {"id": row["id"], "revision": row["revision"], "desired_enabled": bool(row["desired_enabled"]),
                "provider_status": row["status"], "observed_at": row["observed_at"],
                "configuration_ready": applied >= generation}

    def account_status(self, principal: Principal, account: str) -> dict:
        """Owner-scoped availability only. Never return provider or device credentials from status polling."""
        with self._transaction():
            return self._account_status(self._account(principal, account))

    def set_account_enabled(self, principal: Principal, account: str, enabled: bool) -> dict:
        """Persist Offline without deleting ownership/secrets or silently switching a phone to direct SIP."""
        require(type(enabled) is bool)
        with self._transaction():
            row = self._account(principal, account)
            if bool(row["desired_enabled"]) != enabled:
                revision = row["revision"] + 1
                # Provider encryption authenticates the revision. A state-only revision still needs a new seal.
                secret = self.vault.seal(self._provider(row), principal.tenant_id, account, "provider", revision)
                self._db.execute("UPDATE accounts SET desired_enabled=?,revision=?,config=?,status='pending',"
                                 "activated=0,observed_at=NULL WHERE id=? AND tenant=?",
                                 (int(enabled), revision, secret, account, principal.tenant_id))
                if not enabled:
                    self._db.execute("UPDATE calls SET state='cancelled' WHERE account=? AND state='pending'", (account,))
                self._changed()
            return self._account_status(self._account(principal, account))

    def delete_account(self, principal: Principal, account: str):
        with self._transaction():
            self._account(principal, account)
            self._db.execute("DELETE FROM accounts WHERE id=? AND tenant=?", (account, principal.tenant_id))
            self._changed()

    def register_token(self, principal: Principal, token: str):
        require(isinstance(token, str) and FCM_TOKEN.fullmatch(token) is not None)
        with self._transaction():
            self._principal(principal)
            existing = self._db.execute("SELECT revision FROM tokens WHERE installation=?", (principal.installation_id,)).fetchone()
            revision = existing[0] + 1 if existing else 1
            encrypted = self.vault.seal({"token": token}, principal.tenant_id, principal.installation_id, "fcm-token", revision)
            try:
                self._db.execute("INSERT INTO tokens VALUES(?,?,?,?) ON CONFLICT(installation) DO UPDATE SET hash=excluded.hash,revision=excluded.revision,secret=excluded.secret",
                                 (principal.installation_id, _hash(token), revision, encrypted))
            except sqlite3.IntegrityError:
                raise GatewayError(409, "token_already_registered") from None

    def delete_token(self, principal: Principal):
        with self._transaction():
            self._principal(principal)
            self._db.execute("DELETE FROM tokens WHERE installation=?", (principal.installation_id,))

    def revoke_installation(self, principal: Principal):
        with self._transaction():
            self._principal(principal)
            self._revoke_installation(principal)

    def _revoke_installation(self, principal: Principal):
        row = self._db.execute("SELECT bearer_hash FROM installations WHERE id=? AND tenant=?", (principal.installation_id, principal.tenant_id)).fetchone()
        require(row is not None, "unauthorized", 401)
        now = int(self.clock())
        self._db.execute("DELETE FROM revocations WHERE expires<=?", (now,))
        # Admin-issued invitations bound issuance. Cap durable retry records independently of that policy.
        count = self._db.execute("SELECT COUNT(*) FROM revocations").fetchone()[0]
        if count >= 16384:
            self._db.execute("DELETE FROM revocations WHERE bearer_hash IN (SELECT bearer_hash FROM revocations ORDER BY expires LIMIT ?)", (count - 16383,))
        self._db.execute("INSERT INTO revocations VALUES(?,?)", (row["bearer_hash"], now + 30 * 86400))
        self._db.execute("DELETE FROM installations WHERE id=? AND tenant=?", (principal.installation_id, principal.tenant_id))
        if not self._db.execute("SELECT 1 FROM installations WHERE tenant=?", (principal.tenant_id,)).fetchone():
            self._db.execute("DELETE FROM tenants WHERE id=?", (principal.tenant_id,))
        self._changed()

    def revoke_bearer(self, bearer: str):
        """Only DELETE /v1/installation may use revocation tombstones; they grant no normal access."""
        require(isinstance(bearer, str) and re.fullmatch(r"dpi_[A-Za-z0-9_-]{43}", bearer) is not None, "unauthorized", 401)
        hashed = _hash(bearer)
        with self._transaction():
            now = int(self.clock())
            self._db.execute("DELETE FROM revocations WHERE expires<=?", (now,))
            row = self._db.execute("SELECT id,tenant FROM installations WHERE bearer_hash=?", (hashed,)).fetchone()
            if row is None:
                require(self._db.execute("SELECT 1 FROM revocations WHERE bearer_hash=? AND expires>?", (hashed, now)).fetchone() is not None, "unauthorized", 401)
                return
            self._revoke_installation(Principal(row["tenant"], row["id"]))

    def maintenance(self):
        """Trusted periodic cleanup; no caller/device details are emitted."""
        with self._transaction():
            now = int(self.clock())
            self._db.execute("DELETE FROM revocations WHERE expires<=?", (now,))
            self._db.execute("DELETE FROM calls WHERE expires<=?", (now - 300,))

    def push_targets(self, account_id: str) -> list:
        with self._lock:
            rows = self._db.execute("SELECT i.id,i.tenant,t.revision,t.secret,d.endpoint FROM accounts a JOIN devices d ON d.account=a.id JOIN installations i ON i.id=d.installation JOIN tokens t ON t.installation=i.id WHERE a.id=? AND a.desired_enabled=1 ORDER BY i.id", (account_id,)).fetchall()
            return [{"installation_id": row["id"], "provider": "fcm", "gateway_username": row["endpoint"],
                     "token": self.vault.open(row["secret"], row["tenant"], row["id"], "fcm-token", row["revision"])["token"]} for row in rows]

    def remove_push_token(self, installation_id: str, expected_token: str) -> bool:
        with self._transaction():
            return self._db.execute("DELETE FROM tokens WHERE installation=? AND hash=?", (installation_id, _hash(expected_token))).rowcount == 1

    def account_device_endpoints(self, account_id: str) -> list:
        with self._lock:
            return [row[0] for row in self._db.execute("SELECT d.endpoint FROM devices d JOIN accounts a ON a.id=d.account WHERE d.account=? AND a.desired_enabled=1 ORDER BY d.endpoint", (account_id,)).fetchall()]

    def account_call_enabled(self, account_id: str) -> bool:
        with self._lock:
            return self._db.execute("SELECT 1 FROM accounts WHERE id=? AND desired_enabled=1", (account_id,)).fetchone() is not None

    def push_target_allowed(self, account_id: str, installation_id: str, endpoint: str, expected_token: str) -> bool:
        """Recheck queued fanout against current account/device/token ownership immediately before sending."""
        with self._lock:
            return self._db.execute("SELECT 1 FROM accounts a JOIN devices d ON d.account=a.id "
                                    "JOIN installations i ON i.id=d.installation JOIN tokens t ON t.installation=i.id "
                                    "WHERE a.id=? AND a.desired_enabled=1 AND i.id=? AND d.endpoint=? AND t.hash=?",
                                    (account_id, installation_id, endpoint, _hash(expected_token))).fetchone() is not None

    def set_account_status(self, account_id: str, status: str, *, expected_revision=None, observed=False) -> bool:
        """Trusted local reconciler only; Registered requires executed Asterisk registration evidence."""
        require(status in ("pending", "registered", "failed", "disabled"))
        with self._transaction():
            row = self._db.execute("SELECT * FROM accounts WHERE id=?", (account_id,)).fetchone()
            if row is None:
                return False
            if status in ("registered", "failed") and (not row["desired_enabled"] or not row["activated"]):
                return False
            if status == "disabled" and (row["desired_enabled"] or not observed or not self.configuration_applied(
                    self._db.execute("SELECT value FROM metadata WHERE key='generation'").fetchone()[0])):
                return False
            observed_at = int(self.clock()) if observed else None
            if expected_revision is not None:
                require(type(expected_revision) is int and expected_revision >= 1)
                return self._db.execute("UPDATE accounts SET status=?,observed_at=? WHERE id=? AND revision=?", (status, observed_at, account_id, expected_revision)).rowcount == 1
            return self._db.execute("UPDATE accounts SET status=?,observed_at=? WHERE id=?", (status, observed_at, account_id)).rowcount == 1

    def activate_account(self, account_id: str, expected_revision: int, *, verified_endpoint: str) -> bool:
        """Trusted worker only, after observing an authenticated TLS contact for this exact device/account.

        An endpoint ID from another tenant/account, a missing push token or a stale provider revision must never
        trigger registration. The worker owns TLS observation; the registry independently enforces ownership,
        an enrolled push target, and revision. Token presence does not itself prove Google delivery.
        """
        require(isinstance(account_id, str) and ACCOUNT_ID.fullmatch(account_id) is not None)
        require(type(expected_revision) is int and expected_revision >= 1)
        require(isinstance(verified_endpoint, str) and re.fullmatch(r"dgp_[0-9a-f]{32}", verified_endpoint) is not None)
        with self._transaction():
            changed = self._db.execute("UPDATE accounts SET activated=1,status='pending',observed_at=NULL WHERE id=? AND revision=? AND desired_enabled=1 AND activated=0 AND EXISTS(SELECT 1 FROM devices d JOIN tokens t ON t.installation=d.installation WHERE d.account=accounts.id AND d.endpoint=?)",
                                       (account_id, expected_revision, verified_endpoint)).rowcount == 1
            if changed:
                self._changed()
            return changed

    def create_call(self, account_id: str, caller_name: str, caller_number: str, ttl_seconds=60, call_token=None) -> dict:
        text(caller_name, 256, empty=True)
        text(caller_number, 256, empty=True)
        require(type(ttl_seconds) is int and 1 <= ttl_seconds <= 120)
        token = str(uuid.UUID(call_token)) if call_token is not None else str(uuid.uuid4())
        with self._transaction():
            row = self._db.execute("SELECT desired_enabled FROM accounts WHERE id=?", (account_id,)).fetchone()
            require(row is not None, "not_found", 404)
            require(bool(row["desired_enabled"]), "account_disabled", 409)
            now = int(self.clock())
            self._db.execute("DELETE FROM calls WHERE expires<=?", (now - 300,))
            count = self._db.execute("SELECT COUNT(*) FROM calls WHERE account=? AND state='pending' AND expires>?", (account_id, now)).fetchone()[0]
            require(count < self.limits.pending_calls_per_account, "call_limit", 409)
            self._db.execute("INSERT INTO calls VALUES(?,?,'pending',?,?,?,?)", (token, account_id, caller_name, caller_number, now, now + ttl_seconds))
            return dict(self._db.execute("SELECT token AS call_token,account AS account_id,state,caller_name,caller_number,created AS created_at,expires AS expires_at FROM calls WHERE token=?", (token,)).fetchone())

    def get_call(self, call_token: str):
        with self._lock:
            row = self._db.execute("SELECT token AS call_token,account AS account_id,state,caller_name,caller_number,created AS created_at,expires AS expires_at FROM calls WHERE token=?", (call_token,)).fetchone()
            if row is None:
                return None
            result = dict(row)
            if result["state"] == "pending" and result["expires_at"] <= int(self.clock()):
                result["state"] = "expired"
            return result

    def owned_call(self, principal: Principal, call_token: str) -> dict:
        with self._lock:
            self._principal(principal)
            result = self.get_call(call_token)
            require(result is not None, "not_found", 404)
            self._account(principal, result["account_id"])
            return result

    def mark_call(self, call_token: str, state: str) -> bool:
        require(state in ("answered", "cancelled", "ended", "failed", "expired"))
        with self._transaction():
            return self._db.execute("UPDATE calls SET state=? WHERE token=? AND state='pending'", (state, call_token)).rowcount == 1

    def end_call(self, call_token: str, reason="cancelled") -> bool:
        return self.mark_call(call_token, reason)

    def render_snapshot(self) -> dict:
        """Trusted renderer-only plaintext view. Never serialize to HTTP, logs or persistent storage."""
        with self._transaction():
            accounts = []
            for row in self._db.execute("SELECT * FROM accounts ORDER BY id").fetchall():
                devices = []
                for device in self._db.execute("SELECT * FROM devices WHERE account=? ORDER BY endpoint", (row["id"],)).fetchall():
                    secret = self.vault.open(device["secret"], row["tenant"], row["id"] + "/" + device["installation"], "device-sip", device["revision"])
                    devices.append({"endpoint": device["endpoint"], "password": secret["password"]})
                accounts.append({"id": row["id"], "tenant": row["tenant"], "revision": row["revision"], "activated": bool(row["activated"]),
                                 "desired_enabled": bool(row["desired_enabled"]), "provider": self._provider(row), "devices": devices})
            return {"generation": self._db.execute("SELECT value FROM metadata WHERE key='generation'").fetchone()[0], "accounts": accounts}
