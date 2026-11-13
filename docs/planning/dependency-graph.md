# Dependency graph

```mermaid
graph TD
  BUILD001[BUILD-001 PJSIP host build] --> CORE001[CORE-001 engine foundation]
  CORE001 --> CORE002[CORE-002 accounts + registration]
  CORE002 --> CORE003[CORE-003 calls + media]
  CORE003 --> TOOL001[TOOL-001 dringg-cli]
  INFRA001[INFRA-001 Asterisk container] --> IT001
  TOOL001 --> IT001[IT-001 registration ITs]
  IT001 --> IT002[IT-002 call + RTP ITs]
  IT002 --> IT003[IT-003 TLS + SRTP ITs]
  IT002 --> IT004[IT-004 hold/mute/DTMF ITs]
  CORE001 --> CI001[CI-001 core CI]
  IT002 --> CI002[CI-002 integration CI]

  CORE002 --> CORE010[CORE-010 URI/dial-string validation]
  CORE002 --> CORE011[CORE-011 registration retry policy]
  CORE002 --> CORE012[CORE-012 account options: proxy, ICE, STUN/TURN]
  CORE001 --> CORE020[CORE-020 SQLite storage layer]
  CORE020 --> CORE021[CORE-021 account persistence]
  CORE020 --> CORE022[CORE-022 call history]
  CORE003 --> CORE022

  CORE003 --> CORE030[CORE-030 blind transfer]
  CORE030 --> CORE031[CORE-031 attended transfer]
  CORE003 --> CORE032[CORE-032 multi-call + call waiting policy]
  CORE032 --> CORE033[CORE-033 conference]
  CORE003 --> CORE034[CORE-034 audio devices + hot-plug]
  CORE034 --> CORE035[CORE-035 level meters + gain]
  CORE002 --> CORE036[CORE-036 network change recovery]
  CORE003 --> CORE037[CORE-037 codec priority API]
  INFRA001 --> INFRA002[INFRA-002 FreeSWITCH container]
  INFRA002 --> IT013[IT-013 FreeSWITCH interop]

  CORE003 --> BIND001[BIND-001 Swift package]
  BIND001 --> MAC[MAC-* macOS app]
  DOC002[DOC-002 design system] --> MAC
  MAC --> IOS[IOS-* iOS app]
  BUILD050[BUILD-050 PJSIP+OpenSSL iOS] --> IOS
  CORE003 --> BIND030[BIND-030 Qt wrapper] --> LNX[LNX-* Linux app]
  BUILD030[BUILD-030 Linux container build] --> LNX
  CORE003 --> BIND010[BIND-010 C# binding] --> WIN[WIN-* Windows app]
  BUILD020[BUILD-020 Windows PJSIP build in CI] --> WIN
  CORE003 --> BIND020[BIND-020 JNI + Kotlin] --> AND[AND-* Android app]
  BUILD040[BUILD-040 PJSIP+OpenSSL Android NDK] --> AND

  MAC & IOS & LNX & WIN & AND --> M10[M10 interop]
  M10 --> M11[M11 hardening] --> M12[M12 release]
```

## Parallel lanes (no shared files)

| Lane | Paths | Can run alongside |
|---|---|---|
| Core | `core/**`, root CMake | everything except other core tasks touching the same source file |
| Infra | `infrastructure/**` | all |
| Integration tests | `tests/**`, `tools/**` | all (after their core deps) |
| Per-platform build scripts | `scripts/build-pjsip-<platform>.sh`, `third_party/**` | all |
| Each binding | `bindings/<lang>/**` | all |
| Each app | `apps/<platform>/**` | all |
| CI | `.github/**` | all |
| Docs | `docs/**` (one file per task) | all |

Core tasks are serialised when they touch `call_manager.*` or `account_manager.*`; each new feature
adds its own translation unit where practical to keep core work parallelisable.
