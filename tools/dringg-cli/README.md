# dringg-cli

Headless harness over the public C ABI (`dringg.h` only). One command per stdin line
(whitespace-separated tokens), one JSON object per stdout line. Logs go to stderr only.

    dringg-cli [--null-audio] [--log-level N=2] [--udp-port N] [--tcp-port N]
               [--tls] [--tls-port N] [--ca-file PATH] [--tls-trust system|file] [--insecure-skip-verify]
               [--stun HOST] [--dns-servers IP[:PORT],...]

`--tls-trust` (default `system`) selects `dg_engine_config.tls_trust_mode`: `system` verifies TLS servers
against the operating system's trust store plus `--ca-file` if given; `file` trusts only `--ca-file`
(required then). `--dns-servers` sets `dns_servers` (default: the core reads the system resolvers).

Startup prints `{"type":"ready","abi":1,"version":"..."}`; engine creation failure prints
`{"type":"fatal",...}` and exits 2. Quit/EOF exits 0.

## Output
- Result (exactly one per command): `{"type":"result","cmd":"call","seq":3,"status":"DG_OK",
  "status_code":0,"error":"",...extra}`. `seq` is the 1-based input line number. Bad commands or
  arguments yield `"status":"CLI_ERROR","status_code":-1` and the CLI keeps running.
- Events: `{"type":"event","event":"reg_state|call_state|call_media|dtmf|audio_devices_changed|call_transfer",...}`
  with lower-case enum names (`registered`, `active`, `incoming`, `local_hold`, ...) plus `account_id`, `call_id`,
  `sip_status`, `reason`, `remote_uri`, `codec`, `srtp_active`, `digit` as applicable.
  `call_transfer` carries `transfer_state`: `requested|accepted|progress|succeeded|failed` (`sip_status`: the
  REFER response or the NOTIFY sipfrag code, 0 for local outcomes such as a timeout).

## Commands
    account-add user=U domain=H[:P] [auth=U] [display=N] [proxy=H[:P]] [transport=udp|tcp|tls]
                [srtp=disabled|optional|mandatory] [srtp-insecure=0|1] [expiry=SEC] [register=0|1] [password-env=VAR]
                                         -> account_id
    account-remove ID | register ID | unregister ID
    call ACCOUNT DEST                    -> call_id
    answer ID | hangup ID [SIP_STATUS] | hold ID | resume ID | mute ID | unmute ID | dtmf ID DIGITS
    transfer ID DEST                     blind transfer (dg_call_transfer); progress as call_transfer events
    stats ID   -> duration_ms rx_packets tx_packets rx_lost rx_jitter_usec rtt_usec
    devices    -> devices (JSON array of {id,name,driver,input_channels,output_channels,default_input,default_output}),
                  capture, playback (selected ids, -1 = default)
    set-devices CAPTURE PLAYBACK         (each an id from `devices`, or `default`)
    refresh-devices
    network-changed | sleep MS | quit

`srtp` on a UDP/TCP account is refused (`DG_ERR_INVALID_ARG`) unless `srtp-insecure=1`: SDES keys
would travel in clear text. TLS accounts always require secure signalling and ignore the option.

The SIP password is read only from the environment variable named by `password-env`; it cannot
be passed on the command line or stdin and is never printed. A missing variable gives
`DG_ERR_INVALID_ARG` without calling the engine.

## Tests
`ctest -R cli` runs `cli_protocol` (always) and `cli_live` (skipped unless `DRINGG_IT_SERVER` and
`DRINGG_IT_PASSWORD_1002` are set; uses extension 1002 and echo number 600 on port 5060).
