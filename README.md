<div align="center">

<img src="assets/icons/app-icon-256.png" width="96" alt="Dringg Phone icon">

# Dringg Phone

**A fast, native SIP softphone for macOS, Windows, iOS and Android.**

No browser engine, no account with us: bring your own SIP provider and call.

[Download](https://github.com/keytrap-x86/DringgPhone/releases/latest) ·
[Desktop app](apps/desktop-mygo) ·
[iOS](apps/ios) ·
[Android](apps/android) ·
[License](LICENSE)

<br>

<img src="docs/images/calls-dark.png" width="760" alt="Two calls in the desktop app: one on hold, one connected with SRTP">

</div>

## Why

Most softphones are either a web page in a wrapper or a decade-old native app. Dringg Phone is one small SIP engine
written in C++ on top of [PJSIP](https://www.pjsip.org), with a truly native app on each platform. The desktop app is a
single ~30 MB download that starts instantly and draws its own interface with no webview.

## Features

- **Calls that just work**: several calls at once, hold, mute, DTMF keypad, blind and attended transfer.
- **Encrypted**: SIP over TLS and SRTP media, with the security of each call shown on screen.
- **Several accounts**: register as many SIP accounts as you need and pick one per call.
- **History and contacts**: missed-call filter, search, CSV import and export, presence where the server provides it.
- **Fits the desktop**: incoming-call popup, menu bar or tray icon, start at login, `sip:` and `tel:` links, audio
  device selection.
- **Looks right**: light, dark and high-contrast themes; English and French.
- **Updates itself**: signed updates delivered from this repository's releases.
- **On your phone too**: incoming calls through CallKit and push on iOS, and through push on Android.

<div align="center">
<img src="docs/images/call-light.png" width="760" alt="An active call in the light theme">
</div>

## Download

Grab the latest build from the [releases page](https://github.com/keytrap-x86/DringgPhone/releases/latest).

| Platform | File | Notes |
| --- | --- | --- |
| macOS 14+, Apple Silicon | `dringgphone-mygo-<version>-macos-arm64-release.zip` | Signed and notarized. Unzip, move to Applications. |
| macOS 14+, Intel | `dringgphone-mygo-<version>-macos-x86_64-release.zip` | Signed and notarized. |
| Windows 10/11 x64 | `dringgphone-mygo-setup-<version>-amd64.exe` | Per-user installer, no administrator rights. Updates itself. |
| Windows 10/11 x64, portable | `dringgphone-<version>-windows-amd64.exe` | Single file, runs from anywhere. Does not update itself. |

The Windows files are not code-signed yet, so SmartScreen may ask for confirmation. The iOS (17+, iPhone) and Android
(8.0+) apps are built from source.

## Repository layout

| Path | What it is |
| --- | --- |
| [`apps/desktop-mygo`](apps/desktop-mygo) | The desktop app: Go with the [MyGo](https://mygo.run) native UI toolkit. macOS and Windows. |
| [`apps/ios`](apps/ios) | The iOS app (UIKit, CallKit). Uses the shared Swift package in [`apps/apple-shared`](apps/apple-shared). |
| [`apps/android`](apps/android) | The Android app (Kotlin, Jetpack Compose). |
| [`core`](core) | The SIP engine: C++ over PJSIP, exposed through a small C API. |
| [`bindings`](bindings) | Swift and Kotlin wrappers of the core, used by the mobile apps. |
| [`infrastructure`](infrastructure) | SIP test server and the push gateways behind mobile incoming calls. |
| [`docs`](docs) | Architecture notes and decision records. |

## Build from source

The desktop app needs Go, CMake, Ninja and a C++ toolchain (Xcode on macOS). From a fresh clone on an Apple Silicon Mac:

```sh
pnpm build:deps:apple            # OpenSSL, Opus and PJSIP, once
cd apps/desktop-mygo
make core                        # the SIP engine as a shared library
make check                       # build, vet, tests, cross-compile checks
```

Everything else is in each app's own README: [desktop](apps/desktop-mygo/README.md) (including packaging and
releases), [iOS](apps/ios/README.md), [Android](apps/android/README.md). `pnpm run` lists the root tasks, which only
wrap those builds.

## Contributing

Issues and pull requests are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) first.

## License

[GPL-3.0-or-later](LICENSE).
