# Parity gaps, divergences and open decisions (`apps/desktop-mygo`)

Companion to `docs/parity.md` (2026-11-26 audit, foreground-policy follow-up 2026-11-27). It is true as of the `docs/parity-status/*.tsv` files merged by `scripts/parity-merge.py`. `scripts/parity-merge.py --check-gaps` verifies that every row flagged `gap`, `n/a`, `todo`, `gap ⚠ proposed` or `ported ⚠ divergence` in the TSVs is named here and that every row ID named here exists.

Reading rules.
- `tested` means a Go test that cites the row ID passed on macOS arm64. Nothing was executed on Windows or Linux: their code is compiled only. The live SIP tests were never run by an agent (section F).
- Row states used in `parity.md`: `gap` is an accepted difference, `gap ⚠ proposed` is a difference nobody accepted yet, `ported ⚠ divergence` is Go code that differs from Rust and is not accepted yet.
- Section A lists what is decided. Section B lists what awaits the owner (every `gap ⚠ proposed` row). Section C lists every `ported ⚠ divergence` row. Section D lists the open owner decisions that are not rows. Section E lists the rows still `todo`. Section F lists what was never executed. Section G lists the earlier material that is still true (code-level deviations D1 to D11, extensions, inherited defects, `n/a` rows).
- The 12 design-token proposal markers and the engine queue proposal marker were reconciled with the existing A3/A8 decisions on 2026-11-26. CORE-639 is also an accepted design-system gap: retaining five call-state colours does not prove parity for all twenty tokens. Other proposals remain pending.

## A. Accepted gaps (decided)

| Ref | Row IDs | Decision and reason | Decided by | User-visible effect |
|---|---|---|---|---|
| A1 menu bar wording | UI-196 (and the General pane strings of the same family) | On macOS the texts say "menu bar" / « barre des menus » where the Rust app says "tray" / « zone de notification ». | owner | Different word on macOS only. |
| A2 tray icon | PLAT-113, PLAT-114, PLAT-115, PLAT-118 | The tray icon is the phone handset (macOS template image) or the app icon (Windows, Linux) with small state modifiers, rendered to PNG by Go, instead of the round state glyphs drawn as RGBA. MyGo takes one PNG per state (48 px on Linux) instead of 22, 32 and 48 px pixmaps. | owner (request) | Different tray icon look; the states stay distinguishable by the modifiers. |
| A3 blue dark-theme tokens | CORE-631..643 (design tokens), UI-227 | Dark-theme toggle, focus ring and selection use blue tokens (`#4272e6`, `#6e9bff`, selection `#2c4a8f`) that are not in the reference design. The Rust design-token values are not reproduced at all, because the UI is redone on another product's design system (`internal/tokens`, `internal/theme`). The 5 call-state colour tokens are kept (CORE-639). | owner (blue tokens); mission (no Rust token values) | Different colours, sizes and typography. The TSVs now record the accepted replacement, including the partial CORE-639 row. |
| A4 unsaved-changes guard | UI-173, UI-223 (tested) | Every way out of a form with changes (Escape, Cancel, navigation, window close) asks first; Rust had none. Improvement kept. | owner | An extra confirmation before changes are lost. |
| A5 Save disabled with the reason | UI-218, UI-221 (account form) | Save is disabled and the reason is shown, instead of showing the problems after a Save attempt. | owner | The user sees why Save is unavailable before pressing it. The same change for the contact form (UI-174) is pending: B5, D. |
| A6 history call-back account | UI-156 | Call back from History falls back to the first dialable account. The Rust CODE does this although its comment says it falls back to the default account. Kept as the Rust code, and flagged. | owner | Same as Rust in practice. |
| A7 no Answer/Decline buttons in notifications | PLAT-084, PLAT-085, PLAT-087, PLAT-099, PLAT-102, UI-055, UI-056 | MyGo v0.10.0 notifications cannot carry action buttons. A click opens the Calls destination. `Buttons()` still returns the Rust ids for a future native layer. | owner (accepted earlier) | A ringing call can only be answered inside the window, not from the notification. |
| A8 engine event queue | ENG-002, ENG-021, ENG-003 (accepted `gap`) | The engine event queue is bounded at 100,000 events; on overflow ONE overflow marker is queued and the UI resynchronises. Shutdown drains for at most 500 ms and joins the pump. A panicking sink is recovered and reported, the pump continues (Rust ends the thread). Rust uses an unbounded channel. | phase-0 decision, ADR 0016 (`docs/architecture/decisions/0016-desktop-mygo-core-binding.md`), recorded as D6 | No visible effect unless a consumer stalls for 100,000 events; then the UI resynchronises. |
| A9 framework limits (MyGo v0.10.0) | PLAT-100, PLAT-117, PLAT-120, PLAT-128 | No urgency, timeout or category on Linux notifications; no StatusNotifierItem NeedsAttention status; on Linux and macOS a left click on the tray icon opens the menu (macOS: not ShowWindow). | mission (framework) | Tray and notification behaviour differs on Linux and macOS as stated. |
| A10 extensions on macOS and Linux | PLAT-097, PLAT-144, PLAT-147 | macOS posts real notifications, rings through MyGo and raises or flashes the window; Linux and macOS raise or flash the window through MyGo (Rust: Windows only). | PDN-7 (`docs/ui-spec.md` section 13) as an extension; no row to change | More behaviour than Rust on macOS. |
| A11 window structure | UI-025, UI-032, UI-133, UI-191, UI-236, UI-241, UI-272 | One confirmation on every quit path while a call is live (PDN-1). No separate call window: calls are a destination of the main window (PDN-2). Settings is an in-app destination (PDN-5). Mod+2 shows Calls and opens no second window. | `docs/ui-spec.md` section 13 PDN-1, PDN-2, PDN-5 (accepted in the TSV notes) | Different window layout; Mod+Q asks while a call is live. |
| A12 language and platform rules | CORE-131, PLAT-163, PLAT-021, PLAT-049, PLAT-050 (control characters only), PLAT-062, PLAT-070, PLAT-071 | D4: an explicit `Localizer` replaces the process-global language and `with_language`. D7: foreign desktop files and foreign Windows scheme classes are never overwritten, read as ours or removed; a Windows primary that does not answer returns `ErrPrimaryUnresponsive` instead of Forwarded. | mission; code-level decisions D4 and D7 (section G) | A foreign autostart or call-link registration is left alone instead of overwritten. |
| A13 incoming-call foreground | UI-061 | A newly ringing call presents the main window once, creating or restoring it as needed and preserving current drafts. Repeated state publications do not reclaim focus; delayed effects recheck ringing and shutdown. This supersedes the flash-only PDN-4 recommendation. | explicit owner request, 2026-11-27 | Headless controller behavior is tested. Native OS foreground execution remains a plain `gap`, not verified by this decision. |

## B. Proposed gaps awaiting the owner

Every row below is `gap ⚠ proposed`. "Evidence" is the Go file and line from the TSV `impl` column; tests are named in `parity.md`.

### B1. Remaining design-system proposals

The CORE-631..643 replacement is accepted under A3 and is recorded as `gap`; it is no longer a proposal. The following layout choices remain pending.

| Rows | Rust | Go | Why | Recommendation | Evidence |
|---|---|---|---|---|---|
| UI-231 | +1 px body text per OS, dense and tight control rules. | A redesigned token set; no per-OS rule. | Same cause as A3. | Accept (same decision as A3; owner to confirm). | `internal/tokens/doc.go:1` |
| UI-248 | Tab order: dial field, backspace, keys, Call, tabs, Settings. | Focus order follows the redesigned screens (`docs/ui-spec.md` 7.2). | Redesign. | Accept. | `internal/kit/focus.go:12` |

### B2. Engine queue (resolved by A8)

ENG-003 now records the accepted phase-0 queue decision as `gap`. This reconciles the status marker with the existing decision; it does not accept any other proposal.

### B3. Command line, start-up and identity

| Rows | Rust | Go | Why | Recommendation | Evidence |
|---|---|---|---|---|---|
| UI-005 | Autopilot needs only `DRINGG_IT_SERVER` and the password. | Requires isolated `DRINGG_DATA_DIR` (exit 2 without it) and an inspector-enabled development build. `mygo_noinspector` fails explicitly. | Protects real data; native hook is absent from the framework's stripped builds. | Accept the development-tool restriction. | `internal/app/options.go`, `main.go`, ADR 0017 |
| UI-009 | `DRINGG_LANG` named in a doc comment, never read. | `DRINGG_LANG` is read as a second language source (also PLAT-215). | Convenience for tests and CI. | Accept. | `internal/app/core.go:205` |
| UI-012 | A call-link launch honours flags and keeps up to MAX_LINKS links. | A call-link launch honours no flag and keeps one link (same cause as PLAT-033, section C3). | Security: link text can be split into extra arguments on Windows (F9). | Accept. | `internal/app/options.go:124` |
| UI-013 | A primary that does not answer: continue without single instance. | The launch ends with exit 4 and a native message; a forwarded launch exits 0 as in Rust. | Two instances on one database are avoided. | Accept. | `internal/app/boot.go:99` |
| UI-014 | Order: language, preferences, engine options, then the window. | Phase 1 (identity, single instance, watchdog) before the toolkit runs; language, preferences, engine options in phase 2; the window opens after the saved appearance is read. | MyGo toolkit start-up model; documented DEVIATION in code. | Accept. | `internal/app/boot.go:84` |
| UI-018 | `DRINGG_APP_ID` override and production id; debug identity is the Rust dev id. | Default Dev is `org.dringg.phone.mygo.dev`; production `release` is pinned to `org.dringg.phone.mygo` and ignores `DRINGG_APP_ID`. Development override behavior remains separate. Native `org.dringg.phone` and Rust `org.dringg.phone.desktop` data stay protected; no automatic Dev/legacy import. | Explicit production-build request resolves a distinct MyGo namespace while preserving existing apps. | Production identity/profile are implemented and tested headless; no OS GUI/real-store/provider sign-off or other proposal acceptance. Row state/counts unchanged. | `internal/app/identity.go`, `internal/app/storage.go`, `mygo.release.json`; `.local/mygo-production-identity-validation.json` |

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
| UI-084 | A fixed master-notice row (min height `CONTROL_HEIGHT`, at most 32 px at 320/344). | The notice is a block of the status popover (a dialog below 360). | Redesign. | Accept. | `internal/ui/shell/popover.go:162` |
| UI-174 | Contact form: required-field problems are shown after Save. | Save is disabled with a reason while name or address is missing; book errors (duplicate) still show after Save (`TestDuplicateAddressIsTheBooksAnswer`). | Same change as A5. | Accept, pending the owner's confirmation (D). | `internal/ui/contacts/form.go:86` |
| UI-266 | `examples/call_preview.rs` (two fake calls, `--dark`, `--width`, `--height`). | No counterpart; replaced by the screenshot matrix (`docs/ui-spec.md` 12). Running it is forbidden to agents. | Needs the owner's screen. | Accept (owner decision requested). | `internal/ui/uitest/matrix_test.go:99` |

The continuation fixed UI-146 (consultation guard in both modes) and UI-150 (ended panel with reason/Cancel); their TSV states cite passing headless tests. UI-136 now exposes the Dialog role, focuses the destination, permits one panel and restores prior keyboard/opener focus; bounded fallbacks and incoming/reopen cases are tested in FR/EN compact/wide headless views. UI-085 and UI-179 now use the selected Dial account, with core and Contacts-widget regression tests; that defect is no longer a divergence. UI-085 now has the shared Dial/Contacts placing guard, localized callback refusal, retry and stale/reopen regressions; it is `tested`. UI-179 cites the existing Contacts navigation, refusal and retry tests as well as the selected-account tests. UI-017 now reports native factory failure and shuts down with exit 1; its deliberate diagnostic redaction is a divergence documented in C1. UI-273 now includes inline audio plus keypad/mute/hold lifecycle checks. The native widget autopilot is implemented (E), with its cleanup hardening recorded under UI-259 (C1). UI-272 is the accepted PDN-2 window-structure gap, with the incoming-panel replacement implemented.

## C. Divergences (`ported ⚠ divergence`)

26 rows. None is `tested`; each is pinned by a test that does not cite the row ID unless stated.

### C1. Hardening kept (safer than Rust, intentional, documented in the code)

| Rows | Rust | Go | Why | Recommendation | Evidence |
|---|---|---|---|---|---|
| UI-017 | Failure prints `[dringg] the main window could not be opened: <native detail>`, exit 1. | Same failure/exit path, but fixed diagnostic without the native detail. | Avoids disclosing private paths in a launch failure. | Accept the diagnostic redaction; native desktop failure remains unexecuted. | `internal/app/ui.go`, `TestMainWindowCreationFailureShutsDown` (cites UI-017); module-root `TestNativeWindowFailureIsTranslatedWithoutSwallowingBugs` |
| UI-259 | Success requires RTP both ways, ended call and UI account deletion. Failure fallback deletes all saved accounts. | Same success criteria through native widgets; failure fallback cleans only the run's tracked UUID/call. Existing live calls are refused; queued native calls keep their own-profile constraint. | Preserves pre-existing accounts/calls, including delayed startup restoration and late queued work. | Keep this data-preservation hardening; the difference awaits acceptance. | `internal/app/autopilot_ui.go`; `TestNativeAutopilotDrivesTheFiveMountedScreens` cites UI-259, with failure/queued-profile regressions in app tests |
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

### C3. Unexplained, to examine

I read the Go and Rust code for PLAT-033, PLAT-142 and PLAT-059. All three look intentional (each is documented in a Go code comment), but none is recorded as an accepted decision, so they stay here until the owner accepts them.

| Rows | Rust | Go | Finding | Recommendation | Evidence |
|---|---|---|---|---|---|
| PLAT-033 | `call_links_in(args, max)` returns every argument that looks like a link (scheme `sip`, `sips` or `tel` after trimming leading whitespace), up to `max`, flags skipped (`apps/desktop/crates/dringg-app-platform/src/links.rs`). | `CallLinksIn` goes through `ParseInvocation` and returns at most ONE link. With `--open-link` the link is the argument right after its first occurrence; otherwise the first link-looking argument that is not the value of a value flag. A link launch honours no flag, `--help` anywhere wins, `max` below 1 returns none. | Intentional. The code comment gives the security reason (F9: on Windows `%1` is substituted textually, so a link can inject arguments). That reason justifies "honour no flag"; the "one link only" part follows from the `--open-link` rule. Effect: a hand-typed command line with several links forwards only the first, while Rust forwards up to 8. The wire protocol still carries up to 8 links (`MaxLinks = 8`), so nothing else changed. Same cause as UI-012. | Accept. | `internal/platform/links/links.go:236` (`TestLinksArePickedFromArguments` pins Go, does not cite the ID) |
| PLAT-142 | `pcm()` requires RIFF/WAVE, fmt tag 1, 16 bits, channels at least 1, rate not 0, block align = channels x 2, data non-empty and a multiple of the block align; the RIFF size must not exceed the input (it truncates to it). | `ParsePCM16`, a pre-check of the bundled ringtone that mirrors MyGo's decoder. Looser: the block align is not checked; `WAVE_FORMAT_EXTENSIBLE` (0xFFFE with a PCM sub-format) is accepted; a data size of 0 or 0xFFFFFFFF (streamed file) runs to the end of the input; a trailing partial frame is dropped instead of rejected; the RIFF size field is ignored; the walk stops at the first data chunk, and data before fmt is rejected. Stricter: input over 16 MiB and an fmt chunk over 65536 bytes are rejected. | Intentional: the comment says the pre-check accepts a subset of what MyGo v0.10.0 decodes, so that an asset it passes is never rejected by MyGo. For the bundled PCM16 ringtone the outcome is the same, so there is no user-visible effect today. The looser rules only matter if the asset is replaced (see D, ringtone licence). | Accept; keep `TestWaveReaderRejectsTruncatedAndNonPcmAudio` and add a test on the bundled asset when it is replaced. | `internal/platform/ringtone/ringtone.go:194` |
| PLAT-059 | `register()` writes the 22 values of `url_handler_values` (6 ProgID and capabilities values, 3 URL associations, 1 RegisteredApplications, 12 scheme-class values) and stops at the first error. | 25 values: the same 22 plus one owner marker `X-Dringg-AppId` per scheme class (3). Also conditional: the 10 identity-derived values are always written; the 15 scheme-class values only by the production identity, per scheme, and only when the class key does not exist or is already ours (PLAT-062, accepted in A12). A development identity writes 10, never 25. Stops at the first error as Rust. | Intentional: the extra three values are the F10 owner markers (PLAT-064), and the conditional write is the accepted PLAT-062 rule. The count differs from Rust only through these two decisions. Not executed on Windows (in-memory registry only, `TestWindowsRegistrationAndStatus`). | Accept; run once on Windows before release. | `internal/platform/urlhandler/windows.go:76`, `internal/platform/urlhandler/winreg/model.go:134` |

### C4. Differences made explicit by the remaining-row test audit

The 196-row headless audit on 2026-11-26 identified the following pre-existing differences. They remain `ported ⚠ divergence`; tests of the Go behavior do not accept them or establish literal Rust parity. No product decision is inferred from a passing test.

| Rows | Remaining difference | Headless evidence / decision limit |
|---|---|---|
| UI-015 | Saved-appearance startup posts window creation separately before starting the engine; actual window creation is not guaranteed to precede engine creation. | Startup gates and Starting/failure presentation are tested; native timing is not verified. |
| UI-024 | Unpreventable session shutdown uses bounded synchronous engine-first cleanup instead of the Rust quit hook's realtime-first/background sequence. | Fake-resource ordering and normal quit guards tested; no actual OS logout. |
| UI-039 | Realtime publication uses callback invalidation instead of a 100 ms model polling task. | Snapshot publication and stop/withdraw lifetime tested. |
| UI-040 | Two FIFO worker lanes prioritize call actions; they do not provide Rust's single queue's global order. | Per-lane FIFO, off-UI blocking calls, callback dispatch and independence tested. |
| UI-044 | Backend callbacks use worker/UI-hook dispatch instead of one foreground `OsEvent` channel. | Concrete tray, notification, ringtone, network and wake callback effects tested. |
| UI-083 | Automatic selection is a button in the status popover, rather than the top-right ellipsis MenuItem. | The actual automatic action/selection is tested; menu structure remains unaccepted. |
| UI-087 | Incoming caller composition uses an avatar/banner and different account wording. | Guarded actions/focus remain tested; exact icon/heading/caption composition differs. |
| UI-100 | Plain media uses TriangleAlert instead of LockOpen. | SRTP/plain/before-media text and Status semantics tested; glyph difference remains. |
| UI-101, UI-115, UI-119 | Call actions use redesigned rows/overflow and Decline-first ordering; Toolbar/Group structure and prominent Answer styling differ. | Exact call targets, enabled states, row focus and actions tested; no layout/style acceptance. |
| UI-112 | Mute retains a stable toggle label/checked state; keypad uses a call-specific label. | Functional toggles tested; Rust's changing Mute/Unmute and Show keypad labels are not reproduced. |
| UI-113 | Audio notice placement and icons differ from the top-of-view Rust notice. | Notice lifetime/error behavior tested; placement/glyphs remain unaccepted. |
| UI-122, UI-124 | Transfer uses different icons and exposes detail through tooltip/access description rather than a visible detail line. | Progress/status/alert, dismissal, retry and ended-card retention tested; visible detail differs. |
| UI-134 | Copy uses `RemotePartyAddress` rather than Rust's original full remote URI. | Existing copy tests pin the Go value; merged-window structure is already covered by A11. No new copy decision. |
| UI-210 | Audio warning notices use Alert instead of Status; error composition is redesigned. | Notices/error/caption behavior tested; role/composition difference remains. |
| UI-224 | Account-form root is Group; the pinned MyGo public role API has no Form role. | Titles/placeholders tested; no invented role enum or implicit framework-gap acceptance. |
| UI-232 | New surfaces retain local bilingual strings rather than sourcing every string from the core catalogue. | Language switching and actual rendered strings tested; string ownership differs. |
| UI-234 | Display URI cap is 120 rather than 256; the full cross-surface error/history limits are not established. | Sanitization tests remain partial; exact limits are unaccepted. |
| UI-261 | Autopilot logs target names and omits all typed values; Rust logs nonsecret values and a password redaction suffix. | Real app logger/isolated secret-store boundary tested; no field value is logged. |
| UI-262 | Native target/frame readiness replaces the fixed 120 ms frame pause; each UI step also has a bounded cancellation deadline. | Logical engine/registration/media/RTP/end/delete/poll budgets tested; no real desktop/provider execution. |

All remaining ordinary ported rows and their precise unexecuted or unsatisfied obligations are listed in `parity-remaining.md`; partial adapter/model evidence is retained in the main table.

## D. Open owner decisions

| Ref | Question | State |
|---|---|---|
| D-1 Linux credential store | The Linux secret store is unavailable until a dependency is chosen: `github.com/godbus/dbus/v5`. Today `internal/core/store` has in-memory and file stores; the OS credential stores are not implemented on Linux (rows touching the secret store are tested against the seam: CORE-093, CORE-094, RT-016). | OPEN |
| D-2 Release-build identity | Resolved for MyGo production 0.1.0: `org.dringg.phone.mygo`, separate production profile/locales and release-pinned namespace; ignores app-id override, preserves Dev/legacy data and performs no automatic import. Fake/pure identity/storage/Boot/profile tests, race and release checks pass. Signed/notarized ARM64/Intel production archives and 14 non-release headless exact-core fixtures are recorded in `build/desktop-mygo/dist/production-0.1.0-20261127/RELEASE-REPORT.json`; no state/count promotion. Actual GUI/data/credential/provider execution remains unverified. | IDENTITY/PROFILE RESOLVED; runtime field checks remain |
| D-3 Ringtone licence | The licence of the ringtone asset is not settled (relates to PLAT-142: the asset may be replaced). | OPEN |
| D-4 Four inherited Rust defects | Kept as is, pinned by passing tests, recommended to fix: (a) storage mode stays Core after a failed account read (CORE-585); (b) the state and the engine change before the database write (CORE-420, CORE-581, CORE-582, CORE-418); (c) `restore_old` runs for a profile without an engine id (CORE-414); (d) the hosted-route refresh has no rollback (no row; `internal/core/intents/accounts.go:28-33`; not pinned: `TestRefreshAccountRouteIfIdle` covers an unknown profile and a successful re-add, not a failed re-add). | OPEN |
| D-5 Build-tree paths | 12 build-tree path strings inside the core library. | OPEN |
| D-6 Contact form Save | UI-174: Save disabled with the reason shown, as accepted for the account form (A5). | pending owner confirmation |
| D-7 UI proposals | Remaining proposals of section B (including UI-266 and PLAT-050 StartupWMClass). UI-061 policy is decided in A13, with native foreground execution still a field gate; the UI-146 defect is fixed and tested. | OPEN |
| D-8 Earlier product decisions | `docs/ui-spec.md` section 13: PDN-3 (incoming popup now implemented, headless tested), PDN-7 (macOS extensions) and PDN-6 and PDN-8 to PDN-14 remain recommendations. The explicit 2026-11-27 incoming-foreground request supersedes PDN-4's earlier recommendation, with OS execution still unverified. The earlier TSV acceptances for PDN-1, PDN-2 and PDN-5 are unchanged. | OPEN |

UI-085 and UI-136 are complete at the headless test level after the shared placing guard and transfer focus/Dialog continuation. Native desktop focus execution remains unverified (section F).

## E. Implementation completion

No row remains `todo`. UI-257, UI-258 and UI-260 now cite executed native-windowHost tests: the production five-screen mount, real app core/worker queues, native pointer/text dispatch and hidden-frame preparation over an OS drawing surface in memory, with a fake SIP engine. These tests execute the SDK production input dispatcher; OS desktop-window and provider execution remain unverified (F).

The native driver is described in `../../../docs/architecture/decisions/0017-native-mygo-autopilot.md`. It is opt-in, opens no listener, records no field values, verifies exact focus before typing, revokes stale targets and uses bounded canceled UI posts. UI-259 remains a deliberate cleanup divergence (C1); it is implemented, not a missing feature.

## F. Not executed

- Windows: nothing ran. The Windows code (single instance over named pipes, registry, notifications, tray, ringtone, DNS, trust bundle, network change) is compiled only. Rows whose notes say "compiled, not executed" stay `ported`.
- Linux: nothing ran. The desktop file, autostart, logind, notification bus, tray and the Linux credential store are compiled only or absent (D-1).
- Real-window behaviours: no screen was captured by an agent. Layout, focus order, drawing, the tray icon and notifications on a real desktop were not looked at; the owner checks them. Rows whose tests drive a view without a real window are tested at that level only.
- Live SIP tests: `internal/engine/livetest` skips without `DRINGG_IT_SERVER` and was never run by an agent. ENG-078 to ENG-083 stay `ported`; registration, calls and transfers against a real server are not verified.
- Ringtone playback: `TestSleepingPlayer` is skipped; playback is not verified.
- Attention rechecked on macOS arm64 on 2026-11-26: `GOCACHE="$PWD/.local/go-build" ./scripts/env.sh env DRINGG_REQUIRE_CORE=1 CGO_ENABLED=0 go test -count=3 ./internal/platform/attention` passed (1.093 s), including `TestRaiseSequence` and `TestUpdateDrivenByIncomingAttention`. This uses fake windows; real desktop focus/attention remains unverified.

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

### G7. Requested direct-SIP recovery extension (2026-11-26)

After the remaining-row audit, the user reported that disabling a direct `centrex.weaccess.pro` account on Android/phone or Go/MyGo PC left the other device unreachable; toggling the remaining PC account restored incoming calls. The local source now implements a negotiated per-account withdrawal epoch and a one-shot native registration refresh for the eligible remaining direct master. It covers an unchanged master as well as a changed master. This is new requested recovery behavior beyond the Rust reference, not acceptance of any earlier proposal.

RT-025 retains strict unknown-field validation and adds the explicitly known optional `direct_registration_epoch` integer. Legacy payloads remain valid; malformed epochs are rejected. The new field is returned only to clients negotiating `X-Dringg-Realtime-Direct-Recovery: 1`, so older strict clients retain their original response shape. Tests of that extension are listed in the TSV alongside the original wire tests. No original row is promoted by provider claims.

ADR 0018 (`../../../docs/architecture/decisions/0018-direct-sip-registration-recovery.md`) describes the source change, identity/route/authority/live-call guards and compatibility. Backend schema9, Go/MyGo and Android updates remain local, not deployed or device/provider verified. No successful live WeAccess recovery or packet-order observation is claimed. See the direct-recovery section of the repository test report for executed evidence.

### G8. Requested self-update extension (2026-11-30)

No row: the Rust/GPUI app has no updater. The owner asked for an auto updater built on MyGo's updater with the app's own
interface (no update window of the toolkit, no web view). Implemented: `internal/platform/selfupdate`, `updates.go`,
`internal/ui/settings/updates.go` (see "Updates" in `conventions.md`). State: implemented and headless-tested on macOS arm64
(`go test ./internal/platform/selfupdate` under `-race`, `TestUpdates*` in `internal/ui/settings` in English and French,
`TestFinishExitRelaunchesOnlyACleanRestart` and `TestRestartNeverEndsACallAndNeedsAnInstalledUpdate` in the root package);
Windows and Linux are compiled only.

Not done and not verified:
- The feed is configured (`mygo.release.json`: the owner's public key, GitHub releases of `keytrap-x86/DringgPhone`, public
  since 2026-11-30, plain `v<version>` tags), but no production build has been made with it: the released 0.1.0 packages
  never update. macOS 0.2.0 is published (`v0.2.0`). Windows: the release script now makes MyGo's per-user installer and
  signed update files, and only the installed copy updates (`installedCopy`); none of it has run on Windows yet.
- The production macOS pipeline now makes the update files from the delivered bundle (`packaging.md`, "Self-update
  releases": `cmd/updatefiles`, `scripts/update-files-macos-release.sh`, the feed and key added to the metadata proof). It was
  exercised only as a dry run with a throwaway key and ad hoc signing. No delta updates. Windows and Linux have no such step.
- No real check, download, signature verification, swap or relaunch was executed; `App.Relaunch` after the core's shutdown is
  read from the MyGo source, not observed.
- Not offered: prereleases, automatic installation, a badge outside Settings, rendered Markdown notes.
