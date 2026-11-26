# Parity gaps, divergences and open decisions (`apps/desktop-mygo`)

Companion to `docs/parity.md` (update of 2026-11-26). It is true as of the `docs/parity-status/*.tsv` files merged by `scripts/parity-merge.py`. `scripts/parity-merge.py --check-gaps` verifies that every row flagged `gap`, `n/a`, `todo`, `gap ⚠ proposed` or `ported ⚠ divergence` in the TSVs is named here and that every row ID named here exists.

Reading rules.
- `tested` means a Go test that cites the row ID passed on macOS arm64. Nothing was executed on Windows or Linux: their code is compiled only. The live SIP tests were never run by an agent (section F).
- Row states used in `parity.md`: `gap` is an accepted difference, `gap ⚠ proposed` is a difference nobody accepted yet, `ported ⚠ divergence` is Go code that differs from Rust and is not accepted yet.
- Section A lists what is decided. Section B lists what awaits the owner (every `gap ⚠ proposed` row). Section C lists every `ported ⚠ divergence` row. Section D lists the open owner decisions that are not rows. Section E lists the rows still `todo`. Section F lists what was never executed. Section G lists the earlier material that is still true (code-level deviations D1 to D11, extensions, inherited defects, `n/a` rows).
- Where a row is flagged `proposed` in its TSV but the owner or an ADR has already decided it (section A), the TSV flag is out of date; this document says so, and the TSV was not edited.

## A. Accepted gaps (decided)

| Ref | Row IDs | Decision and reason | Decided by | User-visible effect |
|---|---|---|---|---|
| A1 menu bar wording | UI-196 (and the General pane strings of the same family) | On macOS the texts say "menu bar" / « barre des menus » where the Rust app says "tray" / « zone de notification ». | owner | Different word on macOS only. |
| A2 tray icon | PLAT-113, PLAT-114, PLAT-115, PLAT-118 | The tray icon is the phone handset (macOS template image) or the app icon (Windows, Linux) with small state modifiers, rendered to PNG by Go, instead of the round state glyphs drawn as RGBA. MyGo takes one PNG per state (48 px on Linux) instead of 22, 32 and 48 px pixmaps. | owner (request) | Different tray icon look; the states stay distinguishable by the modifiers. |
| A3 blue dark-theme tokens | CORE-631..638, CORE-640..643 (design tokens), UI-227 | Dark-theme toggle, focus ring and selection use blue tokens (`#4272e6`, `#6e9bff`, selection `#2c4a8f`) that are not in the reference design. The Rust design-token values are not reproduced at all, because the UI is redone on another product's design system (`internal/tokens`, `internal/theme`). The 5 call-state colour tokens are kept (CORE-639). | owner (blue tokens); mission (no Rust token values) | Different colours, sizes and typography. The TSVs still flag CORE-631..638 and CORE-640..643 as proposed: out of date, see B1. |
| A4 unsaved-changes guard | UI-173, UI-223 (tested) | Every way out of a form with changes (Escape, Cancel, navigation, window close) asks first; Rust had none. Improvement kept. | owner | An extra confirmation before changes are lost. |
| A5 Save disabled with the reason | UI-218, UI-221 (account form) | Save is disabled and the reason is shown, instead of showing the problems after a Save attempt. | owner | The user sees why Save is unavailable before pressing it. The same change for the contact form (UI-174) is pending: B5, D. |
| A6 history call-back account | UI-156 | Call back from History falls back to the first dialable account. The Rust CODE does this although its comment says it falls back to the default account. Kept as the Rust code, and flagged. | owner | Same as Rust in practice. |
| A7 no Answer/Decline buttons in notifications | PLAT-084, PLAT-085, PLAT-087, PLAT-099, PLAT-102, UI-055, UI-056 | MyGo v0.10.0 notifications cannot carry action buttons. A click opens the Calls destination. `Buttons()` still returns the Rust ids for a future native layer. | owner (accepted earlier) | A ringing call can only be answered inside the window, not from the notification. |
| A8 engine event queue | ENG-002, ENG-021 (flagged `gap`), ENG-003 (flagged `proposed`) | The engine event queue is bounded at 100,000 events; on overflow ONE overflow marker is queued and the UI resynchronises. Shutdown drains for at most 500 ms and joins the pump. A panicking sink is recovered and reported, the pump continues (Rust ends the thread). Rust uses an unbounded channel. | phase-0 decision, ADR 0016 (`docs/architecture/decisions/0016-desktop-mygo-core-binding.md`), recorded as D6 | No visible effect unless a consumer stalls for 100,000 events; then the UI resynchronises. |
| A9 framework limits (MyGo v0.10.0) | PLAT-100, PLAT-117, PLAT-120, PLAT-128 | No urgency, timeout or category on Linux notifications; no StatusNotifierItem NeedsAttention status; on Linux and macOS a left click on the tray icon opens the menu (macOS: not ShowWindow). | mission (framework) | Tray and notification behaviour differs on Linux and macOS as stated. |
| A10 extensions on macOS and Linux | PLAT-097, PLAT-144, PLAT-147 | macOS posts real notifications, rings through MyGo and raises or flashes the window; Linux and macOS raise or flash the window through MyGo (Rust: Windows only). | PDN-7 (`docs/ui-spec.md` section 13) as an extension; no row to change | More behaviour than Rust on macOS. |
| A11 window structure | UI-025, UI-032, UI-133, UI-191, UI-236, UI-241 | One confirmation on every quit path while a call is live (PDN-1). No separate call window: calls are a destination of the main window (PDN-2). Settings is an in-app destination (PDN-5). Mod+2 shows Calls and opens no second window. | `docs/ui-spec.md` section 13 PDN-1, PDN-2, PDN-5 (accepted in the TSV notes) | Different window layout; Mod+Q asks while a call is live. |
| A12 language and platform rules | CORE-131, PLAT-163, PLAT-021, PLAT-049, PLAT-050 (control characters only), PLAT-062, PLAT-070, PLAT-071 | D4: an explicit `Localizer` replaces the process-global language and `with_language`. D7: foreign desktop files and foreign Windows scheme classes are never overwritten, read as ours or removed; a Windows primary that does not answer returns `ErrPrimaryUnresponsive` instead of Forwarded. | mission; code-level decisions D4 and D7 (section G) | A foreign autostart or call-link registration is left alone instead of overwritten. |

## B. Proposed gaps awaiting the owner

Every row below is `gap ⚠ proposed`. "Evidence" is the Go file and line from the TSV `impl` column; tests are named in `parity.md`.

### B1. Design system (decided by A3, TSV flag out of date)

| Rows | Rust | Go | Why | Recommendation | Evidence |
|---|---|---|---|---|---|
| CORE-631, CORE-632, CORE-633, CORE-634, CORE-635, CORE-636, CORE-637, CORE-638, CORE-640, CORE-641, CORE-642, CORE-643 | The GPUI `design` module values (colours, sizes, spacing, radii, type). | Not reproduced in `internal/core`; the UI uses `internal/tokens`. No test. | The UI is redone on another product's design system. | Accept (owner decision A3); update the TSV flag to `gap`. | none (no Go implementation; `internal/tokens/doc.go`) |
| CORE-639 | 20 design tokens including the call-state colours. | The 5 call-state colour tokens are kept (`present/design.go`, `TestStateColourTokens`, no row ID cited); the other 15 use `internal/tokens`. | Same. | Accept. The TSV marks this row `ported` with the proposal only in its note: make it `gap` or cite the row in the test. | `internal/core/present/design.go` |
| UI-231 | +1 px body text per OS, dense and tight control rules. | A redesigned token set; no per-OS rule. | Same cause as A3. | Accept (same decision as A3; owner to confirm). | `internal/tokens/doc.go:1` |
| UI-248 | Tab order: dial field, backspace, keys, Call, tabs, Settings. | Focus order follows the redesigned screens (`docs/ui-spec.md` 7.2). | Redesign. | Accept. | `internal/kit/focus.go:12` |

### B2. Engine queue (decided by A8, TSV flag out of date)

| Rows | Rust | Go | Why | Recommendation | Evidence |
|---|---|---|---|---|---|
| ENG-003 | Unbounded channel, no back-pressure. | Bounded channel with back-pressure into a growable queue capped at 100,000, then one overflow marker. Order is kept. | ADR 0016 (phase 0): losing events silently is not acceptable. | Accept (decided); update the TSV flag. | `internal/engine/pump.go:72` |

### B3. Command line, start-up and identity

| Rows | Rust | Go | Why | Recommendation | Evidence |
|---|---|---|---|---|---|
| UI-005 | Autopilot needs only `DRINGG_IT_SERVER` and the password. | Autopilot also requires `DRINGG_DATA_DIR` (exit 2 without it). | Protects the real data folder from a test run. | Accept. | `internal/app/options.go:196` |
| UI-009 | `DRINGG_LANG` named in a doc comment, never read. | `DRINGG_LANG` is read as a second language source (also PLAT-215). | Convenience for tests and CI. | Accept. | `internal/app/core.go:205` |
| UI-012 | A call-link launch honours flags and keeps up to MAX_LINKS links. | A call-link launch honours no flag and keeps one link (same cause as PLAT-033, section C3). | Security: link text can be split into extra arguments on Windows (F9). | Accept. | `internal/app/options.go:124` |
| UI-013 | A primary that does not answer: continue without single instance. | The launch ends with exit 4 and a native message; a forwarded launch exits 0 as in Rust. | Two instances on one database are avoided. | Accept. | `internal/app/boot.go:99` |
| UI-014 | Order: language, preferences, engine options, then the window. | Phase 1 (identity, single instance, watchdog) before the toolkit runs; language, preferences, engine options in phase 2; the window opens after the saved appearance is read. | MyGo toolkit start-up model; documented DEVIATION in code. | Accept. | `internal/app/boot.go:84` |
| UI-018 | `DRINGG_APP_ID` override and production id; debug identity is the Rust dev id. | Same override and production id; a debug build uses the MyGo dev id `org.dringg.phone.mygo.dev`, never the Rust dev id. | Protects the Rust app's development data. | Accept. | `internal/app/identity.go:15` |

### B4. Platform

| Rows | Rust | Go | Why | Recommendation | Evidence |
|---|---|---|---|---|---|
| PLAT-050 | Desktop entry `Exec=<exe> %u`, `StartupWMClass=<app id>`. (Control-character refusal is accepted, A12.) | `Exec=<exe> --open-link %u`; `StartupWMClass` is the executable base name. Pinned by `TestHandlerEntryExactText`. | `--open-link` follows F9 (C1). The class name follows what the Go window reports (PLAT-216 note). | Accept the Exec change. For StartupWMClass: check on Linux that it equals the window's class, otherwise the dock cannot group the window (not executed). | `internal/platform/desktopfile/entry.go:109` |
| PLAT-068 | macOS: `Unsupported`, nothing written. | macOS registers the call-link schemes through the MyGo host; refuses a development identity (`TestMacOSUsesTheHost`, `TestMacOSRefusesADevelopmentIdentity`). | PDN-7 extension. | Accept. | `internal/platform/urlhandler/macos.go:55` |
| PLAT-182 | Windows: adapters read through `GetAdaptersAddresses`. | The portable `RouteProbe` (UDP connect) plus `net.Interfaces`. Documented in the `route.go` header. | One code path for every OS. | Accept after a Windows run (nothing executed there). | `internal/platform/netstate/route.go:33` |
| PLAT-183 | Interface kind derived from the adapter type. | Not derived on Windows (`Primary` is `Other`). | Same. | Accept after a Windows run. | `internal/platform/netstate/route.go:122` |
| PLAT-184 | Default route and metric from adapter gateways and metrics. | From the kernel source address of the probe. | Same. | Accept after a Windows run. | `internal/platform/netstate/route.go:122` |
| PLAT-185 | SOCKADDR conversion. | `net.Interfaces`; no conversion. | Same. | Accept. | `internal/platform/netstate/route.go:33` |
| PLAT-186 | `NotifyIpInterfaceChange` callback. | MyGo nudges plus 5 s polling. | Framework. | Accept. | `internal/platform/netstate/mygo_trigger.go:7` |
| PLAT-187 | `CancelMibChangeNotify2` on stop. | The MyGo subscription is switched off on Stop (`TestConcurrentStartLeaksNothing`). | Framework. | Accept. | `internal/platform/netstate/mygo_trigger.go:7` |
| PLAT-188 | Other systems: a probe that always reports satisfied. | `RouteProbe` on other systems. | Portable code. | Accept. | `internal/platform/netstate/route.go:145` |
| PLAT-200 | Only the clock-jump detector. | `logind` PrepareForSleep through `gdbus` when the bus has logind; the detector remains the fallback. | Earlier wake detection on Linux. | Accept (extension). | `internal/platform/power/select.go:20` |
| PLAT-205 | Temp file written, then its mode set. | Temp file created with the final mode and synced (deliberate hardening in a code comment). | Hardening. | Accept. | `internal/platform/desktopfile/fsutil.go:87` |

### B5. Application and UI

| Rows | Rust | Go | Why | Recommendation | Evidence |
|---|---|---|---|---|---|
| UI-053, UI-267 | Notifier, ringtone and call-link handler only on Windows and Linux. | macOS gets notifications, ringtone and the call-link handler; Windows and Linux notifiers are MyGo ones without Answer/Decline (A7). | PDN-7 extension. | Accept. | `internal/app/system.go:97` |
| UI-061 | The call window is raised on an incoming call. | The main window is raised only when visible, flashed otherwise (PDN-4). The always-on-top incoming popup that PDN-3 puts in place of the call window is not built (E). | Planned redesign. | Fix: build the popup (otherwise a hidden window has only the tray and the notification to signal a call). | `internal/app/oswire.go:222` |
| UI-084 | A fixed master-notice row (min height `CONTROL_HEIGHT`, at most 32 px at 320/344). | The notice is a block of the status popover (a dialog below 360). | Redesign. | Accept. | `internal/ui/shell/popover.go:162` |
| UI-136 | Opening the transfer sheet focuses the destination field; the sheet replaces the content area. | Focuses the contact search; the panel sits under the card. | Redesign. | Accept. | `internal/ui/calls/transfer.go:44` |
| UI-146 | A blind submit is refused with FinishConsultationFirst while a consultation exists. | The card's Transfer action is disabled while a consultation exists, but the panel's blind confirm is not guarded (only supervised mode is, `transfer.go:179`). | Missing guard in the panel. | Fix: guard the blind confirm too, or prove the panel cannot be open then. | `internal/ui/vm/props.go:94` |
| UI-150 | The sheet stays with Transfer disabled and the reason "The call is no longer active." | The panel closes when its call ends; no reason, no Cancel. Probe: ending the call under an open panel removed the panel. | Simpler behaviour. | Accept. | `internal/ui/calls/calls.go:99` |
| UI-174 | Contact form: required-field problems are shown after Save. | Save is disabled with a reason while name or address is missing; book errors (duplicate) still show after Save (`TestDuplicateAddressIsTheBooksAnswer`). | Same change as A5. | Accept, pending the owner's confirmation (D). | `internal/ui/contacts/form.go:86` |
| UI-266 | `examples/call_preview.rs` (two fake calls, `--dark`, `--width`, `--height`). | No counterpart; replaced by the screenshot matrix (`docs/ui-spec.md` 12). Running it is forbidden to agents. | Needs the owner's screen. | Accept (owner decision requested). | `internal/ui/uitest/matrix_test.go:99` |

## C. Divergences (`ported ⚠ divergence`)

27 rows. None is `tested`; each is pinned by a test that does not cite the row ID unless stated.

### C1. Hardening kept (safer than Rust, intentional, documented in the code)

| Rows | Rust | Go | Why | Recommendation | Evidence |
|---|---|---|---|---|---|
| PLAT-009 | `create_dir_all` with default permissions. | The folder is created 0700 and its owner and mode are verified (F4, `TestEndpointDirectoryIsVerified`). | Another user cannot plant the endpoint folder. | Accept. | `internal/platform/instance/unix.go:65` |
| PLAT-014, PLAT-025 | One connection at a time. | Up to 8 concurrent connections (maxConns); 2 s I/O deadline kept (`TestSlowClientDoesNotBlockOthers`, `TestIdleClientsDoNotStarveALegitimateLaunch`). Windows: served concurrently up to a cap, compiled not executed. | A slow client cannot block a legitimate launch. | Accept. | `internal/platform/instance/unix.go:326`, `internal/platform/instance/windows.go:234` |
| PLAT-015, PLAT-029 | Message limit 8192 bytes. | `MaxMessage` is 12367 bytes, the largest legal message (F3, `TestMaxLegalMessageFits`). | Eight maximum-length links do not fit in 8192, so Rust refuses a legal message. | Accept. | `internal/platform/instance/server.go:40`, `internal/platform/instance/protocol.go:201` |
| PLAT-017, PLAT-020 | One forward attempt (Unix); 20 x 100 ms retries (Windows). | Retries bounded by total time (4 s, `forwardUntil`, `TestForwardUntil`, `TestPrimaryThatDoesNotAnswer`). | A primary that is starting is not mistaken for a dead one. | Accept. | `internal/platform/instance/unix.go:182`, `internal/platform/instance/server.go:139` |
| PLAT-023 | Windows client without timeout. | Bounded by min(ioTimeout, time left) with `CancelIoEx`. Compiled, not executed. | A hung primary cannot hang a launch. | Accept. | `internal/platform/instance/windows.go:156` |
| PLAT-060 | Registered command `"<exe>" "%1"`. | `"<exe>" --open-link "%1"` (F9); other ProgID values match (`TestURLHandlerValuesExact`). | The shell substitutes `%1` as text, so a link such as `sip:a" --flag x "` would add arguments. After `--open-link` everything is data. | Accept. | `internal/platform/urlhandler/winreg/model.go:134` |
| PLAT-064 | Owner decided by the command. | A class owner marker (`X-Dringg-AppId`) decides before command equality (F10); UserChoice precedence as Rust (`TestSchemeOwnerTable`). | A self-install at another path is still recognised as ours. | Accept. | `internal/platform/urlhandler/winreg/model.go:209` |
| PLAT-072 | An unreadable autostart file returns Ok. | An unreadable file (a folder at the path) is an error; missing file Ok and foreign file Err as Rust (`TestLinuxAutostartFileRoundTrip`). | Errors are not hidden. | Accept. | `internal/platform/autostart/autostart.go:135` |
| PLAT-105 | Notification Show errors ignored. | Errors reach `OnError` or the `DroppedErrors` counter (`TestShowErrorsAreNeverDropped`). Compiled, not executed on Linux. | Nothing fails silently. | Accept. | `internal/platform/notify/notify.go:461` |

### C2. Differences forced by the framework or by the port

| Rows | Rust | Go | Why | Recommendation | Evidence |
|---|---|---|---|---|---|
| PLAT-004 | Windows pipe `\\.\pipe\<id>.<user>.instance`. | The name carries `.s<session>` (F6f, one instance per Windows session); mutex `Local\<id>.instance` as Rust (`TestWindowsUserAndEnvironment`). Compiled, not executed. | Per-session single instance. | Accept. | `internal/platform/instance/endpoint.go:126` |
| PLAT-098 | Linux availability: ask the notification server (`get_server_information`). | A session-bus check (`mygo.NotificationsSupported`). Compiled, not executed. | MyGo owns the notifier. | Accept. | `internal/platform/notify/mygo_surface.go:19` |
| PLAT-125 | Tray icon size and id per Rust. | 36 px on macOS (32 on Windows); tray id `<app id>.tray`; menu on left click on macOS (A9). | Framework and owner request A2. | Accept. | `internal/platform/tray/tray.go:208` |
| PLAT-179 | macOS snapshot names `v4-<hash>` / `v6-<hash>`, all interfaces. | Interface names, default-route interfaces only; the probe is a UDP connect as in Rust. | Readable names. | Accept. | `internal/platform/netstate/route.go:33` |
| PLAT-197 | Clock-jump detector only. | macOS uses the MyGo resume hook, Linux uses logind when available; the detector (5 s, strictly more than 15 s) remains the fallback (`TestSelectSource`, `TestWallJumpIsStrictlyMoreThanTheThreshold`). | Earlier wake detection. | Accept. | `internal/platform/power/power.go:61` |
| PLAT-215 | Endpoint fallback without XDG cache. | Also reads `XDG_CACHE_HOME` and `HOME` for the endpoint fallback; `DRINGG_LANG` is read in `internal/app/options.go`. | Robustness on Linux. | Accept. | `internal/platform/instance/endpoint.go:182` |
| PLAT-216 | `StartupWMClass=<app id>`. | `Icon` is the app id, `StartupWMClass` is the executable base name (comment in `TestInstallsMatchingLauncherAndIconWithoutChangingMimeDefaults`). | See PLAT-050 (B4). | Verify on Linux. | `internal/platform/desktopfile/entry.go:109` |
| UI-007 | `--exit-after` logs the window visibility and the render count R. | Logs `--exit-after: window visible=V; quitting` without R; the quit is the normal quit. | No render counter in MyGo. | Accept. | `internal/app/core.go:403` |
| UI-022 | Logs "main window opened" and "first render". | Logs app id, language, data folder and a quit line; never those two. | Same. | Accept. | `internal/app/boot.go:100` |
| UI-258 | The autopilot clicks and types through the real UI. | The autopilot runs against the core API with no window; no headless UI autopilot exists (see E: UI-257, UI-260). | The widget probes are not built. | Accept the headless form; build the probes for the real-window run if the owner wants it. | `internal/app/autopilot.go:20` |

### C3. Unexplained, to examine

I read the Go and Rust code for PLAT-033, PLAT-142 and PLAT-059. All three look intentional (each is documented in a Go code comment), but none is recorded as an accepted decision, so they stay here until the owner accepts them.

| Rows | Rust | Go | Finding | Recommendation | Evidence |
|---|---|---|---|---|---|
| PLAT-033 | `call_links_in(args, max)` returns every argument that looks like a link (scheme `sip`, `sips` or `tel` after trimming leading whitespace), up to `max`, flags skipped (`apps/desktop/crates/dringg-app-platform/src/links.rs`). | `CallLinksIn` goes through `ParseInvocation` and returns at most ONE link. With `--open-link` the link is the argument right after its first occurrence; otherwise the first link-looking argument that is not the value of a value flag. A link launch honours no flag, `--help` anywhere wins, `max` below 1 returns none. | Intentional. The code comment gives the security reason (F9: on Windows `%1` is substituted textually, so a link can inject arguments). That reason justifies "honour no flag"; the "one link only" part follows from the `--open-link` rule. Effect: a hand-typed command line with several links forwards only the first, while Rust forwards up to 8. The wire protocol still carries up to 8 links (`MaxLinks = 8`), so nothing else changed. Same cause as UI-012. | Accept. | `internal/platform/links/links.go:236` (`TestLinksArePickedFromArguments` pins Go, does not cite the ID) |
| PLAT-142 | `pcm()` requires RIFF/WAVE, fmt tag 1, 16 bits, channels at least 1, rate not 0, block align = channels x 2, data non-empty and a multiple of the block align; the RIFF size must not exceed the input (it truncates to it). | `ParsePCM16`, a pre-check of the bundled ringtone that mirrors MyGo's decoder. Looser: the block align is not checked; `WAVE_FORMAT_EXTENSIBLE` (0xFFFE with a PCM sub-format) is accepted; a data size of 0 or 0xFFFFFFFF (streamed file) runs to the end of the input; a trailing partial frame is dropped instead of rejected; the RIFF size field is ignored; the walk stops at the first data chunk, and data before fmt is rejected. Stricter: input over 16 MiB and an fmt chunk over 65536 bytes are rejected. | Intentional: the comment says the pre-check accepts a subset of what MyGo v0.10.0 decodes, so that an asset it passes is never rejected by MyGo. For the bundled PCM16 ringtone the outcome is the same, so there is no user-visible effect today. The looser rules only matter if the asset is replaced (see D, ringtone licence). | Accept; keep `TestWaveReaderRejectsTruncatedAndNonPcmAudio` and add a test on the bundled asset when it is replaced. | `internal/platform/ringtone/ringtone.go:194` |
| PLAT-059 | `register()` writes the 22 values of `url_handler_values` (6 ProgID and capabilities values, 3 URL associations, 1 RegisteredApplications, 12 scheme-class values) and stops at the first error. | 25 values: the same 22 plus one owner marker `X-Dringg-AppId` per scheme class (3). Also conditional: the 10 identity-derived values are always written; the 15 scheme-class values only by the production identity, per scheme, and only when the class key does not exist or is already ours (PLAT-062, accepted in A12). A development identity writes 10, never 25. Stops at the first error as Rust. | Intentional: the extra three values are the F10 owner markers (PLAT-064), and the conditional write is the accepted PLAT-062 rule. The count differs from Rust only through these two decisions. Not executed on Windows (in-memory registry only, `TestWindowsRegistrationAndStatus`). | Accept; run once on Windows before release. | `internal/platform/urlhandler/windows.go:76`, `internal/platform/urlhandler/winreg/model.go:134` |
| UI-085, UI-179 | `call_destination` and the contact dial call on the Dial account selected by the user, with the registered default as fallback. | A contact call passes no account (`domain.None`), so `chosenProfile` picks the first dialable account and the account selected on Dial is ignored (`Snapshot.DialSelected` is published but never read by Contacts). A probe (Home selected on Dial, call from Contacts) went out on the first account. | Not documented anywhere as a decision: a functional defect, not a hardening. | Fix: pass the selected account (fall back to the registered default as Rust). | `internal/ui/contacts/contacts.go:467` |

## D. Open owner decisions

| Ref | Question | State |
|---|---|---|
| D-1 Linux credential store | The Linux secret store is unavailable until a dependency is chosen: `github.com/godbus/dbus/v5`. Today `internal/core/store` has in-memory and file stores; the OS credential stores are not implemented on Linux (rows touching the secret store are tested against the seam: CORE-093, CORE-094, RT-016). | OPEN |
| D-2 Release-build identity | A release build refuses to start until the production identity is decided. | OPEN |
| D-3 Ringtone licence | The licence of the ringtone asset is not settled (relates to PLAT-142: the asset may be replaced). | OPEN |
| D-4 Four inherited Rust defects | Kept as is, pinned by passing tests, recommended to fix: (a) storage mode stays Core after a failed account read (CORE-585); (b) the state and the engine change before the database write (CORE-420, CORE-581, CORE-582, CORE-418); (c) `restore_old` runs for a profile without an engine id (CORE-414); (d) the hosted-route refresh has no rollback (no row; `internal/core/intents/accounts.go:28-33`; not pinned: `TestRefreshAccountRouteIfIdle` covers an unknown profile and a successful re-add, not a failed re-add). | OPEN |
| D-5 Build-tree paths | 12 build-tree path strings inside the core library. | OPEN |
| D-6 Contact form Save | UI-174: Save disabled with the reason shown, as accepted for the account form (A5). | pending owner confirmation |
| D-7 UI proposals | The proposals of section B marked "owner decision requested" or "fix" (UI-061, UI-146, UI-266, PLAT-050 StartupWMClass). | OPEN |
| D-8 Earlier product decisions | `docs/ui-spec.md` section 13: PDN-3 (incoming popup), PDN-4 (raise rule), PDN-7 (macOS extensions) and PDN-6 and PDN-8 to PDN-14 are recommendations; only PDN-1, PDN-2 and PDN-5 are recorded as accepted in the TSV notes. | OPEN |

## E. Rows still `todo`

| Row | What is missing |
|---|---|
| UI-017 | nothing reports "the main window could not be opened" or exits 1 for it: the window is created in main.go newWindow with no error result (grep of internal/app, main.go, view.go, internal/ui/shell finds no such string); only a toolkit Run error is mapped (app.FinishRun, internal/app/ui.go:149) |
| UI-257 | widget probes (painted bounds of add-account, field-*, srtp-*, ...) are not built: autopilot.go says the UI probes "belong to the screens lot" |
| UI-260 | no click/type mechanism into the real widgets exists (see UI-258) |
| UI-272 | call window merged into Calls (PDN-2, accepted); the incoming popup window that takes over its ringing role (PDN-3) is not built, so a ringing call is only the in-window card, tray and notification |
| UI-273 | keypad, typed tones, mute, hold exist on the Calls surface; the inline audio pickers (microphone/speaker toggle) of the call window do not (Settings > Audio only) |

## F. Not executed

- Windows: nothing ran. The Windows code (single instance over named pipes, registry, notifications, tray, ringtone, DNS, trust bundle, network change) is compiled only. Rows whose notes say "compiled, not executed" stay `ported`.
- Linux: nothing ran. The desktop file, autostart, logind, notification bus, tray and the Linux credential store are compiled only or absent (D-1).
- Real-window behaviours: no screen was captured by an agent. Layout, focus order, drawing, the tray icon and notifications on a real desktop were not looked at; the owner checks them. Rows whose tests drive a view without a real window are tested at that level only.
- Live SIP tests: `internal/engine/livetest` skips without `DRINGG_IT_SERVER` and was never run by an agent. ENG-078 to ENG-083 stay `ported`; registration, calls and transfers against a real server are not verified.
- Ringtone playback: `TestSleepingPlayer` is skipped; playback is not verified.
- The attention package (PLAT-149, PLAT-151, PLAT-152, PLAT-162) shows `tested` in the current TSVs; the earlier failures of `TestRaiseSequence` and `TestUpdateDrivenByIncomingAttention` were not re-checked by this documentation update.

## G. Earlier material that is still true

### G1. Code-level deviations

| Ref | Row IDs | What differs | Why | Go code | Pinning test(s) |
|---|---|---|---|---|---|
| D1 app identity folders | none (related: UI-018, UI-021, PLAT-203) | Empty or dot-ending app ids can never alias another folder; stricter than Rust. | Protects user data from folder aliasing. | `internal/core/platform/app_identity.go` | `TestHostileIdsNeverAliasAnotherFolder`, `TestDevAndProductionNeverShareAFolder` |
| D2 contacts export protection | CORE-120, UI-185 | Export refuses a book reached through a symlinked directory, also on case-insensitive volumes and through `..` after a symlink; invalid UTF-8 is rejected in every field. | Protects against writing outside the chosen folder. | `internal/core/contacts/filestore.go` | `TestExportRefusesBookThroughSymlinkedDirectory` and related |
| D3 I/O error text | none | I/O error text carries no path and no `(os error N)`. | Avoids leaking file paths to the UI. | `internal/core/contacts/filestore.go` | `TestIOErrorsDoNotLeakThePath` |
| D4 process-global language | CORE-131, PLAT-163 | See A12. | | `internal/core/i18n/i18n.go`, `internal/i18n/` | `TestNewStoreUsesTheRealSeamsAndOneLocalizer` (`internal/core/wiring`) |
| D5 `intents.Store.Start` lock | CORE-552, CORE-553 | `Start` no longer holds the meta lock across engine calls: it reads both first and takes the lock only to assign. | Avoids a lock-order hazard with an engine that calls back. Same result. | `internal/core/intents/store.go:276-282` | `TestStartDoesNotHoldTheMetaLockDuringEngineCalls` |
| D6 engine adapter | ENG-002, ENG-021, ENG-003 | See A8. | | `internal/engine/pump.go`, `internal/engine/resync.go`, `internal/engine/core.go` | pump tests |
| D7 platform lot A | PLAT-021, PLAT-049, PLAT-050, PLAT-062, PLAT-070, PLAT-071 | See A12. | | `internal/platform/instance`, `desktopfile`, `urlhandler`, `autostart` | `TestForwardUntil`, `TestRegisterNeverOverwritesAForeignDesktopFile`, `TestWindowsSchemeClassesAreNeverTakenFromAnotherApp`, `TestLinuxForeignFileIsNeverReadAsOursOverwrittenOrRemoved` |
| D8 links decoding error text | none (PLAT-044 unchanged) | Error text differs for a signed hex escape (`%+A`); decoding still rejects it. | Message only. | `internal/platform/links/links.go:177` | none |
| D9 prefs file invalid UTF-8 | none | Invalid UTF-8 in the preference file reads as U+FFFD. | Keeps the file readable. | `internal/core/store/prefs_file.go:265` | `TestInvalidUTF8TextIsSanitisedSoTheFileStaysReadable` |
| D10 zero storage mode | CORE-584 | The zero value of the storage mode is SessionOnly; the Rust enum's first variant is Core. | Safer default: unknown state never writes to the database. | `internal/core/store/storage.go:30` | `TestZeroStorageModeIsSessionOnly` |
| D11 Unix socket path too long | none | A socket path that does not fit `sockaddr_un` (macOS limit 103 bytes) is handled by a fallback instead of failing. | macOS limit. | `internal/platform/instance/endpoint.go:75` | `TestSocketPathLengthLimits` |

### G2. Other framework limits

| Row IDs | What differs | Go code |
|---|---|---|
| PLAT-022 (not a gap) | The Windows foreground-lock workaround exists (`AllowSetForegroundWindow`, `internal/platform/instance/windows.go:86`), so PLAT-022 is not a gap. The window-raise side (PLAT-147) is in the attention package. | `internal/platform/instance/windows.go` |
| Ringtone output (no row changed) | Ringtone plays on the system default output only; the Rust app also followed the OS default device. | `internal/platform/ringtone/ringtone.go:2-3` |

### G3. Extensions on macOS (no row)

| Extension | Go code |
|---|---|
| Notifications, including macOS authorisation | `internal/platform/notify/` |
| Ringtone (embedded WAV on the default output) | `internal/platform/ringtone/` (`mygo_backend.go` compile-checked against the MyGo API) |
| Attention (raise or flash the window on an incoming call) | `internal/platform/attention/` |

### G4. Inherited defects pinned by passing tests

| Defect | Row | Pinning test (`internal/core/intents/extra_test.go`) |
|---|---|---|
| (a) storage mode stays Core after a failed account read | CORE-585 | `TestPinDefectAFailedAccountReadLeavesStorageModeCore` |
| (b) save: state and engine change before the database write | CORE-420 | `TestPinDefectBSaveAccountKeepsAccountLiveWhenTheDatabaseWriteFails` |
| (b) set enabled: the flag stays in state when the write fails | CORE-581 | `TestPinDefectBSetAccountEnabledKeepsNewFlagWhenTheDatabaseWriteFails` |
| (b) delete: secret, hint, engine and profile removed when the database delete fails | CORE-582 | `TestPinDefectBDeleteAccountHasRemovedEverythingElseWhenTheDatabaseDeleteFails` |
| (b) edit: engine and state keep the new settings when the write fails | CORE-418 | `TestPinDefectBEditKeepsNewSettingsLiveWhenTheDatabaseWriteFails` |
| `restore_old` runs for a profile without an engine id | CORE-414 | `TestPinRestoreOldRunsForAProfileThatWasNotInTheEngine` |
| hosted-route refresh has no rollback | none | not pinned (D-4) |

### G5. `n/a` rows (GPUI-specific or replaced)

Each `n/a` row says what replaces it. The state comes from the TSV; the text is the TSV note.

| Row | Replacement or reason |
|---|---|
| CORE-136 | policy statement of the Rust module docs (which texts are never translated); nothing to implement, Go keeps log lines, SIP tokens and ids out of the message table |
| CORE-280 | Rust module tree (17 pub mod, re-exports) has no Go counterpart; the Go package internal/core/present replaces it, and sanitising before display is asserted by the text rows |
| CORE-566 | Go sync.Mutex has no poisoning; nothing to ignore |
| CORE-619 | module doc only: no legacy JSON migration exists in Rust and none in Go |
| ENG-023 | Rust Drop-triggered shutdown has no Go equivalent; replaced by the explicit idempotent CoreEngine.Shutdown |
| ENG-071 | Rust cfg(windows) modules are replaced by Go file-name build constraints (trust_windows.go / trust_other.go); Windows compile-checked only |
| ENG-073 | Rust Weak<Store> is replaced by Sink.Event returning false when the consumer is gone |
| ENG-074 | Rust Arc/Send+Sync is replaced by a *CoreEngine documented as safe for concurrent use |
| RT-071 | Go http client construction cannot fail; a nil transport is refused by startChecked |
| RT-075 | test-only helper; Go equivalent isolatedClient in helpers_test.go |
| RT-076 | Rust test-only wrapper; Go tests call publishCurrentAt directly |
| RT-077 | Rust core fakes are replaced by the Go ports in internal/core (wiring.NewRig, engine.FakeEngine, GatewayEngine) |
| RT-079 | Rust use super::* lint note; no Go equivalent |
| PLAT-096 | ChannelNotifier is replaced by the Surface seam (MyGoSurface in production, FakeSurface in tests); toasts go through MyGo |
| PLAT-104 | MyGo replaces a notification by its id (TestPostReplaceRemoveOrdering); there are no waiter threads or handle map |
| PLAT-106 | the application name is owned by MyGo; no caller-supplied name |
| PLAT-107 | toast delivery lives in the UI layer of the Rust app; in Go MyGo owns it (parity-gaps.md section 5) |
| PLAT-112 | FakeTray is replaced by FakeSurface plus the Controller view diff (TestMenuRebuildOnlyWhenTheModelChanges) |
| PLAT-116 | ARGB IconPixmap bytes are replaced by PNG icons handed to MyGo |
| PLAT-121 | ksni watcher_offline callback; MyGo owns the StatusNotifierItem |
| PLAT-130 | MyGo supports the tray on Windows, macOS and Linux; no Unsupported branch exists |
| PLAT-132 | WinMM PlaySound is replaced by one MyGo audio player on every OS |
| PLAT-134 | no PlaySoundW; a failed start is reported through onError (TestStopIdempotentAndStartFailure) |
| PLAT-135 | external pw-play, paplay and aplay processes are replaced by the in-process MyGo player |
| PLAT-136 | no external player argv |
| PLAT-137 | no child process or writer thread; the Go equivalents (no overlap, stop during Start ends silent) are asserted by TestStopDuringSpawnKillsChildBeforeAudioIsWritten and TestStartStopStorm |
| PLAT-138 | no SIGKILL; Stop never blocks the caller (TestStopKillsPlayerWithoutWaitingForSupervisor) |
| PLAT-139 | no external player to skip |
| PLAT-140 | no stderr line; the failure is reported once to onError |
| PLAT-145 | no process::Run; there is no child process |
| PLAT-146 | HOST_OS enum is replaced by runtime.GOOS strings and an explicit goos in every platform constructor |
| PLAT-148 | the window is the MyGo window handle (Options.Window); no EnumWindows lookup by process id and title |
| PLAT-150 | no AttachThreadInput dance; MyGo Show focuses the window on every OS |
| PLAT-156 | Rust Drop calls stop; Go has no destructor, callers call Stop (TestRestartAndSelfDisarm) |
| PLAT-165 | win::wide and OwnedHandle are replaced by golang.org/x/sys/windows |
| PLAT-181 | no DefaultHasher digest; names are interface names |
| PLAT-195 | PowerRegisterSuspendResumeNotification is replaced by the MyGo resume hook (TestWakeEventDelivery) |
| PLAT-196 | the MyGo hook is unregistered by Stop (TestWakeEventDelivery); no boxed callback |
| PLAT-210 | the icon theme directory mtime is set with os.Chtimes on every OS (no FILE_WRITE_ATTRIBUTES) |
| PLAT-212 | absence row in the Rust crate; Go adds internal/platform/secrets as its own package (not a Rust row) |
| PLAT-213 | the stderr diagnostic belongs to the Linux external players; Go reports a failed start through onError |
| UI-041 | GPUI Arc<Mutex> models; replaced by lane jobs and immutable snapshots |
| UI-059 | GPUI system notification ops; replaced by the MyGo notifier (parity-gaps section 5) |
| UI-159 | GPUI per-row focus handles; replaced by the kit list's roving focus (one tab stop, arrows) |
| UI-227 | GPUI themes; replaced by tokens (internal/tokens) and internal/theme (parity-gaps section 5) |
| UI-233 | GPUI element ids; Go addresses controls by localised accessible name |
| UI-269 | GPUI never quits on its own when the last window closes; MyGo OnWindowAllClosed is a no-op and the core decides (main.go:143) |
| UI-277 | call window title used by the OS raise helper; the Go attention helper works on MyGo window handles (ui-spec 2.4) |

### G6. Other open items

- `TestQuitCannotBeDroppedWhenRefreshQueueIsFull` (`internal/realtime/client_test.go`) asserts the latch under a full queue but cites no row ID, so it is not evidence for RT-031. RT-031 and RT-005 carry the corrected texts in `docs/parity-parts/engine-realtime.md` and `parity.md`: RT-031 (`stop()` sets the latch and try-sends Stop, dropped when the 4-slot queue is full; the latch is checked at the loop top, before the held sync, before publishing and before the master post; the network steps at the head of a pass are not guarded, so a pass that starts after `stop()` still performs them; then the final empty sync runs) and RT-005 (only POST requests send `Accept: application/json`; the route lookup and the withdrawal use the client's default). The open-question text of RT-031 in the part file (line 380) still carries the old wording; it is outside the rows.
