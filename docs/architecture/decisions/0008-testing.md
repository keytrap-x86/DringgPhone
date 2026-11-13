# ADR 0008 — doctest for unit tests; real SIP servers in containers for integration
Status: accepted (2026-11-13)

**Decision.** Unit tests use doctest (single header, fetched by CMake at a pinned tag). Integration and interoperability tests drive the real core (through `tools/dringg-cli` or the C ABI directly) against Asterisk and FreeSWITCH containers defined in `infrastructure/sip-test-server`. SIPp is used for scripted negative scenarios. Mocked SIP is never counted as interoperability evidence. Sanitizer builds (ASan+UBSan, TSan) are CMake presets.
