# Parity gaps, extensions and open items (`apps/desktop-mygo`)

Companion to `docs/parity.md` (update of 2026-11-25). Every row whose State is `gap` or `n/a` is listed here, and every
documented difference from the Rust app is recorded here, with the row IDs, what differs, why, the Go file, and the Go
test that pins it (if any). `tested` means a Go test passed on macOS arm64. No row has been executed on Windows or Linux.

Evidence rule used for `tested` in this update: a Go test counts only when it cites the row ID in its own comment and the
package passed. Rust-name matches (`// Rust:` comment) were not accepted on their own, because a spot check found
them loosely related to their rows. Every such row is `ported`, with the Rust-name match written in its Go test cell.
Six inherited-defect pins (section 4) are `tested` on the owner's instruction; their pin tests carry no row ID.

## 1. Deliberate deviations from the Rust app

| Ref | Row IDs | What differs | Why | Go code | Pinning test(s) |
|---|---|---|---|---|---|
| D1 app identity folders | none (no Rust row isolates the rule; related: UI-018, UI-021, PLAT-203) | Empty or dot-ending app ids can never alias another folder; stricter than Rust. | Protects user data from folder aliasing. | `internal/core/platform/app_identity.go` (header note) | `TestHostileIdsNeverAliasAnotherFolder` (`internal/core/platform`), `TestDevAndProductionNeverShareAFolder` (`internal/core/store`) |
| D2 contacts export protection | CORE-120 (format, unchanged), UI-185 (export UI, unchanged) | Export refuses a book reached through a symlinked directory, also on case-insensitive volumes and through `..` after a symlink; invalid UTF-8 is rejected in every field. | Protects against writing outside the chosen folder. | `internal/core/contacts/filestore.go` | `TestExportRefusesBookThroughSymlinkedDirectory`, `TestExportResolvesDotDotAfterSymlinkPhysically` (`filestore_paths_test.go`), `TestInvalidUTF8IsRejectedInEveryField` (`hardening_test.go`). The case-insensitive volume case is not separately named in a test; not verified. |
| D3 I/O error text | none (no Rust row states the path-bearing text) | I/O error text carries no path and no `(os error N)`. | Avoids leaking file paths to the UI. | `internal/core/contacts/filestore.go` | `TestIOErrorsDoNotLeakThePath` (`internal/core/contacts/filestore_paths_test.go`) |
| D4 process-global language | CORE-131, PLAT-163 (`gap`) | The process-global language is replaced by an explicit `Localizer`; a thread-local override (`with_language`) does not exist. | Framework-neutral explicit value; no hidden global state. | `internal/core/i18n/i18n.go`, `internal/i18n/` | `TestNewStoreUsesTheRealSeamsAndOneLocalizer` (`internal/core/wiring`). PLAT-163 has no pinning test. |
| D5 `intents.Store.Start` lock | CORE-552, CORE-553 (behaviour unchanged, `tested` or `ported` as in parity.md) | `Start` no longer holds the meta lock across engine calls: it reads both first and takes the lock only to assign. | Avoids a lock-order hazard with an engine that calls back. Result is the same. | `internal/core/intents/store.go:276-282` | `TestStartDoesNotHoldTheMetaLockDuringEngineCalls` (`internal/core/intents/fallback_test.go`) |
| D6 engine adapter | ENG-002, ENG-021 (`gap`) | Explicit resync signal on event-queue overflow (no Rust equivalent); bounded 500 ms drain at shutdown; sink panic recovered and reported, the pump continues. | Losing events silently is not acceptable; a stuck sink must not block shutdown. | `internal/engine/pump.go`, `internal/engine/resync.go`, `internal/engine/core.go`; `internal/dgcore` for the drain | `TestOverflowMarkerBecomesAnInOrderResyncNotAnEvent`, `TestSinkPanicIsRecoveredReportedAndThePumpContinues` (`internal/engine/pump_test.go`), `TestCoreShutdownDrainDeliversTheFinalRegistrationEventToASlowSink` (`internal/engine`), `TestDestroyWithDrainIsBoundedByTheDeadlineForAStuckConsumer` (`internal/dgcore/drain_test.go`) |
| D7 platform lot A (Linux desktop files, Windows instance and schemes) | PLAT-021, PLAT-049, PLAT-050, PLAT-062, PLAT-070, PLAT-071 (`gap`) | See the per-ID entries in section 2 (framework) and below. Lot A items: autostart state ignores foreign files and enable/disable refuse them (PLAT-070, PLAT-071); call-link registration refuses a foreign desktop file (PLAT-049); Windows instance forward returns an error after 20 retries (PLAT-021); Windows scheme classes are written only by the production identity (PLAT-062); desktop entry text rejects control characters (PLAT-050, found in code, not in the brief). | Rust overwrote or trusted foreign files; Rust's `state()` read a foreign file as Enabled. | `internal/platform/autostart/autostart.go:119`, `internal/platform/desktopfile/handler.go:104`, `internal/platform/desktopfile/entry.go:111`, `internal/platform/instance/windows.go:53`, `internal/platform/instance/protocol.go:209`, `internal/platform/urlhandler/windows.go:44` | `TestLinuxForeignFileIsNeverReadAsOursOverwrittenOrRemoved` (`autostart_test.go`), `TestRegisterNeverOverwritesAForeignDesktopFile` (`desktopfile_test.go`), `TestWindowsSchemeClassesAreNeverTakenFromAnotherApp` (`urlhandler_test.go`), `TestForwardWithRetry` (`instance_test.go`; cites PLAT-020, not PLAT-021). The brief's "refuses an unreadable mimeapps.list" part was not checked in this pass. |
| D8 links decoding error text | none (error text only; PLAT-044 unchanged) | Error text differs for a signed hex escape (`%+A`); decoding still rejects it. | Message only. | `internal/platform/links/links.go:177` | none |
| D9 prefs file invalid UTF-8 | none (no Rust row) | Invalid UTF-8 in the preference file reads as U+FFFD. | Keeps the file readable. | `internal/core/store/prefs_file.go:265` | `TestInvalidUTF8TextIsSanitisedSoTheFileStaysReadable` (`internal/core/store/prefs_file_test.go`) |
| D10 zero storage mode | CORE-584 (behaviour unchanged) | The zero value of the storage mode is SessionOnly; the Rust enum's first variant is Core. | Safer default: unknown state never writes to the database. | `internal/core/store/storage.go:30` | `TestZeroStorageModeIsSessionOnly` (`internal/core/store/storage_test.go`) |
| D11 Unix socket path too long | none (new) | A socket path that does not fit `sockaddr_un` is handled by a fallback instead of failing. | macOS limit of 103 bytes. | `internal/platform/instance/endpoint.go:75` | `TestSocketPathLengthLimits` (`internal/platform/instance`) |

## 2. Framework limits (MyGo v0.10.0)

The package headers name these limits. Each row is `gap` where the limit makes the Go behaviour differ from the row.

| Row IDs | What differs | Go code | Pinning test |
|---|---|---|---|
| PLAT-084, PLAT-085, PLAT-087, PLAT-099 | No Answer or Decline notification buttons on any OS. A click maps to Open only. `Buttons` still returns the Rust ids for a future native layer. | `internal/platform/notify/notify.go` (header lines 5-8) | none |
| PLAT-100 | No urgency, timeout or category on Linux. | `internal/platform/notify/notify.go` (header lines 3-4) | none |
| PLAT-102 | Notification action routing on Linux is not available; the body click is the only action (ActionOpen). | `internal/platform/notify/notify.go` | none |
| PLAT-117 | No StatusNotifierItem "NeedsAttention" status for an incoming call on Linux. | `internal/platform/tray/tray.go` (header, line 33) | none |
| PLAT-120 | Linux: a left click opens the menu (no OnClick-to-Show mapping). | `internal/platform/tray/tray.go` (header, lines 12-25) | none |
| PLAT-128 | macOS: a left click opens the menu, not ShowWindow (the option to keep the menu unset is not implemented). Windows is unchanged. | `internal/platform/tray/tray.go:28-31` | none |
| PLAT-022 (not a gap) | The brief lists "no Windows foreground-lock workaround" as a limit. The code calls `AllowSetForegroundWindow` (`internal/platform/instance/windows.go:86`), so PLAT-022 is `ported`, not `gap`. The window-raise side (PLAT-147) is in the attention package, whose tests fail. | `internal/platform/instance/windows.go` | none |
| Ringtone output (no row changed) | The brief lists "ringtone only on the default output". `internal/platform/ringtone/ringtone.go` says the Rust app also followed the OS default device. No row was changed. | `internal/platform/ringtone/ringtone.go:2-3` | `TestEmbeddedRingtoneIsNonemptyPcm16` (passing); the playback test `TestSleepingPlayer` is skipped |

## 3. Extensions on macOS

No row exists for these. They are recorded here with the Go package and the test state (the rules for rows do not apply).

| Extension | Go code | Test state (macOS arm64) |
|---|---|---|
| Notifications, including macOS authorisation (Prime notification, state machine) | `internal/platform/notify/` (`notify.go`, `mygo_surface.go`) | `tested`: `TestCustomRingtoneDisablesDuplicateNotificationSound`, `TestGatedRingtoneFlagCanChange`, and the other notify tests passed |
| Ringtone (embedded WAV on the default output) | `internal/platform/ringtone/` (`mygo_backend.go` compile-checked only against the MyGo API) | `ported`: `TestEmbeddedRingtoneIsNonemptyPcm16` passed; `TestSleepingPlayer` skipped, so playback is not verified |
| Attention (raise or flash the window on an incoming call) | `internal/platform/attention/` (`attention.go`, `mygo_window.go`) | `ported`: `TestRaiseSequence` and `TestUpdateDrivenByIncomingAttention` FAIL; not verified |

## 4. Inherited behaviours awaiting an owner decision

These reproduce defects of the Rust app on purpose. Each is pinned by a test that passes on macOS arm64.

| Defect | Row | Pinning test (`internal/core/intents/extra_test.go` unless noted) | Note |
|---|---|---|---|
| (a) storage mode stays Core after a failed account read | CORE-585 (`tested`) | `TestPinDefectAFailedAccountReadLeavesStorageModeCore` | Source: `storage.go` (suspected defect a, Rust). |
| (b) save: state and engine change before the database write | CORE-420 (`tested`) | `TestPinDefectBSaveAccountKeepsAccountLiveWhenTheDatabaseWriteFails` | Source: `accounts.go:236`. |
| (b) set enabled: flag stays in state when the database write fails | CORE-581 (`tested`) | `TestPinDefectBSetAccountEnabledKeepsNewFlagWhenTheDatabaseWriteFails` | Source: `accounts.go:334`. |
| (b) delete: secret, hint, engine and profile are removed when the database delete fails | CORE-582 (`tested`) | `TestPinDefectBDeleteAccountHasRemovedEverythingElseWhenTheDatabaseDeleteFails` | Source: `accounts.go:376`. |
| (b) edit: engine and state keep the new settings when the database write fails | CORE-418 (`tested`) | `TestPinDefectBEditKeepsNewSettingsLiveWhenTheDatabaseWriteFails` | |
| `restore_old` runs for a profile without an engine id | CORE-414 (`tested`) | `TestPinRestoreOldRunsForAProfileThatWasNotInTheEngine` | Closest row; the pin is the edit path, not the rollback message. |
| hosted-route refresh has no rollback | none | NOT pinned. `TestRefreshAccountRouteIfIdle` covers an unknown profile and a successful re-add, not a failed re-add. | `internal/core/intents/accounts.go:28-33` documents the missing rollback. Needs an owner decision and a pin test before it is recorded as `tested`. |

## 5. Not applicable (GPUI-specific)

| Row | Why it does not exist in Go | What replaces it |
|---|---|---|
| UI-159 | Tab stops by GPUI focus handle. | Kit focus traversal (`internal/kit/focus.go`); the screen order is `todo`. |
| UI-227 | GPUI themes installed before the first window. | Design tokens: `internal/tokens` and `internal/theme`. |
| UI-059 | GPUI system notification operations on the UI thread. | `internal/platform/notify` (MyGo notifier). |
| UI-269 | GPUI never quits on its own when the last window closes. | Nothing needed: the Go app quits only through its own quit flow. |
| PLAT-107 | Toast delivery via GPUI `show_system_notification` and GPUI's AUMID. | `internal/platform/notify`. The AUMID behaviour of the Go notifier was not verified. |

## 6. Open items

- OS credential stores are not implemented (`internal/core/store` has the in-memory and file stores only).
- App wiring and all screens are not implemented; every UI row is `todo` except the five not-applicable rows.
- Windows and Linux have never been executed. Code compiles, nothing runs; `tested` means macOS arm64 only.
- `internal/platform/attention`: `TestRaiseSequence` and `TestUpdateDrivenByIncomingAttention` FAIL. Its rows are `ported`.
- `internal/engine/livetest` skips without `DRINGG_IT_SERVER` (not set). Live behaviours (ENG-078 and related) are not verified.
- `TestSleepingPlayer` (ringtone) skips; playback is not verified.
- RT-031: the coordinator's correction is applied in `parity.md`. `docs/parity-parts/engine-realtime.md` still carries the old text at the RT-031 row and in its open questions (outside this update's write scope). The generator would restore the old text.
- `TestQuitCannotBeDroppedWhenRefreshQueueIsFull` (`internal/realtime/client_test.go`) asserts the latch under a full queue, but cites no row ID, so it is not counted as evidence for RT-031.
- PLAT-003 (`TestLinuxPrefersTheRuntimeDir` contradicts the row's "always data dir") and ENG-020 are `ported`, not `tested`.
- The evidence rule above demoted 410 rows from `tested` to `ported` (Rust-name matches only). Re-deriving evidence per row needs human or agent review of each test.
- The hosted-route rollback defect (section 4) has no pin test.
