# SIP test server (INFRA-001)

Containerized Asterisk 20 (Ubuntu 24.04 package, multi-arch amd64/arm64, PJSIP) for the
softphone integration tests. Works with a SIP client on the macOS host talking to
`127.0.0.1` through Docker Desktop port publishing, and on Linux/GitHub Actions.

## Start / stop
```
./up.sh        # generates certs if missing, builds, starts, waits until PJSIP is ready
./smoke-test.sh  # needs `sipp` on the host (brew install sipp); non-zero exit on failure
./down.sh
```
CLI: `docker compose exec asterisk asterisk -rvvv` (or `-rx "pjsip show endpoints"`).

## Accounts (digest auth, realm `asterisk`)
Passwords live in `test-accounts.env` (`EXT100x_PASSWORD`). **They are TEST-ONLY fixture
values, not secrets**, and are consumed by the container, `smoke-test.sh` and the tests.

| User | Media | Notes |
|------|-------|-------|
| 1001 | RTP, SDES-SRTP optional | up to 5 contacts |
| 1002 | RTP, SDES-SRTP optional | up to 5 contacts |
| 1003 | SDES-SRTP **required** | plain-RTP offers get 488 |

Codecs: opus, g722, ulaw, alaw. Opus is pass-through only (no transcoding), so an
opus-only caller can use Echo (600) but not Playback (601); offer g722/ulaw too.

## Extensions
| Ext | Behaviour |
|-----|-----------|
| 600 | Answer + Echo |
| 601 | Answer, Playback(demo-congrats), hang up |
| 602 | Answer, wait 1 s, server hangs up (BYE) |
| 603 | "Call me back": answer, hang up after ~1 s, 2 s later Asterisk calls the caller's registered contact (caller ID "Test Callback" 603); that call lands in Echo. Caller must be registered |
| 604 | 486 Busy Here |
| 605 | 180 Ringing for 30 s, never answers (CANCEL tests) |
| 606 | Answer, send DTMF `1234#` (RFC 4733) to the caller, then Echo |
| 1001-1003 | Dial the registered endpoint (30 s) |

## Ports (published on 127.0.0.1)
5060/udp, 5060/tcp, 5061/tcp (TLS 1.2), 10000-10099/udp (RTP, same range in `rtp.conf`).

TLS: `gen-certs.sh` creates a throwaway CA + server cert (SAN localhost, 127.0.0.1, ::1) in
the git-ignored `certs/`. Trust `certs/ca.crt` in the client (or disable verification).
Never commit keys.

## NAT handling
`external_signaling_address`/`external_media_address` and per-endpoint `media_address` are
`127.0.0.1` (override: `EXTERNAL_ADDRESS=... ./up.sh`), plus `rtp_symmetric`, `force_rport`,
`rewrite_contact`, `direct_media=no`. Registered contacts show the Docker gateway
(e.g. `172.19.0.1:port`); that is expected.

## Smoke test coverage
REGISTER 1001 (UDP and TCP) -> 200; wrong password -> 401/403; INVITE 600 answered (200),
ACK, BYE. It does **not** check media; RTP echo was checked separately by hand (UDP to the
published range echoed back), and the softphone core should verify media itself.

## Troubleshooting
- Port in use: stop local Asterisk/other SIP apps using 5060/5061.
- Registered but calls fail after the client restarts: contacts expire in <=60 s, or run
  `asterisk -rx "pjsip show contacts"`; `remove_existing=yes` keeps only the newest 5.
- No audio: confirm client sends RTP to the port in the 200 OK SDP (10000-10099) and uses
  127.0.0.1 as its own media address; `rtp set debug on` in the Asterisk CLI.
- TLS errors: delete `certs/` and rerun `./up.sh` (regenerates, rebuilds mount).
- Config changes: `./up.sh` re-renders `asterisk/*.conf` (image rebuild is automatic).
