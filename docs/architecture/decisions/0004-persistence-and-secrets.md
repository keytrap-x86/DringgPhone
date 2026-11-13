# ADR 0004 — Core owns SQLite for non-secrets; platforms own secrets
Status: accepted (2026-11-13)

**Decision.** The core persists account settings (without passwords), call history and preferences in a SQLite database whose path the app supplies. Passwords are stored only in the platform secure store (Keychain, Windows Credential Locker, Android Keystore-backed EncryptedSharedPreferences successor, libsecret) and handed to the core in `dg_account_config.password` at runtime. The core keeps them in memory, zeroes them on account removal, and never writes them to disk or logs.

**Consequences.** One schema and one migration path for five apps. Apps must re-supply passwords on each launch. Persistence is not part of the first vertical slice; it lands in M2 (`CORE-020..`).
