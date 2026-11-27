# Desktop data formats (Rust app): fact sheet for the Go port

Scope: source code and test fixtures only, read-only. No build, no run, no git state change, and no user data or Keychain access.

Path base: all citations are relative to the repository root `/Users/keytrap/DEV/keytrap-x86/DringgPhone/`. "UI" = `apps/desktop/crates/dringg-app-ui`, "CORE" = `apps/desktop/crates/dringg-app-core`, "PLAT" = `apps/desktop/crates/dringg-app-platform`, "RT" = `apps/desktop/crates/dringg-app-realtime`, "ENG" = `apps/desktop/crates/dringg-app-engine`. The C++ core is `core/src`.

Short answers:
- Q2 location: preferences.txt lives in the CONFIG base (`config_base_dir`), not the data base (`UI/src/main.rs:144-145`). The earlier contradictory inventory is wrong on this point.
- Q6: reserved route UUIDs are a preference key `<app_id>.pref.hostedProfileIDs` in preferences.txt, holding a JSON array of UUID strings. Not a file of its own, not in the secret store.

---

## 1. Directories, identities, environment variables

### 1.1 Base directories (`UI/src/platform/dirs.rs`)

| OS | data base (`data_base_dir`, l.31-42) | config base (`config_base_dir`, l.44-55) |
|---|---|---|
| macOS (`cfg!(target_os="macos")`) | `$HOME/Library/Application Support/DringgDesktop` (`MACOS_BASE` l.21, l.36) | same (l.49) |
| Windows (`cfg!(windows)`) | `%LOCALAPPDATA%` (l.38) | `%APPDATA%` (l.51) |
| Linux (other) | `$XDG_DATA_HOME`, else `$HOME/.local/share` (l.40) | `$XDG_CONFIG_HOME`, else `$HOME/.config` (l.53) |

- Module doc table l.4-8. Windows is marked "UNVERIFIED" at l.8.
- `env_path` (l.23-25) rejects EMPTY values only. It does NOT require absolute paths.
- `home()` = `$HOME` (l.27-29). Returns None when unset, and then no base exists.
- Discrepancy: `PLAT/src/fsutil.rs:8-9` `env_path` also rejects relative values (`.filter(|p| p.is_absolute())`), and `fsutil::xdg_config_home` / `xdg_data_home` (fsutil.rs:12-19) use that stricter version. So with a relative `XDG_DATA_HOME` the database and contacts (dirs.rs path) and the launcher/autostart files (fsutil path, used by `UI/src/os/mod.rs:108-116`) resolve to different roots. Not pinned by any test found.

### 1.2 Identity folder (`CORE/src/platform/app_identity.rs`)

- Production id `"org.dringg.phone.desktop"` (l.15). Unbundled fallback `"org.dringg.phone.desktop.unbundled"` (l.17), used when the id is blank (l.22-26).
- Sanitising (l.32-34): ASCII alphanumerics, `.`, `-`, `_` are kept; every other char becomes `_`; max 120 chars.
- `data_folder_name` (l.45-53):
  - production: `DringgPhoneDesktop` (l.47).
  - id starting with `org.dringg.phone.desktop.` and a non-empty suffix: `DringgPhoneDesktop.<suffix>` (l.49-50). Dev id gives `DringgPhoneDesktop.dev`.
  - otherwise: `DringgPhoneDesktop.<full id>` (l.51).
- `data_directory(base)` = `base/<folder>` (l.70-72). `database_path` = `base/<folder>/dringg.sqlite` (l.75-77).
- Test pins: `production_identity_names` (l.91-103), `dev_identity_is_disjoint_from_production` (l.106-118, expects `/tmp/base/DringgPhoneDesktop.dev/dringg.sqlite`), `missing_or_hostile_ids_never_fall_back_to_production` (l.129-140). `UI/src/app/identity.rs:34` also pins `"DringgPhoneDesktop.dev"`.

### 1.3 Which id a process runs as (`UI/src/app/identity.rs`)

- `APP_ID_ENV = "DRINGG_APP_ID"` (l.8). `DEV_APP_ID = "org.dringg.phone.desktop.dev"` (l.9).
- `resolve(override, debug)` (l.12-18): `Some(id)` => `AppIdentity::new(Some(id))` (so any value is sanitised, a blank value gives UNBUNDLED); `None && debug` => dev; `None && !debug` => production.
- `from_environment` (l.20-22) uses `cfg!(debug_assertions)`. Debug builds therefore use the dev id unless overridden.
- Test: `debug_builds_and_overrides_never_default_to_production` (l.28-35).

### 1.4 Effect of `DRINGG_DATA_DIR` (`UI/src/platform/dirs.rs`)

- `DATA_DIR_ENV = "DRINGG_DATA_DIR"` (l.19).
- If set and non-empty (l.24, l.32-34 for data, l.45-47 for config), it REPLACES both base dirs (on all OSes). The identity folder is still appended by `data_directory` (`main.rs:108,145,149`).
- Docs: l.10 "overrides both (tests and the autopilot can keep everything in one disposable folder)".
- Test `macos_base_never_is_the_swift_apps_folder` (l.59-68) pins the macOS base as `…/DringgDesktop/DringgPhoneDesktop/` when the override is not set.

### 1.5 Bundle/app identifiers and where defined

| Identifier | Value | Defined |
|---|---|---|
| Production app id | `org.dringg.phone.desktop` | `CORE/src/platform/app_identity.rs:15` (used by `production()` l.28-30 and `resolve` `UI/src/app/identity.rs:16`) |
| Dev app id (debug builds) | `org.dringg.phone.desktop.dev` | `UI/src/app/identity.rs:9` |
| Unbundled fallback | `org.dringg.phone.desktop.unbundled` | `CORE/src/platform/app_identity.rs:17` |
| Test id | `org.dringg.phone.desktop.test` | `CORE/src/intents/mod.rs:62` (test rig) |
| Macos Swift app id (NOT used by this app) | `org.dringg.phone` | only in comments and tests: `UI/src/platform/dirs.rs:13`, `CORE/src/platform/app_identity.rs:7,122` |
| Notification categories | `org.dringg.call.incoming`, `org.dringg.call.missed` | `CORE/src/platform/notifier.rs:4-5` |
| Windows call-link ProgID | `<data folder>.CallLink` (prod: `DringgPhoneDesktop.CallLink`) | `PLAT/src/registry_model.rs:76-78` |

- Packaging identifiers (Info.plist, MSIX manifest, Flatpak id): NOT FOUND in the crates. `UI/build.rs:26` only writes `app-icon.rc`.

### 1.6 Every environment variable read

Rust app, non-test code:

| Variable | Read at | Purpose |
|---|---|---|
| `DRINGG_APP_ID` | `UI/src/app/identity.rs:8,21` | application id override |
| `DRINGG_DATA_DIR` | `UI/src/platform/dirs.rs:19,32,45` | both base dirs |
| `DRINGG_LANG` | `PLAT/src/locale.rs:10,20` | UI language (overrides OS language, `--lang` wins over both) |
| `DRINGG_NULL_AUDIO` | `UI/src/main.rs:54` | value `1` only |
| `DRINGG_IT_SERVER` | `UI/src/main.rs:122` | autopilot server (required with `--autopilot`) |
| `DRINGG_AUTOPILOT_PASSWORD`, `EXT1003_PASSWORD` | `UI/src/main.rs:126` | autopilot password (values not recorded here) |
| `DRINGG_AUTOPILOT_USER` | `UI/src/main.rs:130` | autopilot user, default `1003` |
| `HOME` | `UI/src/platform/dirs.rs:27-29`; `PLAT/src/fsutil.rs:14,19` | base dirs fallbacks |
| `XDG_DATA_HOME` | `UI/src/platform/dirs.rs:40`; `PLAT/src/fsutil.rs:19` | Linux data base |
| `XDG_CONFIG_HOME` | `UI/src/platform/dirs.rs:53`; `PLAT/src/fsutil.rs:14` | Linux config base |
| `LOCALAPPDATA` | `UI/src/platform/dirs.rs:38` | Windows data base |
| `APPDATA` | `UI/src/platform/dirs.rs:51` | Windows config base |
| `XDG_RUNTIME_DIR` | `PLAT/src/instance/mod.rs:167` | Linux single-instance socket dir |
| `USERNAME`, `USER` | `PLAT/src/instance/mod.rs:168` | Windows pipe name / fallback |
| `COMPUTERNAME`, `HOSTNAME` | `RT/src/lib.rs:504-505` | device name sent to the realtime service |

Other reads:
- `CORE/src` C++: `SSL_CERT_FILE`, `SSL_CERT_DIR` via `getenv` at `core/src/trust_store_posix.cpp:186`. No other `getenv` in `core/src` (grep).
- `RC` (`UI/build.rs:28`) and `CARGO_*` / `OUT_DIR` / `CARGO_MANIFEST_DIR` are build-time only.
- Test-only: `DRINGG_IT_SERVER`, `EXT1003_PASSWORD` (`ENG/tests/live.rs:53,57`), `DRINGG_DBUS_FAKES`, `DRINGG_FAKE_NOTIFY_LOG` (`PLAT/tests/linux_dbus.rs:20,102`), `SOCK_ENV`/`EXPECT_ENV` (`PLAT/tests/instance_processes.rs:22`), `DRINGG_APP_ID`/`DRINGG_DATA_DIR`/`XDG_*` (`PLAT/tests/linux_container.sh:50,89`).
- Not in the crates: `DRINGG_LANG` consumed by `sys_locale` (third party; OS locale not inspected).

### 1.7 Fallbacks when no base exists

- No data base: `UI/src/main.rs:108` uses `std::env::temp_dir()` for the single-instance endpoint folder (so the socket goes to a temp folder), and `main.rs:148-149` passes `None` (no database, contacts path None; `ENG/src/lib.rs:180-181` returns no db path).
- No config base: `main.rs:146` uses `InMemoryPreferences` (nothing persisted).

---

## 2. preferences.txt

### 2.1 Location (resolved)

- Config base, plus identity folder: `config_base/<identity folder>/preferences.txt`.
  - Code: `UI/src/main.rs:144-145` => `FilePreferences::open(&identity.data_directory(&base))` with base from `dirs::config_base_dir()`.
  - `UI/src/platform/prefs_file.rs:14` `FILE_NAME = "preferences.txt"`; l.87-88 `open(dir)` joins `FILE_NAME`.
- Examples: Linux prod `$XDG_CONFIG_HOME/DringgPhoneDesktop/preferences.txt` (or `~/.config/...`); Windows prod `%APPDATA%\DringgPhoneDesktop\preferences.txt`; macOS dev `~/Library/Application Support/DringgDesktop/DringgPhoneDesktop.dev/preferences.txt`. Windows is UNVERIFIED per dirs.rs:8.

### 2.2 Grammar

- Header line, exactly: `# dringg-preferences 1` (`prefs_file.rs:13`). Compared with `lines.next() != HEADER` (l.58). Any other first line means the whole file is treated as empty (l.56-60, l.89 `and_then(parse)` => default).
- Every later line:
  - empty line or line starting with `#`: skipped (l.63).
  - otherwise split at the FIRST `=` (`split_once('=')`, l.66). Lines without `=` are silently ignored.
  - key and value are each unescaped (l.67).
- Serialization (l.73-83): header, `\n`, then for each entry in `BTreeMap` order (sorted by UNESCAPED key, byte order): `esc(key) "=" esc(value) "\n"`. Every line ends with LF; no CRLF written.
- Escaping (`escape`, l.21-33):
  - `\` becomes `\\`
  - LF becomes `\n` (2 chars)
  - CR becomes `\r`
  - `=` becomes `\e`
  - everything else verbatim (UTF-8).
- Unescaping (`unescape`, l.35-53): `\n`=>LF, `\r`=>CR, `\e`=>`=`, `\\`=>`\`; any other `\x` => `x`; a trailing lone `\` is dropped.
- Encoding: UTF-8 (`read_to_string`, l.89; invalid UTF-8 yields an empty map). No BOM written, none skipped.
- Comments: only whole lines starting with `#` (l.63). Not escaped. A KEY beginning with `#` would be written as a comment line and silently lost on reload. No such key is used in the app (all keys start with the app id).
- Ordering: sorted (BTreeMap, l.61 and l.18).
- Duplicate keys: last one wins (`BTreeMap::insert`, l.67).

Tests pinning grammar: `round_trips_escaped_values_and_survives_reopen` (`prefs_file.rs:161-182`, checks `"weird=key"` and `"a=b\\c\nd\re"`), `unknown_version_or_garbage_reads_as_empty` (l.184-195; `# dringg-preferences 2` => None; comment and `noequals` lines ignored; non-UTF-8 file reads empty).

### 2.3 Atomic write (`write_atomically`, `prefs_file.rs:105-122`)

1. `create_dir_all(parent)` (l.107).
2. Temp name: `.preferences.txt.tmp-<pid>` in the same folder (l.108).
3. Open with `write(true).create(true).truncate(true)` and `mode(0o600)` on Unix (l.110-116).
4. `write_all`, then `sync_all` (l.118-119).
5. `rename(tmp, path)` (l.121). No directory fsync.

Permissions: mode 0600 on Unix, applied at creation of the temp file (l.115). Windows: no ACL change (default inherited from the folder).

### 2.4 Failures

- Missing file: empty map, no error (`open` `.ok()` => `unwrap_or_default`, l.89).
- Parse error or unknown version: empty map (l.89, l.56-60). The next write REPLACES the file (write uses the in-memory map, l.97-101 and l.125-130).
- Write failure in `set_string`/`remove`: value still updated in memory (`set_string` inserts at l.139 before `persist` at l.140). `persist` prints to stderr on EVERY failure (l.98-100). The file header comment (l.4-5) says "reported once"; the code does not do that. Discrepancy.
- Write failure in `try_set_string` (l.125-130): in-memory map NOT updated, returns `Err("Hosted routing could not be saved")` (l.128).
- `get_bool` reads only the exact strings `"true"` / `"false"`, anything else = None (`CORE/src/platform/preferences.rs:14-20`).
- The trait default for `try_set_string` returns `Err("Durable preferences unavailable")` (`preferences.rs:10-12`); `InMemoryPreferences` does not override it.

### 2.5 Complete key list

All keys are `<app_id>.pref.<name>` via `AppIdentity::pref_key` (`CORE/src/platform/app_identity.rs:65-67`). For production the prefix is `org.dringg.phone.desktop.pref.`.

| name | type and values | default if absent | written by |
|---|---|---|---|
| `showTrayItem` | bool `"true"`/`"false"` | true (`CORE/src/presentation/settings.rs:172`, doc l.175) | `set_show_tray_item` (`settings.rs:178-180`) via `UI/src/os/mod.rs:568` |
| `keepRunningInTray` | bool | true (`settings.rs:183`, doc l.182) | `set_keep_running_in_tray` (`settings.rs:185-187`) via `UI/src/os/mod.rs:582` |
| `appearance` | string `system` / `light` / `dark` (`settings.rs:122-128`) | `system` (`settings.rs:136-138`) | `set_appearance` (`settings.rs:191-193`) via `UI/src/settings/general.rs:23` |
| `settingsPane` | string `general` / `accounts` / `audio` (`settings.rs:20-26`) | `general` (`settings.rs:35-37`) | `set_settings_pane` (`settings.rs:197-199`) via `settings.rs:223` |
| `audioInput` | string `driver U+001F name` (`CORE/src/presentation/audio.rs:28-34`) | absent = system default | `AudioPreference::save` (`audio.rs:55-62`); removed when None (`audio.rs:59`) |
| `audioOutput` | same as audioInput | same | same |
| `hasPassword.<uuid>` | bool `"true"`; set = true, cleared by REMOVE (`CORE/src/storage/mod.rs:52-62`) | false (`storage/mod.rs:55`) | `PasswordHints::set` (`storage/mod.rs:57-62`) |
| `hostedProfileIDs` | JSON array of UUID strings, see section 6 | empty array | `UI/src/main.rs:165-172` (`try_set_string`) and read at `main.rs:159` |

- The audio value is the UTF-8 bytes `driver` + U+001F + `name`; empty name is rejected on decode (`audio.rs:31-34`). An unreadable value means system default (`audio.rs:48-49`).
- Test names pinning these:
  - `CORE/src/presentation/settings.rs`: `default_is_system_and_nothing_written_until_chosen` (l.269), `appearance_round_trip_under_identity_derived_key` (l.276), `unknown_stored_value_is_system` (l.288), `tray_preferences_default_on_and_persist` (l.311), `defaults_to_general_unknown_falls_back_and_last_pane_persists` (l.332).
  - `CORE/src/presentation/audio.rs:227` `preference_persistence_uses_identity_derived_keys`. This pins `audioInput` and the garbage-value case.
  - `CORE/src/storage/mod.rs:241` `password_hints_round_trip_per_identity`; `CORE/src/intents/tests.rs:396,529` set `hasPassword.<uuid>` directly.
  - Test names only: `UI/src/platform/prefs_file.rs:161` and `:184`.

---

## 3. contacts.csv

### 3.1 Location

- Data base, plus identity folder, file name `contacts.csv`: `UI/src/platform/contacts_file.rs:13` (`FILE_NAME`), l.26-28 (`for_identity`: `identity.data_directory(&p).join(FILE_NAME)`), called from `UI/src/main.rs:149` with `dirs::data_base_dir()`.
- Temp file during save: `.dringg-contacts-<pid>-<seq>.tmp` in the same folder (`contacts_file.rs:124`).
- Export default name: `contacts-export.csv` (`UI/src/contacts.rs:436`).

### 3.2 Two formats

Storage (the app's own book) and interchange (import/export) are DIFFERENT formats.

Storage (`encode_storage`/`decode_storage`, `CORE/src/contacts.rs:290-311`):
- First line: `# dringg-contacts 1\n` (`STORAGE_HEADER`, `contacts.rs:14`, LF only).
- Then CSV with header `id,name,address,email,notes\r\n` (`contacts.rs:314`).
- Record: id, then the 4 fields, each wrapped in `"` (see 3.3). Each record ends with `\r\n` (`contacts.rs:327`).
- Decode requires the exact prefix `# dringg-contacts 1\n` (l.298, else `InvalidStorage("Missing or unsupported version.")`), the exact header row (l.301-303), exactly 5 fields per row (l.306), and a valid UUID in column 0 (l.307). Storage limit 8 MiB (`MAX_STORAGE_BYTES`, `contacts.rs:12`, checked l.297). Max 10,000 contacts (`MAX_CONTACTS`, l.13).

Interchange (`export_csv` = `csv_for_contacts(.., false)`, `contacts.rs:189-191`, `313-329`):
- Header `name,address,email,notes\r\n` (no id column, no storage prefix).
- Same quoting and CRLF as above.

### 3.3 Quoting and line endings

- Every field is always quoted on write (`contacts.rs:319-326`). A `"` inside a field is doubled. No backslash escaping. Embedded CR/LF are written literally inside the quotes.
- Record terminator: CRLF on write.
- Read (`parse_csv`, `contacts.rs:357-402`): accepts CR, LF, or CRLF as terminator (l.382-384); physically blank lines are ignored (l.383-385); NUL byte is an error (l.361); a quote is only allowed at the start of a field (l.376); text after a closing quote is an error (l.393); unclosed quote is an error (l.397); max 64 columns (l.379).
- Round trip test: `csv_round_trip_keeps_unicode_commas_quotes_and_multiline_notes` (`contacts.rs:483`).

### 3.4 Encoding, BOM

- UTF-8. Storage: `read_bounded` then `String::from_utf8` (`contacts_file.rs:58-66`); non-UTF-8 is an error.
- BOM: stripped ONLY on import (`parse_import`, `contacts.rs:335`: `strip_prefix('\u{feff}')`). Storage decode does not strip a BOM, so a BOM before `# dringg-contacts 1` makes the file invalid.
- Export and storage write NO BOM.

### 3.5 Import rules (`parse_import`, `contacts.rs:334-355`; `import_csv`, `contacts.rs:169-187`)

- Header is matched case-insensitively after trim (l.337-339). Aliases mapped to `address`: `phone`, `number`, `phone number`, `sip`, `sip address` (l.338).
- Required: `name` and `address` (l.343-344). Optional `email` and `notes` (l.345-346). Other columns are ignored.
- Column names must be nonempty and unique (l.342), else error at CSV row 1.
- Every data row must have exactly as many fields as the header (l.349), else error at that row.
- Each row validated by `validate_draft` (l.351). On ANY error the whole import fails and nothing is saved (test `malformed_import_never_partially_saves`, `contacts.rs:508-523`).
- Validation (`contacts.rs:231-254`):
  - name trimmed; non-empty; <= 256 bytes; no control chars.
  - address trimmed; non-empty; <= 1024 bytes; no control chars; then `sanitise_paste` (`presentation/dial.rs`); then no whitespace, no `<`, `>`, `"`.
  - email trimmed; <= 320 bytes; no control or whitespace.
  - notes <= 4096 bytes; control chars other than `\n`, `\r`, `\t` rejected.
- Merge rule: NONE. Dedup key is `address_key` (`contacts.rs:256-268`): SIP/SIPS scheme and host lowercased, user part case kept, `tel:` prefix stripped, phone formatting normalised via `sanitise_paste`. An imported row whose key matches an existing contact OR an earlier row of the same file is SKIPPED (`contacts.rs:177-181`). Existing contacts are never updated.
- Import limits: 5 MiB (`MAX_IMPORT_BYTES`, l.11, checked l.171). Max 10,000 contacts (`MAX_CONTACTS`, parse l.335 and `validate_book`).
- Fixture expectations: `portable_fixture_matches_mobile_interchange_contract` (`contacts.rs:611-623`) and `import_accepts_aliases_reordered_columns_and_ignores_unknown_columns` (`contacts.rs:499`).

### 3.6 Export

- `export_csv` = interchange format (no ids) (`contacts.rs:189-191`).
- Write: `write_csv` (`contacts_file.rs:72-97`) refuses a target that is the protected book file (by path, l.73-82) or whose first bytes equal `# dringg-contacts 1\n` (l.85-91). Then `write_atomic`.

### 3.7 ID generation

- Random UUID v4 (`UI/src/platform/ids.rs:33-39`): 16 bytes from `RandomState` SipHash mixes of time, counter, salt, PID (`ids.rs:22-30`), then `Uuid::from_random_bytes` (v4).
- Core allocates via `fresh_id` (`contacts.rs:205-212`), retrying until unique, max `MAX_CONTACTS+1` tries.
- Storage stores the UUID in lowercase hyphenated form (`CORE/src/domain/ids.rs:48-53`).
- Test: `restarted_id_generator_does_not_reuse_saved_identity` (`contacts.rs:601`); `ids_are_v4_and_distinct` (`UI/src/platform/ids.rs:46-53`).

### 3.8 Malformed saved files

- Unreadable or invalid storage: `load` fails, the model is not loaded, and writes are blocked (`contacts.rs:113-122`, `require_loaded` l.194-196). Tests: `unreadable_or_invalid_repository_blocks_writes_until_recovered` (l.550), `invalid_saved_files_are_never_read_as_an_empty_address_book` (l.571).
- Missing file = empty book (`contacts_file.rs:36-43`, NotFound branch).
- `UI/src/platform/contacts_file.rs` tests: `corrupt_data_is_not_silently_overwritten` (l.192), `exports_replace_only_interchange_files_and_preserve_book` (l.203), `export_cannot_replace_even_a_missing_or_corrupt_private_book` (l.218), `bounded_reads_and_failed_replace_do_not_leave_temporary_files` (l.230), `missing_data_directory_reports_failure` (l.242), `create_edit_delete_survive_restart_with_stable_identity` (l.174).

### 3.9 Fixtures (verbatim)

Location: `tests/fixtures/contacts/` at the REPO ROOT (`/Users/keytrap/DEV/keytrap-x86/DringgPhone/tests/fixtures/contacts/`). The path `apps/desktop/crates/dringg-app-ui/tests/fixtures/contacts/` does NOT exist (NOT FOUND). Referenced at `CORE/src/contacts.rs:613` and by `include_str!("../../../../../tests/fixtures/contacts/malformed.csv")` near `contacts.rs:620`.

`portable.csv` (239 bytes, LF line endings, UTF-8, no BOM). The `Élodie` name is raw UTF-8 `É`:

```
name,address,email,notes
"Élodie, support","+33 (1) 23-45-67-89","elodie@example.com","First line
Second line with ""quotes"""
"Alice","sip:Alice@EXAMPLE.com","","SIP user names keep their case"
"Bob","1002","bob@example.com","Extension"
```

Expected import: 3 imported, 0 skipped (`contacts.rs:614`). The Élodie address is normalised to `+33123456789` (`contacts.rs:616`).

`malformed.csv` (106 bytes, LF):

```
name,address,email,notes
Alice,1001,,Valid first record must not be saved
Bob,1002,,"Unclosed quoted note
```

Expected: import error and no change to the book (`contacts.rs:620-622`).

---

## 4. SQLite database

### 4.1 File and location

- File name: `dringg.sqlite` (`CORE/src/platform/app_identity.rs:18`, `DATABASE_FILE_NAME`).
- Location: `data_base/<identity folder>/dringg.sqlite` (`app_identity.rs:75-77`), with the data base from 1.1. The engine derives the path at `ENG/src/lib.rs:180-181` and `194`.
- Folder created by the Rust engine with mode 0700 on Unix (`ENG/src/lib.rs:299-309`, chmod l.306). File created by the core.
- SQLite side files: `dringg.sqlite-wal` and `dringg.sqlite-shm` (WAL mode, see below), same folder, inheriting the main file's permissions (`CORE/src/storage/database.cpp:37` comment; the crates use the path `core/src/storage/database.cpp`).

### 4.2 Who creates it: the C++ core

- The schema and migrations are in the C++ core: `core/src/storage/schema.cpp`. The Rust code does not execute DDL.
- Open path: `open_and_migrate` (`schema.cpp:81-85`) calls `Database::open(path, latest_version())` and then `migrate`.
- Open (`core/src/storage/database.cpp:165-225`):
  - `sqlite3_open_v2(path, SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_FULLMUTEX)` (l.175).
  - `PRAGMA quick_check(1)` must be `ok` (l.192-196).
  - `user_version` above the max => error "the database schema version N is newer than this version of the core supports (M)" (l.199-201).
  - version 0 with existing tables => "the file is a SQLite database that does not belong to DringgPhone" (l.203).
  - version > 0 requires `PRAGMA application_id` = 0x44524E47 (l.205-207).
  - `PRAGMA foreign_keys=ON` (l.216), `PRAGMA secure_delete=ON` (l.217), `PRAGMA journal_mode=WAL` (l.219-222; non-WAL only warns).
  - Busy timeout `kDefaultBusyTimeoutMs = 5000` (`core/src/storage/database.hpp:38`, applied at database.cpp:179).
- File permissions (`database.cpp:33-52`): created with `open(O_CREAT, 0600)`. Existing files are chmodded to 0600 only after they pass the checks (`restrict_own_file`, l.54-60). Windows relies on the inherited ACL (comment l.65-70).

### 4.3 Schema v1, verbatim (`core/src/storage/schema.cpp:11-50`)

```sql
PRAGMA application_id = 1146244679;

CREATE TABLE accounts (
  uuid           TEXT    NOT NULL PRIMARY KEY CHECK (length(uuid) = 36),
  display_name   TEXT    NOT NULL DEFAULT '',
  username       TEXT    NOT NULL,
  domain         TEXT    NOT NULL,
  auth_username  TEXT    NOT NULL DEFAULT '',
  outbound_proxy TEXT    NOT NULL DEFAULT '',
  transport      INTEGER NOT NULL CHECK (transport BETWEEN 0 AND 2),
  srtp           INTEGER NOT NULL CHECK (srtp BETWEEN 0 AND 2),
  srtp_allow_insecure_signaling INTEGER NOT NULL DEFAULT 0 CHECK (srtp_allow_insecure_signaling IN (0, 1)),
  reg_expiry_sec INTEGER NOT NULL DEFAULT 0 CHECK (reg_expiry_sec BETWEEN 0 AND 86400),
  enabled        INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  sort_order     INTEGER NOT NULL DEFAULT 0,
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL
);
CREATE INDEX accounts_order ON accounts (sort_order, created_at);

CREATE TABLE call_history (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  account_uuid   TEXT,
  account_label  TEXT    NOT NULL DEFAULT '',
  direction      INTEGER NOT NULL CHECK (direction IN (0, 1)),
  remote_uri     TEXT    NOT NULL DEFAULT '',
  remote_display TEXT    NOT NULL DEFAULT '',
  started_at     INTEGER NOT NULL,
  answered_at    INTEGER,
  ended_at       INTEGER NOT NULL,
  duration_ms    INTEGER NOT NULL DEFAULT 0,
  end_sip_status INTEGER NOT NULL DEFAULT 0,
  end_reason     TEXT    NOT NULL DEFAULT '',
  answered       INTEGER NOT NULL DEFAULT 0 CHECK (answered IN (0, 1)),
  missed         INTEGER NOT NULL DEFAULT 0 CHECK (missed IN (0, 1)),
  srtp           INTEGER NOT NULL DEFAULT 0 CHECK (srtp IN (0, 1)),
  codec          TEXT    NOT NULL DEFAULT ''
);
```

- The comment (`schema.cpp:7-10`) says the accounts table has NO password column (ADR 0004). Timestamps are unix milliseconds.
- Schema version mechanism: `PRAGMA user_version` plus an ordered migration list `kMigrations = {{1, kV1}}` (`schema.cpp:52-54`). `migrate` (`schema.cpp:62-79`) runs in one `BEGIN IMMEDIATE` transaction (`core/src/storage/database.cpp:300-301`, `Transaction`), runs each migration above the current `user_version`, and sets `PRAGMA user_version = N`. Only append to the list (`schema.hpp:1-3`).
- Locking: `ProcessLock` (`core/src/storage/database.cpp:320-345`) takes an exclusive byte-range lock on the DB file at offset `kLockOffset = 0x40000000 + 0x10000` (`database.hpp:170`), `F_OFD_SETLK` where available. Windows uses offset `kWindowsLockOffset` (`database.hpp:171`). Owned by `persistence.cpp:11`. A second engine gets "the database is in use by another DringgPhone engine". No separate lock file exists.
- Tests (`core/tests/test_storage.cpp`): `storage: migration from an empty database creates schema v1` (l.90), `storage: connection settings of a file database (WAL, foreign keys, secure delete)` (l.104), `storage: migrations are ordered, transactional and extendable` (l.136), `storage: a newer schema version is refused and untouched` (l.211), `storage: another program's SQLite database is not adopted` (l.225), `storage: the database file and its -wal/-shm files are not readable by others (umask 0)` (l.247).

---

## 5. Secrets

### 5.1 The store API

- Trait: `CORE/src/platform/secret_store.rs:32-38` (`password`, `set_password`, `delete_password`, keyed by account `Uuid`). Error type `SecretStoreError` (l.10-16). "Never contains a secret."
- Production implementation: `UI/src/platform/secret_store.rs`, `CredentialSecretStore`. It uses GPUI's credential API `write_credentials` / `read_credentials` / `delete_credentials` (`secret_store.rs:70-83`). The doc comment (l.1-2) names the backends: macOS Keychain (internet password), Windows Credential Manager, Linux Secret Service via oo7. The GPUI implementation is in `gpui-kit` (not in this crates tree), so NOT FOUND in these crates; the OS mapping is only from that doc comment.
- Calls must come from a non-UI thread; the UI thread refuses (`secret_store.rs:101-103`). Requests are bounded by a 20 s timeout (`secret_store.rs:60`, wait at l.108-110).
- Read: value must be valid UTF-8 (`secret_store.rs:72`, error `CredPasswordNotText`).

### 5.2 Service name and account key

- Service: `<app_id>.sip` (`CORE/src/platform/app_identity.rs:56-58`). Production: `org.dringg.phone.desktop.sip`.
- Item URL: `<service>/<uuid>` (`UI/src/platform/secret_store.rs:94-96`). Example shape: `org.dringg.phone.desktop.sip/<lowercase-uuid>`.
- Username passed to the OS: the same account UUID string (`secret_store.rs:105-106`).
- Test pins: `UI/src/platform/secret_store.rs:177-180` (`org.dringg.phone.desktop.dev.sip/00000000-...`), core `CORE/src/platform/secret_store.rs:116` `round_trip_and_errors_are_surfaced`.

### 5.3 Secret 1: SIP password per account

- Key: the account `Uuid` (profile id). Value: the RAW password string, UTF-8, NOT JSON (`secret_store.rs:77-79`, `password.as_bytes()`).
- Delete on missing item is treated as success (`secret_store.rs:122-124`).

### 5.4 Secret 2: realtime session document

- Key: a fixed UUID `SESSION_KEY = Uuid(0xd1607cf9_231c_4ed3_91b7_3f9de292ce11)` (`RT/src/lib.rs:29`). So its URL is `org.dringg.phone.desktop.sip/d1607cf9-231c-4ed3-91b7-3f9de292ce11` (same service as SIP passwords, same store).
- Value: `serde_json::to_string(&Session)` (`RT/src/lib.rs:474-478`). Plain JSON object, no outer envelope.
- JSON field names (`Session`, `RT/src/lib.rs:166-176`, no rename attribute, so Rust names): `key`, `bearer`, `client_nonce`, `name`, `installation_id` (optional), `tenant_id` (optional), `challenge` (optional object: `id`, `signature`, `expires`, from `ProofChallenge` l.160-164), `routes` (array, `#[serde(default)]`).
- `routes` items are `routing::Route` (`RT/src/routing.rs:33-40`): `local_id`, `remote_id`, `proof`, `username`, `password`. THE `password` FIELD IS THE HOSTED GATEWAY PASSWORD, so the realtime session document carries a secret inside its JSON. Routes are written at `RT/src/lib.rs:917-919` (`if s.routes != routes { s.routes = routes; save(...) }`).
- The `key` field holds a base64 PKCS#8 ECDSA P-256 private key (`RT/src/lib.rs:486-487`, `EcdsaKeyPair::generate_pkcs8`), and `bearer` is a `dpi_` + base64 random token (l.491). Values not recorded here.
- Load: `load_or_create` (`RT/src/lib.rs:480-502`): if the store returns `Some`, parse JSON (invalid JSON => STORAGE error, no regeneration); if `None`, generate and save a new session.
- Error string: `STORAGE = "Real time credentials could not be read or saved securely."` (`RT/src/lib.rs:31`).

Session test: `paused_hosted_provider_retains_only_the_matching_protected_route` (`RT/src/lib.rs:1323`).

### 5.5 Other secrets

- None persisted by the Rust crates beyond the above. The gateway route password in `GatewayEngine` memory (`CORE/src/engine/gateway.rs`) is not written to disk (only the session document carries it).
- Hosted route validation: `Gateway` password must be 43 chars of `[A-Za-z0-9_-]` (`RT/src/routing.rs:64-69`).

### 5.6 Store unavailable

- Read error for SIP password: account resolves to "password required" (visible, not silent). `CORE/src/storage/mod.rs:1-10` doc. Test `unreadable_secret_store_surfaces_error_and_requires_password` (`storage/mod.rs:192`).
- Realtime routing: `Saved SIP password unavailable` (`RT/src/routing.rs:108-109, 139-140`).
- Write failure on save: engine account change is rolled back (test `secret_store_write_failure_rolls_back_engine_account`, `CORE/src/intents/tests.rs:471`).
- Realtime session read/write failure: `STORAGE` error string (`RT/src/lib.rs:474-482`); no fallback file, no regeneration on read error.

---

## 6. Realtime route reservations

- Persisted in the PREFERENCES FILE (section 2), key `<app_id>.pref.hostedProfileIDs`. Example production key: `org.dringg.phone.desktop.pref.hostedProfileIDs`.
- Value: `serde_json::to_string(ids)` where `ids: Vec<String>` of profile UUIDs, lowercase hyphenated (`UI/src/main.rs:170-171`). Example shape: `["<uuid>","<uuid>"]`. No spaces are added by serde_json.
- Read at startup: `UI/src/main.rs:159` => `RT/src/routing.rs:82-88`: parse as `Vec<String>`; any parse failure yields empty; entries that fail `Uuid::parse` are dropped; each becomes reserved with `None`.
- Written by `RT/src/routing.rs:172-173` (`reserve(&ids)`, ids are the keys of `desired`, which holds reserved and hosted profiles) through the closure in `UI/src/main.rs:170-172`, which calls `prefs.try_set_string(&key, &raw)`.
- Failure: `try_set_string` returns Err `"Hosted routing could not be saved"` (`UI/src/platform/prefs_file.rs:128`), and the in-memory map is not changed; `apply` then returns the error and does not commit the route (`routing.rs:173`).
- Tests: `failed_marker_or_native_handoff_never_commits_a_route_and_retry_can_recover` (`RT/src/routing.rs:267`) and `edited_provider_credentials_never_use_an_old_gateway_route` (`RT/src/routing.rs:224`).

Answer to Q6 (one line): reservations are the JSON array of UUIDs in the preference key `<app_id>.pref.hostedProfileIDs` inside preferences.txt (no separate file, no secret store).

---

## 7. Other run-time files, sockets, registry, autostart

| Artifact | Location | Format or content | Source |
|---|---|---|---|
| preferences.txt | config base/identity folder | section 2 | `UI/src/platform/prefs_file.rs` |
| preferences temp | same folder | `.preferences.txt.tmp-<pid>` | `prefs_file.rs:108` |
| contacts.csv | data base/identity folder | section 3 | `UI/src/platform/contacts_file.rs:13,26-28` |
| contacts temp | same folder | `.dringg-contacts-<pid>-<seq>.tmp` | `contacts_file.rs:124` |
| dringg.sqlite, -wal, -shm | data base/identity folder | section 4 | `CORE/src/storage/database.cpp` |
| tls-windows-roots.pem | identity data folder (db_path parent), Windows only | PEM text of native root certs | `ENG/src/windows_trust.rs:42` |
| tls temp | same folder | `.tls-windows-roots-<pid>.tmp` | `windows_trust.rs:43` |
| Single-instance endpoint, Linux | `$XDG_RUNTIME_DIR/<app id>.instance.sock` if the dir exists, else `<data folder>/instance.sock` | Unix socket, mode 0600 (`PLAT/src/instance/unix.rs:33`) | `PLAT/src/instance/mod.rs:158-160` |
| Single-instance endpoint, macOS | `<data folder>/instance.sock` | same | `mod.rs:158-160` (non-Linux branch) and doc table l.7-8 |
| Single-instance mutex, Windows | `Local\<app id>.instance` | named mutex | `mod.rs:153` |
| Single-instance pipe, Windows | `\\.\pipe\<app id>.<user>.instance` (user: ASCII alnum, else `_`, max 64) | named pipe, local only | `mod.rs:154-156` |
| Instance message | ASCII lines: `DRINGG-INSTANCE/1`, `ACTIVATE`, optional `LINK <pct-encoded>`, `END`; max 8 KiB, max 8 links | wire protocol | `mod.rs:24-28, 79-86, 96-130` |
| Linux desktop entry (call links) | `$XDG_DATA_HOME/applications/<app id>.desktop` | Desktop Entry text (exact text: test `handler_entry_exact_text`, `PLAT/src/desktop_entry.rs:224`) | `PLAT/src/linux_desktop.rs:28`; builder `desktop_entry.rs:72-82` |
| Linux icon | `$XDG_DATA_HOME/icons/hicolor/256x256/apps/<app id>.png` | PNG (embedded asset) | `linux_desktop.rs:39-42` |
| Linux autostart | `$XDG_CONFIG_HOME/autostart/<app id>.desktop` | Desktop Entry text: `[Desktop Entry]`, `Type=Application`, `Version=1.5`, `Name=Dringg Phone`, `Comment=…`, `Exec=<exe> --start-in-tray`, `Icon=<app id>`, `NoDisplay=true`, `X-GNOME-Autostart-enabled=true`, `X-Dringg-AppId=<app id>` (exact text: test `autostart_entry_exact_text_and_state`, `desktop_entry.rs:236`) | `PLAT/src/autostart.rs:91`, `desktop_entry.rs:83` |
| Linux mimeapps | `$XDG_CONFIG_HOME/mimeapps.list` | INI, `[Default Applications]` section edited, only own file ownership markers | `PLAT/src/url_handler.rs:121,149-152`; `desktop_entry.rs:140` |
| Windows autostart | `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, value `Dringg Phone` (or `Dringg Phone (<id>)`) = `"<exe>" "--start-in-tray"` | REG_SZ | `PLAT/src/registry_model.rs:13,61-69`; `autostart.rs:6` |
| Windows Task Manager toggle | `HKCU\...\Explorer\StartupApproved\Run` | read only | `registry_model.rs:15,71` |
| Windows call links | `HKCU\Software\Classes\<scheme>\shell\open\command`, ProgID `<folder>.CallLink` | REG_SZ | `registry_model.rs:76-78, 91-127` |
| Windows capabilities | `HKCU\Software\<folder>\Capabilities` (`URLAssociations`) | REG_SZ | `registry_model.rs:81-82, 91-118` |
| Windows mic consent | `HKCU\...\CapabilityAccessManager\ConsentStore\microphone` | read only | `registry_model.rs:152-153` |
| Logs | none in files | stderr (`eprintln!`) and `--trace` lines | `UI/src/main.rs:100,139`, `prefs_file.rs:99`. `CORE/src/log.cpp` has a sink callback; grep found no file output (`fopen`/`ofstream`) in it |
| Test artefacts | `build/desktop/test-tmp/` and `build/desktop/live-engine-*` | tests only | `prefs_file.rs:156`, `ENG/tests/live.rs:58` |

- Writes to the Linux desktop entry and mimeapps only happen when `linux_desktop::install` / `SystemRegistrar` run, which needs OS integration on (not `--no-os-integration`, `UI/src/main.rs:107,163`).

---

## 8. Go port: must read and write identically

| Artifact | Location rule | Format | Pinned by | Risk if changed |
|---|---|---|---|---|
| Identity folder name | `DringgPhoneDesktop` (prod) / `DringgPhoneDesktop.<suffix>` (`app_identity.rs:45-53`) | string | `app_identity.rs` tests l.91-140; `identity.rs:34` | a new name orphans all data and reads another app's |
| Data base | `$XDG_DATA_HOME` or `~/.local/share` (Linux); `LOCALAPPDATA` (Win); `~/Library/Application Support/DringgDesktop` (mac) | path | `dirs.rs:60-68` (mac) | DB and contacts not found |
| Config base | `$XDG_CONFIG_HOME` or `~/.config`; `APPDATA`; same mac | path | none for Linux/Windows | prefs not found |
| `DRINGG_DATA_DIR` | overrides both bases | env | `dirs.rs` | test harness breaks |
| preferences.txt | config/identity folder | `# dringg-preferences 1` header, `k=v` LF lines, escapes `\\ \n \r \e` | `prefs_file.rs:161-195` | wrong parse loses all prefs (file replaced on next write) |
| preferences key names | `<app id>.pref.<name>`: showTrayItem, keepRunningInTray, appearance, settingsPane, audioInput, audioOutput, hasPassword.<uuid>, hostedProfileIDs | strings/bools as section 2.5 | `settings.rs:269-340`; `audio.rs:227`; `storage/mod.rs:241` | settings reset; hosted routing forgotten |
| audio value | `driver` + U+001F + `name` | UTF-8 | `audio.rs:227` | device not restored |
| contacts.csv storage | data/identity folder; `# dringg-contacts 1\n` + `id,name,address,email,notes\r\n`; every field quoted; CRLF | CSV | `contacts.rs:483-507`; `contacts_file.rs:173-246` | book unreadable; app refuses to write |
| contacts export/import | `name,address,email,notes` CRLF, quoted, BOM ignored on import; aliases `phone`/`number`/`phone number`/`sip`/`sip address` | CSV | `contacts.rs:499-523, 611-623`; fixtures in `tests/fixtures/contacts/` | mobile interchange breaks (fixture contract) |
| dringg.sqlite | data/identity folder; `application_id` 1146244679; `user_version` 1; tables `accounts`, `call_history` as section 4.3; WAL; foreign keys; secure_delete | SQLite | `core/tests/test_storage.cpp` | DB rejected as foreign or newer |
| single-instance socket/pipe/mutex | section 7 names | protocol `DRINGG-INSTANCE/1` | `instance/mod.rs:225-300`; `tests/instance_processes.rs` | second launch not forwarded |
| SIP password | keychain/credential item, service `<app id>.sip`, URL `<service>/<uuid>`, username = uuid, value = raw UTF-8 | OS store | `ui/platform/secret_store.rs:135`; `core/secret_store.rs:116` | existing passwords unreadable (users must re-enter) |
| realtime session item | same service, URL `<service>/d1607cf9-231c-4ed3-91b7-3f9de292ce11`, value JSON (`key`, `bearer`, `client_nonce`, `name`, `installation_id`, `tenant_id`, `challenge`, `routes`) | JSON | `RT/src/lib.rs:1323`; `RT/src/routing.rs:224,267` | device re-enrolls; session secrets leak if logged |
| hostedProfileIDs | preference key above, JSON array of UUID strings | JSON array | `routing.rs:224,267` | reservations lost or duplicated |
| Linux desktop/autostart/mimeapps files | section 7 paths; exact text per test | Desktop Entry | `desktop_entry.rs:224-246`; `autostart.rs:164`; `url_handler.rs:216` | launcher and autostart break or are seen as foreign (`X-Dringg-AppId` ownership) |
| Windows registry values | section 7 keys and value names | REG_SZ | `registry_model.rs:175-200` | autostart and call links break |

---

## NOT FOUND list

- Packaging identifiers (Info.plist, MSIX, Flatpak): not in crates. Searched `identifier`, `bundle`, `org.dringg`, `com.dringg` across `apps/desktop/crates`.
- `apps/desktop/crates/dringg-app-ui/tests/fixtures/contacts/`: does not exist. The fixtures are at repo-root `tests/fixtures/contacts/`.
- GPUI credential backends (Keychain / Credential Manager / Secret Service code): in `gpui-kit`, not in these crates. Only the doc comment at `UI/src/platform/secret_store.rs:1-2` names them.
- Any run-time log file: none found in the crates or `core/src/log.cpp`.
- `dringg.h` (the C ABI header, `db_path` doc): not read. Only the core source was searched.
- OS locale env vars read by `sys_locale`: third-party code, not inspected.
- Windows runtime behaviour of any of the above: marked UNVERIFIED in source (`dirs.rs:8`, `instance/mod.rs:7` table, `autostart.rs:6`). Not checked here.

Searches run (read-only): `grep` over `apps/desktop/crates` for `env::var`, `var_os`, `env!`, `XDG_`, `APPDATA`, `LOCALAPPDATA`, `dirs::`, `ProjectDirs`, `com.dringg`, `org.dringg`, `fs::write`, `File::create`, `OpenOptions`, `create_dir`, `rename`, `set_permissions`, `pref_key`, `set_string`, `get_string`, `try_set_string`, `CREATE TABLE`, `PRAGMA`, `getenv` in `core/src`.

---

## Discrepancies found in code vs comments (for the port)

1. Relative `XDG_*` values: accepted by `dirs.rs:23-25`, rejected by `fsutil.rs:8-9`.
2. Preferences write errors: header says "reported once" (`prefs_file.rs:4-5`), code reports each time (`prefs_file.rs:98-100`).
3. Preference keys starting with `#` are lost on reload (`prefs_file.rs:63`, `escape` l.21-33 does not escape `#`). No such key exists today.
4. Realtime session item contains the hosted gateway password (`RT/src/routing.rs:33-40`, `RT/src/lib.rs:175`). Not a file, but it is a secret inside the JSON.
5. No data base => single-instance endpoint goes to the temp dir (`UI/src/main.rs:108`).
