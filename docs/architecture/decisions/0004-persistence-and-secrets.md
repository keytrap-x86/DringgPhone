# ADR 0004 — Core owns SQLite for non-secrets; platforms own secrets
Status: accepted (2026-11-13); implemented by CORE-020, CORE-021 and CORE-022

**Decision.** The core persists account settings (without passwords), call history and preferences in a SQLite database whose path the app supplies. Passwords are stored only in the platform secure store (Keychain, Windows Credential Locker, Android Keystore-backed EncryptedSharedPreferences successor, libsecret) and handed to the core in `dg_account_config.password` at runtime. The core keeps them in memory, zeroes them on account removal, and never writes them to disk or logs.

**Consequences.** One schema and one migration path for five apps. Apps must re-supply passwords on each launch.

## As implemented

**Opt-in and path.** `dg_engine_config.db_path` (appended field). NULL or `""` disables persistence: nothing is recorded and every `dg_saved_account_*` / `dg_history_*` call returns `DG_ERR_INVALID_STATE`. `":memory:"` is a private in-memory database (tests). The core never creates directories and never opens a path the app did not supply.

**Library.** The system SQLite (`find_package(SQLite3)`; macOS SDK, `libsqlite3-dev` on Linux). No other dependency.

**Thread.** All SQLite access happens on the engine thread (decision for components.md C-1): the database is opened inside `dg_engine_create` on that thread, every `dg_saved_account_*` / `dg_history_*` call is a `run_on_engine` task, and the call-history recorder runs inside `Engine::post_event`, which is called on the engine thread. Queries are small (rows are bounded by the 5000-row retention cap and 64 saved accounts), so no third core thread is needed and ADR 0003 stands. `storage::Database` records its owner thread at open and aborts in debug builds when used from another one.

**Open-time safety.** The file is created with mode 0600 before SQLite sees it (independent of the umask; an existing file we own is tightened to 0600); SQLite gives `-wal`/`-shm` the same permissions, and the core also tightens them if they exist. Before anything is written, the open checks that the file is a SQLite database, passes `PRAGMA quick_check`, has `application_id` "DRNG" (or is empty), and has a `user_version` not newer than the build's schema. A garbage, corrupt, foreign or newer-schema file makes `dg_engine_create` return `DG_ERR_STORAGE` with a clear message; the file is never truncated or modified. Settings: `journal_mode=WAL`, `foreign_keys=ON`, `secure_delete=ON`, 5 s busy timeout, defensive mode, untrusted schema off.

**SQL discipline.** Prepared statements only; SQL text is constant and every value is bound. Migrations are an ordered list (`storage/schema.cpp`, v1 creates everything) applied in one transaction together with `PRAGMA user_version`; a failing migration changes nothing. Shipped migrations are never edited.

**Schema v1.** `accounts` (uuid, display_name, username, domain, auth_username, outbound_proxy, transport, srtp, srtp_allow_insecure_signaling, reg_expiry_sec, enabled, sort_order, created_at, updated_at) has no password or other secret column; a test fails if any column or table name matches `pass|secret|token|cred`, and another test greps the database and WAL bytes for a password given to `dg_account_add`. `call_history` (id AUTOINCREMENT, account_uuid, account_label, direction, remote_uri, remote_display, started_at, answered_at, ended_at, duration_ms, end_sip_status, end_reason, answered, missed, srtp, codec) keeps at most 5000 rows (oldest pruned in the insert transaction).

**Saved accounts.** Settings only: they never create live accounts. At launch an app lists the saved accounts, fetches each password from the OS keystore and calls `dg_account_add` itself, passing the saved uuid in the optional `dg_account_config.uuid` so history rows can refer to it. `dg_saved_account_put` validates with the same functions as `dg_account_add` (`validate.hpp`).

**Call history.** The recorder derives one row per call when it ends, from the core's own event stream (no hook inside CallManager). An unanswered incoming call is "declined" when it ends with 480/486/600/603 (codes the core sends when the user rejects) and "missed" otherwise; see the limits in `dringg.h` (`dg_history_entry.missed`). Peer-supplied text is stored as bound data after stripping control characters, replacing invalid UTF-8 and truncating on a code-point boundary. Deleting rows overwrites them (`secure_delete`) and truncates the WAL.

**Not done / later.** Preferences storage, history filters by account/direction/outcome (FR-HIST-003) and a per-installation switch beyond leaving `db_path` unset (FR-HIST-005, app side).
