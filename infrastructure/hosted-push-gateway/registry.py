"""Tenant-owned enrollment, encrypted SIP configuration and device registry.

Methods taking Principal are the public API boundary. Methods without Principal are trusted local worker APIs,
never public routes. The registry is not an indication that an upstream SIP registration has succeeded.
"""

import contextlib
import functools
import hashlib
import hmac
import json
import ipaddress
import math
import os
import re
import secrets
import sqlite3
import stat
import threading
import unicodedata
import time
import uuid
from dataclasses import dataclass
from pathlib import Path

from crypto import Vault
from errors import GatewayError, require
from validation import ACCOUNT_ID, FCM_TOKEN, ProviderValidator, display_text, object_keys, public_ip, public_provider, text

REALTIME_LEASE_SECONDS = 3
MAX_ACCOUNT_MEMBERS = 8
MAX_DIRECT_REGISTRATION_EPOCH = 2**63 - 1
HANDOFF_OFFER_SECONDS = 20
HANDOFF_CLAIM_SECONDS = 12
HANDOFF_LISTING_SECONDS = 10
MAX_HANDOFF_TARGETS = 7
HANDOFF_ID = re.compile(r"hof_[0-9a-f]{32}\Z")
HANDOFF_SLOT = re.compile(r"[0-9*#+]{1,32}\Z")


def credential_proof(host: str, username: str, auth_username: str, password: str) -> str:
    """Password-equivalent proof; never persist, return, log, or use as an unkeyed database verifier."""
    try:
        canonical = str(ipaddress.ip_address(host))
    except ValueError:
        canonical = host.encode("idna").decode("ascii").lower().rstrip(".")
    encoded = [value.encode("utf-8") for value in (canonical, username, auth_username or username, password)]
    message = b"DRINGGPHONE-ACCOUNT-V1\n" + b"".join(str(len(value)).encode("ascii") + b":" + value for value in encoded)
    return hashlib.sha256(message).hexdigest()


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


def _scrubbed(method):
    """Run a handoff operation, then (outside any transaction) truncate the WAL if personal data was erased."""
    @functools.wraps(method)
    def wrapper(self, *args, **kwargs):
        try:
            return method(self, *args, **kwargs)
        finally:
            self._scrub_wal()
    return wrapper


def _display_name(kind: str, *candidates: str) -> str:
    """Handoff output only: strip control/format/separator characters; the first non-empty candidate wins."""
    for name in candidates:
        cleaned = "".join(c for c in name if unicodedata.category(c) not in ("Cc", "Cf", "Zl", "Zp"))
        if cleaned.strip():
            return cleaned
    return "Desktop" if kind == "desktop" else "Android"  # "Android" is the service's default installation name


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
        self._presence_key = hmac.new(key, b"dringg-presence-account-index-v1", hashlib.sha256).digest()
        self._lock = threading.RLock()
        self._wal_dirty = False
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
        # Deleted handoff slots/caller details must not linger in free pages.
        self._db.execute("PRAGMA secure_delete=ON")
        if self._db.execute("PRAGMA user_version").fetchone()[0] not in (0, 1, 2, 3, 4, 5, 6, 7, 8, 9):
            self._db.close()
            raise ValueError("unsupported registry schema version")
        self._db.executescript("""
            CREATE TABLE IF NOT EXISTS tenants(id TEXT PRIMARY KEY, created INTEGER NOT NULL);
            CREATE TABLE IF NOT EXISTS invites(hash BLOB PRIMARY KEY, tenant TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
                expires INTEGER NOT NULL, consumed INTEGER);
            CREATE TABLE IF NOT EXISTS installations(id TEXT PRIMARY KEY, tenant TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
                bearer_hash BLOB NOT NULL UNIQUE, name TEXT NOT NULL, created INTEGER NOT NULL);
            CREATE TABLE IF NOT EXISTS pairing_redemptions(invite_hash BLOB PRIMARY KEY,
                installation TEXT NOT NULL UNIQUE REFERENCES installations(id) ON DELETE CASCADE);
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
            CREATE TABLE IF NOT EXISTS presence_accounts(id TEXT PRIMARY KEY, identity_hash BLOB NOT NULL UNIQUE);
            CREATE TABLE IF NOT EXISTS presence_members(account TEXT NOT NULL REFERENCES presence_accounts(id) ON DELETE CASCADE,
                installation TEXT NOT NULL REFERENCES installations(id) ON DELETE CASCADE,
                client_account_id TEXT NOT NULL,label TEXT NOT NULL,mode TEXT NOT NULL CHECK(mode IN ('direct','gateway')),
                PRIMARY KEY(account,installation),UNIQUE(installation,client_account_id));
            CREATE TABLE IF NOT EXISTS presence_aliases(installation TEXT NOT NULL REFERENCES installations(id) ON DELETE CASCADE,
                client_account_id TEXT NOT NULL,account TEXT NOT NULL REFERENCES presence_accounts(id) ON DELETE CASCADE,label TEXT NOT NULL,
                PRIMARY KEY(installation,client_account_id));
            CREATE TABLE IF NOT EXISTS upstream_refresh_requests(account TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
                revision INTEGER NOT NULL,endpoint TEXT NOT NULL,request TEXT NOT NULL);
            CREATE TABLE IF NOT EXISTS master_preferences(account TEXT PRIMARY KEY REFERENCES presence_accounts(id) ON DELETE CASCADE,
                installation TEXT NOT NULL REFERENCES installations(id) ON DELETE CASCADE);
            CREATE TABLE IF NOT EXISTS realtime_devices(installation TEXT PRIMARY KEY REFERENCES installations(id) ON DELETE CASCADE,
                kind TEXT NOT NULL CHECK(kind IN ('desktop','mobile')), name TEXT NOT NULL, expires REAL NOT NULL);
            CREATE TABLE IF NOT EXISTS realtime_ready(installation TEXT NOT NULL REFERENCES installations(id) ON DELETE CASCADE,
                account TEXT NOT NULL REFERENCES presence_accounts(id) ON DELETE CASCADE, PRIMARY KEY(installation,account));
            CREATE TABLE IF NOT EXISTS realtime_intent(installation TEXT PRIMARY KEY REFERENCES installations(id) ON DELETE CASCADE);
            CREATE TABLE IF NOT EXISTS realtime_enabled(installation TEXT NOT NULL REFERENCES installations(id) ON DELETE CASCADE,
                account TEXT NOT NULL REFERENCES presence_accounts(id) ON DELETE CASCADE, PRIMARY KEY(installation,account));
            INSERT OR IGNORE INTO metadata(key,value) VALUES('generation',0);
            INSERT OR IGNORE INTO metadata(key,value) VALUES('applied_generation',-1);
            INSERT OR IGNORE INTO metadata(key,value) VALUES('realtime_revision',0);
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
        self._db.execute("CREATE INDEX IF NOT EXISTS revocations_expires ON revocations(expires)")
        self._db.execute("CREATE INDEX IF NOT EXISTS calls_expires ON calls(expires)")
        self._db.execute("CREATE INDEX IF NOT EXISTS devices_installation ON devices(installation)")
        try:
            with self._transaction():
                check = self._db.execute("SELECT value FROM vault_check WHERE id=1").fetchone()
                if check is None:
                    encrypted = self.vault.seal({"format": 1}, "system", "vault", "key-check", 1)
                    self._db.execute("INSERT INTO vault_check VALUES(1,?)", (encrypted,))
                else:
                    require(self.vault.open(check[0], "system", "vault", "key-check", 1) == {"format": 1}, "invalid_storage_key", 503)
                # This schema9 addition must not mutate an existing database on a wrong-key open.
                self._db.execute("CREATE TABLE IF NOT EXISTS direct_registration_epochs("
                    "account TEXT PRIMARY KEY REFERENCES presence_accounts(id) ON DELETE CASCADE,"
                    "epoch INTEGER NOT NULL CHECK(typeof(epoch)='integer' AND epoch>=0 AND epoch<=9223372036854775807))")
                # Device-to-device call handoff. Slot and caller details are deleted when a handoff finishes/leaves the listing.
                self._db.execute("CREATE TABLE IF NOT EXISTS handoffs(id TEXT PRIMARY KEY,"
                    "account TEXT NOT NULL REFERENCES presence_accounts(id) ON DELETE CASCADE,"
                    "source TEXT NOT NULL REFERENCES installations(id) ON DELETE CASCADE,"
                    "state TEXT NOT NULL CHECK(state IN ('offered','claimed','completed','failed','declined','cancelled','expired')),"
                    "slot TEXT,caller_name TEXT NOT NULL,caller_number TEXT NOT NULL,"
                    "claimed_by TEXT REFERENCES installations(id) ON DELETE SET NULL,"
                    "expires REAL NOT NULL,claim_deadline REAL,finished REAL)")
                self._db.execute("CREATE UNIQUE INDEX IF NOT EXISTS handoffs_live ON handoffs(account,source) "
                    "WHERE state IN ('offered','claimed')")
                self._db.execute("CREATE TABLE IF NOT EXISTS handoff_targets("
                    "handoff TEXT NOT NULL REFERENCES handoffs(id) ON DELETE CASCADE,"
                    "installation TEXT NOT NULL REFERENCES installations(id) ON DELETE CASCADE,"
                    "declined INTEGER NOT NULL DEFAULT 0 CHECK(declined IN (0,1)),PRIMARY KEY(handoff,installation))")
                self._db.execute("CREATE INDEX IF NOT EXISTS handoff_targets_installation ON handoff_targets(installation)")
                self._db.execute("CREATE TABLE IF NOT EXISTS handoff_revisions("
                    "installation TEXT PRIMARY KEY REFERENCES installations(id) ON DELETE CASCADE,"
                    "value INTEGER NOT NULL CHECK(value>=0),digest BLOB NOT NULL)")
                self._migrate_presence()
                # Never advance the durable schema marker when the supplied storage key cannot open this database.
                self._db.execute("PRAGMA user_version=9")
        except Exception:
            self._db.close()
            raise ValueError("registry cannot be opened with this storage key") from None

    def close(self):
        with self._lock:
            self._db.close()

    def _proof_index(self, proof: str) -> bytes:
        require(isinstance(proof, str) and re.fullmatch(r"[0-9a-f]{64}", proof) is not None)
        return hmac.new(self._presence_key, bytes.fromhex(proof), hashlib.sha256).digest()

    def _provider_index(self, provider: dict) -> bytes:
        return self._proof_index(credential_proof(provider["host"], provider["username"],
                                                provider["auth_username"], provider["password"]))

    def _migrate_presence(self):
        for account in self._db.execute("SELECT * FROM accounts ORDER BY id").fetchall():
            if self._db.execute("SELECT 1 FROM presence_accounts WHERE id=?", (account["id"],)).fetchone() is None:
                identity = self._provider_index(self._provider(account))
                # Never silently merge legacy upstream registrations or invalidate cached generated device secrets.
                require(self._db.execute("SELECT 1 FROM presence_accounts WHERE identity_hash=?", (identity,)).fetchone() is None,
                        "legacy_account_identity_conflict", 503)
                self._db.execute("INSERT INTO presence_accounts VALUES(?,?)", (account["id"], identity))
            for device in self._db.execute("SELECT installation FROM devices WHERE account=?", (account["id"],)).fetchall():
                local = account["client_account_id"] or str(uuid.UUID(account["id"][4:]))
                self._db.execute("INSERT OR IGNORE INTO presence_members VALUES(?,?,?,?, 'gateway')",
                                 (account["id"], device["installation"], local, account["label"]))
        self._db.execute("INSERT OR IGNORE INTO presence_aliases SELECT installation,client_account_id,account,label FROM presence_members")
        for name in ("realtime_ready", "realtime_enabled"):
            if any(row[2] == "accounts" for row in self._db.execute("PRAGMA foreign_key_list(" + name + ")")):
                self._db.execute("CREATE TABLE " + name + "_v7(installation TEXT NOT NULL REFERENCES installations(id) ON DELETE CASCADE,"
                                 "account TEXT NOT NULL REFERENCES presence_accounts(id) ON DELETE CASCADE,PRIMARY KEY(installation,account))")
                self._db.execute("INSERT INTO " + name + "_v7 SELECT installation,account FROM " + name)
                self._db.execute("DROP TABLE " + name)
                self._db.execute("ALTER TABLE " + name + "_v7 RENAME TO " + name)

    @staticmethod
    def _client_key(value):
        require(isinstance(value, str) and len(value) == 36)
        try:
            normalized = str(uuid.UUID(value))
        except ValueError:
            raise GatewayError(400, "invalid_client_account_id") from None
        require(normalized == value.lower(), "invalid_client_account_id")
        return normalized

    def _membership(self, principal: Principal, account: str):
        self._principal(principal)
        require(isinstance(account, str) and ACCOUNT_ID.fullmatch(account) is not None, "not_found", 404)
        row = self._db.execute("SELECT * FROM presence_members WHERE account=? AND installation=?",
                               (account, principal.installation_id)).fetchone()
        require(row is not None, "not_found", 404)
        return row

    def _forget_unused_account(self, account: str):
        self._wal_dirty = True  # account removal cascades to handoffs (slot, caller name/number)
        if self._db.execute("SELECT 1 FROM devices WHERE account=?", (account,)).fetchone() is None:
            self._db.execute("DELETE FROM accounts WHERE id=?", (account,))
        if self._db.execute("SELECT 1 FROM presence_members WHERE account=?", (account,)).fetchone() is None:
            self._db.execute("DELETE FROM presence_accounts WHERE id=?", (account,))

    def _direct_registration_withdrawn(self, installation: str, accounts=None):
        """Transaction-only: explicit enabled direct-member withdrawal, never a readiness/lease change.

        The account-scoped monotonic token contains no device identity or credential. Saturation cannot
        wrap/reuse a token; an exhausted token remains at its signed SQLite integer maximum.
        """
        if accounts is not None and not accounts:
            return
        for row in self._db.execute("SELECT m.account FROM presence_members m JOIN realtime_enabled e "
                "ON e.account=m.account AND e.installation=m.installation "
                "WHERE m.installation=? AND m.mode='direct'", (installation,)).fetchall():
            if accounts is None or row["account"] in accounts:
                self._db.execute("INSERT INTO direct_registration_epochs VALUES(?,1) ON CONFLICT(account) DO UPDATE SET "
                    "epoch=MIN(epoch+CASE WHEN epoch<? THEN 1 ELSE 0 END,?)",
                    (row["account"], MAX_DIRECT_REGISTRATION_EPOCH, MAX_DIRECT_REGISTRATION_EPOCH))

    @_scrubbed
    def associate_presence(self, principal: Principal, raw: dict) -> dict:
        object_keys(raw, {"accounts"}, {"accounts"})
        require(isinstance(raw["accounts"], list) and len(raw["accounts"]) <= self.limits.accounts_per_tenant)
        claims = []
        for item in raw["accounts"]:
            object_keys(item, {"client_account_id", "label", "proof"}, {"client_account_id", "label", "proof"})
            claims.append((self._client_key(item["client_account_id"]), text(item["label"], 80, empty=True), self._proof_index(item["proof"])))
        require(len({item[0] for item in claims}) == len(claims))
        with self._transaction():
            self._principal(principal)
            previous = {row["account"]: dict(row) for row in self._db.execute("SELECT * FROM presence_members WHERE installation=?",
                                                                            (principal.installation_id,)).fetchall()}
            wanted = []
            aliases = []
            modes = {}
            for local, label, identity in claims:
                row = self._db.execute("SELECT id FROM presence_accounts WHERE identity_hash=?", (identity,)).fetchone()
                account = row[0] if row is not None else _id("acc_")
                if row is None:
                    self._db.execute("INSERT INTO presence_accounts VALUES(?,?)", (account, identity))
                count = self._db.execute("SELECT COUNT(*) FROM presence_members WHERE account=? AND installation!=?",
                                         (account, principal.installation_id)).fetchone()[0]
                require(count < MAX_ACCOUNT_MEMBERS, "device_limit", 409)
                gateway = self._db.execute("SELECT 1 FROM devices WHERE account=? AND installation=?", (account, principal.installation_id)).fetchone()
                mode = "gateway" if gateway else "direct"
                if account not in modes:
                    wanted.append((account, principal.installation_id, local, label, mode))
                    modes[account] = mode
                aliases.append((principal.installation_id, local, account, label))
            keep = {item[0] for item in wanted}
            changed = False
            self._direct_registration_withdrawn(principal.installation_id, previous.keys() - keep)
            for account in previous.keys() - keep:
                self._db.execute("DELETE FROM devices WHERE account=? AND installation=?", (account, principal.installation_id))
                for table in ("presence_members", "realtime_ready", "realtime_enabled"):
                    self._db.execute("DELETE FROM " + table + " WHERE account=? AND installation=?", (account, principal.installation_id))
                self._forget_unused_account(account)
                changed = True
            # Delete/upsert memberships as a batch so swapping two local UUID bindings is atomic and conflict-free.
            self._db.execute("DELETE FROM presence_members WHERE installation=?", (principal.installation_id,))
            self._wal_dirty = True  # membership removal voids the installation's live handoffs on the next sweep
            self._db.executemany("INSERT INTO presence_members VALUES(?,?,?,?,?)", wanted)
            old_aliases = [tuple(row) for row in self._db.execute("SELECT installation,client_account_id,account,label FROM presence_aliases WHERE installation=? ORDER BY client_account_id", (principal.installation_id,))]
            self._db.execute("DELETE FROM presence_aliases WHERE installation=?", (principal.installation_id,))
            self._db.executemany("INSERT INTO presence_aliases VALUES(?,?,?,?)", aliases)
            changed = changed or any(previous.get(item[0]) != dict(zip(("account", "installation", "client_account_id", "label", "mode"), item)) for item in wanted)
            changed = changed or sorted(aliases) != old_aliases
            if changed:
                self._changed()
            return {"accounts": [{"id": item[2], "client_account_id": item[1], "label": item[3], "mode": modes[item[2]]} for item in aliases]}

    def attach_presence_route(self, principal: Principal, raw: dict) -> str:
        """Reuse an already-consented hosted provider for this proved account only; never upload provider credentials."""
        object_keys(raw, {"account_id"}, {"account_id"})
        account = raw["account_id"]
        with self._transaction():
            self._membership(principal, account)
            row = self._db.execute("SELECT * FROM accounts WHERE id=?", (account,)).fetchone()
            require(row is not None, "not_found", 404)
            require(bool(row["desired_enabled"]), "account_disabled", 409)
            if self._db.execute("SELECT 1 FROM devices WHERE account=? AND installation=?", (account, principal.installation_id)).fetchone() is None:
                # Stop treating an old direct registration as ready during the generated-route handoff.
                self._db.execute("DELETE FROM realtime_ready WHERE account=? AND installation=?", (account, principal.installation_id))
                self._device(account, principal.installation_id, row["tenant"])
                self._changed()
            return account

    @contextlib.contextmanager
    def _transaction(self):
        with self._lock:
            self._db.execute("BEGIN IMMEDIATE")
            try:
                yield
                self._db.execute("COMMIT")
            except BaseException:
                if self._db.in_transaction:
                    self._db.execute("ROLLBACK")
                raise

    @contextlib.contextmanager
    def _read_transaction(self):
        with self._lock:
            self._db.execute("BEGIN DEFERRED")
            try:
                yield
                self._db.execute("COMMIT")
            except BaseException:
                if self._db.in_transaction:
                    self._db.execute("ROLLBACK")
                raise

    def _changed(self):
        self._wal_dirty = True  # account/device mutations may cascade-delete or void handoffs
        self._db.execute("UPDATE metadata SET value=value+1 WHERE key='generation'")
        self._realtime_changed()

    def _realtime_changed(self):
        self._db.execute("UPDATE metadata SET value=value+1 WHERE key='realtime_revision'")

    def reset_realtime(self):
        """HTTP-service startup only; other API/worker Registry opens must preserve live leases."""
        with self._transaction():
            self._db.execute("UPDATE realtime_devices SET expires=0")
            self._realtime_changed()

    def pairing_invite(self, principal: Principal) -> dict:
        with self._transaction():
            self._principal(principal)
            now = int(self.clock())
            self._db.execute("DELETE FROM invites WHERE expires<=? OR consumed IS NOT NULL", (now,))
            require(self._db.execute("SELECT COUNT(*) FROM installations WHERE tenant=?", (principal.tenant_id,)).fetchone()[0]
                    < self.limits.devices_per_tenant, "device_limit", 409)
            require(self._db.execute("SELECT COUNT(*) FROM invites WHERE tenant=? AND consumed IS NULL AND expires>?",
                                     (principal.tenant_id, now)).fetchone()[0] < 3, "pairing_limit", 429)
            invite = "dgi_" + secrets.token_urlsafe(32)
            expires = now + 300
            self._db.execute("INSERT INTO invites VALUES(?,?,?,NULL)", (_hash(invite), principal.tenant_id, expires))
            return {"invite": invite, "expires_at": expires}

    def _handoffs_need_expiry(self, now: float | None = None) -> bool:
        if now is None:
            now = self.clock()
        return self._db.execute(
            "SELECT 1 FROM handoffs WHERE "
            "(state='offered' AND expires<=?) "
            "OR (state='claimed' AND claim_deadline<=?) "
            "OR (state='offered' AND NOT EXISTS("
            "SELECT 1 FROM handoff_targets t JOIN presence_members m ON m.account=handoffs.account AND m.installation=t.installation "
            "WHERE t.handoff=handoffs.id AND t.declined=0)) "
            "OR (state IN ('offered','claimed') AND NOT EXISTS("
            "SELECT 1 FROM presence_members m WHERE m.account=handoffs.account AND m.installation=handoffs.source)) "
            "OR (finished IS NOT NULL AND finished+?<=?) LIMIT 1",
            (now, now, HANDOFF_LISTING_SECONDS, now),
        ).fetchone() is not None

    def _expire_handoffs(self):
        """Apply deadlines lazily (callers hold a transaction). Handoff changes do not touch the global realtime revision;
        devices opt in to a per-installation handoff_revision on /v1/realtime/sync instead."""
        now = self.clock()
        if not self._handoffs_need_expiry(now):
            return
        changed = 0
        # Personal data and the slot are erased as soon as a handoff finishes, not only when its listing row goes.
        finish = "state=?,finished=?,slot=NULL"
        changed += self._db.execute("UPDATE handoffs SET " + finish + " WHERE state='offered' AND expires<=?",
                                    ("expired", now, now)).rowcount
        changed += self._db.execute("UPDATE handoffs SET " + finish + " WHERE state='claimed' AND claim_deadline<=?",
                                    ("failed", now, now)).rowcount
        # Targets that were revoked or left the account can no longer answer; an offer nobody can answer is declined.
        changed += self._db.execute("UPDATE handoffs SET " + finish + " WHERE state='offered' AND NOT EXISTS("
            "SELECT 1 FROM handoff_targets t JOIN presence_members m ON m.account=handoffs.account AND m.installation=t.installation "
            "WHERE t.handoff=handoffs.id AND t.declined=0)", ("declined", now)).rowcount
        # A handoff whose source left the account (or was revoked) is void: nobody may learn its slot.
        changed += self._db.execute("UPDATE handoffs SET " + finish + " WHERE state IN ('offered','claimed') AND NOT EXISTS("
            "SELECT 1 FROM presence_members m WHERE m.account=handoffs.account AND m.installation=handoffs.source)",
            ("cancelled", now)).rowcount
        if changed:
            self._wal_dirty = True
        if self._db.execute("DELETE FROM handoffs WHERE finished IS NOT NULL AND finished+?<=?", (HANDOFF_LISTING_SECONDS, now)).rowcount:
            self._wal_dirty = True

    def _scrub_wal(self):
        """Truncate the WAL after slot/caller data was erased so no old page image survives. Never raises: a busy
        result (a reader elsewhere) keeps the flag set and the next pass (request, sync tick, maintenance) retries."""
        if not self._wal_dirty:
            return
        with self._lock:
            if self._db.in_transaction:
                return
            try:
                self._db.execute("PRAGMA busy_timeout=100")
                self._wal_dirty = bool(self._db.execute("PRAGMA wal_checkpoint(TRUNCATE)").fetchone()[0])
                self._db.execute("PRAGMA busy_timeout=5000")
            except sqlite3.Error:
                with contextlib.suppress(sqlite3.Error):
                    self._db.execute("PRAGMA busy_timeout=5000")

    @_scrubbed
    def _handoff_sweep(self):
        """Commit lazily-applied deadlines (and their revision bump) before a request that may then fail with 4xx and roll back."""
        with self._transaction():
            self._expire_handoffs()

    def _handoff(self, principal: Principal, raw: dict):
        """Locked handoff row for a current member of its account; anyone else gets 404."""
        object_keys(raw, {"handoff_id"}, {"handoff_id"})
        handoff_id = raw["handoff_id"]
        require(isinstance(handoff_id, str))
        require(HANDOFF_ID.fullmatch(handoff_id) is not None, "not_found", 404)
        self._principal(principal)
        self._expire_handoffs()
        row = self._db.execute("SELECT * FROM handoffs WHERE id=?", (handoff_id,)).fetchone()
        require(row is not None, "not_found", 404)
        self._membership(principal, row["account"])
        target = self._db.execute("SELECT declined FROM handoff_targets WHERE handoff=? AND installation=?",
                                  (handoff_id, principal.installation_id)).fetchone()
        require(target is not None or row["source"] == principal.installation_id, "not_found", 404)
        return row, target

    def _handoff_device(self, installation: str) -> dict:
        row = self._db.execute("SELECT i.id,r.name AS seen,i.name AS enrolled,COALESCE(r.kind,'mobile') AS kind FROM installations i "
                               "LEFT JOIN realtime_devices r ON r.installation=i.id WHERE i.id=?", (installation,)).fetchone()
        return {"installation_id": row["id"], "name": _display_name(row["kind"], row["seen"] or "", row["enrolled"]), "kind": row["kind"]}

    def _handoff_digest(self, principal: Principal) -> bytes:
        entries = self.handoff_list_entries(principal)
        for entry in entries:
            entry.pop("expires_in")
        return hashlib.sha256(json.dumps(entries, sort_keys=True, separators=(",", ":")).encode()).digest()

    def _handoff_revision(self, principal: Principal, *, expire_handoffs: bool = True) -> int:
        """Per-installation counter that increases exactly when this installation's /v1/handoff/list would change in
        any field except expires_in. Persisted with a digest of the last listing, so it survives restarts, and computed
        from the list itself so it also reflects membership changes and cannot be moved by other installations."""
        if expire_handoffs:
            self._expire_handoffs()
        digest = self._handoff_digest(principal)
        row = self._db.execute("SELECT value,digest FROM handoff_revisions WHERE installation=?", (principal.installation_id,)).fetchone()
        if row is not None and hmac.compare_digest(row["digest"], digest):
            return row["value"]
        value = (row["value"] if row is not None else 0) + 1
        self._db.execute("INSERT INTO handoff_revisions VALUES(?,?,?) ON CONFLICT(installation) DO UPDATE SET value=excluded.value,digest=excluded.digest",
                         (principal.installation_id, value, digest))
        return value

    @_scrubbed
    def handoff_offer(self, principal: Principal, raw: dict) -> dict:
        object_keys(raw, {"account_id", "targets", "slot", "caller_name", "caller_number"},
                    {"account_id", "targets", "slot", "caller_name", "caller_number"})
        targets, slot = raw["targets"], raw["slot"]
        require(isinstance(targets, list) and 1 <= len(targets) <= MAX_HANDOFF_TARGETS and
                all(isinstance(t, str) and re.fullmatch(r"ins_[0-9a-f]{32}", t) for t in targets) and len(set(targets)) == len(targets))
        require(isinstance(slot, str) and HANDOFF_SLOT.fullmatch(slot) is not None)
        names = []
        for key, maximum in (("caller_name", 128), ("caller_number", 64)):
            value = raw[key]
            display_text(value, maximum * 4, empty=True)
            require(len(value) <= maximum)
            names.append(value)
        self._handoff_sweep()
        with self._transaction():
            self._membership(principal, raw["account_id"])
            self._expire_handoffs()
            members = {row[0] for row in self._db.execute("SELECT installation FROM presence_members WHERE account=?", (raw["account_id"],))}
            require(principal.installation_id not in targets and set(targets) <= members, "invalid_target")
            require(self._db.execute("SELECT 1 FROM handoffs WHERE account=? AND source=? AND state IN ('offered','claimed')",
                                     (raw["account_id"], principal.installation_id)).fetchone() is None, "handoff_active", 409)
            handoff_id, now = _id("hof_"), self.clock()
            self._db.execute("INSERT INTO handoffs(id,account,source,state,slot,caller_name,caller_number,expires) VALUES(?,?,?,?,?,?,?,?)",
                             (handoff_id, raw["account_id"], principal.installation_id, "offered", slot, names[0], names[1],
                              now + HANDOFF_OFFER_SECONDS))
            self._db.executemany("INSERT INTO handoff_targets(handoff,installation) VALUES(?,?)", [(handoff_id, t) for t in targets])
            return {"handoff_id": handoff_id, "expires_in": HANDOFF_OFFER_SECONDS}

    @_scrubbed
    def handoff_list(self, principal: Principal, raw: dict) -> dict:
        object_keys(raw, set(), set())
        with self._transaction():
            self._principal(principal)
            self._expire_handoffs()
            return {"handoffs": self.handoff_list_entries(principal)}

    def handoff_list_entries(self, principal: Principal) -> list:
        now, result = self.clock(), []
        # Read-time membership: caller, source and every listed target must still belong to the account.
        rows = self._db.execute(
            "SELECT h.id,h.account,h.source,h.state,h.caller_name,h.caller_number,h.claimed_by,h.expires,h.claim_deadline,h.finished,"
            "src_i.name AS src_enrolled,src_r.name AS src_seen,COALESCE(src_r.kind,'mobile') AS src_kind,"
            "clm_m.installation AS claimer_member,"
            "clm_i.name AS clm_enrolled,clm_r.name AS clm_seen,COALESCE(clm_r.kind,'mobile') AS clm_kind "
            "FROM handoffs h "
            "JOIN presence_members me ON me.account=h.account AND me.installation=? "
            "JOIN presence_members src ON src.account=h.account AND src.installation=h.source "
            "LEFT JOIN installations src_i ON src_i.id=h.source "
            "LEFT JOIN realtime_devices src_r ON src_r.installation=h.source "
            "LEFT JOIN presence_members clm_m ON clm_m.account=h.account AND clm_m.installation=h.claimed_by "
            "LEFT JOIN installations clm_i ON clm_i.id=clm_m.installation "
            "LEFT JOIN realtime_devices clm_r ON clm_r.installation=clm_m.installation "
            "WHERE h.source=? OR EXISTS(SELECT 1 FROM handoff_targets t WHERE t.handoff=h.id AND t.installation=?) "
            "ORDER BY h.rowid", (principal.installation_id,) * 3).fetchall()
        for row in rows:
            if row["finished"] is not None:
                remaining = row["finished"] + HANDOFF_LISTING_SECONDS - now
            elif row["state"] == "claimed":
                remaining = row["claim_deadline"] - now
            else:
                remaining = row["expires"] - now
            from_device = {
                "installation_id": row["source"],
                "name": _display_name(row["src_kind"], row["src_seen"] or "", row["src_enrolled"]),
                "kind": row["src_kind"],
            }
            claimed_by = None
            if row["claimer_member"] is not None:
                claimed_by = {
                    "installation_id": row["claimer_member"],
                    "name": _display_name(row["clm_kind"], row["clm_seen"] or "", row["clm_enrolled"]),
                    "kind": row["clm_kind"],
                }
            result.append({"handoff_id": row["id"], "account_id": row["account"],
                           "role": "source" if row["source"] == principal.installation_id else "target",
                           "state": row["state"], "from": from_device,
                           "caller_name": row["caller_name"], "caller_number": row["caller_number"],
                           "claimed_by": claimed_by,
                           "expires_in": max(0, math.ceil(remaining))})
        return result

    def handoff_peers(self, principal: Principal, raw: dict) -> dict:
        """The other installations that are members of exactly this account, to pick valid offer targets."""
        object_keys(raw, {"account_id"}, {"account_id"})
        with self._lock:
            self._membership(principal, raw["account_id"])
            now = self.clock()
            rows = self._db.execute("SELECT i.id,r.name AS seen,i.name AS enrolled,COALESCE(r.kind,'mobile') AS kind,"
                "COALESCE(r.expires,0) AS expires FROM presence_members m JOIN installations i ON i.id=m.installation "
                "LEFT JOIN realtime_devices r ON r.installation=i.id WHERE m.account=? AND m.installation!=? ORDER BY i.id",
                (raw["account_id"], principal.installation_id)).fetchall()
            return {"devices": [{"installation_id": row["id"], "name": _display_name(row["kind"], row["seen"] or "", row["enrolled"]),
                                 "kind": row["kind"],
                                 "online": row["expires"] > now} for row in rows]}

    @_scrubbed
    def handoff_claim(self, principal: Principal, raw: dict) -> dict:
        self._handoff_sweep()
        with self._transaction():
            row, target = self._handoff(principal, raw)
            require(target is not None, "forbidden", 403)
            now = self.clock()
            if row["state"] == "claimed" and row["claimed_by"] == principal.installation_id and row["claim_deadline"] > now:
                return {"slot": row["slot"]}  # winner's retry after a lost response; the deadline is not extended
            # BEGIN IMMEDIATE serializes writers across processes; the conditional UPDATE is the single arbiter.
            won = self._db.execute(
                "UPDATE handoffs SET state='claimed',claimed_by=?,claim_deadline=? WHERE id=? AND state='offered' AND expires>? "
                "AND EXISTS(SELECT 1 FROM handoff_targets t WHERE t.handoff=handoffs.id AND t.installation=? AND t.declined=0)",
                (principal.installation_id, now + HANDOFF_CLAIM_SECONDS, row["id"], now, principal.installation_id)).rowcount
            require(won == 1, "handoff_unavailable", 409)
            return {"slot": row["slot"]}

    @_scrubbed
    def _handoff_finish(self, principal: Principal, raw: dict, state: str) -> dict:
        self._handoff_sweep()
        with self._transaction():
            row, target = self._handoff(principal, raw)
            require(row["claimed_by"] == principal.installation_id, "forbidden", 403)
            now = self.clock()
            require(self._db.execute("UPDATE handoffs SET state=?,finished=?,slot=NULL WHERE id=? AND state='claimed' AND claimed_by=?",
                                     (state, now, row["id"], principal.installation_id)).rowcount == 1, "handoff_unavailable", 409)
            self._wal_dirty = True
            return {"state": state}

    def handoff_complete(self, principal: Principal, raw: dict) -> dict:
        return self._handoff_finish(principal, raw, "completed")

    def handoff_release(self, principal: Principal, raw: dict) -> dict:
        return self._handoff_finish(principal, raw, "failed")

    @_scrubbed
    def handoff_decline(self, principal: Principal, raw: dict) -> dict:
        self._handoff_sweep()
        with self._transaction():
            row, target = self._handoff(principal, raw)
            require(target is not None, "forbidden", 403)
            if target["declined"]:
                return {"state": row["state"]}  # idempotent per target
            require(row["state"] == "offered", "handoff_unavailable", 409)
            self._db.execute("UPDATE handoff_targets SET declined=1 WHERE handoff=? AND installation=?", (row["id"], principal.installation_id))
            self._expire_handoffs()  # every remaining eligible target declined -> declined
            return {"state": self._db.execute("SELECT state FROM handoffs WHERE id=?", (row["id"],)).fetchone()[0]}

    @_scrubbed
    def handoff_cancel(self, principal: Principal, raw: dict) -> dict:
        self._handoff_sweep()
        with self._transaction():
            row, target = self._handoff(principal, raw)
            require(row["source"] == principal.installation_id, "forbidden", 403)
            require(self._db.execute("UPDATE handoffs SET state='cancelled',finished=?,slot=NULL WHERE id=? AND state='offered'",
                                     (self.clock(), row["id"])).rowcount == 1, "handoff_unavailable", 409)
            self._wal_dirty = True
            return {"state": "cancelled"}

    def _expire_realtime(self):
        if self._db.execute("UPDATE realtime_devices SET expires=0 WHERE expires>0 AND expires<=?", (self.clock(),)).rowcount:
            self._realtime_changed()

    def _master(self, account_id: str, *, installation_id=None):
        # A suspended mobile remains reachable through push. A desktop must hold an unexpired lease AND
        # declare this account registered. Stable installation IDs break ties without heartbeat flapping.
        parameters = [account_id, self.clock()]
        self_only = ""
        if installation_id is not None:
            self_only = "AND i.id=? "
            parameters.append(installation_id)
        parameters.append(self.clock())
        return self._db.execute("SELECT i.id AS installation_id,COALESCE(r.name,i.name) AS name,"
            "COALESCE(r.kind,'mobile') AS kind,d.endpoint,m.mode FROM presence_members m "
            "JOIN installations i ON i.id=m.installation LEFT JOIN accounts a ON a.id=m.account "
            "LEFT JOIN devices d ON d.account=m.account AND d.installation=i.id LEFT JOIN realtime_devices r ON r.installation=i.id "
            "LEFT JOIN realtime_ready q ON q.installation=i.id AND q.account=m.account "
            "LEFT JOIN realtime_intent n ON n.installation=i.id LEFT JOIN realtime_enabled e ON e.installation=i.id AND e.account=m.account "
            "LEFT JOIN master_preferences preferred ON preferred.account=m.account AND preferred.installation=i.id "
            "LEFT JOIN tokens t ON t.installation=i.id WHERE m.account=? AND "
            "((m.mode='direct' AND (a.id IS NULL OR a.desired_enabled=0)) OR (m.mode='gateway' AND a.desired_enabled=1)) AND "
            "(n.installation IS NULL OR e.account IS NOT NULL) AND "
            "((r.expires>? AND q.account IS NOT NULL) OR (m.mode='gateway' AND d.endpoint IS NOT NULL AND COALESCE(r.kind,'mobile')='mobile' AND t.installation IS NOT NULL)) "
            + self_only + "ORDER BY CASE WHEN preferred.installation IS NOT NULL THEN 0 ELSE 1 END,"
            "CASE WHEN r.kind='desktop' THEN 0 WHEN r.expires>? AND q.account IS NOT NULL THEN 1 ELSE 2 END,i.id LIMIT 1",
            parameters).fetchone()

    def select_master(self, principal: Principal, raw: dict, *, direct_recovery=False, provider_status=False) -> dict:
        """Account-scoped user preference. It changes only subsequent routing decisions, never a live call."""
        object_keys(raw, {"account_id", "mode"}, {"account_id", "mode"})
        require(raw["mode"] in ("this_device", "automatic"))
        account = raw["account_id"]
        with self._transaction():
            member = self._membership(principal, account)
            previous = self._db.execute("SELECT installation FROM master_preferences WHERE account=?", (account,)).fetchone()
            if raw["mode"] == "this_device":
                hosted = self._db.execute("SELECT desired_enabled FROM accounts WHERE id=?", (account,)).fetchone()
                require(not (member["mode"] == "direct" and hosted is not None and hosted[0]), "gateway_route_required", 409)
                require(self._master(account, installation_id=principal.installation_id) is not None, "device_not_ready", 409)
                if previous is None or previous[0] != principal.installation_id:
                    self._db.execute("INSERT INTO master_preferences VALUES(?,?) ON CONFLICT(account) DO UPDATE SET installation=excluded.installation",
                                     (account, principal.installation_id))
                    self._realtime_changed()
            elif previous is not None:
                self._db.execute("DELETE FROM master_preferences WHERE account=?", (account,))
                self._realtime_changed()
            return self._realtime_snapshot(principal, direct_recovery=direct_recovery, provider_status=provider_status)

    def master_endpoint(self, account_id: str) -> str | None:
        """Trusted call-worker selection, recomputed for every push/contact/dial attempt."""
        with self._lock:
            row = self._master(account_id)
            return row["endpoint"] if row is not None else None

    def master_mode(self, account_id: str) -> str | None:
        with self._lock:
            row = self._master(account_id)
            return row["mode"] if row is not None else None

    def _realtime_snapshot(
        self,
        principal: Principal,
        *,
        direct_recovery=False,
        provider_status=False,
        check_principal=True,
        expire_realtime=True,
        expire_handoffs=True,
    ) -> dict:
        if check_principal:
            self._principal(principal)
        if expire_realtime:
            self._expire_realtime()
        if expire_handoffs:
            self._expire_handoffs()
        now = self.clock()
        owned = self._db.execute(
            "SELECT m.account,m.label,m.mode,COALESCE(ep.epoch,0) AS direct_registration_epoch,"
            "a.status AS provider_status,a.observed_at AS observed_at "
            "FROM presence_members m "
            "LEFT JOIN direct_registration_epochs ep ON ep.account=m.account "
            "LEFT JOIN accounts a ON a.id=m.account "
            "WHERE m.installation=? ORDER BY m.account",
            (principal.installation_id,),
        ).fetchall()
        masters = {}
        if owned:
            for row in self._db.execute(
                "SELECT account,installation_id,name,kind FROM ("
                "SELECT m.account,i.id AS installation_id,COALESCE(r.name,i.name) AS name,"
                "COALESCE(r.kind,'mobile') AS kind,"
                "ROW_NUMBER() OVER (PARTITION BY m.account ORDER BY "
                "CASE WHEN preferred.installation IS NOT NULL THEN 0 ELSE 1 END,"
                "CASE WHEN r.kind='desktop' THEN 0 WHEN r.expires>? AND q.account IS NOT NULL THEN 1 ELSE 2 END,"
                "i.id) AS rn "
                "FROM presence_members mine "
                "JOIN presence_members m ON m.account=mine.account "
                "JOIN installations i ON i.id=m.installation LEFT JOIN accounts a ON a.id=m.account "
                "LEFT JOIN devices d ON d.account=m.account AND d.installation=i.id LEFT JOIN realtime_devices r ON r.installation=i.id "
                "LEFT JOIN realtime_ready q ON q.installation=i.id AND q.account=m.account "
                "LEFT JOIN realtime_intent n ON n.installation=i.id LEFT JOIN realtime_enabled e ON e.installation=i.id AND e.account=m.account "
                "LEFT JOIN master_preferences preferred ON preferred.account=m.account AND preferred.installation=i.id "
                "LEFT JOIN tokens t ON t.installation=i.id WHERE mine.installation=? AND "
                "((m.mode='direct' AND (a.id IS NULL OR a.desired_enabled=0)) OR (m.mode='gateway' AND a.desired_enabled=1)) AND "
                "(n.installation IS NULL OR e.account IS NOT NULL) AND "
                "((r.expires>? AND q.account IS NOT NULL) OR (m.mode='gateway' AND d.endpoint IS NOT NULL AND COALESCE(r.kind,'mobile')='mobile' AND t.installation IS NOT NULL))"
                ") WHERE rn=1",
                (now, principal.installation_id, now),
            ).fetchall():
                masters[row["account"]] = {key: row[key] for key in ("installation_id", "name", "kind")}
        accounts = []
        for account in owned:
            entry = {"account_id": account["account"], "label": account["label"], "master": masters.get(account["account"])}
            if direct_recovery:
                entry["direct_registration_epoch"] = account["direct_registration_epoch"]
            if provider_status and account["mode"] == "gateway" and account["provider_status"] is not None:
                entry["provider_status"] = account["provider_status"]
                entry["observed_at"] = account["observed_at"]
            accounts.append(entry)
        devices = [{"installation_id": row["id"], "name": row["name"], "kind": row["kind"], "online": row["expires"] > now}
            for row in self._db.execute("SELECT i.id,COALESCE(r.name,i.name) AS name,COALESCE(r.kind,'mobile') AS kind,"
                "COALESCE(r.expires,0) AS expires FROM installations i LEFT JOIN realtime_devices r ON r.installation=i.id "
                "WHERE i.id=? OR EXISTS(SELECT 1 FROM presence_members theirs JOIN presence_members mine ON mine.account=theirs.account "
                "WHERE mine.installation=? AND theirs.installation=i.id) ORDER BY i.id", (principal.installation_id, principal.installation_id)).fetchall()]
        return {"revision": self._db.execute("SELECT value FROM metadata WHERE key='realtime_revision'").fetchone()[0],
                "lease_seconds": REALTIME_LEASE_SECONDS, "accounts": accounts, "devices": devices}

    def realtime_sync(self, principal: Principal, raw: dict, *, gateway_ready: set[str] | None = None, direct_recovery=False, handoff=False, provider_status=False) -> dict:
        object_keys(raw, {"kind", "name", "ready_accounts", "enabled_accounts", "after_revision", "wait_seconds"}, {"kind", "name", "ready_accounts"})
        require(raw["kind"] in ("desktop", "mobile"))
        name = text(raw["name"], 80)
        ready = raw["ready_accounts"]
        require(isinstance(ready, list) and len(ready) <= self.limits.accounts_per_tenant and
                all(isinstance(account, str) and ACCOUNT_ID.fullmatch(account) for account in ready) and len(ready) == len(set(ready)))
        if gateway_ready is not None:
            require(isinstance(gateway_ready, (set, frozenset)) and len(gateway_ready) <= self.limits.accounts_per_tenant and
                    all(isinstance(account, str) and ACCOUNT_ID.fullmatch(account) for account in gateway_ready) and
                    gateway_ready <= set(ready), "invalid_gateway_ready")
        enabled = raw.get("enabled_accounts")
        require(enabled is None or isinstance(enabled, list) and len(enabled) <= self.limits.accounts_per_tenant and
                all(isinstance(account, str) and ACCOUNT_ID.fullmatch(account) for account in enabled) and len(enabled) == len(set(enabled)))
        after = raw.get("after_revision")
        require(after is None or type(after) is int and 0 <= after <= 2**63 - 1)
        wait = raw.get("wait_seconds", 0)
        require(type(wait) in (int, float) and 0 <= wait <= 4)
        # Accept older clients' four-second request, but return before their three-second
        # readiness lease can expire. Only a new authenticated sync renews readiness.
        wait = min(wait, 1)
        handoff_computed = False
        with self._transaction():
            self._principal(principal)
            self._expire_realtime()
            owned_members = {
                row["account"]: row
                for row in self._db.execute("SELECT account,mode FROM presence_members WHERE installation=?", (principal.installation_id,)).fetchall()
            }
            # Missing field keeps legacy clients enabled for all owned accounts. An explicit empty list is a
            # durable local opt-out, distinct from an enabled phone whose SIP or realtime connection is suspended.
            if enabled is None:
                enabled = list(owned_members)
            if gateway_ready is not None:
                for account in gateway_ready:
                    require(account in owned_members, "invalid_gateway_ready")
            for account in set(ready) | set(enabled):
                require(account in owned_members, "not_found", 404)
            require(set(ready) <= set(enabled))
            if gateway_ready is not None:
                # A concurrent route request changes membership and clears readiness before configuration ACK.
                # A cached direct heartbeat must not revive that new, still-unregistered generated endpoint.
                ready = [account for account in ready if (owned_members[account]["mode"] == "gateway") == (account in gateway_ready)]
            ready_set = set(ready)
            enabled_set = set(enabled)
            previous = self._db.execute(
                "SELECT r.kind,r.name,r.expires,n.installation IS NOT NULL AS has_intent "
                "FROM realtime_devices r LEFT JOIN realtime_intent n ON n.installation=r.installation "
                "WHERE r.installation=?",
                (principal.installation_id,),
            ).fetchone()
            old_ready = {row[0] for row in self._db.execute("SELECT account FROM realtime_ready WHERE installation=?", (principal.installation_id,))}
            old_enabled = {row[0] for row in self._db.execute("SELECT account FROM realtime_enabled WHERE installation=?", (principal.installation_id,))}
            self._direct_registration_withdrawn(principal.installation_id, old_enabled - enabled_set)
            now = self.clock()
            if (previous is None or previous["kind"] != raw["kind"] or previous["name"] != name or
                    previous["expires"] <= now or old_ready != ready_set or old_enabled != enabled_set):
                self._realtime_changed()
            self._db.execute("INSERT INTO realtime_devices VALUES(?,?,?,?) ON CONFLICT(installation) DO UPDATE SET "
                "kind=excluded.kind,name=excluded.name,expires=excluded.expires",
                (principal.installation_id, raw["kind"], name, now + REALTIME_LEASE_SECONDS))
            if ready_set != old_ready:
                self._db.execute("DELETE FROM realtime_ready WHERE installation=?", (principal.installation_id,))
                if ready:
                    self._db.executemany("INSERT INTO realtime_ready VALUES(?,?)", [(principal.installation_id, account) for account in ready])
            if previous is None or not previous["has_intent"]:
                self._db.execute("INSERT OR IGNORE INTO realtime_intent VALUES(?)", (principal.installation_id,))
            if enabled_set != old_enabled:
                self._db.execute("DELETE FROM realtime_enabled WHERE installation=?", (principal.installation_id,))
                if enabled:
                    self._db.executemany("INSERT INTO realtime_enabled VALUES(?,?)", [(principal.installation_id, account) for account in enabled])
            if raw["kind"] == "desktop":
                was_online = previous is not None and previous["kind"] == "desktop" and previous["expires"] > now
                for account in ready:
                    if was_online and account in old_ready:
                        continue
                    row = self._db.execute("SELECT a.revision,d.endpoint FROM accounts a JOIN devices d ON d.account=a.id "
                        "JOIN presence_members m ON m.account=a.id AND m.installation=d.installation "
                        "WHERE a.id=? AND d.installation=? AND m.mode='gateway' AND a.activated=1 AND a.desired_enabled=1",
                        (account, principal.installation_id)).fetchone()
                    if row is not None:
                        self._db.execute("INSERT INTO upstream_refresh_requests VALUES(?,?,?,?) ON CONFLICT(account) DO UPDATE SET "
                            "revision=excluded.revision,endpoint=excluded.endpoint,request=excluded.request",
                            (account, row["revision"], row["endpoint"], secrets.token_hex(16)))
            result = self._realtime_snapshot(principal, direct_recovery=direct_recovery, provider_status=provider_status, check_principal=False, expire_realtime=False)
            if handoff and (wait <= 0 or after != result["revision"]):
                result = dict(result, handoff_revision=self._handoff_revision(principal, expire_handoffs=False))
                handoff_computed = True
        self._scrub_wal()
        # SQLite polling observes changes committed by other API and AGI processes; never hold its lock while waiting.
        deadline = time.monotonic() + wait
        while after == result["revision"] and time.monotonic() < deadline:
            time.sleep(min(0.1, max(0, deadline - time.monotonic())))
            needs_write = False
            with self._read_transaction():
                self._principal(principal)
                current_rev = self._db.execute("SELECT value FROM metadata WHERE key='realtime_revision'").fetchone()[0]
                if current_rev != result["revision"]:
                    needs_write = True
                else:
                    now = self.clock()
                    if self._db.execute("SELECT 1 FROM realtime_devices WHERE expires>0 AND expires<=? LIMIT 1", (now,)).fetchone() is not None:
                        needs_write = True
                    elif self._handoffs_need_expiry(now):
                        needs_write = True
            if needs_write:
                with self._transaction():
                    result = self._realtime_snapshot(principal, direct_recovery=direct_recovery, provider_status=provider_status)
                self._scrub_wal()
        if handoff and not handoff_computed:
            # After deadlines were applied, including at the end of a held poll. Opt-in: old clients reject unknown fields.
            needs_write = True
            handoff_rev = None
            with self._read_transaction():
                if not self._handoffs_need_expiry():
                    digest = self._handoff_digest(principal)
                    row = self._db.execute("SELECT value,digest FROM handoff_revisions WHERE installation=?", (principal.installation_id,)).fetchone()
                    if row is not None and hmac.compare_digest(row["digest"], digest):
                        handoff_rev = row["value"]
                        needs_write = False
            if needs_write:
                with self._transaction():
                    result = dict(result, handoff_revision=self._handoff_revision(principal))
                self._scrub_wal()
            else:
                result = dict(result, handoff_revision=handoff_rev)
        return result

    def pending_upstream_refreshes(self) -> list[dict]:
        """Trusted worker only. Discard stale/departed handoffs; never accept an installation-selected command."""
        with self._lock:
            if self._db.execute("SELECT 1 FROM upstream_refresh_requests LIMIT 1").fetchone() is None:
                return []
        with self._transaction():
            rows = self._db.execute("SELECT * FROM upstream_refresh_requests ORDER BY account").fetchall()
            pending = []
            for row in rows:
                if self._upstream_refresh_allowed(row):
                    pending.append(dict(row))
                else:
                    self._db.execute("DELETE FROM upstream_refresh_requests WHERE account=? AND request=?", (row["account"], row["request"]))
            return pending

    def _upstream_refresh_allowed(self, receipt: dict) -> bool:
        return self._db.execute("SELECT 1 FROM accounts a JOIN devices d ON d.account=a.id "
            "JOIN presence_members m ON m.account=a.id AND m.installation=d.installation "
            "JOIN realtime_devices r ON r.installation=d.installation JOIN realtime_ready q ON q.installation=d.installation AND q.account=a.id "
            "JOIN realtime_enabled e ON e.installation=d.installation AND e.account=a.id "
            "WHERE a.id=? AND a.revision=? AND a.activated=1 AND a.desired_enabled=1 AND d.endpoint=? "
            "AND m.mode='gateway' AND r.kind='desktop' AND r.expires>?",
            (receipt["account"], receipt["revision"], receipt["endpoint"], self.clock())).fetchone() is not None

    def upstream_refresh_allowed(self, receipt: dict) -> bool:
        with self._lock:
            row = self._db.execute("SELECT 1 FROM upstream_refresh_requests WHERE account=? AND revision=? AND endpoint=? AND request=?",
                (receipt["account"], receipt["revision"], receipt["endpoint"], receipt["request"])).fetchone()
            return row is not None and self._upstream_refresh_allowed(receipt)

    def acknowledge_upstream_refresh(self, receipt: dict):
        with self._transaction():
            self._db.execute("DELETE FROM upstream_refresh_requests WHERE account=? AND revision=? AND endpoint=? AND request=?",
                (receipt["account"], receipt["revision"], receipt["endpoint"], receipt["request"]))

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
        with self._read_transaction():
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
        row = self._db.execute("SELECT * FROM accounts WHERE id=?", (account,)).fetchone()
        if self._db.execute("SELECT 1 FROM presence_accounts WHERE id=?", (account,)).fetchone() is None:
            self._db.execute("INSERT INTO presence_accounts VALUES(?,?)", (account, self._provider_index(self._provider(row))))
        member = self._db.execute("SELECT client_account_id,label FROM presence_members WHERE account=? AND installation=?", (account, installation)).fetchone()
        local = member["client_account_id"] if member else row["client_account_id"] or str(uuid.UUID(account[4:]))
        label = member["label"] if member else row["label"]
        self._db.execute("INSERT INTO presence_members VALUES(?,?,?,?, 'gateway') ON CONFLICT(account,installation) DO UPDATE SET mode='gateway'", (account, installation, local, label))
        self._db.execute("INSERT OR IGNORE INTO presence_aliases VALUES(?,?,?,?)", (installation, local, account, label))

    def enroll(self, invite: str, installation_name: str = "Android", *, installation_bearer: str | None = None) -> dict:
        require(isinstance(invite, str) and re.fullmatch(r"dgi_[A-Za-z0-9_-]{43}", invite) is not None, "invalid_invite", 401)
        text(installation_name, 80)
        require(installation_bearer is None or isinstance(installation_bearer, str) and
                re.fullmatch(r"dpi_[A-Za-z0-9_-]{43}", installation_bearer) is not None, "invalid_bearer")
        with self._transaction():
            now = int(self.clock())
            invite_hash = _hash(invite)
            if installation_bearer is not None:
                bearer_hash = _hash(installation_bearer)
                # The client persists both private values before the first request. This receipt stores only hashes;
                # exact retries recover the existing device even when the one-use invitation has since expired.
                existing = self._db.execute("SELECT i.id,i.tenant FROM pairing_redemptions r JOIN installations i ON i.id=r.installation "
                                            "WHERE r.invite_hash=? AND i.bearer_hash=?", (invite_hash, bearer_hash)).fetchone()
                if existing is not None:
                    return {"installation_id": existing["id"], "tenant_id": existing["tenant"], "bearer": installation_bearer}
                require(self._db.execute("SELECT 1 FROM installations WHERE bearer_hash=?", (bearer_hash,)).fetchone() is None
                        and self._db.execute("SELECT 1 FROM revocations WHERE bearer_hash=?", (bearer_hash,)).fetchone() is None,
                        "bearer_conflict", 409)
            row = self._db.execute("SELECT tenant FROM invites WHERE hash=? AND consumed IS NULL AND expires>?", (invite_hash, now)).fetchone()
            require(row is not None, "invalid_invite", 401)
            tenant = row["tenant"]
            count = self._db.execute("SELECT COUNT(*) FROM installations WHERE tenant=?", (tenant,)).fetchone()[0]
            require(count < self.limits.devices_per_tenant, "device_limit", 409)
            installation, bearer = _id("ins_"), installation_bearer or "dpi_" + secrets.token_urlsafe(32)
            self._db.execute("INSERT INTO installations VALUES(?,?,?,?,?)", (installation, tenant, _hash(bearer), installation_name, now))
            self._db.execute("UPDATE invites SET consumed=? WHERE hash=?", (now, invite_hash))
            self._db.execute("INSERT INTO pairing_redemptions VALUES(?,?)", (invite_hash, installation))
            for account in self._db.execute("SELECT id FROM accounts WHERE tenant=?", (tenant,)).fetchall():
                self._device(account["id"], installation, tenant)
            self._changed()
            return {"installation_id": installation, "tenant_id": tenant, "bearer": bearer}

    def _account(self, principal: Principal, account: str):
        self._membership(principal, account)
        row = self._db.execute("SELECT * FROM accounts WHERE id=?", (account,)).fetchone()
        require(row is not None, "not_found", 404)
        return row

    def _provider(self, row):
        return self.vault.open(row["config"], row["tenant"], row["id"], "provider", row["revision"])

    def _public_account(self, row, installation: str):
        device = self._db.execute("SELECT * FROM devices WHERE account=? AND installation=?", (row["id"], installation)).fetchone()
        require(device is not None, "not_found", 404)
        secret = self.vault.open(device["secret"], row["tenant"], row["id"] + "/" + installation, "device-sip", device["revision"])
        member = self._db.execute("SELECT client_account_id,label FROM presence_members WHERE account=? AND installation=?", (row["id"], installation)).fetchone()
        return {"id": row["id"], "client_account_id": member["client_account_id"], "revision": row["revision"], "label": member["label"],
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
            client_key = self._client_key(client_key)
        # Reject unauthenticated/stale principals before DNS or other potentially costly work.
        with self._lock:
            self._principal(principal)
        provider = self.validator.provider(raw["provider"])
        label = text(raw.get("label", ""), 80, empty=True)
        with self._transaction():
            self._principal(principal)
            identity = self._provider_index(provider)
            if client_key is not None:
                existing = self._db.execute("SELECT p.identity_hash FROM presence_aliases m JOIN presence_accounts p ON p.id=m.account WHERE m.installation=? AND m.client_account_id=?", (principal.installation_id, client_key)).fetchone()
                if existing is not None:
                    require(existing["identity_hash"] == identity, "idempotency_conflict", 409)
            group = self._db.execute("SELECT id FROM presence_accounts WHERE identity_hash=?", (identity,)).fetchone()
            account = group[0] if group else _id("acc_")
            if group is None:
                self._db.execute("INSERT INTO presence_accounts VALUES(?,?)", (account, identity))
            existing = self._db.execute("SELECT * FROM accounts WHERE id=?", (account,)).fetchone()
            created = existing is None
            current_member = self._db.execute("SELECT * FROM presence_members WHERE account=? AND installation=?", (account, principal.installation_id)).fetchone()
            if current_member is None:
                require(self._db.execute("SELECT COUNT(*) FROM presence_members WHERE installation=?", (principal.installation_id,)).fetchone()[0] < self.limits.accounts_per_tenant, "account_limit", 409)
                require(self._db.execute("SELECT COUNT(*) FROM presence_members WHERE account=?", (account,)).fetchone()[0] < MAX_ACCOUNT_MEMBERS, "device_limit", 409)
            if created:
                secret = self.vault.seal(provider, principal.tenant_id, account, "provider", 1)
                self._db.execute("INSERT INTO accounts(id,tenant,label,revision,config,status,client_account_id) VALUES(?,?,?,?,?,'pending',?)", (account, principal.tenant_id, label, 1, secret, client_key))
            else:
                require(self._provider_identity(self._provider(existing)) == self._provider_identity(provider), "configuration_conflict", 409)
            row = self._db.execute("SELECT * FROM accounts WHERE id=?", (account,)).fetchone()
            device = self._db.execute("SELECT 1 FROM devices WHERE account=? AND installation=?", (account, principal.installation_id)).fetchone()
            if device is None:
                self._device(account, principal.installation_id, row["tenant"])
            local = client_key or (current_member["client_account_id"] if current_member else str(uuid.UUID(account[4:])))
            own_label = current_member["label"] if current_member else label
            self._db.execute("UPDATE presence_members SET client_account_id=?,label=?,mode='gateway' WHERE account=? AND installation=?", (local, own_label, account, principal.installation_id))
            self._db.execute("INSERT INTO presence_aliases VALUES(?,?,?,?) ON CONFLICT(installation,client_account_id) DO UPDATE SET account=excluded.account,label=excluded.label", (principal.installation_id, local, account, own_label))
            if created or device is None:
                self._changed()
            result = self._public_account(self._account(principal, account), principal.installation_id)
            return (result, created) if with_created else result

    def list_accounts(self, principal: Principal) -> list:
        with self._lock:
            self._principal(principal)
            rows = self._db.execute("SELECT a.* FROM accounts a JOIN devices d ON d.account=a.id WHERE d.installation=? ORDER BY a.id", (principal.installation_id,)).fetchall()
            return [self._public_account(row, principal.installation_id) for row in rows]

    def get_account(self, principal: Principal, account: str) -> dict:
        with self._lock:
            return self._public_account(self._account(principal, account), principal.installation_id)

    @_scrubbed
    def update_account(self, principal: Principal, account: str, raw: dict) -> dict:
        object_keys(raw, {"label", "provider"}, {"provider"})
        with self._lock:
            self._account(principal, account)
            require(self._db.execute("SELECT 1 FROM devices WHERE account=? AND installation=?", (account, principal.installation_id)).fetchone() is not None, "not_found", 404)
        provider = self.validator.provider(raw["provider"])
        if "label" in raw:
            text(raw["label"], 80, empty=True)
        with self._transaction():
            row = self._account(principal, account)
            identity = self._provider_index(provider)
            other = self._db.execute("SELECT id FROM presence_accounts WHERE identity_hash=?", (identity,)).fetchone()
            require(other is None or other[0] == account, "account_identity_conflict", 409)
            old_identity = self._db.execute("SELECT identity_hash FROM presence_accounts WHERE id=?", (account,)).fetchone()[0]
            if old_identity != identity:
                # Old credential knowledge must not keep access after the provider password/identity changes.
                for table in ("devices", "presence_members", "presence_aliases", "realtime_ready", "realtime_enabled", "master_preferences"):
                    self._db.execute("DELETE FROM " + table + " WHERE account=? AND installation!=?", (account, principal.installation_id))
                self._db.execute("UPDATE presence_accounts SET identity_hash=? WHERE id=?", (identity, account))
            revision = row["revision"] + 1
            secret = self.vault.seal(provider, row["tenant"], account, "provider", revision)
            self._db.execute("UPDATE accounts SET revision=?,config=?,label=?,status='pending',activated=0,observed_at=NULL WHERE id=?",
                             (revision, secret, raw.get("label", row["label"]), account))
            if "label" in raw:
                self._db.execute("UPDATE presence_members SET label=? WHERE account=? AND installation=?", (raw["label"], account, principal.installation_id))
                self._db.execute("UPDATE presence_aliases SET label=? WHERE account=? AND installation=?", (raw["label"], account, principal.installation_id))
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
        with self._read_transaction():
            return self._account_status(self._account(principal, account))

    def set_account_enabled(self, principal: Principal, account: str, enabled: bool) -> dict:
        """Persist Offline without deleting ownership/secrets or silently switching a phone to direct SIP."""
        require(type(enabled) is bool)
        with self._transaction():
            row = self._account(principal, account)
            require(self._db.execute("SELECT 1 FROM devices WHERE account=? AND installation=?", (account, principal.installation_id)).fetchone() is not None, "not_found", 404)
            if bool(row["desired_enabled"]) != enabled:
                revision = row["revision"] + 1
                # Provider encryption authenticates the revision. A state-only revision still needs a new seal.
                secret = self.vault.seal(self._provider(row), row["tenant"], account, "provider", revision)
                self._db.execute("UPDATE accounts SET desired_enabled=?,revision=?,config=?,status='pending',"
                                 "activated=0,observed_at=NULL WHERE id=?",
                                 (int(enabled), revision, secret, account))
                if not enabled:
                    self._db.execute("UPDATE calls SET state='cancelled' WHERE account=? AND state='pending'", (account,))
                self._changed()
            return self._account_status(self._account(principal, account))

    @_scrubbed
    def delete_account(self, principal: Principal, account: str):
        with self._transaction():
            self._account(principal, account)
            require(self._db.execute("DELETE FROM devices WHERE account=? AND installation=?", (account, principal.installation_id)).rowcount == 1, "not_found", 404)
            self._db.execute("UPDATE presence_members SET mode='direct' WHERE account=? AND installation=?", (account, principal.installation_id))
            self._db.execute("DELETE FROM realtime_ready WHERE account=? AND installation=?", (account, principal.installation_id))
            self._forget_unused_account(account)
            self._changed()

    def _rehome_account(self, account, tenant):
        row = self._db.execute("SELECT * FROM accounts WHERE id=?", (account,)).fetchone()
        if row is None or row["tenant"] == tenant:
            return
        secret = self.vault.seal(self._provider(row), tenant, account, "provider", row["revision"])
        for device in self._db.execute("SELECT * FROM devices WHERE account=?", (account,)).fetchall():
            plaintext = self.vault.open(device["secret"], row["tenant"], account + "/" + device["installation"], "device-sip", device["revision"])
            encrypted = self.vault.seal(plaintext, tenant, account + "/" + device["installation"], "device-sip", device["revision"])
            self._db.execute("UPDATE devices SET secret=? WHERE account=? AND installation=?", (encrypted, account, device["installation"]))
        self._db.execute("UPDATE accounts SET tenant=?,client_account_id=NULL,config=? WHERE id=?", (tenant, secret, account))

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
                self._realtime_changed()
            except sqlite3.IntegrityError:
                raise GatewayError(409, "token_already_registered") from None

    def delete_token(self, principal: Principal):
        with self._transaction():
            self._principal(principal)
            self._db.execute("DELETE FROM tokens WHERE installation=?", (principal.installation_id,))
            self._realtime_changed()

    @_scrubbed
    def revoke_installation(self, principal: Principal):
        with self._transaction():
            self._principal(principal)
            self._revoke_installation(principal)

    def _revoke_installation(self, principal: Principal):
        self._wal_dirty = True  # the installation's handoffs (as source or target) are deleted by cascade
        row = self._db.execute("SELECT bearer_hash FROM installations WHERE id=? AND tenant=?", (principal.installation_id, principal.tenant_id)).fetchone()
        require(row is not None, "unauthorized", 401)
        now = int(self.clock())
        self._db.execute("DELETE FROM revocations WHERE expires<=?", (now,))
        # Admin-issued invitations bound issuance. Cap durable retry records independently of that policy.
        count = self._db.execute("SELECT COUNT(*) FROM revocations").fetchone()[0]
        if count >= 16384:
            self._db.execute("DELETE FROM revocations WHERE bearer_hash IN (SELECT bearer_hash FROM revocations ORDER BY expires LIMIT ?)", (count - 16383,))
        self._db.execute("INSERT INTO revocations VALUES(?,?)", (row["bearer_hash"], now + 30 * 86400))
        self._direct_registration_withdrawn(principal.installation_id)
        self._db.execute("DELETE FROM installations WHERE id=? AND tenant=?", (principal.installation_id, principal.tenant_id))
        if not self._db.execute("SELECT 1 FROM installations WHERE tenant=?", (principal.tenant_id,)).fetchone():
            for account in self._db.execute("SELECT id FROM accounts WHERE tenant=?", (principal.tenant_id,)).fetchall():
                survivor = self._db.execute("SELECT i.tenant FROM devices d JOIN installations i ON i.id=d.installation WHERE d.account=? ORDER BY i.id LIMIT 1", (account["id"],)).fetchone()
                if survivor is not None:
                    self._rehome_account(account["id"], survivor[0])
            self._db.execute("DELETE FROM tenants WHERE id=?", (principal.tenant_id,))
        for account in self._db.execute("SELECT id FROM presence_accounts").fetchall():
            self._forget_unused_account(account[0])
        self._changed()

    @_scrubbed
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
            self._expire_handoffs()
        self._scrub_wal()

    def push_targets(self, account_id: str) -> list:
        with self._lock:
            rows = self._db.execute("SELECT i.id,i.tenant,t.revision,t.secret,d.endpoint FROM accounts a JOIN devices d ON d.account=a.id JOIN installations i ON i.id=d.installation JOIN tokens t ON t.installation=i.id WHERE a.id=? AND a.desired_enabled=1 ORDER BY i.id", (account_id,)).fetchall()
            return [{"installation_id": row["id"], "provider": "fcm", "gateway_username": row["endpoint"],
                     "token": self.vault.open(row["secret"], row["tenant"], row["id"], "fcm-token", row["revision"])["token"]} for row in rows]

    def remove_push_token(self, installation_id: str, expected_token: str) -> bool:
        with self._transaction():
            changed = self._db.execute("DELETE FROM tokens WHERE installation=? AND hash=?", (installation_id, _hash(expected_token))).rowcount == 1
            if changed:
                self._realtime_changed()
            return changed

    def account_device_endpoints(self, account_id: str) -> list:
        with self._lock:
            return [row[0] for row in self._db.execute("SELECT d.endpoint FROM devices d JOIN accounts a ON a.id=d.account WHERE d.account=? AND a.desired_enabled=1 ORDER BY d.endpoint", (account_id,)).fetchall()]

    def account_call_enabled(self, account_id: str) -> bool:
        with self._lock:
            return self._db.execute("SELECT 1 FROM accounts WHERE id=? AND desired_enabled=1", (account_id,)).fetchone() is not None

    def push_target_allowed(self, account_id: str, installation_id: str, endpoint: str, expected_token: str) -> bool:
        """Recheck queued fanout against current account/device/token ownership immediately before sending."""
        with self._lock:
            return self.master_endpoint(account_id) == endpoint and self._db.execute("SELECT 1 FROM accounts a JOIN devices d ON d.account=a.id "
                                    "JOIN installations i ON i.id=d.installation JOIN tokens t ON t.installation=i.id "
                                    "WHERE a.id=? AND a.desired_enabled=1 AND i.id=? AND d.endpoint=? AND t.hash=?",
                                    (account_id, installation_id, endpoint, _hash(expected_token))).fetchone() is not None

    def call_poll_state(
        self,
        account_id: str,
        call_token: str | None = None,
        *,
        pushed_installations=frozenset(),
        include_push_target: bool = True,
    ) -> dict:
        """Consolidated read snapshot for call-worker wake polling; decrypts at most one unpushed master token."""
        with self._lock:
            enabled = self._db.execute(
                "SELECT 1 FROM accounts WHERE id=? AND desired_enabled=1",
                (account_id,),
            ).fetchone() is not None
            if not enabled:
                return {
                    "enabled": False,
                    "master_mode": None,
                    "master_endpoint": None,
                    "master_installation": None,
                    "endpoints": [],
                    "call": None,
                    "push_target": None,
                }
            call = None
            if call_token is not None:
                call_row = self._db.execute(
                    "SELECT token AS call_token,account AS account_id,state,caller_name,caller_number,"
                    "created AS created_at,expires AS expires_at FROM calls WHERE token=?",
                    (call_token,),
                ).fetchone()
                if call_row is not None:
                    call = dict(call_row)
                    if call["state"] == "pending" and call["expires_at"] <= int(self.clock()):
                        call["state"] = "expired"
            master = self._master(account_id)
            master_mode = master["mode"] if master is not None else None
            master_endpoint = master["endpoint"] if master is not None else None
            master_installation = master["installation_id"] if master is not None else None
            if master_mode == "direct" or (
                call_token is not None
                and include_push_target
                and (call is None or call["state"] != "pending")
            ):
                return {
                    "enabled": True,
                    "master_mode": master_mode,
                    "master_endpoint": master_endpoint,
                    "master_installation": master_installation,
                    "endpoints": [],
                    "call": call,
                    "push_target": None,
                }
            endpoints = [
                row[0]
                for row in self._db.execute(
                    "SELECT endpoint FROM devices WHERE account=? ORDER BY endpoint",
                    (account_id,),
                ).fetchall()
            ]
            push_target = None
            if (
                include_push_target
                and master_endpoint is not None
                and master_installation is not None
                and master_endpoint in endpoints
                and master_installation not in pushed_installations
            ):
                row = self._db.execute(
                    "SELECT i.id,i.tenant,t.revision,t.secret,d.endpoint FROM devices d "
                    "JOIN installations i ON i.id=d.installation "
                    "JOIN tokens t ON t.installation=i.id "
                    "WHERE d.account=? AND i.id=? AND d.endpoint=?",
                    (account_id, master_installation, master_endpoint),
                ).fetchone()
                if row is not None:
                    push_target = {
                        "installation_id": row["id"],
                        "provider": "fcm",
                        "gateway_username": row["endpoint"],
                        "token": self.vault.open(
                            row["secret"], row["tenant"], row["id"], "fcm-token", row["revision"]
                        )["token"],
                    }
            return {
                "enabled": True,
                "master_mode": master_mode,
                "master_endpoint": master_endpoint,
                "master_installation": master_installation,
                "endpoints": endpoints,
                "call": call,
                "push_target": push_target,
            }

    def can_send_push(
        self,
        call_token: str,
        account_id: str,
        installation_id: str,
        endpoint: str,
        expected_token: str,
    ) -> bool:
        """Recheck pending call state, master selection, and device/token ownership in one locked pass."""
        with self._lock:
            row = self._db.execute(
                "SELECT account,state,expires FROM calls WHERE token=?",
                (call_token,),
            ).fetchone()
            if (
                row is None
                or row["account"] != account_id
                or row["state"] != "pending"
                or row["expires"] <= int(self.clock())
            ):
                return False
            master = self._master(account_id)
            if master is None or master["endpoint"] != endpoint:
                return False
            return self._db.execute(
                "SELECT 1 FROM accounts a JOIN devices d ON d.account=a.id "
                "JOIN installations i ON i.id=d.installation JOIN tokens t ON t.installation=i.id "
                "WHERE a.id=? AND a.desired_enabled=1 AND i.id=? AND d.endpoint=? AND t.hash=?",
                (account_id, installation_id, endpoint, _hash(expected_token)),
            ).fetchone() is not None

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

    @staticmethod
    def _status_write_needed(row, status: str, expected_revision, observed: bool, observed_at, config_applied: bool, refresh_seconds: int) -> bool:
        if row is None:
            return False
        if expected_revision is not None and row["revision"] != expected_revision:
            return False
        if status in ("registered", "failed") and (not row["desired_enabled"] or not row["activated"]):
            return False
        if status == "disabled" and (row["desired_enabled"] or not observed or not config_applied):
            return False
        if row["status"] != status:
            return True
        current_observed = row["observed_at"]
        if not observed:
            return current_observed is not None
        if current_observed is None or observed_at < current_observed:
            return True
        return observed_at - current_observed >= refresh_seconds

    def set_account_statuses(self, updates, *, observed=False, refresh_seconds=15) -> int:
        """Trusted local reconciler only; batch status updates into one transaction with a bounded heartbeat."""
        require(type(refresh_seconds) is int and refresh_seconds >= 0)
        normalized = []
        for item in updates:
            if len(item) == 2:
                account_id, status, expected_revision = item[0], item[1], None
            else:
                account_id, status, expected_revision = item
            require(status in ("pending", "registered", "failed", "disabled"))
            if expected_revision is not None:
                require(type(expected_revision) is int and expected_revision >= 1)
            normalized.append((account_id, status, expected_revision))
        if not normalized:
            return 0
        observed = bool(observed)
        with self._read_transaction():
            observed_at = int(self.clock()) if observed else None
            meta = {row["key"]: row["value"] for row in self._db.execute(
                "SELECT key,value FROM metadata WHERE key IN ('generation','applied_generation')").fetchall()}
            config_applied = meta["applied_generation"] >= meta["generation"]
            rows = {row["id"]: dict(row) for row in self._db.execute(
                "SELECT id,revision,desired_enabled,activated,status,observed_at FROM accounts").fetchall()}
            needs_write = any(
                self._status_write_needed(rows.get(account_id), status, expected_revision, observed, observed_at, config_applied, refresh_seconds)
                for account_id, status, expected_revision in normalized
            )
        if not needs_write:
            return 0
        with self._transaction():
            observed_at = int(self.clock()) if observed else None
            meta = {row["key"]: row["value"] for row in self._db.execute(
                "SELECT key,value FROM metadata WHERE key IN ('generation','applied_generation')").fetchall()}
            config_applied = meta["applied_generation"] >= meta["generation"]
            rows = {row["id"]: dict(row) for row in self._db.execute(
                "SELECT id,revision,desired_enabled,activated,status,observed_at FROM accounts").fetchall()}
            updated = 0
            status_changed = False
            for account_id, status, expected_revision in normalized:
                row = rows.get(account_id)
                if not self._status_write_needed(row, status, expected_revision, observed, observed_at, config_applied, refresh_seconds):
                    continue
                if expected_revision is not None:
                    count = self._db.execute(
                        "UPDATE accounts SET status=?,observed_at=? WHERE id=? AND revision=?",
                        (status, observed_at, account_id, expected_revision),
                    ).rowcount
                else:
                    count = self._db.execute(
                        "UPDATE accounts SET status=?,observed_at=? WHERE id=?",
                        (status, observed_at, account_id),
                    ).rowcount
                if count:
                    updated += count
                    if row["status"] != status:
                        status_changed = True
                    row["status"] = status
                    row["observed_at"] = observed_at
            if status_changed:
                self._realtime_changed()
            return updated

    def refresh_provider_addresses(self) -> int:
        """Trusted worker only: re-resolve provider/proxy DNS so static permit= ACLs stay current across IP rotations."""
        with self._read_transaction():
            rows = self._db.execute(
                "SELECT id,tenant,revision,config FROM accounts WHERE desired_enabled=1 ORDER BY id"
            ).fetchall()
            targets = []
            for row in rows:
                provider = self._provider(row)
                targets.append((row["id"], row["tenant"], row["revision"], provider))
        updates = []
        for account_id, tenant, revision, provider in targets:
            changed = False
            updated_provider = dict(provider)
            try:
                resolved = sorted({public_ip(addr) for addr in self.validator.resolve(provider["host"], provider["port"])})
                if 0 < len(resolved) <= 16 and resolved != provider["resolved_addresses"]:
                    updated_provider["resolved_addresses"] = resolved
                    changed = True
            except GatewayError:
                pass
            if provider.get("outbound_proxy"):
                proxy = dict(provider["outbound_proxy"])
                try:
                    proxy_resolved = sorted({public_ip(addr) for addr in self.validator.resolve(proxy["host"], proxy["port"])})
                    if 0 < len(proxy_resolved) <= 16 and proxy_resolved != proxy["resolved_addresses"]:
                        proxy["resolved_addresses"] = proxy_resolved
                        updated_provider["outbound_proxy"] = proxy
                        changed = True
                except GatewayError:
                    pass
            if changed:
                updates.append((account_id, tenant, revision, updated_provider))
        if not updates:
            return 0
        applied = 0
        with self._transaction():
            for account_id, tenant, revision, updated_provider in updates:
                row = self._db.execute(
                    "SELECT tenant,revision,desired_enabled FROM accounts WHERE id=?", (account_id,)
                ).fetchone()
                if row is None or not row["desired_enabled"] or row["revision"] != revision or row["tenant"] != tenant:
                    continue
                secret = self.vault.seal(updated_provider, tenant, account_id, "provider", revision)
                self._db.execute("UPDATE accounts SET config=? WHERE id=? AND revision=?", (secret, account_id, revision))
                applied += 1
            if applied:
                self._db.execute("UPDATE metadata SET value=value+1 WHERE key='generation'")
        return applied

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
            changed = self._db.execute("UPDATE accounts SET activated=1,status='pending',observed_at=NULL WHERE id=? AND revision=? AND desired_enabled=1 AND activated=0 AND EXISTS(SELECT 1 FROM devices d LEFT JOIN tokens t ON t.installation=d.installation LEFT JOIN realtime_devices r ON r.installation=d.installation LEFT JOIN realtime_ready q ON q.installation=d.installation AND q.account=d.account LEFT JOIN realtime_intent n ON n.installation=d.installation LEFT JOIN realtime_enabled e ON e.installation=d.installation AND e.account=d.account WHERE d.account=accounts.id AND d.endpoint=? AND (n.installation IS NULL OR e.account IS NOT NULL) AND (t.installation IS NOT NULL OR (r.kind='desktop' AND r.expires>? AND q.account IS NOT NULL)))",
                                       (account_id, expected_revision, verified_endpoint, self.clock())).rowcount == 1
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

    def reconcile_state(self) -> dict:
        """Trusted worker-only non-secret view for polling; never decrypts provider or device secrets."""
        with self._read_transaction():
            generation = self._db.execute("SELECT value FROM metadata WHERE key='generation'").fetchone()[0]
            rows = self._db.execute(
                "SELECT id,revision,activated,desired_enabled,status,observed_at FROM accounts ORDER BY id"
            ).fetchall()
            devices_by_account = {}
            if any(row["desired_enabled"] and not row["activated"] for row in rows):
                for device in self._db.execute("SELECT account,endpoint FROM devices ORDER BY account,endpoint").fetchall():
                    devices_by_account.setdefault(device["account"], []).append({"endpoint": device["endpoint"]})
            accounts = [
                {
                    "id": row["id"],
                    "revision": row["revision"],
                    "activated": bool(row["activated"]),
                    "desired_enabled": bool(row["desired_enabled"]),
                    "status": row["status"],
                    "observed_at": row["observed_at"],
                    "devices": devices_by_account.get(row["id"], []),
                }
                for row in rows
            ]
            return {"generation": generation, "accounts": accounts}

    def render_snapshot(self) -> dict:
        """Trusted renderer-only plaintext view. Never serialize to HTTP, logs or persistent storage."""
        with self._read_transaction():
            account_rows = self._db.execute("SELECT * FROM accounts ORDER BY id").fetchall()
            devices_by_account = {}
            for device in self._db.execute("SELECT * FROM devices ORDER BY account,endpoint").fetchall():
                devices_by_account.setdefault(device["account"], []).append(device)
            accounts = []
            for row in account_rows:
                devices = []
                for device in devices_by_account.get(row["id"], ()):
                    secret = self.vault.open(device["secret"], row["tenant"], row["id"] + "/" + device["installation"], "device-sip", device["revision"])
                    devices.append({"endpoint": device["endpoint"], "password": secret["password"]})
                accounts.append({"id": row["id"], "tenant": row["tenant"], "revision": row["revision"], "activated": bool(row["activated"]),
                                 "desired_enabled": bool(row["desired_enabled"]), "provider": self._provider(row), "devices": devices})
            return {"generation": self._db.execute("SELECT value FROM metadata WHERE key='generation'").fetchone()[0], "accounts": accounts}
