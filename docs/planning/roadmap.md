# Roadmap

Ordering principle: prove the architecture with a **headless end-to-end vertical slice** (register →
place call → receive call → exchange RTP against a real Asterisk) before building any UI. Apps are
then built in the order their build environments are available to the project.

## Build-environment reality (assessed 2026-11-13, development host: macOS 27 arm64)

| Target | Can build here | Can test here | Gap |
|---|---|---|---|
| Core (macOS arm64) | yes | yes (unit, sanitizers, Asterisk in Docker) | — |
| macOS app | yes (Xcode 27.2 via `DEVELOPER_DIR`) | yes | `xcode-select` points at CLT; scripts set `DEVELOPER_DIR` |
| iOS app | yes (simulator) | simulator only | CallKit/PushKit/audio need a physical device + Apple developer account |
| Linux core + Qt app | via Docker (linux/arm64) | headless only | GUI/audio testing needs a Linux desktop or CI runner |
| Android | partial | emulator present | NDK not installed; JDK only inside Android Studio |
| Windows | **no** | **no** | needs a Windows machine or GitHub Actions `windows-latest`; .NET 10 SDK on macOS cannot build WinUI 3 |

Consequence: Windows is developed against CI only until a Windows environment is provided, and is
never reported as supported on the basis of CI compilation alone (principle 14).

## Phases

| Phase | Milestones | Outcome |
|---|---|---|
| 1. Foundation | M0, M1 | Docs, repo, PJSIP build, engine thread/event model, CI for core |
| 2. Vertical slice | M2 (minimal), M3 | `dringg-cli` registers, calls, receives calls, RTP verified vs Asterisk (UDP/TCP/TLS, SRTP) |
| 3. Core completeness | M2 (rest), M4 | Persistence, multi-account, transfer, conference, devices, network change, FreeSWITCH interop |
| 4. First GUI | M6 macOS | Design system proven on one native app; Swift binding shared with iOS |
| 5. Remaining desktops | M7 Linux, M5 Windows | Qt app (Docker/CI), WinUI app (CI + Windows host when available) |
| 6. Mobile | M9 iOS, M8 Android | CallKit / Telecom integration, lifecycle, documented push limitations |
| 7. Hardening | M10, M11 | Interop matrix, security review, fuzzing, performance, accessibility |
| 8. Release | M12 | Signed packages, reproducible CI releases, licence notices — publication needs owner approval |

Milestone numbering follows the brief; execution order is 0 → 1 → 2/3 → 4 → 6 → 7 → 5 → 9 → 8 → 10 → 11 → 12.
macOS precedes Windows only because it is the environment available for build *and* test.

## Decisions waiting on the project owner

See `risk-register.md` and ADR 0005/0007. None blocks phases 1–5.
