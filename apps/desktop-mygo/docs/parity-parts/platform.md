# Parity inventory: `dringg-app-platform` (OS integrations)

Source of truth: the Rust code and tests of `apps/desktop/crates/dringg-app-platform`, read in full (every file under `src/`, `tests/`, `examples/`, plus `Cargo.toml`). Context only: `apps/desktop/WINDOWS-CHECKLIST.md` and `apps/desktop/README.md` (both read in full). Disagreements between docs and code are listed in section 6.

Conventions: all paths in this file are relative to `apps/desktop/crates/dringg-app-platform/` unless they start with `apps/` or `assets/`. Line numbers refer to the files as read. "doc claim" marks a statement taken from a module doc comment whose implementation or caller was not read. Nothing was built, run or executed for this inventory.

## 1. Module map

| File | Lines | Target OS | Purpose | Public items |
|---|---|---|---|---|
| `Cargo.toml` | 45 | all (per-target deps) | Manifest: windows-sys (Windows), tray-icon (Windows and macOS), ksni and notify-rust (Linux), sys-locale (all), core as dependency; feature `native-tray` (default) | feature `native-tray`; dev-dep `dringg-app-core` with `test-util` |
| `src/lib.rs` | 56 | all | Crate root: module list, `HostOs` and `HOST_OS` | `enum HostOs {Windows, Linux, MacOsDev, Other}`, `const HOST_OS`; `mod`s listed below (`win` only on Windows) |
| `src/locale.rs` | 24 | all | UI language chosen from `--lang` / `DRINGG_LANG` / OS locales | `const LANG_ENV`, `fn os_languages()`, `fn init_language(explicit)` |
| `src/fsutil.rs` | 54 | all | XDG base folders and atomic file write | `fn xdg_config_home()`, `fn xdg_data_home()`, `fn write_atomic(path, bytes, mode)` |
| `src/win.rs` | 133 | Windows only (`cfg(windows)`) | Registry helpers (HKCU writes, HKCU/HKLM reads), UTF-16 helper, owned `HANDLE` | `fn wide`, `struct OwnedHandle`, `enum Hive {CurrentUser, LocalMachine}`, `fn read_string`, `fn read_binary`, `fn read_dword`, `fn write_string`, `fn delete_value`, `fn delete_tree` |
| `src/linux_desktop.rs` | 89 | compiled on all; meaningful on Linux (caller gating not read) | Installs the per-user launcher `.desktop` file and icon under the XDG data home | `fn install(identity, exe, data_home)` |
| `src/dns.rs` | 107 | all (effective on Windows only) | DNS server selection for the engine (Windows adapters; empty elsewhere) | `const MAX_SERVERS = 4`, `fn select_servers`, `fn system_dns_servers` |
| `src/audio.rs` | 226 | all | Audio hardware hot-plug polling (armed only while needed); Windows microphone-privacy probe | `struct PollingAudioHardwareSource` (`new`, `set_active`, `is_active`, impl `AudioHardwareSource`), `enum MicrophoneAccess`, `const WINDOWS_MIC_SETTINGS`, `fn decide_windows_microphone`, `fn microphone_access` |
| `src/autostart.rs` | 184 | all (implementation per OS) | Start-at-login state and writer | `enum AutostartState`, `trait Autostart {state, set_enabled}`, `struct FakeAutostart`, `struct SystemAutostart` (`new`, `linux_path`) |
| `src/desktop_entry.rs` | 273 | all (pure text builders) | Text of freedesktop `.desktop` files, Exec quoting, `mimeapps.list` editing | `const START_IN_TRAY_FLAG`, `const OWNER_KEY`, `fn desktop_file_name`, `fn display_name`, `fn exec_arg`, `fn exec_value`, `fn handler_entry`, `fn autostart_entry`, `fn entry_value`, `fn autostart_active`, `fn mimeapps_default`, `fn mimeapps_with_defaults`, `fn scheme_mimes` |
| `src/foreground.rs` | 155 | Windows effective; other OS no-op | Brings the app window to the front for incoming calls (window found by process id and exact title) | `enum Raised {Focused, OnTop, NotFound, Unsupported}`, `fn raise(title, keep_on_top)`, `fn release(title)` |
| `src/instance/mod.rs` | 300 | all (transport per OS) | Single-instance protocol, endpoint naming, `acquire` | `const MAGIC`, `const MAX_MESSAGE`, `const MAX_LINKS`, `struct Forwarded {links}`, `enum ProtocolError`, `fn encode`, `fn is_complete`, `fn decode`, `struct Endpoint {address, mutex_name}` (`for_identity`, `from_environment`), `type ForwardSink`, `enum Acquired {Primary, Forwarded, Unavailable}`, `struct InstanceServer` (`serve`), `fn acquire` |
| `src/instance/unix.rs` | 227 | Linux and macOS (`cfg(unix)`) | Unix-domain socket transport: bind, forward, listener thread, stale-socket takeover | none public (`Server`, `bind`, `forward`, `acquire`, `serve`, `read_message` are `pub(super)` or private) |
| `src/instance/windows.rs` | 140 | Windows only | Named mutex and named pipe transport | none public (`Server`, `acquire`, `forward`, `serve_one` are private or `pub(super)`) |
| `src/links.rs` | 301 | all (pure) | Parses `sip:`, `sips:`, `tel:` call links into a dial pre-fill request | `const MAX_LINK_LEN = 512`, `const MAX_DIAL_LEN = 256`, `enum LinkScheme {Sip, Sips, Tel}` (`ALL`, `as_str`), `struct DialRequest {scheme, destination}`, `enum LinkError`, `fn looks_like_call_link`, `fn call_links_in`, `fn parse_call_link` |
| `src/url_handler.rs` | 231 | Linux and Windows impls; macOS stub | Call-link handler registration and status (Linux: desktop file + mimeapps.list; Windows: HKCU) | `enum HandlerStatus` (`from_owners`, `text`), `trait UrlHandlerRegistrar {status, register, system_settings_uri}`, `struct FakeRegistrar`, `struct SystemRegistrar` (`new`) |
| `src/registry_model.rs` | 226 | all (pure; used on Windows) | Windows registry key paths, values and command lines; scheme owner decision; microphone consent key paths | consts `RUN_KEY`, `STARTUP_APPROVED_RUN_KEY`, `CLASSES`, `REGISTERED_APPLICATIONS`, `URL_ASSOCIATIONS`, `MIC_CONSENT_KEY`, `MIC_CONSENT_NONPACKAGED_KEY`; `struct RegValue`; `fn quote_arg`, `fn command_line`, `fn run_value_name`, `fn autostart_value`, `fn startup_approved`, `fn prog_id`, `fn capabilities_key`, `fn open_command`, `fn url_handler_values`, `fn user_choice_key`, `fn scheme_command_key`, `fn scheme_owner`; `enum SchemeOwner {Us, OtherApp, Nobody}` |
| `src/notify/mod.rs` | 321 | all | Notification actions, focus gate, background worker running the core `CallNotifier`, channel backend for the UI thread, unavailable backend | consts `ACTION_ANSWER`, `ACTION_DECLINE`, `ACTION_DEFAULT`; `fn buttons`, `fn action_for`, `fn status_text`; `type ActionSink`; `struct GatedNotifier` (`new`, `with_custom_ringtone`); `enum NotifierOp`; `struct ChannelNotifier` (`new`); `struct UnavailableNotifier`; `struct NotificationWorker` (`start`, `state_changed`, `refresh`, `authorization`) |
| `src/notify/freedesktop.rs` | 90 | Linux only (`cfg(target_os = "linux")`) | freedesktop notifications through notify-rust | `struct FreedesktopNotifier` (`new`) |
| `src/tray/mod.rs` | 199 | all (backend per OS) | Tray menu model and status-to-tray mapping; backend selection | `enum TrayCommand`, `enum TrayEntry`, `struct TrayView`, consts `ID_SHOW`, `ID_SETTINGS`, `ID_QUIT`, `fn tray_view`, `fn command_for`, `type CommandSink`, `enum TrayError`, `trait TrayBackend {update}`, `struct FakeTray`, `fn create_system_tray` |
| `src/tray/icons.rs` | 108 | all | Tray status glyphs drawn in code (RGBA and ARGB) | `fn rgba(state, size)`, `fn argb_be(state, size)` |
| `src/tray/ksni_backend.rs` | 123 | Linux only, with feature `native-tray` | StatusNotifierItem + dbusmenu tray through ksni | none public (`create` is `pub(super)`) |
| `src/tray/tray_icon_backend.rs` | 81 | Windows and macOS, with feature `native-tray` | tray-icon backend | none public (`create` is `pub(super)`) |
| `src/wake.rs` | 175 | all (Windows source separate) | "Machine resumed" source: Windows power notification; clock-jump monitor elsewhere | `fn is_wake_jump`, `struct ClockJumpWakeSource` (`new`, impl `WakeSource`, `Default`), `struct PowerResumeSource` (Windows, `Default`, impl `WakeSource`), `fn system_wake_source` |
| `src/ringtone.rs` | 398 | Windows and Linux play; other OS silent | Looping incoming-call ringtone from the embedded WAV | `trait RingtonePlayer {start, stop}`, `fn system_ringtone`. Internal: `fn pcm`, `process::Run`, Linux and Windows `Player` |
| `src/network/mod.rs` | 209 | all (probe per OS) | Path snapshots from interface facts; polling source; macOS coarse probe; per-OS source selection | `struct InterfaceFacts`, `fn snapshot_from`, `struct PollingPathSource` (`new`), `fn coarse_probe` (macOS), `fn system_path_source`; `pub mod linux`; `pub mod windows` (Windows) |
| `src/network/linux.rs` | 145 | parsers all; `probe` reads Linux paths | sysfs and procfs parsers and probe | `fn parse_proc_route`, `fn parse_ipv6_route`, `fn interface_from`, `fn facts`, `fn probe` |
| `src/network/windows.rs` | 222 | Windows only | GetAdaptersAddresses snapshot, DNS candidate list, IP change notifications | `struct Adapter {facts, dns}`, `fn adapters`, `fn probe`, `fn dns_candidates`, `struct WindowsPathSource` (`new`, `Default`, impl `NetworkPathSource`) |
| `examples/linux_smoke.rs` | 72 | Linux (prints "Linux only" elsewhere) | Container smoke tool: `xdg`, `net`, `watch <secs>` subcommands | none (binary) |
| `tests/instance_processes.rs` | 61 | Unix only (`#![cfg(unix)]`) | Two real processes through the Unix single-instance transport | none (test binary) |
| `tests/linux_dbus.rs` | 145 | Linux only (`#![cfg(target_os = "linux")]`) | tray and notifications against fake D-Bus services; each test no-ops unless `DRINGG_DBUS_FAKES` is set | none (test binary) |
| `tests/fake_dbus_services.py` | 101 | test infrastructure (Python 3, dbus, gi), not shipped | Fake `org.kde.StatusNotifierWatcher` and `org.freedesktop.Notifications` on the session bus | none |
| `tests/linux_container.sh` | 99 | test infrastructure (Linux container) | Script: build, clippy, tests, XDG writers, dummy network interface, fake D-Bus, real binary | none |

Totals: 33 files; 5,320 lines by `wc -l` across all files listed above (Rust, Python, shell, TOML). Rust source and tests alone: 4,797 lines in `src/` (`src/**/*.rs`).

Public surface used from outside the crate (by grep in the workspace, callers not read in full): `dringg-app-ui/src/os/mod.rs` (autostart, registrar, network, wake, ringtone, microphone, tray, `dns::system_dns_servers`, `linux_desktop::install` at line 108), `dringg-app-ui/src/main.rs` (`locale::init_language`, `instance::acquire`), `dringg-app-engine/src/lib.rs:193,209-210` (`dns::system_dns_servers`), `dringg-app-ui/tests/ui.rs:1743-1748` (`instance::acquire`).

## 2. Behaviours

Columns: `ID`, `Area`, `OS`, `Behaviour`, `Rust source` (file:line, relative to the crate), `Rust test that pins it` (file::test_name, or `none`). `(d)` marks a behaviour stated only in a doc comment.

| ID | Area | OS | Behaviour | Rust source | Rust test that pins it |
|---|---|---|---|---|---|
| PLAT-001 | single instance | all | The endpoint is derived from the app id, so a dev build and a production build get different socket, mutex and pipe names | src/instance/mod.rs:151-163 | src/instance/mod.rs::endpoints_are_keyed_by_identity |
| PLAT-002 | single instance | Linux | Socket path `$XDG_RUNTIME_DIR/<app id>.instance.sock` when the runtime dir (env `XDG_RUNTIME_DIR`, non-empty) is an existing directory; otherwise `<data dir>/instance.sock` | src/instance/mod.rs:158-161, 166-167 | src/instance/mod.rs::linux_prefers_the_runtime_dir |
| PLAT-003 | single instance | macOS | Socket path is always `<data dir>/instance.sock` (the runtime-dir branch is disabled by `cfg!(target_os = "linux")`) | src/instance/mod.rs:158-160 | src/instance/mod.rs::endpoints_are_keyed_by_identity (non-Windows branch asserts `/data/x/DringgPhoneDesktop.dev/instance.sock`) |
| PLAT-004 | single instance | Windows | Mutex name `Local\<app id>.instance` (session-local); pipe name `\\.\pipe\<app id>.<user>.instance` | src/instance/mod.rs:153-157 | src/instance/mod.rs::endpoints_are_keyed_by_identity (windows branch) |
| PLAT-005 | single instance | Windows | User part of the pipe name: every non-ASCII-alphanumeric character becomes `_`, truncated to 64 characters | src/instance/mod.rs:155 | none |
| PLAT-006 | single instance | Windows | User name from env `USERNAME`, falling back to `USER`, else empty | src/instance/mod.rs:168 | none |
| PLAT-007 | single instance | Linux, macOS | Endpoint env read: `XDG_RUNTIME_DIR` (empty treated as unset), `USERNAME` then `USER` | src/instance/mod.rs:166-169 | none |
| PLAT-008 | single instance | Unix | Bind of the `UnixListener`, then socket mode set to 0600 with `set_permissions` | src/instance/unix.rs:30-35 | src/instance/unix.rs::primary_then_forward_then_cleanup (asserts mode 0o600) |
| PLAT-009 | single instance | Unix | Parent directory of the socket created with `create_dir_all` (default permissions; the runtime dir is assumed private, not checked) | src/instance/unix.rs:56-61 | none |
| PLAT-010 | single instance | Unix | Bind reports AddrInUse: the process connects and forwards its message; on an `OK\n` reply `acquire` returns Forwarded (the caller exits) | src/instance/unix.rs:63-66; src/instance/unix.rs:42-54 | src/instance/unix.rs::primary_then_forward_then_cleanup; tests/instance_processes.rs::second_process_forwards_its_links_and_a_later_one_takes_over |
| PLAT-011 | single instance | Unix | Stale socket: when the first forward attempt fails with ConnectionRefused or NotFound and the path is a socket, the file is removed and bind is retried once | src/instance/unix.rs:62-69 | src/instance/unix.rs::stale_socket_is_taken_over |
| PLAT-012 | single instance | Unix | Path exists but is not a socket: never deleted; `acquire` returns Unavailable("... exists and is not a socket") | src/instance/unix.rs:70-72 | src/instance/unix.rs::regular_file_is_never_deleted |
| PLAT-013 | single instance | Unix | Any other bind error, a second failed forward, or a failed takeover returns Unavailable(text); the app then runs without single instance | src/instance/unix.rs:65-67, 74-79 | none |
| PLAT-014 | single instance | Unix | Listener thread `dringg-instance`: one connection at a time, read and write timeouts 2 s (`IO_TIMEOUT`) | src/instance/unix.rs:21, 106-126, 83-86 | src/instance/unix.rs::garbage_and_oversized_clients_are_ignored_and_the_server_keeps_working |
| PLAT-015 | single instance | Unix | Reading one message stops at 8192 bytes (`MAX_MESSAGE`) or at `\nEND\n`; more than 8192 bytes → message dropped | src/instance/unix.rs:83-103 | src/instance/unix.rs::garbage_and_oversized_clients_are_ignored_and_the_server_keeps_working |
| PLAT-016 | single instance | Unix | The server writes `OK\n` only after the message decodes, then calls the sink; an undecodable message gets no reply and no delivery | src/instance/unix.rs:117-122 | src/instance/unix.rs::garbage_and_oversized_clients_are_ignored_and_the_server_keeps_working |
| PLAT-017 | single instance | Unix | Client forward: connect, write the encoded message, read exactly 3 bytes that must equal `OK\n` (else InvalidData); no retry | src/instance/unix.rs:42-54 | tests/instance_processes.rs::second_process_forwards_its_links_and_a_later_one_takes_over |
| PLAT-018 | single instance | Unix | Server Drop: sets the stop flag, connects to itself to wake `accept`, joins the thread only if that connect succeeded; removes the socket file when it is a socket | src/instance/unix.rs:129-141 | src/instance/unix.rs::drop_does_not_hang_when_the_socket_file_was_removed; src/instance/unix.rs::primary_then_forward_then_cleanup (path removed) |
| PLAT-019 | single instance | Windows | Primary election: `CreateMutexW(Local\<id>.instance)`; `GetLastError() == ERROR_ALREADY_EXISTS` makes the process a client; a primary keeps the mutex handle (OwnedHandle) for the process lifetime | src/instance/windows.rs:33-44, 57; src/win.rs:21-34 | none |
| PLAT-020 | single instance | Windows | Client drops its mutex handle, then retries the forward up to 20 times with 100 ms sleeps (about 2 s) | src/instance/windows.rs:45-52 | none |
| PLAT-021 | single instance | Windows | After 20 failed retries the client still returns Forwarded, so the second process exits and its call links are lost (comment: two instances would share the database) | src/instance/windows.rs:53-55 | none |
| PLAT-022 | single instance | Windows | Client forward opens the pipe read/write with `std::fs::OpenOptions`, then calls `AllowSetForegroundWindow(server pid)` (pid from `GetNamedPipeServerProcessId`) before writing | src/instance/windows.rs:60-67 | none |
| PLAT-023 | single instance | Windows | Client has no read or write timeout on the pipe; it reads 3 reply bytes and ignores their content (success = read completed) | src/instance/windows.rs:68-71 | none |
| PLAT-024 | single instance | Windows | Server pipe instance: `CreateNamedPipeW` with PIPE_ACCESS_DUPLEX; PIPE_TYPE_BYTE, PIPE_READMODE_BYTE, PIPE_WAIT, PIPE_REJECT_REMOTE_CLIENTS; PIPE_UNLIMITED_INSTANCES; 4096-byte in and out buffers; null security attributes (default DACL) | src/instance/windows.rs:74-87 | none |
| PLAT-025 | single instance | Windows | Server loop `serve_one` repeated until CreateNamedPipeW fails: blocking ConnectNamedPipe (one client at a time, no OVERLAPPED), read until `\nEND\n` or 8 KiB, decode, `OK\n`, sink, DisconnectNamedPipe; thread name `dringg-instance` | src/instance/windows.rs:95-137 | none |
| PLAT-026 | single instance | all | Wire format: `DRINGG-INSTANCE/1\n`, `ACTIVATE\n`, zero or more `LINK <pct>\n`, `END\n`; ASCII only | src/instance/mod.rs:24, 79-88 | src/instance/mod.rs::round_trip (exact bytes `DRINGG-INSTANCE/1\nACTIVATE\nLINK tel:1%202\nEND\n`) |
| PLAT-027 | single instance | all | encode drops links longer than 512 bytes (`MAX_LINK_LEN`) and keeps at most 8 (`MAX_LINKS`), silently | src/instance/mod.rs:79-88 | src/instance/mod.rs::encode_limits |
| PLAT-028 | single instance | all | Percent-encoding: every byte outside 0x21..0x7E and every `%` is written as `%XX` (space becomes `%20`) | src/instance/mod.rs:47-57, 59-75 | src/instance/mod.rs::round_trip |
| PLAT-029 | single instance | all | decode is strict: > 8192 bytes → TooLarge; non-ASCII → NotAscii; not ending `\nEND\n` → Incomplete; first line not the magic → BadMagic; unknown line → BadLine; any line after END → BadLine; a ninth link → TooManyLinks; bad `%` escape or invalid UTF-8 after decoding → BadEncoding; a decoded link > 512 bytes → TooLarge | src/instance/mod.rs:96-137 | src/instance/mod.rs::garbage_and_oversized_messages_are_rejected |
| PLAT-030 | single instance | all | `is_complete` is a suffix test for `\nEND\n`; the transports stop reading there | src/instance/mod.rs:91-93 | src/instance/mod.rs::round_trip (asserts is_complete) |
| PLAT-031 | single instance | all | Forwarded links are untrusted and never dialled by this crate; the primary is expected to run them through `links::parse_call_link` (d) | src/instance/mod.rs:12-13 | none (UI caller not read) |
| PLAT-032 | URL schemes | all | Scheme recognised case-insensitively: `sip`, `sips`, `tel`; any other scheme is NotACallLink | src/links.rs:59-68 | src/links.rs::accepted_links_table (`SIP:alice@example.com`) |
| PLAT-033 | URL schemes | all | looks_like_call_link trims leading whitespace and checks the scheme only; call_links_in keeps raw arguments that look like links, up to `max`, flags skipped | src/links.rs:55-57, 71-73 | src/links.rs::links_are_picked_from_arguments |
| PLAT-034 | URL schemes | all | Raw argument longer than 512 bytes (`MAX_LINK_LEN`): TooLong if it looks like a link, else NotACallLink | src/links.rs:17, 181-183 | src/links.rs::hostile_links_table (600-char link → TooLong; 1000 `x` → NotACallLink) |
| PLAT-035 | URL schemes | all | Any control character in a link-looking argument → Malformed("control characters") | src/links.rs:184-186 | src/links.rs::hostile_links_table (CR LF row) |
| PLAT-036 | URL schemes | all | Non-ASCII in the part after the scheme → Malformed("non-ASCII characters") | src/links.rs:188-190 | src/links.rs::hostile_links_table (`älice`, `exämple`, RLO character) |
| PLAT-037 | URL schemes | all | sip/sips: leading `//` stripped; everything from the first `?` dropped before decoding (headers never applied); host part is after the last `@`; `;` parameters in the host part dropped | src/links.rs:129-138 | src/links.rs::accepted_links_table (`?Subject=…` row; `;transport=tcp` row) |
| PLAT-038 | URL schemes | all | sip/sips user part: percent-decoded; `user:password` keeps only the user; must be non-empty and use RFC 3261 user characters plus `#` (`-_.!~*'()&=+$,;?/#` and alphanumerics) | src/links.rs:142-153, 125-127 | src/links.rs::accepted_links_table (`sip:alice:secret@…`, `sip:%2B4930123@…`); src/links.rs::hostile_links_table (`sip:@`, `sip:a<b>@`) |
| PLAT-039 | URL schemes | all | `;` parameters that appear before the `@` are kept in the destination (`sip:+1-555;phone-context=x@example.com` → same text). This contradicts the module doc, which says URI parameters are dropped (see section 6) | src/links.rs:125-127, 129-158 | src/links.rs::accepted_links_table (row `sip:+1-555;phone-context=x@example.com`) |
| PLAT-040 | URL schemes | all | Host validation: ASCII letters, digits, `.` and `-` only; no leading `.` or `-`; at most 253 bytes; bracketed IPv6 literal parsed by Ipv6Addr | src/links.rs:98-106 | src/links.rs::hostile_links_table (`exa mple.com`, `[not-v6]`, `sip:`) |
| PLAT-041 | URL schemes | all | host:port: split at the last colon; port 1..=65535, digits only, at most 5 characters; bracketed IPv6 may be followed by `:port` | src/links.rs:109-122 | src/links.rs::hostile_links_table (`:0`, `:99999`); src/links.rs::accepted_links_table (`[2001:db8::1]:5060`) |
| PLAT-042 | URL schemes | all | sip/sips result text: `scheme:user@hostport` or `scheme:hostport`, with the scheme lower-cased | src/links.rs:154-157 | src/links.rs::accepted_links_table (`SIP:alice…` → `sip:alice…`) |
| PLAT-043 | URL schemes | all | tel: `//` stripped; cut at the first `;`; percent-decoded; any ASCII letter → Malformed("letters in a telephone number"); allowed characters digits `+ * # - . ( )` and space; `+` only as first character; then `dial::sanitise_paste` (core); at least one digit required | src/links.rs:160-177 | src/links.rs::accepted_links_table (`tel:+1-555-123-4567` → `+15551234567`; `tel:600;phone-context=…` → `600`); src/links.rs::hostile_links_table (`1-800-FLOWERS`, `12+34`, `---`, `600<>&`) |
| PLAT-044 | URL schemes | all | percent_decode: `%XX` needs two hex digits; every decoded byte must be 0x20..0x7E (rejects CR, LF, NUL, non-ASCII); result must be UTF-8 | src/links.rs:76-96 | src/links.rs::hostile_links_table (`%0D%0A`, `%00`, `%0A600`, `%C3%A4`, `%ZZ`, trailing `%`) |
| PLAT-045 | URL schemes | all | Destination longer than 256 bytes (`MAX_DIAL_LEN`) → TooLong; the accepted destination is passed through `dial::destination` (core) | src/links.rs:195-200 | src/links.rs::hostile_links_table (long result row) |
| PLAT-046 | URL schemes | all | The output is a DialRequest {scheme, destination} only; no code in this crate dials, sends or registers a call. Pre-fill and the user pressing Call are UI responsibilities (not read) | src/links.rs:1-4, 41-44 | src/links.rs::results_never_contain_controls_or_spaces (output shape only) |
| PLAT-047 | URL schemes | Linux | MIME types for the call-link schemes: `x-scheme-handler/sip`, `x-scheme-handler/sips`, `x-scheme-handler/tel` | src/desktop_entry.rs:193-195; src/links.rs:21-37 | src/desktop_entry.rs::mimeapps_editing |
| PLAT-048 | URL schemes | Linux | register(): writes `<data home>/applications/<app id>.desktop` (write_atomic, mode 0644) first, then merges `<config home>/mimeapps.list`: the three schemes → `<app id>.desktop;` in `[Default Applications]`; returns the status read back | src/url_handler.rs:145-154, 117-122 | src/url_handler.rs::linux_registration_round_trip |
| PLAT-049 | URL schemes | Linux | register() overwrites an existing `<app id>.desktop` at that path without checking `X-Dringg-AppId`. Contrast: linux_desktop::install refuses a foreign file (PLAT-206) and SystemAutostart::set_enabled(false) refuses to remove one | src/url_handler.rs:149 | none |
| PLAT-050 | URL schemes | Linux | Desktop entry text, exact: `[Desktop Entry]`, Type=Application, Version=1.5, Name=<display name>, Comment=`Open sip:, sips: and tel: links in Dringg Phone`, Exec=<quoted exe> %u, Icon=<app id>, Terminal=false, Categories=`Network;Telephony;`, StartupWMClass=<app id>, MimeType=`x-scheme-handler/sip;x-scheme-handler/sips;x-scheme-handler/tel;`, X-Dringg-AppId=<app id> | src/desktop_entry.rs:72-80 | src/desktop_entry.rs::handler_entry_exact_text |
| PLAT-051 | URL schemes | Linux | Exec quoting (Desktop Entry 1.5): an argument is double-quoted when empty or containing whitespace or any of `"'\><~\|&;$*?#()` backtick; inside quotes `"`, backtick, `$` and `\` are backslash-escaped; `%` doubled first; then the whole value has `\` doubled (string-value escaping); field code `%u` appended unescaped | src/desktop_entry.rs:33-65 | src/desktop_entry.rs::exec_quoting_table |
| PLAT-052 | URL schemes | Linux | Display name is flattened to one line (control characters become spaces) before use as Name | src/desktop_entry.rs:67-69, 25-31, 76, 86 | src/desktop_entry.rs::control_characters_never_reach_the_file (asserts no raw newline for id `x\ny`; core id sanitising not read) |
| PLAT-053 | URL schemes | Linux | mimeapps merge: only lines inside `[Default Applications]` whose key is one of the three schemes are rewritten (first occurrence kept, duplicates dropped); missing keys appended to that group; group appended at the end if absent; other groups and lines unchanged; idempotent | src/desktop_entry.rs:140-190 | src/desktop_entry.rs::mimeapps_editing (Added/Removed groups preserved; second run identical) |
| PLAT-054 | URL schemes | Linux | mimeapps default read: first `;`-separated, non-empty entry of the key in `[Default Applications]` only | src/desktop_entry.rs:119-136 | src/desktop_entry.rs::mimeapps_editing (`other.desktop;` read; `[Added Associations]` entry ignored) |
| PLAT-055 | URL schemes | Linux | Per-scheme status: default equals our id AND our desktop file exists → Us; default is a different id → OtherApp; otherwise Nobody (including our id with the file missing) | src/url_handler.rs:127-144 | src/url_handler.rs::linux_registration_round_trip (before register: Partly {other_app [Tel], unset [Sip, Sips]}) |
| PLAT-056 | URL schemes | all | HandlerStatus::from_owners: all Us → Registered; all Nobody → NotRegistered; otherwise Partly {other_app, unset} | src/url_handler.rs:31-43 | src/url_handler.rs::status_from_owners |
| PLAT-057 | URL schemes | all | HandlerStatus::text: Registered → "sip:, sips: and tel: links open in Dringg Phone."; Partly → two-part texts from core Msg keys; NotRegistered → Msg text; Unsupported → no row | src/url_handler.rs:46-61 | src/url_handler.rs::status_from_owners (English strings asserted) |
| PLAT-058 | URL schemes | all | Registration is written only by `register()`. The module comment claims a status read on each render; the actual UI caches it and re-reads it when General is shown or on explicit refresh. | src/url_handler.rs:1-3, 63-66; ui/src/os/mod.rs:534-557; ui/src/settings/mod.rs:47,60 | none |
| PLAT-059 | URL schemes | Windows | register(): writes the 22 values of `url_handler_values` in HKCU through write_string (RegCreateKeyExW then RegSetValueExW); stops at the first error with Err; then returns the status read back | src/url_handler.rs:174-179; src/registry_model.rs:91-118; src/win.rs:87-109 | src/registry_model.rs::url_handler_values_exact (count 6+3+1+3×4 = 22; none under HKLM) |
| PLAT-060 | URL schemes | Windows | ProgID `<data folder>.CallLink` values: default `Dringg Phone call link`; `URL Protocol` empty; `DefaultIcon` = `"<exe>",0`; `shell\open\command` = `"<exe>" "%1"` | src/registry_model.rs:76-78, 86-88, 95, 98-101 | src/registry_model.rs::url_handler_values_exact |
| PLAT-061 | URL schemes | Windows | Capabilities under `Software\<data folder>\Capabilities`: ApplicationName = display name; ApplicationDescription `SIP softphone`; `URLAssociations\sip|sips|tel` = ProgID; `Software\RegisteredApplications` value named by the display name → the capabilities key | src/registry_model.rs:80-83, 102-108 | src/registry_model.rs::url_handler_values_exact |
| PLAT-062 | URL schemes | Windows | Scheme classes `HKCU\Software\Classes\sip|sips|tel`: default `URL:<SCHEME> link`; `URL Protocol` empty; DefaultIcon; `shell\open\command` = our command. These overwrite any existing per-user command for the three schemes without comparing it | src/registry_model.rs:110-116 | src/registry_model.rs::url_handler_values_exact (command and URL Protocol per scheme) |
| PLAT-063 | URL schemes | Windows | status(): per scheme reads `HKCU\Software\Microsoft\Windows\Shell\Associations\UrlAssociations\<s>\UserChoice` value `ProgId` and the default value of `HKCU\Software\Classes\<s>\shell\open\command` | src/url_handler.rs:159-172; src/registry_model.rs:121-128 | none (reads not unit-tested; decision is PLAT-064) |
| PLAT-064 | URL schemes | Windows | scheme_owner precedence: non-empty UserChoice ProgId equal (case-insensitive) to our ProgID → Us; other non-empty UserChoice → OtherApp; no UserChoice: class command equal to ours → Us; other non-empty class command → OtherApp; else Nobody | src/registry_model.rs:138-148 | src/registry_model.rs::scheme_owner_table |
| PLAT-065 | URL schemes | Windows | The app never writes UserChoice. When another app is the user's choice, the user must pick Dringg Phone in Settings; `system_settings_uri` returns `ms-settings:defaultapps` (d for the user flow) | src/url_handler.rs:174-182; src/registry_model.rs:121 | none |
| PLAT-066 | URL schemes | Windows | Command lines use CommandLineToArgvW rules: every argument wrapped in quotes; backslashes before a quote doubled plus one; trailing backslashes doubled; `"` escaped | src/registry_model.rs:32-59 | src/registry_model.rs::quoting_table |
| PLAT-067 | URL schemes | Windows | Identity-dependent names: ProgID `DringgPhoneDesktop.CallLink` (prod) and `DringgPhoneDesktop.dev.CallLink` (dev); capabilities `Software\DringgPhoneDesktop.dev\Capabilities` (dev); folder names come from core `AppIdentity::data_folder_name` (not read) | src/registry_model.rs:75-83 | src/registry_model.rs::url_handler_values_exact (dev assertions) |
| PLAT-068 | URL schemes | macOS | status() = Unsupported (no row); register() = Err(ErrLinksUnsupported); nothing is written | src/url_handler.rs:185-193 | none |
| PLAT-069 | autostart | Linux | State Enabled when `<config home>/autostart/<app id>.desktop` exists, is readable, and its [Desktop Entry] has neither `Hidden=true` nor `X-GNOME-Autostart-enabled=false`; otherwise Disabled | src/autostart.rs:95-102; src/desktop_entry.rs:93-116 | src/autostart.rs::linux_autostart_file_round_trip (Hidden=true → Disabled); src/desktop_entry.rs::autostart_entry_exact_text_and_state |
| PLAT-070 | autostart | Linux | state() does not check the `X-Dringg-AppId` owner key: a foreign file at that path reads as Enabled while set_enabled(false) refuses to delete it | src/autostart.rs:97-101 vs 109-115 | none |
| PLAT-071 | autostart | Linux | set_enabled(true) writes the autostart entry atomically (mode 0644), overwriting any file at the path: Exec = quoted exe + ` --start-in-tray`; NoDisplay=true; X-GNOME-Autostart-enabled=true; Icon and X-Dringg-AppId = app id | src/autostart.rs:103-108; src/desktop_entry.rs:83-90 | src/autostart.rs::linux_autostart_file_round_trip (Exec line asserted); src/desktop_entry.rs::autostart_entry_exact_text_and_state |
| PLAT-072 | autostart | Linux | set_enabled(false) removes the file only when its X-Dringg-AppId equals our id; a foreign file → Err("not written by this app"); a missing or unreadable file → Ok(()) | src/autostart.rs:109-116 | src/autostart.rs::linux_autostart_file_round_trip (foreign file kept; error returned) |
| PLAT-073 | autostart | Linux | Without an absolute `XDG_CONFIG_HOME` and `HOME`, set_enabled returns Err(ErrNoXdgConfig) and state() is Disabled | src/autostart.rs:90-92, 104; src/fsutil.rs:13-15 | none |
| PLAT-074 | autostart | Windows | state(): Disabled when HKCU `…\CurrentVersion\Run` has no value named by the display name; otherwise reads HKCU `…\Explorer\StartupApproved\Run` value of that name: first byte with bit 0 set → DisabledInSystemSettings; missing or even → Enabled | src/autostart.rs:121-134; src/registry_model.rs:71-73 | src/registry_model.rs::autostart_value_exact (startup_approved bytes [2], [3], [6], None) |
| PLAT-075 | autostart | Windows | Run value: name = display name (`Dringg Phone`, or `Dringg Phone (<app id>)` for a non-production id); data = `"<exe>" "--start-in-tray"`; key `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` | src/registry_model.rs:13, 62-68 | src/registry_model.rs::autostart_value_exact |
| PLAT-076 | autostart | Windows | set_enabled(true): writes the Run value, then deletes the StartupApproved value of the same name (clears a Task Manager "off" flag) | src/autostart.rs:135-143 | none |
| PLAT-077 | autostart | Windows | set_enabled(false): deletes only the Run value; the StartupApproved entry is left as it is | src/autostart.rs:144 | none |
| PLAT-078 | autostart | Windows | state() does not compare the Run value's data with the running exe; a Run entry pointing elsewhere reads Enabled | src/autostart.rs:123-134 | none |
| PLAT-079 | autostart | Windows | Deleting a missing value is success (ERROR_FILE_NOT_FOUND); other delete errors return Err with the key text | src/win.rs:112-121 | none |
| PLAT-080 | autostart | macOS | state() = Unsupported (no row); set_enabled returns Err(ErrAutostartUnsupported); nothing is written | src/autostart.rs:149-157 | none |
| PLAT-081 | autostart | all | FakeAutostart: in-memory state; every set_enabled is recorded in `writes`; state becomes Enabled or Disabled; always Ok | src/autostart.rs:48-73 | none (test double) |
| PLAT-082 | autostart | all | UI text: is_on only for Enabled; caption for Enabled and Disabled = AutostartCaption; DisabledInSystemSettings = AutostartDisabledInSystem; Unsupported = no caption | src/autostart.rs:28-41 | none |
| PLAT-083 | autostart | Windows, Linux | The flag `--start-in-tray` is written into the Run data and the Exec line; this crate never parses it (parsing is in the UI, dringg-app-ui/src/main.rs, not read) | src/desktop_entry.rs:14-15; src/registry_model.rs:67 | src/registry_model.rs::autostart_value_exact (data contains the flag) |
| PLAT-084 | notifications | all | Action ids: `answer`, `decline`, `default` | src/notify/mod.rs:27-30 | src/notify/mod.rs::response_routing_table |
| PLAT-085 | notifications | all | Buttons: incoming call → [answer, Answer label], [decline, Decline label]; missed call → none | src/notify/mod.rs:33-38 | src/notify/mod.rs::response_routing_table (len 2 and empty) |
| PLAT-086 | notifications | all | Identifier format `incoming.<i32>` or `missed.<i32>`; anything else → None | src/notify/mod.rs:40-47 | src/notify/mod.rs::response_routing_table (`other.7`, `incoming.x`, empty) |
| PLAT-087 | notifications | all | action_for: no action or `default` → Open for either kind; answer/decline → Answer/Decline only for incoming; answer/decline on a missed call, or any other action → None | src/notify/mod.rs:52-60 | src/notify/mod.rs::response_routing_table (`rm -rf` ignored) |
| PLAT-088 | notifications | all | GatedNotifier: when the foreground flag is true, an incoming call is not posted (the in-window banner shows it); a missed call is posted with plays_sound = false | src/notify/mod.rs:91-99 | src/notify/mod.rs::gate_suppresses_incoming_while_focused_and_quiets_missed |
| PLAT-089 | notifications | all | Foreground false: incoming posted with plays_sound = true; with custom ringtone enabled the incoming banner is posted with plays_sound = false | src/notify/mod.rs:95-97 | src/notify/mod.rs::custom_ringtone_disables_duplicate_notification_sound |
| PLAT-090 | notifications | all | The decision (suppress / banner and sound / quiet) comes from the core `decide_presentation(kind, fg, fg)`; the core was not read | src/notify/mod.rs:93 | none (indirect via gate tests) |
| PLAT-091 | notifications | all | NotificationWorker: thread `dringg-notify`; calls `CallNotifier::refresh_authorization` first; then processes jobs in FIFO order: Change(old, new) → `process` with `account_title_in(new, call)`; Refresh → refresh_authorization; publishes status after each job | src/notify/mod.rs:160-184 | src/notify/mod.rs::worker_posts_and_removes_through_a_fake_backend |
| PLAT-092 | notifications | all | Worker scenario pinned by test: incoming call → Post(identifier `incoming.5`, title `Alice` with a BiDi override stripped, kind IncomingCall); then Remove([`incoming.5`]); then Post(`missed.5`, quiet) | src/notify/mod.rs:287-312 | src/notify/mod.rs::worker_posts_and_removes_through_a_fake_backend |
| PLAT-093 | notifications | all | Worker authorization: NotDetermined until the first job completes; afterwards the CallNotifier status; NotificationWorker::authorization reads the last published value | src/notify/mod.rs:166-173, 182, 202-204 | src/notify/mod.rs::worker_posts_and_removes_through_a_fake_backend (asserts Authorized) |
| PLAT-094 | notifications | all | state_changed clones both states and enqueues them; refresh enqueues Refresh; a send error (worker gone) is ignored | src/notify/mod.rs:189-200 | none |
| PLAT-095 | notifications | all | status_text: Authorized → "on" text; Denied → "off" text; NotDetermined → "checking" text; Unavailable → no row | src/notify/mod.rs:208-215 | src/notify/mod.rs::unavailable_has_no_settings_row (Denied contains "Off"; Unavailable None) |
| PLAT-096 | notifications | Windows, macOS | ChannelNotifier: post and remove are forwarded as NotifierOp::Post(content) and NotifierOp::Remove(ids) to a sink (the UI thread drains it, UI not read); status fixed at construction | src/notify/mod.rs:113-137 | src/notify/mod.rs::worker_posts_and_removes_through_a_fake_backend (uses ChannelNotifier) |
| PLAT-097 | notifications | macOS | UnavailableNotifier: post and remove are no-ops; authorization and request_authorization = Unavailable | src/notify/mod.rs:140-151 | src/notify/mod.rs::unavailable_has_no_settings_row |
| PLAT-098 | notifications | Linux | FreedesktopNotifier.authorization: Authorized when `notify_rust::get_server_information()` succeeds (a D-Bus call made on every call), else Unavailable; request_authorization returns the same (no prompt) | src/notify/freedesktop.rs:50-59 | tests/linux_dbus.rs::notifications_post_with_actions_route_answer_and_close (asserts Authorized); tests/linux_dbus.rs::notifications_unavailable_without_a_service |
| PLAT-099 | notifications | Linux | Incoming banner: appname = caller's app name; summary = title; body; icon `call-start`; actions `answer`/Answer, `decline`/Decline, `default`/Show; urgency Critical; timeout Never; category `x-dringg.call.incoming`; hint resident = true | src/notify/freedesktop.rs:28-37; src/notify/mod.rs:33-38 | tests/linux_dbus.rs::notifications_post_with_actions_route_answer_and_close (summary, action list, urgency=2) |
| PLAT-100 | notifications | Linux | Missed banner: action `default`/Show only; urgency Low; category `x-dringg.call.missed`; no timeout set | src/notify/freedesktop.rs:38-40 | none |
| PLAT-101 | notifications | Linux | SuppressSound hint is set only when plays_sound is false | src/notify/freedesktop.rs:42-44 | none |
| PLAT-102 | notifications | Linux | Each posted notification gets a thread `dringg-notify-wait` that blocks in `notify_rust::handle_action(id)`; only a Custom action is routed through `action_for(identifier, action)` to the sink; the body click arrives as `default` | src/notify/freedesktop.rs:60-79 | tests/linux_dbus.rs::notifications_post_with_actions_route_answer_and_close (answer → Answer(7); default → Open) |
| PLAT-103 | notifications | Linux | remove(identifiers): takes the stored handles and calls `close()` (CloseNotification); the waiter thread ends on NotificationClosed | src/notify/freedesktop.rs:81-89 | tests/linux_dbus.rs::notifications_post_with_actions_route_answer_and_close (CLOSE logged for id 8) |
| PLAT-104 | notifications | Linux | Re-posting an identifier overwrites its map entry without closing the earlier handle; the earlier waiter thread keeps running | src/notify/freedesktop.rs:66-68 | none |
| PLAT-105 | notifications | Linux | Errors from `show()` are ignored silently; no retry; the caller is not told | src/notify/freedesktop.rs:61-64 | none |
| PLAT-106 | notifications | Linux | Application name is supplied by the caller (`FreedesktopNotifier::new`); the UI passes it (not read) | src/notify/freedesktop.rs:24-30 | none |
| PLAT-107 | notifications | Windows | Toast delivery (GPUI `show_system_notification`, AUMID written by GPUI, activation only while running, silent, no incomingCall scenario) lives in dringg-app-ui; this crate only supplies ChannelNotifier. The AUMID details are doc claims (d) | src/notify/mod.rs:9 | none |
| PLAT-108 | tray icon and tray menu | all | tray_view: menu from core `menu_items(state)`: headers and info → disabled items (id None); account → disabled `<title> — <status>`; call → disabled `<title> — <status>` plus an enabled item with id `call:<n>:end` and label from TrayCallAction(action, title); separator; Show, Settings, Quit items with ids `show`, `settings`, `quit` | src/tray/mod.rs:65-84, 56-58, 60-62 | src/tray/mod.rs::menu_model_to_tray_entries |
| PLAT-109 | tray icon and tray menu | all | Tooltip = `TrayState::compute(state).accessibility_description()`; with no accounts it reads "Dringg Phone: no accounts" | src/tray/mod.rs:82-83 | src/tray/mod.rs::menu_model_to_tray_entries |
| PLAT-110 | tray icon and tray menu | all | command_for: `show` → ShowWindow; `settings` → Settings; `quit` → Quit; `call:<i32>:end` → EndCall(CallId); anything else → None (case-sensitive) | src/tray/mod.rs:87-97 | src/tray/mod.rs::menu_ids_to_commands (`call:-3:end` accepted; `call::end`, `Quit`, `call:1` rejected) |
| PLAT-111 | tray icon and tray menu | all | end-call id format `call:<n>:end` | src/tray/mod.rs:60-62 | src/tray/mod.rs::menu_ids_to_commands |
| PLAT-112 | tray icon and tray menu | all | FakeTray records a view only when it differs from the last recorded one | src/tray/mod.rs:117-128 | none (test double) |
| PLAT-113 | tray icon and tray menu | all | Glyph shape per TrayState (unit radius; disc radius 0.82): AllRegistered filled disc; Connecting ring 0.52-0.82; NoAccounts thin ring 0.66-0.82; SomeFailed disc with a white bar |x| ≤ 0.48, |y| ≤ 0.13; InCall disc with white centre r ≤ 0.28; Incoming disc r ≤ 0.6 plus ring 0.78-0.98 | src/tray/icons.rs:22-35 | src/tray/icons.rs::every_state_has_a_distinct_icon_with_transparent_corners |
| PLAT-114 | tray icon and tray menu | all | Glyph colours are the light values of design tokens: AllRegistered STATE_OK; Connecting STATE_WARN; SomeFailed STATE_ERROR; NoAccounts STATE_ENDED; InCall and Incoming STATE_INCOMING. Dark values are not used; hex values are in core (not read) | src/tray/icons.rs:37-45 | none |
| PLAT-115 | tray icon and tray menu | all | rgba(state, size): 4×4 supersampling per pixel; alpha = covered samples × 255 / 16; colour mixed toward white by the fraction of white samples; straight (not premultiplied) RGBA row-major | src/tray/icons.rs:48-72 | src/tray/icons.rs::every_state_has_a_distinct_icon_with_transparent_corners (32 px; corner alpha 0) |
| PLAT-116 | tray icon and tray menu | all | argb_be: RGBA reordered to ARGB, big-endian byte order (StatusNotifierItem IconPixmap) | src/tray/icons.rs:75-77 | src/tray/icons.rs::argb_is_rgba_reordered |
| PLAT-117 | tray icon and tray menu | Linux | ksni item: id = app id; title `Dringg Phone` (fixed, not identity-dependent); category Communications; status NeedsAttention when the state is Incoming, else Active; tooltip title = view tooltip | src/tray/ksni_backend.rs:28-43, 50-52 | tests/linux_dbus.rs::tray_registers_and_its_activate_and_status_work (ToolTip "Dringg Phone: no accounts"; Status NeedsAttention after Incoming update) |
| PLAT-118 | tray icon and tray menu | Linux | Icon pixmaps at 22, 32 and 48 px square, ARGB from icons::argb_be | src/tray/ksni_backend.rs:44-46 | none |
| PLAT-119 | tray icon and tray menu | Linux | Menu: each entry → StandardItem; label has `_` doubled (ksni access-key escape); enabled only when its id maps through command_for; activation sends that command to the sink; Separator → separator | src/tray/ksni_backend.rs:23-25, 56-78 | src/tray/ksni_backend.rs::underscores_are_shown_literally; tests/linux_dbus.rs::tray_registers_and_its_activate_and_status_work (dbusmenu layout has "Quit Dringg Phone" and "Show Dringg Phone") |
| PLAT-120 | tray icon and tray menu | Linux | Left click (Activate) → ShowWindow command | src/tray/ksni_backend.rs:53-55 | tests/linux_dbus.rs::tray_registers_and_its_activate_and_status_work |
| PLAT-121 | tray icon and tray menu | Linux | watcher_offline returns true: the service is kept when the StatusNotifierWatcher goes away (a host may come back) | src/tray/ksni_backend.rs:79-81 | none |
| PLAT-122 | tray icon and tray menu | Linux | create(): ksni spawn; errors map to Dbus → NoHost(D-Bus text), Watcher → NoHost(detail), WontShow → NoHost(TrayNoHost text), any other → Failed(text) | src/tray/ksni_backend.rs:89-98 | tests/linux_dbus.rs::tray_without_a_watcher_reports_no_host (asserts the NoHost variant only) |
| PLAT-123 | tray icon and tray menu | Linux | update(): no-op when the view equals the last one; otherwise sends the new view to ksni's service thread (blocking handle) | src/tray/ksni_backend.rs:101-108 | none |
| PLAT-124 | tray icon and tray menu | Linux | Drop calls `handle.shutdown()` (the item leaves the bus) | src/tray/ksni_backend.rs:111-115 | none |
| PLAT-125 | tray icon and tray menu | Windows, macOS | tray-icon setup: 32×32 RGBA icon; tray id `dringg`; tooltip; menu on right click only (`with_menu_on_left_click(false)`) | src/tray/tray_icon_backend.rs:12, 19-21, 47-54 | none (module says never run) |
| PLAT-126 | tray icon and tray menu | Windows, macOS | Menu build: item with id → enabled MenuItem with that id; item without id → disabled MenuItem; separator → PredefinedMenuItem::separator | src/tray/tray_icon_backend.rs:23-33 | none |
| PLAT-127 | tray icon and tray menu | Windows, macOS | update(): icon and tooltip are set only when the state changed; the menu is rebuilt only when the entries changed | src/tray/tray_icon_backend.rs:58-74 | none |
| PLAT-128 | tray icon and tray menu | Windows, macOS | TrayIconEvent and MenuEvent handlers are process-global; a left-button Up → ShowWindow; menu ids → command_for → sink; handlers cleared on Drop | src/tray/tray_icon_backend.rs:35-46, 76-81 | none |
| PLAT-129 | tray icon and tray menu | Windows, macOS | Creation must happen on the UI thread (doc claim: GPUI's message loop dispatches tray-icon messages); not enforced in code | src/tray/mod.rs:130; src/tray/tray_icon_backend.rs:1-4 | none |
| PLAT-130 | tray icon and tray menu | other or without native-tray feature | create_system_tray returns Err(TrayError::Unsupported) | src/tray/mod.rs:141-145 | none |
| PLAT-131 | tray icon and tray menu | Linux | With no StatusNotifierWatcher or host, create returns NoHost; the README says the UI then quits when the window closes (UI not read) (d) | src/tray/mod.rs:10-11, 102-104 | tests/linux_dbus.rs::tray_without_a_watcher_reports_no_host |
| PLAT-132 | ringtone and audio playback | Windows | Ringtone via WinMM `PlaySoundW` from memory: SND_MEMORY, SND_ASYNC, SND_LOOP, SND_NODEFAULT over the embedded WAV | src/ringtone.rs:37-62 | none |
| PLAT-133 | ringtone and audio playback | Windows | start() is idempotent while playing; stop() calls PlaySoundW(null) only when playing; Drop calls stop | src/ringtone.rs:47-51, 68-76, 79-83 | none |
| PLAT-134 | ringtone and audio playback | Windows | PlaySoundW failure → Err("Windows could not play the incoming-call ringtone") (English literal, not localised) | src/ringtone.rs:61-63 | none |
| PLAT-135 | ringtone and audio playback | Linux | Worker thread `dringg-ringtone` tries external players in order `pw-play`, `paplay`, `aplay`; each plays the embedded PCM in a loop until stop or the player exits | src/ringtone.rs:213-237 | none |
| PLAT-136 | ringtone and audio playback | Linux | Player argv: pw-play `--format=s16 --rate <R> --channels <C> -`; paplay `--raw --format=s16le --rate <R> --channels <C> --client-name=Dringg Phone --stream-name=Incoming call`; aplay `-q -t raw -f S16_LE -r <R> -c <C>`; stdin piped, stdout and stderr null | src/ringtone.rs:254-278 | none |
| PLAT-137 | ringtone and audio playback | Linux | Child is registered before any sample is written; a stop during spawn kills it; writer thread `dringg-ringtone-pcm` writes 8192-byte chunks in an endless loop until stop or a write error; supervisor polls every 20 ms and kills on stop or exit | src/ringtone.rs:286-310 | src/ringtone.rs::stop_during_spawn_kills_child_before_audio_is_written |
| PLAT-138 | ringtone and audio playback | Linux | stop(): sets cancelled, sends SIGKILL to the child without waiting, unparks the worker; the caller never joins; the worker reaps the child and joins the writer | src/ringtone.rs:239-245, 172-179, 182-191, 309-310 | src/ringtone.rs::stop_kills_player_without_waiting_for_supervisor (runs on every OS: test subprocess) |
| PLAT-139 | ringtone and audio playback | Linux | A player that cannot be spawned, or has no stdin, is skipped silently | src/ringtone.rs:278-285 | none |
| PLAT-140 | ringtone and audio playback | Linux | When every player fails, one line `[dringg] ringtone unavailable: …` is printed to stderr (once per Player via `warned`) | src/ringtone.rs:224-232 | none |
| PLAT-141 | ringtone and audio playback | Linux | Drop calls stop() | src/ringtone.rs:248-252 | none |
| PLAT-142 | ringtone and audio playback | all | pcm(): RIFF/WAVE only; fmt tag 1 (PCM), 16 bits, channels ≥ 1, rate ≠ 0, block align = channels × 2; other chunks skipped with odd-size padding; fmt and data required; data non-empty and a multiple of block align; otherwise an error string | src/ringtone.rs:95-133 | src/ringtone.rs::embedded_ringtone_is_nonempty_pcm16; src/ringtone.rs::wave_reader_rejects_truncated_and_non_pcm_audio; src/ringtone.rs::wave_reader_skips_padded_metadata |
| PLAT-143 | ringtone and audio playback | Windows, Linux, tests | Embedded asset `assets/audio/ringtone.wav` (1,668,174 bytes on disk) compiled in with include_bytes!; on other OS targets the constant does not exist outside tests | src/ringtone.rs:8-9 | src/ringtone.rs::embedded_ringtone_is_nonempty_pcm16 |
| PLAT-144 | ringtone and audio playback | macOS | system_ringtone() = SilentPlayer (no sound, no error) | src/ringtone.rs:17-35 | none |
| PLAT-145 | ringtone and audio playback | Linux | process::Run: mutex held only across non-blocking operations; register kills a child if stop already happened; running() via try_wait; reap kills then waits | src/ringtone.rs:142-191 | src/ringtone.rs::stop_kills_player_without_waiting_for_supervisor; src/ringtone.rs::stop_during_spawn_kills_child_before_audio_is_written |
| PLAT-146 | other | all | HOST_OS: Windows when cfg(windows); else Linux when target_os = linux; else MacOsDev when target_os = macos; else Other | src/lib.rs:48-56 | none |
| PLAT-147 | other | all | Window focus (foreground.rs) is Windows-only; on other OS raise → Unsupported, release does nothing | src/foreground.rs:32-38 | src/foreground.rs::other_platforms_do_nothing |
| PLAT-148 | other | Windows | raise: find the top-level window of this process whose title equals the given text exactly (EnumWindows; process id match first) | src/foreground.rs:55-87 | src/foreground.rs::unknown_title_is_not_found (NotFound) |
| PLAT-149 | other | Windows | raise: ShowWindow SW_RESTORE if minimised, else SW_SHOW; SetWindowPos HWND_TOPMOST (no move or resize, SWP_SHOWWINDOW); when keep_on_top is false, SetWindowPos HWND_NOTOPMOST straight away | src/foreground.rs:94-104 | none |
| PLAT-150 | other | Windows | raise: SetForegroundWindow; if that is not enough, AttachThreadInput to the foreground thread (when it is another thread), BringWindowToTop and SetForegroundWindow again, then detach | src/foreground.rs:105-115 | none |
| PLAT-151 | other | Windows | raise returns Focused when the window is now foreground; otherwise FlashWindowEx(FLASHW_TRAY | FLASHW_TIMERNOFG) on the taskbar button and returns OnTop | src/foreground.rs:116-128 | none |
| PLAT-152 | other | Windows | release(title): SetWindowPos HWND_NOTOPMOST with SWP_NOACTIVATE (z-order only) | src/foreground.rs:131-135 | none |
| PLAT-153 | other | all | Audio hot-plug source: thread `dringg-audio-poll`; the callback fires every `period` (a constructor argument; the doc says about 3 s, the caller decides) only while armed and a callback is set; idle thread waits on a condvar | src/audio.rs:34-37, 40-42, 59-94 | src/audio.rs::polls_only_while_active |
| PLAT-154 | other | all | set_active(bool) notifies the thread only on change; is_active = armed AND callback present | src/audio.rs:45-57 | src/audio.rs::polls_only_while_active |
| PLAT-155 | other | all | start() installs the callback and starts the thread only once (later starts reuse it); stop() clears the callback, sets stopped and wakes the thread; a restart before the thread exits reuses it | src/audio.rs:98-116 | src/audio.rs::polls_only_while_active (stop leaves is_active false) |
| PLAT-156 | other | all | Drop of the source calls stop() | src/audio.rs:119-123 | none |
| PLAT-157 | other | Windows | Microphone probe reads: HKLM ConsentStore `microphone` value `Value` (device switch); HKCU same key (account switch); HKCU `…\microphone\NonPackaged` (desktop apps) | src/audio.rs:153-162; src/registry_model.rs:152-153 | src/audio.rs::windows_microphone_decision_table (decision only; reads not run) |
| PLAT-158 | other | Windows | Decision: value trimmed and compared case-insensitively with `Deny`; priority device, then account, then desktop apps; any Deny → Denied; missing or Allow → Allowed | src/audio.rs:138-150 | src/audio.rs::windows_microphone_decision_table |
| PLAT-159 | other | Windows | Denied → notice (Msg MicOffInWindows text, English "Microphone access is off in Windows settings"), detail (one of three Msg texts: device, account, desktop apps), settings_uri `ms-settings:privacy-microphone` | src/audio.rs:135, 149 | src/audio.rs::windows_microphone_decision_table |
| PLAT-160 | other | Windows | Missing key or value → None → Allowed (no default-deny); a Windows read error is therefore indistinguishable from Allow | src/audio.rs:138-148; src/win.rs:70-75 | src/audio.rs::windows_microphone_decision_table (None, None, None → Allowed) |
| PLAT-161 | other | Linux, macOS | Microphone probe is NotApplicable (nothing to probe; a Flatpak would use a portal, not implemented) | src/audio.rs:164-167 | src/audio.rs::nothing_to_probe_here |
| PLAT-162 | other | Windows | raise() returns Focused, OnTop, NotFound; release() cannot report | src/foreground.rs:21-30, 94-135 | src/foreground.rs::unknown_title_is_not_found |
| PLAT-163 | other | all | init_language(explicit): precedence explicit argument (`--lang`) > env `DRINGG_LANG` > OS preferred languages; the result is set as the process language via core `set_language` and returned | src/locale.rs:17-24 | none |
| PLAT-164 | other | all | os_languages(): `sys_locale::get_locales()` (sys-locale 0.3.2, pinned in Cargo.toml); the OS sources are stated in the doc comment (CoreFoundation on macOS, GetUserPreferredUILanguages on Windows, LC_ALL/LC_MESSAGES/LANG/LANGUAGE on Linux) (d; sys-locale source not read) | src/locale.rs:1-3, 12-15; Cargo.toml:24 | none |
| PLAT-165 | other | Windows | win::wide: UTF-16 with terminating NUL; OwnedHandle: CloseHandle on drop, Send | src/win.rs:16-34 | none |
| PLAT-166 | other | Windows | read_string: RRF_RT_REG_SZ; size query then read; size 0 or > 64 KiB → None; UTF-16 truncated at first NUL; lossy decode. read_binary: RRF_RT_REG_BINARY. read_dword: RRF_RT_REG_DWORD, first 4 bytes LE | src/win.rs:49-84 | none |
| PLAT-167 | other | Windows | Hive: reads use HKCU, and HKLM only for the microphone device switch; writes and deletes always use HKCU | src/win.rs:37-47, 87-133; src/audio.rs:159 | none |
| PLAT-168 | other | Windows | write_string: RegCreateKeyExW (HKCU, KEY_WRITE, non-volatile) then RegSetValueExW as REG_SZ with the NUL included; error text names `HKCU\<key>` | src/win.rs:87-109 | none (used by PLAT-059 and PLAT-075 paths) |
| PLAT-169 | other | Windows | delete_value / delete_tree: missing value or key is success; other errors → Err naming `HKCU\<key>` | src/win.rs:112-133 | none |
| PLAT-170 | network state | all | snapshot_from: usable = up and not loopback; routed = usable with a default route (v4 or v6); satisfied = any routed; primary kind = lowest-metric routed interface (ties by name); interface_names = all usable names (sorted set); supports_ipv4 / supports_ipv6 = any routed with that default | src/network/mod.rs:38-49 | src/network/mod.rs::classifier_glue_table |
| PLAT-171 | network state | all | PollingPathSource: thread `dringg-netpoll`; reports the first snapshot as the baseline, then reports only snapshots that differ from the previous one; interval fixed at construction | src/network/mod.rs:56-92 | src/network/mod.rs::polling_reports_baseline_then_changes_only |
| PLAT-172 | network state | all | Each start() replaces and stops the previous stop flag; stop() ends the thread at its next tick | src/network/mod.rs:69-99 | none |
| PLAT-173 | network state | Linux | system_path_source: polling every 3 s of `network::linux::probe` | src/network/mod.rs:128-131 | none (container run described in README; not reproduced here) |
| PLAT-174 | network state | Linux | Interface list: every entry in /sys/class/net; flags (hex, IFF_UP 0x1) and operstate read from `<if>/flags` and `<if>/operstate`; up = IFF_UP AND operstate `up` or `unknown` | src/network/linux.rs:53-57, 77-90 | src/network/linux.rs::interface_kinds (down, no carrier, unknown) |
| PLAT-175 | network state | Linux | Interface kind: `lo` or ARPHRD 772 → Loopback; `wireless` or `phy80211` entry present → Wifi; name starting `wwan` → Cellular; ARPHRD 1 (Ethernet) → Wired; else Other; type from `<if>/type` | src/network/linux.rs:58-68, 85 | src/network/linux.rs::interface_kinds |
| PLAT-176 | network state | Linux | IPv4 default routes: /proc/net/route rows with destination 00000000, mask 00000000 and RTF_UP; lowest metric per interface (decimal column) | src/network/linux.rs:16-31 | src/network/linux.rs::proc_route_parsing |
| PLAT-177 | network state | Linux | IPv6 default routes: /proc/net/ipv6_route rows with all-zero destination, prefix 00, RTF_UP, no RTF_REJECT (0x200), interface not `lo`; metric is hex | src/network/linux.rs:35-50 | src/network/linux.rs::ipv6_route_parsing (`lo` reject route skipped) |
| PLAT-178 | network state | Linux | Interface metric = min of IPv4 and IPv6 metric, or u32::MAX when neither; unreadable sysfs or procfs files are treated as empty, silently | src/network/linux.rs:72-74, 77-90 | none |
| PLAT-179 | network state | macOS | coarse_probe: UDP connect (no packet sent) to 192.0.2.1:9 and to [2001:db8::1]:9 to learn the local source address; a non-unspecified result means a route; names are `v4-<8 hex>` and `v6-<8 hex>` of a DefaultHasher digest, so no address leaves the process | src/network/mod.rs:102-124 | src/network/mod.rs::macos_coarse_probe_runs_and_reveals_no_address |
| PLAT-180 | network state | macOS | Polling every 5 s of coarse_probe; primary kind = Other when any route | src/network/mod.rs:132-135, 123 | src/network/mod.rs::macos_coarse_probe_runs_and_reveals_no_address (names only) |
| PLAT-181 | network state | macOS | DefaultHasher output is not a stable format across Rust releases; the digest is only compared within one build | src/network/mod.rs:118-120 | none |
| PLAT-182 | network state | Windows | Adapter snapshot: GetAdaptersAddresses(AF_UNSPEC, INCLUDE_GATEWAYS | SKIP_ANYCAST | SKIP_MULTICAST); buffer starts at 16 KiB, grows on ERROR_BUFFER_OVERFLOW, at most 4 attempts; failure → empty list | src/network/windows.rs:58-76 | none |
| PLAT-183 | network state | Windows | Interface kind: IF_TYPE_IEEE80211 → Wifi; IF_TYPE_ETHERNET_CSMACD → Wired; IF_TYPE_SOFTWARE_LOOPBACK → Loopback; IF_TYPE 243 and 244 (mobile broadband) → Cellular; else Other | src/network/windows.rs:26-27, 88-94 | none |
| PLAT-184 | network state | Windows | up = OperStatus == IfOperStatusUp; default_v4 / default_v6 when a non-unspecified gateway exists; metric = Ipv4Metric when a v4 gateway exists, else Ipv6Metric | src/network/windows.rs:95-106, 117-118 | none |
| PLAT-185 | network state | Windows | Socket address conversion: AF_INET (length-checked against SOCKADDR_IN) and AF_INET6 (against SOCKADDR_IN6) only; other families ignored | src/network/windows.rs:36-55 | none |
| PLAT-186 | network state | Windows | WindowsPathSource.start(): registers NotifyIpInterfaceChange and NotifyUnicastIpAddressChange (AF_UNSPEC; callbacks only send a wake); thread `dringg-netwatch` reports the baseline, then after each wake waits 500 ms, drains further wakes, re-probes and reports if changed; return codes of the two registrations are ignored | src/network/windows.rs:180-209 (registrations 188-189; settle 197) | none |
| PLAT-187 | network state | Windows | WindowsPathSource.stop(): CancelMibChangeNotify2 on each non-null handle (waits for running callbacks), then frees the shared context; dropping its sender ends the worker | src/network/windows.rs:211-221 | none |
| PLAT-188 | network state | other OS (neither Linux, macOS nor Windows) | system_path_source fallback: polling every 5 s of a probe that always reports satisfied | src/network/mod.rs:140-143 | none |
| PLAT-189 | Windows DNS | Windows | dns_candidates: adapters that are up and not loopback, sorted default-gateway first then by metric; their DNS servers flattened in that order | src/network/windows.rs:130-134 | none |
| PLAT-190 | Windows DNS | Windows | system_dns_servers = dns::select_servers(dns_candidates()) | src/dns.rs:51-55 | none |
| PLAT-191 | Windows DNS | Windows | select_servers: IPv4-mapped IPv6 → IPv4; drops IPv4 unspecified, multicast and broadcast (255.255.255.255); drops IPv6 unspecified, multicast, fe80::/10 and fec0::/10; removes duplicates; keeps order; at most 4 | src/dns.rs:22-48 | src/dns.rs::filtering_and_formatting_table; src/dns.rs::output_is_what_the_core_parser_accepts |
| PLAT-192 | Windows DNS | Windows | Output is textual IP addresses (no port, no scope id, no brackets); joined later by the binding (joined length ≤ 512 is asserted by the test, not enforced) | src/dns.rs:33-47 | src/dns.rs::output_is_what_the_core_parser_accepts |
| PLAT-193 | Windows DNS | non-Windows | system_dns_servers returns an empty list; the core reads /etc/resolv.conf itself (doc claim (d)) | src/dns.rs:56-59 | src/dns.rs::non_windows_lets_the_core_discover |
| PLAT-194 | Windows DNS | all | Known gap (doc): the list is passed at engine creation and never refreshed by the core; the UI re-reads it on network change; a restart is needed to use a new list (d) | src/dns.rs:9-11 | none |
| PLAT-195 | sleep-wake | Windows | PowerRegisterSuspendResumeNotification(DEVICE_NOTIFY_CALLBACK) with a boxed callback as context; the callback fires only on PBT_APMRESUMEAUTOMATIC or PBT_APMRESUMESUSPEND; returns 0 for every event | src/wake.rs:93-100, 108-114 | none |
| PLAT-196 | sleep-wake | Windows | Registration failure: nothing is installed and nothing is reported; stop() unregisters the handle, then frees the parameter and callback boxes | src/wake.rs:115-121, 127-136 | none |
| PLAT-197 | sleep-wake | Linux, macOS | ClockJumpWakeSource: thread `dringg-wake`; every 5 s compares the wall-clock delta with the monotonic delta; fires when wall − mono > 15 s (strict) | src/wake.rs:18-27, 37-61 | src/wake.rs::jump_decision; src/wake.rs::start_and_stop_do_not_fire_without_a_jump |
| PLAT-198 | sleep-wake | Linux, macOS | A clock set backwards does not fire (saturating subtraction); a manual clock change forward fires too (doc claim (d)) | src/wake.rs:14-16, 53 | src/wake.rs::jump_decision (clock set back → false) |
| PLAT-199 | sleep-wake | Linux, macOS | stop() sets the thread's stop flag (thread ends at its next tick, up to 5 s); start() replaces and stops the previous flag | src/wake.rs:37-41, 62-68 | src/wake.rs::start_and_stop_do_not_fire_without_a_jump |
| PLAT-200 | sleep-wake | Linux | logind PrepareForSleep (D-Bus) is not used; zbus is not a direct dependency; only the clock-jump detector runs | src/wake.rs:6 | none |
| PLAT-201 | data directories | Linux | xdg_config_home: `$XDG_CONFIG_HOME` when absolute and non-empty, else `$HOME/.config` when HOME is absolute; relative values ignored; None if neither | src/fsutil.rs:8-15 | none |
| PLAT-202 | data directories | Linux | xdg_data_home: `$XDG_DATA_HOME` when absolute and non-empty, else `$HOME/.local/share` | src/fsutil.rs:17-20 | none |
| PLAT-203 | data directories | Linux | Per-app paths: autostart `<config>/autostart/<app id>.desktop`; launcher `<data>/applications/<app id>.desktop`; mimeapps `<config>/mimeapps.list`; icon `<data>/icons/hicolor/256x256/apps/<app id>.png` | src/autostart.rs:89-92; src/url_handler.rs:117-122; src/linux_desktop.rs:28, 39-40 | src/autostart.rs::linux_autostart_file_round_trip; src/url_handler.rs::linux_registration_round_trip; src/linux_desktop.rs::installs_matching_launcher_and_icon_without_changing_mime_defaults |
| PLAT-204 | data directories | all | write_atomic: creates parent directories; writes `.<file name>.tmp-<pid>` beside the target; on Unix sets the mode (error ignored); renames over the target; on rename failure removes the temp file and returns Err. No fsync | src/fsutil.rs:22-37 | src/fsutil.rs::atomic_write_replaces_and_leaves_no_temp_file |
| PLAT-205 | data directories | Unix | Mode is set after the write, so the file exists briefly with default permissions | src/fsutil.rs:28-32 | none |
| PLAT-206 | data directories | Linux | linux_desktop::install: an existing `<data>/applications/<app id>.desktop` must carry X-Dringg-AppId equal to the app id, else Err("belongs to another application"); a missing file is created | src/linux_desktop.rs:27-38 | src/linux_desktop.rs::installs_matching_launcher_and_icon_without_changing_mime_defaults (foreign file refused and kept) |
| PLAT-207 | data directories | Linux | install rewrites the desktop file only when the new text differs from the existing text | src/linux_desktop.rs:47-50 | src/linux_desktop.rs::installs_matching_launcher_and_icon_without_changing_mime_defaults (content asserted; no mtime check on the desktop file) |
| PLAT-208 | data directories | Linux | install writes the icon (bytes embedded from `assets/icons/app-icon-256.png`, 10,329 bytes on disk) only when the bytes differ, and after a write sets the icon theme root directory's mtime to now (cache invalidation); unchanged icons leave the mtime alone | src/linux_desktop.rs:10, 39-46 | src/linux_desktop.rs::installs_matching_launcher_and_icon_without_changing_mime_defaults (mtime asserted before and after) |
| PLAT-209 | data directories | Linux | install never touches mimeapps.list | src/linux_desktop.rs:27-52 | src/linux_desktop.rs::installs_matching_launcher_and_icon_without_changing_mime_defaults (file asserted unchanged) |
| PLAT-210 | data directories | Windows | set_directory_modified opens the directory with FILE_WRITE_ATTRIBUTES and FILE_FLAG_BACKUP_SEMANTICS (cfg windows) | src/linux_desktop.rs:12-23 | none |
| PLAT-211 | data directories | Windows, macOS | This crate computes no Windows or macOS data, config, cache or log directory (no `%LOCALAPPDATA%`, `%APPDATA%` or Application Support path appears in src) | grep over src: none | none |
| PLAT-212 | secrets storage | all | Not implemented in this crate: no keychain, Credential Manager or Secret Service code, no password handling (grep over src: none). Passwords live in the core and UI | grep over src: none | none |
| PLAT-213 | logging | all | The crate has one diagnostic print on a normal path: stderr `[dringg] ringtone unavailable: …` (Linux, when no player works) | src/ringtone.rs:230-232 | none |
| PLAT-214 | logging | all | No log file, log directory, `log` or `tracing` crate used in this crate | grep over src: none | none |
| PLAT-215 | other | Linux, Windows, macOS | Environment variables read by this crate: `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `HOME`, `XDG_RUNTIME_DIR`, `USERNAME`, `USER`, `DRINGG_LANG` (no other env names) | src/fsutil.rs:8-20; src/instance/mod.rs:167-168; src/locale.rs:10, 20 | none |
| PLAT-216 | other | Linux | Launcher and window identity: `Icon=<app id>` and `StartupWMClass=<app id>` so the desktop matches the window to the launcher (doc claim (d); desktop behaviour not verified here) | src/desktop_entry.rs:75-78; src/linux_desktop.rs:1-2 | src/desktop_entry.rs::handler_entry_exact_text |

Row count: 216 behaviour rows (PLAT-001 to PLAT-216).

## 3. Identifiers and paths

Only what this crate constructs or tests. Production and dev identities are the two ids used by the tests; the identity derivation itself is in `dringg-app-core` (not read).

### 3.1 Application ids, names and data folder

| Item | Exact value | Source |
|---|---|---|
| App id, production | `org.dringg.phone.desktop` | pinned by src/desktop_entry.rs:231, 237-240; src/registry_model.rs:178 (`AppIdentity::production()`) |
| App id, development | `org.dringg.phone.desktop.dev` | src/desktop_entry.rs:202, 225-226; src/instance/mod.rs:275 |
| Unbundled fallback id | `org.dringg.phone.desktop.unbundled` | documented in README only; not in this crate |
| Data folder name (used for ProgID and Capabilities) | `DringgPhoneDesktop` (prod); `DringgPhoneDesktop.dev` (dev) | src/registry_model.rs:76-83 (via `data_folder_name()`); tests src/instance/mod.rs:278-286 and src/registry_model.rs:209-210 |
| Display name (Run value name, RegisteredApplications value name, ApplicationName, Name=) | `Dringg Phone` (prod); `Dringg Phone (<app id>)` (non-production) | src/desktop_entry.rs:24-31; src/registry_model.rs:61-64 |
| Windows ApplicationDescription | `SIP softphone` | src/registry_model.rs:103 |
| Windows ProgID default value | `Dringg Phone call link` | src/registry_model.rs:98 |
| Windows scheme class default | `URL:SIP link`, `URL:SIPS link`, `URL:TEL link` | src/registry_model.rs:112 (uppercased scheme) |
| Desktop Entry Comment | `Open sip:, sips: and tel: links in Dringg Phone` | src/desktop_entry.rs:75 |
| Autostart Comment | `Start Dringg Phone in the tray when you sign in` | src/desktop_entry.rs:85 |
| Desktop Entry Categories | `Network;Telephony;` | src/desktop_entry.rs:75 |
| Desktop Entry Version | `1.5` | src/desktop_entry.rs:74, 85 |
| Owner marker key | `X-Dringg-AppId` | src/desktop_entry.rs:17 |
| Start flag | `--start-in-tray` | src/desktop_entry.rs:15 |
| Bundle identifier (macOS) | none in this crate | grep: no Info.plist or bundle id |

### 3.2 Linux files and paths

| Item | Exact path or name | Source |
|---|---|---|
| Launcher / handler desktop file | `$XDG_DATA_HOME/applications/<app id>.desktop` (`$XDG_DATA_HOME` = absolute env value or `$HOME/.local/share`) | src/url_handler.rs:117-119; src/linux_desktop.rs:28; src/fsutil.rs:17-20 |
| File name pattern | `<app id>.desktop` (e.g. `org.dringg.phone.desktop.dev.desktop`) | src/desktop_entry.rs:19-22 |
| Autostart file | `$XDG_CONFIG_HOME/autostart/<app id>.desktop` (`$XDG_CONFIG_HOME` = absolute env value or `$HOME/.config`) | src/autostart.rs:89-92; src/fsutil.rs:8-15 |
| Default applications file | `$XDG_CONFIG_HOME/mimeapps.list`, group `[Default Applications]` | src/url_handler.rs:120-122; src/desktop_entry.rs:118-190 |
| Icon | `$XDG_DATA_HOME/icons/hicolor/256x256/apps/<app id>.png`; theme root `$XDG_DATA_HOME/icons/hicolor` (mtime bumped) | src/linux_desktop.rs:39-46 |
| Icon key in entries | `Icon=<app id>`; `StartupWMClass=<app id>` | src/desktop_entry.rs:75-78, 85-88 |
| Embedded icon asset | `assets/icons/app-icon-256.png` (repo root; 10,329 bytes) | src/linux_desktop.rs:10 |
| Embedded ringtone asset | `assets/audio/ringtone.wav` (repo root; 1,668,174 bytes) | src/ringtone.rs:8-9 |
| Unix instance socket (Linux) | `$XDG_RUNTIME_DIR/<app id>.instance.sock` when `XDG_RUNTIME_DIR` is an existing directory; otherwise `<data dir>/instance.sock` | src/instance/mod.rs:158-161 |
| Unix instance socket (macOS dev) | `<data dir>/instance.sock` | src/instance/mod.rs:158-160 |
| Temporary write file | `<dir>/.<file name>.tmp-<pid>` | src/fsutil.rs:26 |
| Unix file modes | desktop, autostart and mimeapps written 0644; socket 0600 | src/linux_desktop.rs:42, 49; src/autostart.rs:107; src/url_handler.rs:149, 152; src/instance/unix.rs:33 |
| Linux D-Bus names (used by ksni and notify-rust, not spelled out here) | `org.kde.StatusNotifierWatcher`, `org.freedesktop.Notifications`; ksni service names `org.kde.StatusNotifierItem-<pid>-<n>` | tests/linux_dbus.rs:51-52, 55; tests/fake_dbus_services.py:30, 99 |
| Notification icon name | `call-start` | src/notify/freedesktop.rs:30 |
| Notification category hints | `x-dringg.call.incoming`, `x-dringg.call.missed` | src/notify/freedesktop.rs:36, 39 |
| Test-only fake interface name | `org.dringg.FakeNotifications` (test double) | tests/fake_dbus_services.py:92 |
| MIME types | `x-scheme-handler/sip`, `x-scheme-handler/sips`, `x-scheme-handler/tel` | src/links.rs:31-37 (`as_str`); src/desktop_entry.rs:193-195 |
| Desktop-file Exec for players (paplay) | `--client-name=Dringg Phone`, `--stream-name=Incoming call` | src/ringtone.rs:270-271 |
| Linux audio player commands | `pw-play`, `paplay`, `aplay` | src/ringtone.rs:224, 258-276 |

### 3.3 Windows registry (all under HKEY_CURRENT_USER unless marked)

| Item | Exact key and value | Source |
|---|---|---|
| Autostart value | `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, value name = display name, data `"<exe>" "--start-in-tray"` | src/registry_model.rs:13, 62-68 |
| Task Manager flag | `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`, value name = display name, binary (first byte bit 0 set = disabled) | src/registry_model.rs:15, 71-73 |
| ProgID | `HKCU\Software\Classes\DringgPhoneDesktop.CallLink` (prod); `HKCU\Software\Classes\DringgPhoneDesktop.dev.CallLink` (dev) | src/registry_model.rs:76-78, 98-101 |
| ProgID command | `…\CallLink\shell\open\command` = `"<exe>" "%1"` | src/registry_model.rs:101, 86-88 |
| ProgID icon | `…\CallLink\DefaultIcon` = `"<exe>",0` | src/registry_model.rs:95, 100 |
| ProgID URL Protocol | `…\CallLink` value `URL Protocol` = empty | src/registry_model.rs:99 |
| Capabilities | `HKCU\Software\DringgPhoneDesktop\Capabilities` (prod); `HKCU\Software\DringgPhoneDesktop.dev\Capabilities` (dev); values `ApplicationName`, `ApplicationDescription` | src/registry_model.rs:80-83, 102-103 |
| URL associations (capabilities) | `…\Capabilities\URLAssociations` values `sip`, `sips`, `tel` = ProgID | src/registry_model.rs:105-107 |
| RegisteredApplications | `HKCU\Software\RegisteredApplications`, value name = display name, data = capabilities key path | src/registry_model.rs:17, 108 |
| Scheme classes | `HKCU\Software\Classes\sip`, `\sips`, `\tel` (default `URL:<SCHEME> link`, `URL Protocol`, `DefaultIcon`, `shell\open\command`) | src/registry_model.rs:110-116 |
| User choice (read only) | `HKCU\Software\Microsoft\Windows\Shell\Associations\UrlAssociations\<scheme>\UserChoice`, value `ProgId` | src/registry_model.rs:18, 121-123 |
| Class command (read) | `HKCU\Software\Classes\<scheme>\shell\open\command` default value | src/registry_model.rs:126-128 |
| Microphone device switch (read) | `HKLM\Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone`, value `Value` | src/registry_model.rs:152; src/audio.rs:159 |
| Microphone account switch (read) | `HKCU\…\ConsentStore\microphone`, value `Value` | src/registry_model.rs:152; src/audio.rs:160 |
| Microphone desktop apps (read) | `HKCU\…\ConsentStore\microphone\NonPackaged`, value `Value` | src/registry_model.rs:153; src/audio.rs:161 |
| Settings URIs | `ms-settings:privacy-microphone`; `ms-settings:defaultapps` | src/audio.rs:135; src/url_handler.rs:181 |
| Windows named mutex | `Local\<app id>.instance` | src/instance/mod.rs:153 |
| Windows named pipe | `\\.\pipe\<app id>.<user>.instance` (user: alphanumerics kept, others `_`, max 64 chars) | src/instance/mod.rs:155-156 |
| Toast AppUserModelID | `HKCU\Software\Classes\AppUserModelId\<app id>` written by GPUI (doc claim; not in this crate) | notify/mod.rs:9 (d); README (d) |

### 3.4 Other identifiers

| Item | Exact value | Source |
|---|---|---|
| Tray id (Windows, macOS) | `dringg` | src/tray/tray_icon_backend.rs:48 |
| Tray id (Linux, ksni) | app id | src/tray/ksni_backend.rs:90 |
| Tray title (Linux) | `Dringg Phone` | src/tray/ksni_backend.rs:32 |
| Tray menu ids | `show`, `settings`, `quit`, `call:<n>:end` | src/tray/mod.rs:56-58, 60-62 |
| Notification action ids | `answer`, `decline`, `default` | src/notify/mod.rs:27-30 |
| Notification identifiers | `incoming.<call id>`, `missed.<call id>` | src/notify/mod.rs:40-47 |
| Single-instance protocol magic | `DRINGG-INSTANCE/1` | src/instance/mod.rs:24 |
| Single-instance message tokens | `ACTIVATE`, `LINK `, `END`, reply `OK` | src/instance/mod.rs:79-88; src/instance/unix.rs:120 |
| Environment variables | `DRINGG_LANG`, `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_RUNTIME_DIR`, `HOME`, `USERNAME`, `USER` | see PLAT-215 |
| Test-only env vars | `DRINGG_DBUS_FAKES` (values `full`, `no-watcher`), `DRINGG_FAKE_NOTIFY_LOG`, `DRINGG_TEST_INSTANCE_SOCK`, `DRINGG_TEST_INSTANCE_EXPECT` | tests/linux_dbus.rs:19-21, 102; tests/instance_processes.rs:12-13 |
| Thread names | `dringg-audio-poll`, `dringg-instance`, `dringg-notify`, `dringg-notify-wait`, `dringg-wake`, `dringg-netpoll`, `dringg-netwatch`, `dringg-ringtone`, `dringg-ringtone-pcm` | see Behaviours (src/audio.rs:62, src/instance/unix.rs:110, src/instance/windows.rs:130, src/notify/mod.rs:170, src/notify/freedesktop.rs:71, src/wake.rs:45, src/network/mod.rs:77, src/network/windows.rs:192, src/ringtone.rs:221, 291) |
| Diagnostic line | `[dringg] ringtone unavailable: install pw-play, paplay, or aplay and check the default audio output` | src/ringtone.rs:231 |
| Keychain / credential service and account names | none in this crate (the README names `<app id>.sip/<account uuid>` for the UI) | grep over src: none |
| Log file locations | none in this crate | grep over src: none |

### 3.5 Directory construction per OS (this crate only)

- Linux: data home = `$XDG_DATA_HOME` (absolute) else `$HOME/.local/share`; config home = `$XDG_CONFIG_HOME` (absolute) else `$HOME/.config`; runtime dir = `$XDG_RUNTIME_DIR` (existing directory). Source: src/fsutil.rs:8-20; src/instance/mod.rs:166-167.
- Windows: no data, config or cache directory is computed here. The data directory used for the instance-endpoint fallback is an argument (`for_identity(data_dir, …)`) that is only used on Unix; on Windows the endpoint is the mutex and pipe name. Source: src/instance/mod.rs:151-163.
- macOS (dev): the instance socket is `<data dir>/instance.sock` where `<data dir>` is passed in by the caller (the README gives `~/Library/Application Support/DringgDesktop/`; that path is not in this crate). Source: src/instance/mod.rs:158-160.

## 4. Third-party crates used per integration

| Crate (version) | Targets | Integration(s) in this crate | OS API underneath (per crate docs or this crate's comments) |
|---|---|---|---|
| `dringg-app-core` (workspace path, dev-dep with `test-util`) | all | Traits (`Notifier`, `WakeSource`, `NetworkPathSource`, `AudioHardwareSource`), `AppIdentity`, `CallNotifier`, `decide_presentation`, `menu_items`, `TrayState`, `i18n` (`t`, `tr!`, `set_language`, `choose_language`), `design::color`, `dial::destination`, `dial::sanitise_paste`, `CallId`, `PathChangePolicy` | none (pure Rust) |
| `sys-locale` `=0.3.2` | all | `locale::os_languages` | CoreFoundation (macOS), `GetUserPreferredUILanguages` (Windows), `LC_ALL`/`LC_MESSAGES`/`LANG`/`LANGUAGE` (Linux) per the locale.rs doc (d; source not read) |
| `tray-icon` `0.26` (`default-features = false`; optional, feature `native-tray`) | Windows, macOS | `tray::tray_icon_backend` | Windows: `Shell_NotifyIconW` plus a hidden message window on the creating thread; macOS: `NSStatusItem`; menus through `muda` (transitive; README) |
| `ksni` `0.3` (`default-features = false`, features `async-io`, `blocking`; optional, feature `native-tray`) | Linux | `tray::ksni_backend` | StatusNotifierItem and com.canonical.dbusmenu over the D-Bus session bus (zbus, async-io; no GTK); StatusNotifierWatcher |
| `notify-rust` `4.19` (no features in this Cargo.toml) | Linux | `notify::freedesktop` | `org.freedesktop.Notifications` (`Notify`, `CloseNotification`, `GetServerInformation`, signals) through zbus; the zbus backend choice is inherited from the lock file per the README (lock not read) |
| `windows-sys` `0.61` (features: `Win32_Foundation`, `Win32_Media_Audio`, `Win32_Security`, `Win32_Storage_FileSystem`, `Win32_System_IO`, `Win32_System_Pipes`, `Win32_System_Power`, `Win32_System_Registry`, `Win32_System_Threading`, `Win32_NetworkManagement_IpHelper`, `Win32_NetworkManagement_Ndis`, `Win32_Networking_WinSock`, `Win32_UI_WindowsAndMessaging`) | Windows | `win`, `instance::windows`, `foreground`, `wake::windows`, `network::windows`, `ringtone::windows`, `linux_desktop` (FILE flags) | Registry (`RegGetValueW`, `RegCreateKeyExW`, `RegSetValueExW`, `RegDeleteKeyValueW`, `RegDeleteTreeW`, `RegCloseKey`); `CreateMutexW`, `CreateNamedPipeW`, `ConnectNamedPipe`, `DisconnectNamedPipe`, `GetNamedPipeServerProcessId`; `AllowSetForegroundWindow`; `EnumWindows`, `GetWindowTextW`, `GetWindowThreadProcessId`, `ShowWindow`, `IsIconic`, `SetWindowPos`, `SetForegroundWindow`, `GetForegroundWindow`, `BringWindowToTop`, `FlashWindowEx`, `AttachThreadInput`, `GetCurrentThreadId`, `GetCurrentProcessId`; `PowerRegisterSuspendResumeNotification`, `PowerUnregisterSuspendResumeNotification`; `PlaySoundW`; `GetAdaptersAddresses`; `NotifyIpInterfaceChange`, `NotifyUnicastIpAddressChange`, `CancelMibChangeNotify2`; `CloseHandle`, `GetLastError` |
| std only (`std::os::unix::net`, `std::process`, `std::sync` condvar, `std::net`, `std::fs`, `std::time`) | Linux, macOS, Windows as applicable | sockets (`UnixListener`, `UnixStream`), child processes (ringtone), threads, file I/O, `UdpSocket::connect` (macOS coarse probe), `DefaultHasher` (macOS names) | POSIX sockets, fork/exec, sysfs and procfs reads (`/sys/class/net`, `/proc/net/route`, `/proc/net/ipv6_route`) |

Windows-sys feature notes: `Win32_Security` and `Win32_System_IO` are listed in Cargo.toml but no `use` of them was found in `src/` (open question 14).

## 5. Test list

67 test functions (`#[test]`, counted with grep over `src/`, `tests/`, `examples/`). Gate column: the `cfg` or runtime condition under which the test body runs. "no-op unless" means the test returns immediately otherwise.

| # | File | Test | Gate | Description (5-10 words) |
|---|---|---|---|---|
| 1 | src/autostart.rs | linux_autostart_file_round_trip | linux | Autostart enable, disable, Hidden flag, foreign-file protection |
| 2 | src/foreground.rs | other_platforms_do_nothing | not Windows | Foreground raise and release are no-ops elsewhere |
| 3 | src/foreground.rs | unknown_title_is_not_found | Windows | Unknown window title reports NotFound |
| 4 | src/links.rs | accepted_links_table | all | Valid sip, sips and tel links normalised |
| 5 | src/links.rs | hostile_links_table | all | Malicious and malformed links rejected with reasons |
| 6 | src/links.rs | links_are_picked_from_arguments | all | Call links selected from a mixed argument list |
| 7 | src/links.rs | results_never_contain_controls_or_spaces | all | Accepted destinations never contain controls or spaces |
| 8 | src/ringtone.rs | stop_kills_player_without_waiting_for_supervisor | all | Stop kills a running player before supervisor runs |
| 9 | src/ringtone.rs | stop_during_spawn_kills_child_before_audio_is_written | all | Stop during spawn kills the late child |
| 10 | src/ringtone.rs | sleeping_player | all; `#[ignore]` fixture | Subprocess fixture that sleeps thirty seconds |
| 11 | src/ringtone.rs | embedded_ringtone_is_nonempty_pcm16 | all | Bundled ringtone parses as non-empty PCM16 |
| 12 | src/ringtone.rs | wave_reader_rejects_truncated_and_non_pcm_audio | all | Truncated and float WAV data rejected |
| 13 | src/ringtone.rs | wave_reader_skips_padded_metadata | all | Padded metadata chunks skipped by the WAV reader |
| 14 | src/registry_model.rs | quoting_table | all | Command-line quoting for registry paths |
| 15 | src/registry_model.rs | autostart_value_exact | all | Run value name, data and startup-approved bytes |
| 16 | src/registry_model.rs | url_handler_values_exact | all | Exact call-link registry keys and values |
| 17 | src/registry_model.rs | scheme_owner_table | all | Which app owns each call-link scheme |
| 18 | src/dns.rs | filtering_and_formatting_table | all | DNS server filtering, deduplication and cap table |
| 19 | src/dns.rs | output_is_what_the_core_parser_accepts | all | DNS output satisfies the core parser constraints |
| 20 | src/dns.rs | non_windows_lets_the_core_discover | not Windows | Non-Windows systems return no DNS servers |
| 21 | src/wake.rs | jump_decision | all | Wall-clock jump threshold decision cases |
| 22 | src/wake.rs | start_and_stop_do_not_fire_without_a_jump | all | Clock monitor silent without a time jump |
| 23 | src/desktop_entry.rs | exec_quoting_table | all | Exec argument quoting and percent doubling |
| 24 | src/desktop_entry.rs | handler_entry_exact_text | all | Launcher and call-link handler exact text |
| 25 | src/desktop_entry.rs | autostart_entry_exact_text_and_state | all | Autostart entry text and active-state rules |
| 26 | src/desktop_entry.rs | mimeapps_editing | all | Default-application edits merged idempotently |
| 27 | src/desktop_entry.rs | control_characters_never_reach_the_file | all | Control characters kept out of generated files |
| 28 | src/linux_desktop.rs | installs_matching_launcher_and_icon_without_changing_mime_defaults | all | Launcher and icon install, foreign file refused |
| 29 | src/audio.rs | polls_only_while_active | all | Hardware polling runs only while armed |
| 30 | src/audio.rs | windows_microphone_decision_table | all (decision only) | Windows microphone deny decision table |
| 31 | src/audio.rs | nothing_to_probe_here | not Windows | Microphone probe not applicable off Windows |
| 32 | src/fsutil.rs | atomic_write_replaces_and_leaves_no_temp_file | all | Atomic write replaces file and leaves no temp |
| 33 | src/network/mod.rs | classifier_glue_table | all | Interface facts classified into path snapshots |
| 34 | src/network/mod.rs | polling_reports_baseline_then_changes_only | all | Path poller reports baseline then changes only |
| 35 | src/network/mod.rs | macos_coarse_probe_runs_and_reveals_no_address | macOS | macOS probe exposes hashed names, no addresses |
| 36 | src/notify/mod.rs | response_routing_table | all | Notification responses routed to actions |
| 37 | src/notify/mod.rs | gate_suppresses_incoming_while_focused_and_quiets_missed | all | Focus gate suppresses incoming banner |
| 38 | src/notify/mod.rs | custom_ringtone_disables_duplicate_notification_sound | all | Custom ringtone silences the banner sound |
| 39 | src/notify/mod.rs | worker_posts_and_removes_through_a_fake_backend | all | Worker posts and removes notifications in order |
| 40 | src/notify/mod.rs | unavailable_has_no_settings_row | all | Unavailable state gives no settings row |
| 41 | src/url_handler.rs | status_from_owners | all | Handler status derived from scheme owners |
| 42 | src/url_handler.rs | linux_registration_round_trip | linux | Linux handler registration and status round trip |
| 43 | src/tray/icons.rs | every_state_has_a_distinct_icon_with_transparent_corners | all | Tray glyphs distinct with transparent corners |
| 44 | src/tray/icons.rs | argb_is_rgba_reordered | all | ARGB conversion reorders channels correctly |
| 45 | src/network/linux.rs | proc_route_parsing | all | IPv4 default-route parsing from procfs text |
| 46 | src/network/linux.rs | ipv6_route_parsing | all | IPv6 default routes, reject routes ignored |
| 47 | src/network/linux.rs | interface_kinds | all | Interface kind and up-state from sysfs values |
| 48 | src/network/linux.rs | probe_reads_this_machine | linux | Sysfs probe finds the loopback interface |
| 49 | src/instance/mod.rs | round_trip | all | Instance message encodes and decodes |
| 50 | src/instance/mod.rs | encode_limits | all | Encoder caps link count and link length |
| 51 | src/instance/mod.rs | garbage_and_oversized_messages_are_rejected | all | Malformed and oversized messages rejected |
| 52 | src/instance/mod.rs | endpoints_are_keyed_by_identity | all | Dev and production endpoints differ |
| 53 | src/instance/mod.rs | linux_prefers_the_runtime_dir | linux | Runtime directory preferred when present |
| 54 | src/tray/mod.rs | menu_model_to_tray_entries | all | Menu model mapped to tray entries and tooltip |
| 55 | src/tray/mod.rs | menu_ids_to_commands | all | Tray menu ids mapped to commands |
| 56 | src/tray/ksni_backend.rs | underscores_are_shown_literally | Linux with `native-tray` | Underscores escaped in menu labels |
| 57 | tests/linux_dbus.rs | tray_registers_and_its_activate_and_status_work | Linux; no-op unless `DRINGG_DBUS_FAKES=full` | Tray registers with fake watcher and responds |
| 58 | tests/linux_dbus.rs | tray_without_a_watcher_reports_no_host | Linux; no-op unless `no-watcher` | Missing watcher reported as NoHost |
| 59 | tests/linux_dbus.rs | notifications_post_with_actions_route_answer_and_close | Linux; no-op unless `full` | Notification actions, close and routing via fake service |
| 60 | tests/linux_dbus.rs | notifications_unavailable_without_a_service | Linux; no-op unless `no-watcher` | No notification service means unavailable |
| 61 | src/instance/unix.rs | primary_then_forward_then_cleanup | Unix | Primary forwards launch, then removes socket |
| 62 | src/instance/unix.rs | drop_does_not_hang_when_the_socket_file_was_removed | Unix | Server drop returns when socket file already gone |
| 63 | src/instance/unix.rs | stale_socket_is_taken_over | Unix | Stale socket file replaced by a new primary |
| 64 | src/instance/unix.rs | regular_file_is_never_deleted | Unix | Regular file at socket path survives |
| 65 | src/instance/unix.rs | garbage_and_oversized_clients_are_ignored_and_the_server_keeps_working | Unix | Bad clients ignored; server keeps serving |
| 66 | tests/instance_processes.rs | child_second_launch | Unix; fixture, no-op unless env set | Second-launch child process; does nothing unless env set |
| 67 | tests/instance_processes.rs | second_process_forwards_its_links_and_a_later_one_takes_over | Unix | Second process forwards links across processes |

Per-OS note: on a plain `cargo test` the four `tests/linux_dbus.rs` tests and `child_second_launch` return without asserting; they only assert when the named environment is set. `sleeping_player` is ignored by default and runs only as the subprocess of two ringtone tests.

## 6. Open questions

1. Doc versus code, unsafe modules: `src/lib.rs:15` says `unsafe` appears only in `win`, `instance::windows`, `network::windows` and `wake`. `src/foreground.rs` and `src/ringtone.rs` also contain `unsafe` blocks (grep). The `lib.rs` list is incomplete.
2. Doc versus code, `HostOs::MacOsDev`: `src/lib.rs:43` says integrations with effects outside the process are not provided on this variant. The crate does compile and run the Unix instance socket, the coarse network probe, the clock-jump wake source and (type-checked only) the tray-icon backend on macOS (src/instance/unix.rs, src/network/mod.rs:103, 132, src/wake.rs, src/tray/tray_icon_backend.rs). Which of these actually run on the owner's Mac is a UI-level decision not read.
3. Doc versus code, URI parameters: `src/links.rs:8-9, 137` say URI parameters are dropped. The user-part `;` parameters are kept (PLAT-039). Decide whether the Go port should match the test (kept) or the doc (dropped).
4. Doc versus code, `from_environment`: `src/instance/mod.rs:165` documents the user name as `USERNAME`; the code also falls back to `USER` (PLAT-006).
5. Doc versus code, DNS filter: `src/dns.rs:5-7` lists the skipped addresses but omits IPv4 broadcast, which the code and test (`255.255.255.255`) also skip (PLAT-191).
6. Doc versus code, audio poll period: `src/audio.rs:5` says "every ~3 s". The period is a constructor argument (`src/audio.rs:40`); the value used by the UI was not read.
7. Doc versus README, platform module list: `README.md` line 26 lists the platform modules and omits `foreground`, `ringtone`, `linux_desktop` and `locale`, which exist in `src/lib.rs`.
8. Doc versus README, DNS: `README.md` line 25 says the engine's Windows DNS is a documented stub returning none. This crate's `src/dns.rs` and `src/network/windows.rs` implement adapter enumeration. The engine side (`dringg-app-engine`) was not read, so the discrepancy may be in the README rather than the code.
9. Doc versus README, test counts: `README.md` line 282 reports "platform 50 + 2 two-process + 4 D-Bus no-ops" for Linux and line 322 "platform 38" for Windows. This crate contains 67 `#[test]` functions in total, gated per OS (section 5). The README counts are from an earlier state and were not re-run here.
10. Doc claims not checked: every "RUN", "TYPE-CHECKED" and "UNVERIFIED" label in the module docs and README was not executed or re-checked by this inventory (nothing was run). In particular, the Windows instance, registry, network, wake, tray and foreground code is marked UNVERIFIED AT RUNTIME in the docs.
11. Linux autostart asymmetry: `state()` ignores `X-Dringg-AppId` (PLAT-070). A foreign file at the autostart path reads as Enabled, but disable refuses to remove it. The Go port must choose one rule.
12. Linux call-link registration overwrites the launcher without an owner check (PLAT-049), while `linux_desktop::install` refuses a foreign file (PLAT-206). Two code paths write the same file name with different rules.
13. Windows single instance: after 20 failed forward retries the second process exits silently and its call links are lost (PLAT-021). Unix returns Unavailable in the equivalent failure case and the app runs anyway (PLAT-013). The two platforms differ; the Go port must pick one behaviour.
14. Unused features: `Win32_Security` and `Win32_System_IO` are listed in `Cargo.toml` (windows-sys features) but no `use` was found in `src/`. Confirm whether they are needed transitively before dropping them in the Go equivalent (no Go equivalent is implied).
15. Unused helpers: `win::delete_tree` and `win::read_dword` have no callers anywhere in the workspace (grep). `win::read_binary` is used only by autostart (`src/autostart.rs:130`).
16. Windows registry writes: `url_handler_values` overwrites the per-user `sip`, `sips` and `tel` command keys unconditionally (PLAT-062). Any other app's per-user handler is replaced without a check; the user's UserChoice is not touched (PLAT-065). Confirm this is the intended product behaviour.
17. Windows autostart state: the Run value is considered Enabled whatever its data says (PLAT-078); a stale Run entry for a moved exe is not detected.
18. Windows microphone: a registry read failure is indistinguishable from "Allow" (PLAT-160). Decide whether the Go port should treat failures differently.
19. Windows ringtone error text is English and not localised (PLAT-134); the notice strings elsewhere are localised through core `Msg` keys.
20. Linux notifications: each shown notification costs one waiter thread until closed or signalled (PLAT-102), and re-posting an identifier leaks the earlier waiter (PLAT-104). Confirm whether the UI re-posts identifiers during a call.
21. Linux notifications: `authorization()` issues a D-Bus call on every call (PLAT-098). Callers' frequency was not read.
22. Linux tray: the title is fixed to `Dringg Phone` and does not use the identity (PLAT-117), while the menu ids and tooltip do. Decide whether the dev build should show a different title.
23. Windows and macOS tray: creation must happen on the UI thread (PLAT-129); this is not enforced in code and the UI call site was not read.
24. Atomic writes: `write_atomic` does not fsync before the rename (PLAT-204), and on Unix the mode is set after the write (PLAT-205). The core's contacts store is documented as flushed (README, core not read). Decide the durability requirement for the Go port.
25. Windows network change: the return codes of the two IP change registrations are ignored (PLAT-186). If registration fails the source reports only the baseline, silently.
26. Windows network: `adapters()` returns an empty list after four overflow attempts with no log (PLAT-182); an empty snapshot reads as no network to the core (core not read).
27. macOS coarse probe: `DefaultHasher` digests are not a stable format (PLAT-181). Names are only compared within one run, so this is harmless today but the Go port should not reproduce the hash.
28. Wake source: the Windows power callback returns 0 for every event (PLAT-195) and no logind signal is used on Linux (PLAT-200). A real suspend on Linux is therefore detected only by the clock jump, which the README marks unverified.
29. Instance socket directory: on Linux with no runtime dir, the data directory is created with default permissions (PLAT-009). The README says the runtime directory is 0700; this crate does not check or set it.
30. Instance endpoint on Windows: the user part of the pipe name is sanitised (PLAT-005), but the pipe itself is created with the default DACL (PLAT-024). The README claims local-only access; `PIPE_REJECT_REMOTE_CLIENTS` is set, the DACL is not restricted.
31. `control_characters_never_reach_the_file` (PLAT-052) asserts only that a raw newline does not survive for an identity built from `x\ny`; whether the core sanitises ids before this crate sees them was not read.
32. `dns::system_dns_servers` is called from more than one place in the workspace (`dringg-app-ui/src/os/mod.rs:135` (field `dns_at_start`), `:484`, and `dringg-app-engine/src/lib.rs:193` and `:209-210`). The call count and cost were not analysed (callers not fully read).
33. `linux_desktop::install` is called from `dringg-app-ui/src/os/mod.rs:108`; the gating (Linux only) was not read.
34. Tests that depend on the environment: `tests/instance_processes.rs` spawns the test binary as a child and depends on the socket path being writable; `ringtone` subprocess tests need `current_exe()`. Neither was run here.
35. `examples/linux_smoke.rs` prints "Linux only" and exits 0 on non-Linux hosts (`examples/linux_smoke.rs:69-72`); a CI that relies on its exit code would not detect a wrong host.
36. Versions and lock contents: `Cargo.lock` was not read. Exact resolved versions of `ksni`, `notify-rust`, `tray-icon`, `muda`, `zbus` and whether `notify-rust` uses the zbus backend are from the README only (d).
37. Callers outside this crate were grepped, not read: `dringg-app-core` (`platform/app_identity.rs`, `platform/*`, `presentation`, `intents`, `i18n`, `design`), `dringg-app-ui` (`src/os/mod.rs`, `src/main.rs`, `src/settings/audio.rs`, `tests/ui.rs`), `dringg-app-engine` (`src/lib.rs`). Behaviour attributed to them (for example AppIdentity derivation, `decide_presentation`, menu text, `dial::sanitise_paste`, the start flag parser) is marked as not read.
38. Documentation claims about Windows toast activation (no activation after exit, silent, no `incomingCall` scenario) come from `notify/mod.rs:9` and `WINDOWS-CHECKLIST.md` section 9 and are not implemented in this crate (PLAT-107).

## Handback summary (for the caller)

- File written: `apps/desktop-mygo/docs/parity-parts/platform.md`.
- Behaviour rows: 216 (PLAT-001 to PLAT-216).
- Rust test functions listed: 67 (of which 1 is `#[ignore]`).
- Files read in full: every file under `apps/desktop/crates/dringg-app-platform` (src, tests, examples, Cargo.toml), plus `WINDOWS-CHECKLIST.md` and `README.md`.
- Not read in full (grep or reference only): `dringg-app-core`, `dringg-app-ui`, `dringg-app-engine`, `Cargo.lock`, the sys-locale source, and the assets (only their existence and size were checked with `ls`).
