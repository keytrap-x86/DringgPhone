# DringgKit (Swift binding)

Thin Swift 6 wrapper over the native core C ABI (`core/include/dringg/dringg.h`). No UI, no Keychain.

## Build
```
scripts/build-core-apple.sh          # -> build/apple/DringgCore.xcframework (macOS arm64)
cd bindings/swift
export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer   # if xcode-select points at CLT
swift build && swift test
DRINGG_IT_SERVER=127.0.0.1 DRINGG_IT_PASSWORD_1002=... swift test   # live Asterisk tests (echo call, two-call focus)
```
The script builds the core's own objects with `CMAKE_OSX_DEPLOYMENT_TARGET=14.0`; the package links
`Security` and `CoreFoundation` (system trust store) in addition to the audio frameworks.
Note: prebuilt PJSIP/OpenSSL/Opus are built for macOS 27, so the linker prints
"built for newer macOS" warnings when linking a test/app binary.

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
`Event.audioDevicesChanged` is a pattern-matchable static value delivered as `.unknown(type: 5)`
(not an enum case, to keep existing exhaustive `switch` statements compiling); `event.isAudioDevicesChanged` also works.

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
