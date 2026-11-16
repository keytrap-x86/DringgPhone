"""Authenticated storage. AAD binds every value to its tenant, record, purpose and revision."""

import json
import os
import stat
from pathlib import Path

from cryptography.hazmat.primitives.ciphers.aead import AESGCM


def load_key(path: str) -> bytes:
    info = os.stat(path, follow_symlinks=False)
    if not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077 or info.st_uid != os.getuid():
        raise ValueError("key file must be a private regular file owned by this user")
    with open(path, "rb") as source:
        key = source.read(33)
    if len(key) != 32:
        raise ValueError("key file must contain exactly 32 binary bytes")
    return key


def create_private_file(path: str, value: bytes) -> None:
    """Never overwrite an existing credential/key or follow a symlink."""
    fd = os.open(Path(path), os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "wb") as target:
        target.write(value)
        target.flush()
        os.fsync(target.fileno())


class Vault:
    def __init__(self, key: bytes):
        if len(key) != 32:
            raise ValueError("AES-256 key required")
        self._cipher = AESGCM(key)

    @staticmethod
    def _aad(tenant: str, record: str, purpose: str, revision: int) -> bytes:
        return json.dumps(["dringg-hosted-v1", tenant, record, purpose, revision], separators=(",", ":")).encode()

    def seal(self, value: dict, tenant: str, record: str, purpose: str, revision: int) -> bytes:
        nonce = os.urandom(12)
        data = json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode()
        return nonce + self._cipher.encrypt(nonce, data, self._aad(tenant, record, purpose, revision))

    def open(self, value: bytes, tenant: str, record: str, purpose: str, revision: int) -> dict:
        data = self._cipher.decrypt(value[:12], value[12:], self._aad(tenant, record, purpose, revision))
        return json.loads(data)
