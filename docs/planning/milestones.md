# Milestones

Exit criteria are detailed in `../specifications/acceptance-criteria.md`. Task ids refer to `task-backlog.md`.

| M | Name | Depends on | Key tasks | Exit evidence |
|---|---|---|---|---|
| M0 | Architecture & dev environment | — | DOC-001..003, BUILD-001, INFRA-001, CI-001 | Docs present; PJSIP builds from pin; Asterisk container smoke test passes; CI green for core |
| M1 | Core foundation | M0 | CORE-001 | Engine create/destroy tests pass under ASan/UBSan/TSan |
| M2 | Registration & accounts | M1 | CORE-002, CORE-010..013, CORE-020..022 | Register/unregister/auth-failure vs Asterisk over UDP/TCP/TLS; accounts persisted without secrets |
| M3 | Basic audio calls | M2 (CORE-002) | CORE-003, TOOL-001, IT-001..004 | Outgoing + incoming call with bidirectional RTP vs Asterisk; hold, mute, DTMF; SRTP call |
| M4 | Advanced call management | M3 | CORE-030..039, IT-010..013, INFRA-002 | Transfer (blind/attended), multi-call, conference, device selection, network-change recovery; FreeSWITCH pass |
| M5 | Windows app | M4, BUILD-020, BIND-010 | WIN-* | Built and tested on Windows hardware/VM; not claimable from CI compile alone |
| M6 | macOS app | M3 (M4 for full UI), BIND-001 | MAC-* | App registers and calls vs Asterisk on this host; UI tests pass |
| M7 | Linux app | M4, BUILD-030, BIND-030 | LNX-* | Builds in container/CI; manual audio test on a Linux desktop |
| M8 | Android app | M4, BUILD-040, BIND-020 | AND-* | Emulator call vs Asterisk; Telecom integration on a device |
| M9 | iOS app | M6, BUILD-050 | IOS-* | Simulator registration/call; CallKit + audio on a physical device |
| M10 | Cross-platform integration & interop | M5–M9 | IOP-* | Interop matrix filled with evidence; app↔app calls across platforms |
| M11 | Security, performance, accessibility | M10 | SEC-*, PERF-*, A11Y-* | Independent security review closed; fuzzers run; budgets met or deviations documented |
| M12 | Packaging & release | M11 | REL-* | Signed, reproducible artifacts traceable to commits; owner approval to publish |

Current: **M0/M1 in progress**, vertical slice (M2-minimal + M3) next.
