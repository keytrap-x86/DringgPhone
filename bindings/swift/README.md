# DringgKit (Swift binding)

Thin Swift 6 wrapper over the native core C ABI (`core/include/dringg/dringg.h`). No UI, no Keychain.

## Build
```
scripts/build-core-apple.sh          # -> build/apple/DringgCore.xcframework (macos-arm64_x86_64, ios-arm64, ios-arm64-simulator)
cd bindings/swift
export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer   # if xcode-select points at CLT
swift build && swift test
DRINGG_IT_SERVER=127.0.0.1 DRINGG_IT_PASSWORD_1002=... swift test   # live Asterisk tests (echo call, two-call focus)
```
The core stores saved accounts and call history with SQLite, so the package links the system
`libsqlite3` (`.linkedLibrary("sqlite3")`; the xcframework leaves `sqlite3_*` undefined). Apps that
link `DringgKit` through SwiftPM get it automatically; Xcode projects that link `libDringgCore.a`
directly must add `-lsqlite3`.
The script builds the core, and (via `scripts/build-deps-apple.sh` + `scripts/build-pjsip-apple.sh`, run
automatically) the pinned OpenSSL, Opus and PJSIP, for macOS 14.0 (arm64 and x86_64, merged with `lipo` into one
universal macOS library so the app also runs on Intel Macs) and iOS 16.0 (device and simulator), so
linking produces no "built for newer macOS" warnings. `DRINGG_APPLE_DEPS=homebrew scripts/build-core-apple.sh
macos-arm64` is the fallback that uses the host PJSIP build and Homebrew's OpenSSL/Opus (it brings the
warnings back). The package links `Security`/`CoreFoundation`/`AudioToolbox` everywhere, the macOS audio
frameworks on macOS and CoreAudio/AVFoundation/CFNetwork/UIKit on iOS (found by linking, mirroring PJSIP's own iOS build).

### iOS
```
export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer
scripts/build-core-apple.sh                      # all three slices
cd bindings/swift
xcrun simctl boot "iPhone 17 Pro"                # headless; no need to open Simulator.app
xcodebuild test -scheme DringgKit -destination 'platform=iOS Simulator,name=iPhone 17 Pro,OS=26.5'
# live tests (the simulator shares the host network, so 127.0.0.1 reaches a local Asterisk);
# xcodebuild only forwards variables with the TEST_RUNNER_ prefix:
TEST_RUNNER_DRINGG_IT_SERVER=127.0.0.1 TEST_RUNNER_DRINGG_IT_PASSWORD_1002=... xcodebuild test ...same flags...
xcrun simctl shutdown "iPhone 17 Pro"
```
`pnpm test:swift:ios` runs the same (it maps `DRINGG_IT_SERVER`/`DRINGG_IT_PASSWORD_1002` itself; override the
destination with `DRINGG_IOS_DESTINATION`). Add `OS=` to the destination if the simulator's runtime is not
the newest installed one (`OS:latest` otherwise matches nothing). Tests use the null audio device; real audio
routes, CallKit and push need a physical iPhone. `testSystemTrustModeStartsWithTLSOnThisMac` is skipped on iOS
(the core cannot export the system trust store there yet, CORE-040: use `tlsTrustMode = .fileOnly`).

## Usage
```swift
import DringgKit
var cfg = EngineConfiguration(); cfg.nullAudio = false
let engine = try Engine(configuration: cfg) { level, msg in print(msg) }  // log: core thread
var acc = AccountConfiguration(username: "1002", domain: "pbx.example:5060")
acc.password = secret
let id = try engine.addAccount(acc)
Task { @MainActor in
  for await event in engine.events {            // single consumer
    if case .registration(_, let state, _, _) = event { print(state) }
  }
}
let call = try engine.makeCall(account: id, to: "600")
try engine.hangUp(call)
engine.shutdown()
```

## TLS trust and DNS
- `tlsTrustMode = .system` (default): OS trust store (macOS Keychain trust settings; Linux CA bundle)
  plus `tlsCAFile` as extra anchors. `.fileOnly`: only `tlsCAFile` (required, else `.invalidArgument`).
- iOS (and Android/Windows): the system store is not implemented in the core yet, so use
  `.fileOnly` with a bundled CA file, and pass the active network's resolvers in `dnsServers`
  (IP literals, optional port, max 4). On macOS leave `dnsServers` empty; the core reads
  `/etc/resolv.conf` and re-reads it on `handleNetworkChange()`. Explicit lists are kept as-is.
- `tlsInsecureSkipVerify` disables verification for every TLS connection: debugging only.
- Invalid `dnsServers` entries make `Engine.init` throw `.invalidArgument` (message names `dns_servers`).

## Audio devices
```swift
let devices = try engine.audioDevices()            // [AudioDevice], ids valid until the next change
try engine.setAudioDevices(capture: .device(devices[1].id), playback: .systemDefault)
let sel = try engine.selectedAudioDevices()
try engine.refreshAudioDevices()                   // call from the OS device-change notification
```
The core cannot detect hot-plug: apps must call `refreshAudioDevices()` themselves (e.g. from a
CoreAudio listener). The core then emits `Event.audioDevicesChanged` only if something changed;
re-read the list and do not reuse old ids. A selected device that vanished falls back to the system default.
With `nullAudio` the list and selection work but no sound device is opened.
`Event.audioDevicesChanged` is an enum case. `Event` may gain cases as the core grows, so consumers
with exhaustive `switch` statements must update when the binding does (or handle `default`).

## Audio state and the iOS audio session
```swift
var cfg = EngineConfiguration()
cfg.audioSessionMode = .appControlled        // iOS: the app (CallKit) decides when audio may start
let engine = try Engine(configuration: cfg)
// CXProvider delegate:  didActivate   -> try engine.setAudioSessionActive(true)
//                       didDeactivate -> try engine.setAudioSessionActive(false)
// events: .audioState(state: .opening/.open/.failed/.closed/.waitingForSession, reason: String?)
```
iOS rule: create the engine with `.appControlled`, call `setAudioSessionActive(true)` only from CallKit's
`provider(_:didActivate:)` and `false` from `provider(_:didDeactivate:)`; never in `.automatic` mode, where
it throws `.invalidState`. Until the session is active a call that needs audio reports `.waitingForSession`
(not a failure) and runs without local audio. `.automatic` (default) opens the device as soon as a call needs
it. `Event.audioState` is never sent with `nullAudio`, and `setAudioSessionActive` then succeeds without
effect. Older cores without the field decode to `.none`. Full sequence: docs/architecture/mobile-lifecycle.md.

## Call transfer
```swift
try engine.transfer(call, to: "602")     // blind transfer (RFC 3515 REFER)
// events: .callTransfer(accountID:callID:state:sipStatus:reason:)
//   .requested -> .accepted -> .progress* -> .succeeded | .failed
```
There is no automatic hold: call `setHold(true, for:)` first if the peer should not hear the hand-over.
On `.succeeded` the core ends our leg (`.callState(... .ended ...)` follows once). On `.failed` the call
is unchanged (still active) and the transfer may be retried; `.failed` with `sipStatus` 0 means no final
status arrived (90 s) or the call ended first. Incoming transfer requests (REFER, Replaces) are always
declined. `transfer` throws `.notFound` (unknown call), `.invalidState` (not active / transfer already
running), `.invalidArgument` (bad destination; nothing is sent).

## Persistence: saved accounts and call history
Set `EngineConfiguration.databasePath` to enable a SQLite database of NON-secret data; `nil` (default)
disables persistence and every method below throws `.invalidState`. A corrupt file or a newer schema makes
`Engine.init` throw `.storage` (the file is not modified). **iOS apps must pass a path inside their app
container** (e.g. Application Support); the directory must exist. Use a path only one process opens.
```swift
var cfg = EngineConfiguration(); cfg.databasePath = dir.appendingPathComponent("dringg.sqlite").path
let uuid = try engine.saveAccount(SavedAccount(displayName: "Work", username: "1002", domain: "pbx.example:5060"))
for saved in try engine.savedAccounts() {            // ordered by sortOrder, then creation time
    var live = AccountConfiguration(username: saved.username, domain: saved.domain)
    live.password = keychainPassword(for: saved)    // passwords are never stored by the core
    live.uuid = saved.uuid                           // labels the call history rows
    _ = try engine.addAccount(live)
}
try engine.deleteSavedAccount(uuid)
let page = try engine.history(offset: 0, limit: 50)  // newest first; re-read on .historyChanged
try engine.deleteHistoryEntry(id: page[0].id); try engine.clearHistory()
```
- Saved accounts never create, change or remove a live account; there is no password field.
- `saveAccount` validates like `addAccount`. The core's fixed-size fields are enforced by the binding:
  display name / username / auth username up to 127 UTF-8 bytes, domain / outbound proxy up to 255; longer
  values (or values with NUL) throw `.invalidArgument` instead of being truncated. At most 64 accounts (`.limit`).
- The core records one history row when every call ends. `missed` is inferred: an unanswered incoming call
  ending with 480/486/600/603 counts as declined, anything else as missed. At most 5000 rows are kept.
- `Event.historyChanged` fires on recording, delete, clear and pruning.

## ABI rule for maintainers: `struct_size` on events
The core may append fields to `dg_event` (`transfer_state` was the first) and always passes its own,
complete struct. This binding can run against a core whose struct is smaller, so it never copies
`event.pointee` as a whole. All event reads go through `eventField(_:_:fallback:)` in `Engine.swift`, which
returns the field only if `struct_size >= offset(of: field) + size(of: field)` and the fallback otherwise.
When a field is appended to `dg_event`: read it ONLY through `eventField` with a sensible "absent" fallback
(and add a test in `EventDecodingTests` that feeds `decodeEvent` a raw event with the old `struct_size`).
The same applies to every other struct whose size the caller sets (`dg_*_get` honour the caller's `struct_size`).

## Multiple calls and audio focus
- At most `Engine.maxCalls` (4) live calls; beyond that `makeCall` throws `.limit` and incoming calls get 486.
- Only one call is focused (connected to the sound device). Focus moves by `answer`, `setHold(false, ...)`,
  and a placed call when its media starts or it is answered. Dialling or a ringing waiting call never takes it.
- Other ACTIVE calls are held automatically (`.callMedia(... .localHold ...)`). A failed automatic hold leaves
  the call `.active` but silent. Ending the focused call resumes nothing: the app picks the next call.
- Mute is per call; DTMF goes to the call by id.
- Events for a new call/account id may arrive before `makeCall`/`addAccount` returns.

## Rules for app authors
- One `Engine` per process; a second throws `DringgError` with `.alreadyExists`.
- Call `shutdown()` when done. It is idempotent and blocks until core threads stop (about 1 s),
  so do not call it on the main thread of a UI that must stay responsive.
- Dropping the last reference without `shutdown()` destroys the engine on a background thread;
  a new `Engine` may throw `.alreadyExists` for a moment afterwards.
- Methods are callable from any thread; each blocks briefly on the core engine thread.
  After `shutdown()` they throw `.invalidState`.
- `events` buffers without limit and has one consumer; events are delivered in order and may
  arrive before `addAccount`/`makeCall` returns. It finishes after `shutdown()`.
- Never call the engine from the log handler (any `dg_*` call there fails with `.invalidState`), and do not capture the `Engine` strongly in it.
- `DringgError.message` is read on the failing thread right after the call.
- Enums carry `.unknown(Int32)` for values from a newer core; handle `default`.

## Contact availability
Rebuild `build/apple/DringgCore.xcframework` with `scripts/build-core-apple.sh` before compiling this binding: both its
header and binary must provide `dg_presence_subscribe` / `dg_presence_unsubscribe` and the appended presence event fields.
`try engine.subscribePresence(account: accountID, to: "600")` returns a `PresenceID`; stop it with
`try engine.unsubscribePresence(id)`. At most `Engine.maxPresenceSubscriptions` (64) are active. The account's existing
authentication and routes are used. `Event.presence(PresenceUpdate)` provides the subscription ID, account, completed URI,
state, SIP response code and reason. Events can arrive before subscribe returns. IDs are never reused within the engine;
ignore events from removed IDs.

`PresenceState` is `.unknown`, `.available`, `.busy`, `.away`, `.offline`, `.ringing`, `.inCall`, or `.unrecognized(Int32)` for a newer core's value.
Only remote presence notifications establish availability. Unsupported or terminated subscriptions become Unknown;
Offline specifically means the remote contact announced a closed presence. Status depends on the server and sharing
permissions. It must not be inferred from the subscribing account's registration. `PresenceTests` covers raw decoding,
unknown values, and the `struct_size` boundary for the new fields; Apple compilation/tests still require macOS/Xcode.

## Push gateway (PUSH-002)
`AccountConfiguration.push` (`PushParameters`, `.apnsVoIP(teamID:bundleID:deviceToken:)` builds the APNs VoIP form) maps
to `dg_account_config.push_provider/push_param/push_prid`: RFC 8599 parameters in the REGISTER Contact, validated by the core
(`.invalidArgument` otherwise). `Event.callState` has a trailing `pushToken: UUID?` (default nil, so existing constructions
compile): the gateway's `X-Dringg-Call-Token` of an incoming INVITE, read only when the event's `struct_size` covers
`dg_event.push_token` (nil from an older core). Pattern matches of `.callState` gain one more element.
