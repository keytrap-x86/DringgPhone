# DringgKit (Swift binding)

Thin Swift 6 wrapper over the native core C ABI (`core/include/dringg/dringg.h`). No UI, no Keychain.

## Build
```
scripts/build-core-apple.sh          # -> build/apple/DringgCore.xcframework (macOS arm64)
cd bindings/swift
export DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer   # if xcode-select points at CLT
swift build && swift test
DRINGG_IT_SERVER=127.0.0.1 DRINGG_IT_PASSWORD_1002=... swift test   # live Asterisk test
```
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
- Never call the engine from the log handler, and do not capture the `Engine` strongly in it.
- `DringgError.message` is read on the failing thread right after the call.
- Enums carry `.unknown(Int32)` for values from a newer core; handle `default`.
