# dringg-cli

Headless harness over the public C ABI (`dringg.h` only). One command per stdin line
(whitespace-separated tokens), one JSON object per stdout line. Logs go to stderr only.

    dringg-cli [--null-audio] [--log-level N=2] [--udp-port N] [--tcp-port N]
               [--tls] [--tls-port N] [--ca-file PATH] [--tls-trust system|file] [--insecure-skip-verify]
               [--stun HOST] [--dns-servers IP[:PORT],...] [--db PATH] [--audio-session auto|app]

`--tls-trust` (default `system`) selects `dg_engine_config.tls_trust_mode`: `system` verifies TLS servers
against the operating system's trust store plus `--ca-file` if given; `file` trusts only `--ca-file`
(required then). `--dns-servers` sets `dns_servers` (default: the core reads the system resolvers).
`--db PATH` sets `db_path`: the SQLite database for saved accounts and call history (without it the
persistence commands return `DG_ERR_INVALID_STATE`); a bad file is a `fatal` line with `DG_ERR_STORAGE`.
`--audio-session app` sets `audio_session_mode = DG_AUDIO_SESSION_APP_CONTROLLED` (CORE-039, iOS CallKit model):
the sound device is only opened after `audio-session 1`; default `auto` (the core opens it when a call needs it).

Startup prints `{"type":"ready","abi":1,"version":"..."}`; engine creation failure prints
`{"type":"fatal",...}` and exits 2. Quit/EOF exits 0.

## Output
- Result (exactly one per command): `{"type":"result","cmd":"call","seq":3,"status":"DG_OK",
  "status_code":0,"error":"",...extra}`. `seq` is the 1-based input line number. Bad commands or
  arguments yield `"status":"CLI_ERROR","status_code":-1` and the CLI keeps running.
- Events: `{"type":"event","event":"reg_state|call_state|call_media|dtmf|audio_devices_changed|call_transfer|history_changed|audio_state|presence",...}`
  `call_state` of an incoming call whose INVITE carried a valid `X-Dringg-Call-Token` (push gateway, ADR 0014) also
  has `push_token` (lower-case UUID).
  Events use lower-case enum names (`registered`, `active`, `incoming`, `local_hold`, ...) plus `account_id`, `call_id`,
  `sip_status`, `reason`, `remote_uri`, `codec`, `srtp_active`, `digit` as applicable.
  `call_transfer` carries `transfer_state`: `requested|accepted|progress|succeeded|failed` (`sip_status`: the
  REFER response or the NOTIFY sipfrag code, 0 for local outcomes such as a timeout).
  `audio_state` (never with `--null-audio`) carries `audio_state`: `opening|open|failed|closed|waiting_for_session` and, for
  `failed`, `reason`: the sound device is opened off the engine thread when a call needs it (CORE-038);
  `waiting_for_session` only with `--audio-session app` while the session is inactive (CORE-039).
  `presence` carries `presence_id`, `remote_uri` and `presence_state`:
  `unknown|available|busy|away|offline|ringing|in_call` (`ringing`/`in_call`: RPID `on-the-phone` with the note
  "Ringing" or any other note, see `dg_presence_state`); `reason` is the PIDF note (Asterisk: `Ready`, `Ringing`,
  `On the phone`, `On hold`, `Unavailable`). A value the CLI does not know prints as `unknown`.

## Commands
    account-add user=U domain=H[:P] [auth=U] [display=N] [proxy=H[:P]] [transport=udp|tcp|tls]
                [srtp=disabled|optional|mandatory] [srtp-insecure=0|1] [expiry=SEC] [register=0|1] [password-env=VAR]
                [uuid=SAVED_UUID] [pn-provider=P pn-prid=TOKEN [pn-param=X]]
                                         -> account_id   (uuid links call history rows to a saved account;
                                            pn-*: RFC 8599 push parameters added to the REGISTER Contact, PUSH-002)
    account-remove ID | register ID | unregister ID
    call ACCOUNT DEST                    -> call_id
    answer ID | hangup ID [SIP_STATUS] | hold ID | resume ID | mute ID | unmute ID | dtmf ID DIGITS
    transfer ID DEST                     blind transfer (dg_call_transfer); progress as call_transfer events
    attended ID CONSULT_ID               attended transfer of ID to the peer of CONSULT_ID (dg_call_transfer_attended,
                                         REFER with Replaces); progress as call_transfer events of ID
    stats ID   -> duration_ms rx_packets tx_packets rx_lost rx_jitter_usec rtt_usec
    level ID   -> remote_level local_level (dg_call_get_audio_level, 0.0..1.0; e.g. hold music vs silence)
    presence ACCOUNT DEST -> presence_id (dg_presence_subscribe; `presence` events: presence_state
               unknown|available|busy|away|offline|ringing|in_call, reason = the PIDF note)   |   presence-stop ID
    devices    -> devices (JSON array of {id,name,driver,input_channels,output_channels,default_input,default_output}),
                  capture, playback (selected ids, -1 = default)
    set-devices CAPTURE PLAYBACK         (each an id from `devices`, or `default`)
    refresh-devices
    audio-session 0|1                    dg_audio_session_set_active (DG_ERR_INVALID_STATE without --audio-session app)
    network-changed | sleep MS | quit

Persistence (needs `--db`; see `docs/architecture/decisions/0004-persistence-and-secrets.md`). Values cannot
contain spaces; the database never holds a password.

    saved-accounts                       -> count, accounts (array of the stored settings, in list order)
    saved-account-put user=U domain=H[:P] [uuid=UUID] [auth=U] [display=N] [proxy=H[:P]] [transport=udp|tcp|tls]
                [srtp=disabled|optional|mandatory] [srtp-insecure=0|1] [expiry=SEC] [enabled=0|1] [sort=N]
                                         -> uuid (generated when none is given; an existing uuid is updated)
    saved-account-delete UUID
    history [OFFSET]                     -> count, offset, entries (at most 20, newest first, from OFFSET)
    history-clear                        (emits a history_changed event when rows were deleted)

Calls are recorded in the history automatically when they end; each entry has `id`, `direction`, `remote_uri`,
`remote_display`, `account_uuid`, `account_label`, `started_at`/`answered_at`/`ended_at` (unix ms),
`duration_ms`, `end_sip_status`, `end_reason`, `answered`, `missed`, `srtp`, `codec`.

`srtp` on a UDP/TCP account is refused (`DG_ERR_INVALID_ARG`) unless `srtp-insecure=1`: SDES keys
would travel in clear text. TLS accounts always require secure signalling and ignore the option.

The SIP password is read only from the environment variable named by `password-env`; it cannot
be passed on the command line or stdin and is never printed. A missing variable gives
`DG_ERR_INVALID_ARG` without calling the engine.

## Tests
`ctest -R cli` runs `cli_protocol` (always; includes the persistence commands against a temporary database) and `cli_live` (skipped unless `DRINGG_IT_SERVER` and
`DRINGG_IT_PASSWORD_1002` are set; uses extension 1002 and echo number 600 on port 5060).
