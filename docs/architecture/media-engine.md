# Media engine

Design document. No claim of implementation or testing. PJSIP feature availability is stated from design-time
knowledge of PJSIP and is marked **needs validation** against the pinned 2.17 build wherever it is not
certain. ADR 0001 compiles out video, Speex, iLBC, GSM, L16 and G.722.1 codecs.

## 1. Codecs

| Codec | Payload / clock | In build (ADR 0001) | Default priority (high to low) |
|---|---|---|---|
| Opus | dynamic, 48000/2 | yes (external libopus) | 1 |
| G.722 | static 9, 8000 clock / 16 kHz audio | yes | 2 |
| PCMA (G.711 A-law) | static 8 | yes | 3 |
| PCMU (G.711 mu-law) | static 0 | yes | 4 |
| `telephone-event` | dynamic, 8000 (and 48000 if offered) | yes | always offered (RFC 4733) |

Priority is applied with `Endpoint::codecSetPriority`. A codec-priority API is planned (`native-interop.md`),
not in the header. Whether users may reorder or disable codecs per account is open (M-1). Opus parameters
(bitrate, FEC, DTX, `maxplaybackrate`) are open (M-2).

## 2. SRTP

| `dg_srtp_mode` | PJSUA2 `srtpUse` | Behaviour |
|---|---|---|
| `DISABLED` | `PJMEDIA_SRTP_DISABLED` | RTP/AVP only; offer has no crypto |
| `OPTIONAL` | `PJMEDIA_SRTP_OPTIONAL` | Offer RTP/AVP with crypto lines (opportunistic); accept either |
| `MANDATORY` | `PJMEDIA_SRTP_MANDATORY` | Offer RTP/SAVP; reject calls where peer does not accept SRTP |

| Key exchange | Status |
|---|---|
| SDES (RFC 4568) | Supported by PJSIP via libsrtp. Keys appear in SDP: signalling must be TLS for confidentiality (`srtpSecureSignaling`; policy in `security.md`). |
| DTLS-SRTP (RFC 5763/5764) | PJSIP 2.17 includes DTLS-SRTP support as understood at design time; **needs validation** (OpenSSL 3 build, interop with Asterisk/FreeSWITCH, mode negotiation). Not committed to the ABI. |
| ZRTP / MIKEY | Not planned. |

`dg_event.srtp_active` reports whether the active media is protected. Crypto suites allowed and their
preference order are open (M-3).

## 3. Jitter buffer and PLC

| Item | Design |
|---|---|
| Jitter buffer | PJMEDIA adaptive jitter buffer; per-stream `jbInit`, `jbMinPre`, `jbMaxPre`, `jbMax` via `MediaConfig`. Defaults first, tuning only on measured evidence. |
| PLC | Codec-provided where available (Opus built-in PLC/FEC; G.711 PLC from PJMEDIA); frame-level concealment in the decoder path. Behaviour per codec needs validation. |
| Stats | `dg_call_stats`: `rx_lost`, `rx_jitter_usec`, `rtt_usec` from RTCP-derived stream info |
| Silence suppression (VAD) | `MediaConfig.noVad`; default undecided (M-4) |

## 4. Echo cancellation

| Option | Availability | Notes |
|---|---|---|
| WebRTC AEC3 | Bundled with PJSIP (BSD-3 per ADR 0005); enable via `MediaConfig.ecOptions`/`ecTailLen`; build flag availability **needs validation** in `config_site.h` | Candidate default |
| Speex AEC | PJSIP includes Speex DSP AEC independent of the Speex codec; ADR 0001 removes the Speex codec, so confirm the DSP remains available | Candidate fallback |
| Platform AEC | iOS VoiceProcessingIO, Android AEC effect, Windows/macOS voice processing: possible per backend | Mutual exclusion with software AEC needed |
| Default selection / tail length | Not decided (M-5) |

## 5. Audio backends

| Platform | Backend | In PJSIP | Status |
|---|---|---|---|
| Windows | WASAPI | Present (PJMEDIA `pjmedia_aud_wmme`, DirectSound, and WASAPI backends exist in 2.x) | Select WASAPI; **needs validation** on 2.17 build flags |
| macOS | CoreAudio | Present (`pjmedia_aud_coreaudio` for macOS) | Validate device enumeration and hot-plug |
| iOS | AudioUnit (VoiceProcessingIO / RemoteIO) | Present (CoreAudio module on iOS; one fixed "iPhone IO device") | Session owned by the app (CallKit); core gated by `DG_AUDIO_SESSION_APP_CONTROLLED` (section 6b, CORE-039); on-device validation open |
| Android | Oboe | PJSIP ships OpenSL ES and an Oboe backend (Oboe added in a 2.1x release; **needs validation** for 2.17) | Choice Oboe vs OpenSL ES is open (M-6) |
| Android | OpenSL ES | Present (`opensl_dev.c`, no extra dependency) | Compiled in by the Android build (`third_party/config_site.h` `__ANDROID__` block, docs/build/android.md); PJSIP's JNI backend is off. Interim choice until M-6 is decided; no audio validated on a device yet |
| Android | AAudio | No separate PJSIP backend assumed; via Oboe | n/a |
| Linux | ALSA | Present | Baseline |
| Linux | PulseAudio | Not a stock PJSIP backend as understood; **needs validation** (PulseAudio/PipeWire commonly reached via ALSA plug-ins or an out-of-tree device) | Open (M-7) |
| Linux | PipeWire | No native PJSIP backend assumed; via PulseAudio/ALSA compat | Open (M-7) |
| All | Null device (`null_audio = 1`) | Present (`Endpoint::audDevManager().setNullDev()`) | Tests, headless |

Platform split: the app owns session/route policy and the microphone permission; the core opens the device
through PJMEDIA, off the engine thread (section 6a; see also `platform-integrations.md`).

## 6. Device enumeration, selection, hot-plug

Implemented by CORE-034 (`core/src/audio_devices.*`, `api_audio.cpp`).

| Capability | Behaviour | ABI |
|---|---|---|
| Enumerate | `AudDevManager::enumDev2` on the engine thread, cached; names/drivers sanitised to valid UTF-8 and truncated on a code-point boundary on copy-out. "Default" flags are what PJSIP itself opens for its default ids (`getDevInfo(-1/-2)`) | `dg_audio_device_count/get` |
| Select capture/playback | By list index; the core remembers the selection as (name, driver, ordinal) and re-resolves it after every refresh. `DG_AUDIO_DEVICE_DEFAULT` (-1) follows the default. Both ids are validated, then handed to the core's `SoundDevice` (never to PJSUA, section 6a); invalid ids change nothing | `dg_audio_set_devices/get_devices` |
| Refresh | `AudDevManager::refreshDevs` + re-enumeration; `DG_EVENT_AUDIO_DEVICES_CHANGED` only when the list (ids, names, channels, default flags) changed. A selected device that vanished falls back to the default (selection cleared). Deferred while a device open runs on the worker (PJMEDIA's device list must not change under it) | `dg_audio_refresh_devices`, event |
| No device present | Empty list; selecting the default is a no-op. The first call's open fails: `DG_EVENT_AUDIO_STATE` FAILED, the call goes on without local audio (M-8: behaviour now defined, UI wording open) | `DG_EVENT_AUDIO_STATE` |
| `null_audio = 1` | The real device list is still enumerated and selection is validated and remembered, but PJSUA is not touched: the null device stays in use | |

Selection while a call is active: the core detaches the open device from the conference bridge's master port
(port 0; PJSUA's null clock takes over), destroys it on the worker and opens the new devices there
(`DG_EVENT_AUDIO_STATE` OPENING, then OPEN or FAILED). The call's conference slots and their connections
(call <-> port 0, including the mute disconnect) belong to the bridge and are not touched, so the call survives with a
short audio gap. `dg_audio_set_devices` returns `DG_OK` once the ids are valid; the outcome of the reopen is the event.
When the sound device is closed (no call) only the ids are updated; enumeration and selection never open the
microphone.

Hot-plug detection per backend (PJSIP 2.17, verified in the source under `pjmedia/src/pjmedia-audiodev`):

| Backend | Can the core detect a change itself? |
|---|---|
| CoreAudio (macOS) | No. `coreaudio_dev.m` registers no `AudioObjectAddPropertyListener` and PJSIP 2.17 has no device observer API (PJSUA2 only has `AudDevErrorEvent` for stream failures). The list is re-read only by `refreshDevs`. macOS apps call `dg_audio_refresh_devices` from their own CoreAudio property listener (`kAudioHardwarePropertyDevices`, default input/output device) |
| ALSA (Linux) | No. `alsa_factory_refresh` re-runs `snd_device_name_hint` on demand only; there is no udev/inotify watcher. Apps may poll `dg_audio_refresh_devices` (cheap) or watch `/dev/snd` |
| iOS CoreAudio | `refresh` is a no-op (one fixed device); the route belongs to the app / AVAudioSession |
| WASAPI / Android | Not verified here; assume no notification until validated |

Quirk of PJSIP's CoreAudio list: it moves the default input/output devices to the front, so indices shift when the
system default changes. This is why selections are remembered by (name, driver) and not by index.

## 6a. Sound device opening (CORE-038)

**Problem.** PJSUA opens the sound device itself, on the thread that calls it and with `PJSUA_LOCK` held:

```
dg_call_make -> CallManager::make -> pj::Call::makeCall -> pjsua_call_make_call   (pjsua_call.c:878 PJSUA_LOCK)
  -> pjsua_set_snd_dev(cap, play)                                                  (pjsua_call.c:923-926)
  -> pjsua_set_snd_dev2                                                            (pjsua_aud.c:2225 PJSUA_LOCK)
  -> open_snd_dev (clock-rate loop, pjsua_aud.c:2324) -> pjmedia_snd_port_create2  (pjsua_aud.c:1965)
  -> start_sound_device (sound_port.c:689) -> pjmedia_aud_stream_create (sound_port.c:373)
       -> ca_factory_create_stream -> create_audio_unit -> AudioUnitInitialize     (coreaudio_dev.m:1691/1780/1681)
  -> pjmedia_aud_stream_start (sound_port.c:474) -> ca_stream_start -> AudioOutputUnitStart (coreaudio_dev.m:2197/2226)
```

The incoming/answer path reaches the same open through `SipCall::sync_device` -> `pjsua_conf_connect` ->
`pjsua_conf_connect2` (`PJSUA_LOCK` at pjsua_aud.c:980, `pjsua_set_snd_dev` at :1089), and a device change during a
call through `pjsua_set_snd_dev2`. With a real device on macOS the CoreAudio input unit start waits until the user
answers the microphone permission prompt (observed: `dg_call_make` never returned in a headless run), so the engine
thread stopped: no SIP message processed, no timer fired, every `dg_*` call from any thread waited, and
`dg_engine_destroy` could not finish. Running PJSUA's open on another thread would not help: it holds `PJSUA_LOCK`
for the whole open (pjsua_aud.c:2225-2337), and the engine thread takes that lock for nearly every PJSUA call.

**Design** (`core/src/audio_open.hpp/.cpp`, `SoundDevice`, owned by `AudioDevices`):

| Piece | Behaviour |
|---|---|
| PJSUA's device | Always the null device (`setNullDev()` at engine start, also with `null_audio = 0`): a master port that clocks the conference bridge. PJSUA's device ids therefore stay `PJSUA_SND_NULL_DEV`, so neither `pjsua_call_make_call` nor `pjsua_conf_connect` ever opens a real device. |
| Opening | `dg_call_make` / `dg_call_answer` request the device. A dedicated worker thread (`dg-audio-open`, registered with PJLIB) opens it with plain PJMEDIA (`pjmedia_aud_dev_default_param` + `pjmedia_snd_port_create2`, the configured clock rate first, then 44.1/48/32/16/8 kHz, PJSUA's own parameters for latency, EC and VAD). No PJSUA function and no PJSUA lock is involved. |
| Attaching | The worker posts the result; the engine thread calls `pjsua_set_no_snd_dev()` (stops the null clock) and `pjmedia_snd_port_connect()` (device -> bridge master port, through a resampler when the rates differ). Call links to port 0 exist all along, so nothing else changes. |
| Until then / on failure | Calls proceed normally on the null clock: SIP, timers, RTP both ways, DTMF, hold. Only local speaker/microphone are missing. `DG_EVENT_AUDIO_STATE` OPENING -> OPEN, or FAILED (`reason`: PJMEDIA's error). The next `dg_call_make`/`dg_call_answer` or a device change retries. |
| Closing | About 1 s after the last call ended the device is detached (null clock back) and destroyed on the worker: CLOSED. |
| Device list | `dg_audio_refresh_devices` is deferred while the worker opens (PJMEDIA's factory lists must not change under it). |
| Shutdown | `dg_engine_destroy` detaches the device and waits up to 2 s (`SoundDevice::kShutdownWait`) for the worker. |
| `null_audio = 1` | Unchanged: no worker, no event, PJSUA's null device. |

**Residual risk (what the code does not guarantee).**
- The OS open itself is not interruptible. If it is still blocked when `dg_engine_destroy` has waited 2 s, the engine
  thread stops anyway but does NOT call `libDestroy` (PJMEDIA must stay alive for the blocked call): the PJSIP library
  instance is leaked, the worker finishes the open in the background and frees the device, and every later
  `dg_engine_create` in that process fails (PJSUA2 `PJ_EEXISTS`). Apps quitting while the prompt is shown are not
  affected in practice (process exit).
- While an open is blocked, `dg_audio_refresh_devices` cannot re-enumerate (deferred; the list stays as it was).
- A second device change while an open is blocked queues behind it (the worker runs one open at a time).
- The microphone prompt still appears at the first call if the app did not ask before; only its effect on the engine
  is gone. Whether a permission DENIAL makes CoreAudio fail the open or deliver silence is OS behaviour; the core
  reports what PJMEDIA returns (FAILED or OPEN).

**What apps must do.**

| Platform | Before the first call | If they do not |
|---|---|---|
| macOS | Request microphone access (`AVCaptureDevice.requestAccess(for: .audio)`; Info.plist `NSMicrophoneUsageDescription`; hardened runtime `com.apple.security.device.audio-input`) and wait for the answer | The prompt appears when the first call opens the device; the call proceeds silently (OPENING) until the user answers, then OPEN (or FAILED / silence if denied) |
| iOS | `AVAudioApplication.requestRecordPermission` (iOS 17+) or `AVAudioSession.requestRecordPermission`; create the engine with `DG_AUDIO_SESSION_APP_CONTROLLED` and report CallKit's `didActivate`/`didDeactivate` (section 6b) | Prompt as macOS. In AUTOMATIC mode the open would run before CallKit activated the session (fails or silence) -- iOS apps must use APP_CONTROLLED |
| Android | `RECORD_AUDIO` runtime permission | The open fails -> FAILED; the call has no local audio |
| Windows / Linux | Windows privacy setting "microphone access for desktop apps"; Linux none | The open fails or delivers silence; FAILED when PJMEDIA reports an error |

Apps show "connecting audio..." on OPENING and an actionable message on FAILED (e.g. "microphone unavailable").

**Manual verification on macOS (owner; real device, not automated).**
1. Build the CLI (`cmake --build --preset dev`) and reset the permission of the terminal app you run it from, e.g.
   `tccutil reset Microphone com.apple.Terminal` (do this yourself; the automated agents never run `tccutil`).
2. Start `build/dev/tools/dringg-cli/dringg-cli` WITHOUT `--null-audio`, add an account on the test server
   (`account-add user=1001 domain=127.0.0.1 password-env=...`) and `call 1 600` (echo).
3. Expect at once: the `call` result, then `audio_state` `opening`, `call_state` ... `active` and `call_media` `active`
   while the macOS prompt is still on screen; `stats 1` returns immediately with growing `tx_packets`/`rx_packets`.
4. Leave the prompt open for 10+ s: further commands (`devices`, `stats 1`, `mute 1`) answer at once.
5. Click Allow: `audio_state` `open`; your voice comes back from the echo service.
6. `hangup 1`: `call_state` `ended`, about 1 s later `audio_state` `closed`.
7. Repeat with "Don't Allow" (reset again first): the call stays up; expect `audio_state` `failed` with a reason or
   `open` with silence (OS-dependent); nothing hangs.
8. With the prompt open, type `quit`: the CLI exits within about 2 s (the log says the open was left to finish).

## 6b. App-controlled audio session (CORE-039, iOS CallKit)

`dg_engine_config.audio_session_mode` (appended field, 0 = `DG_AUDIO_SESSION_AUTOMATIC` = section 6a unchanged) set to
`DG_AUDIO_SESSION_APP_CONTROLLED` adds one gate in front of the 6a open: the app reports whether its audio session is
active with `dg_audio_session_set_active` (starts inactive). App sequence: `mobile-lifecycle.md` section 1.1.

| Situation | `SoundDevice` (`audio_open.cpp`) | `DG_EVENT_AUDIO_STATE` |
|---|---|---|
| A call needs audio, session inactive | No job for the worker, nothing opened; PJSUA's null clock drives the bridge (calls, RTP, DTMF, hold as in 6a) | WAITING_FOR_SESSION (5) |
| `set_active(1)` while waiting | 6a open starts (worker) | OPENING -> OPEN / FAILED |
| `set_active(1)` with no call | Remembered; the next call that needs audio opens directly | none until then |
| `set_active(0)` with the device open / opening / failed | Generation bumped (an open still running is discarded when it returns), queued opens dropped, device detached on the engine thread and destroyed by the worker, null clock back | WAITING_FOR_SESSION |
| `set_active(0)` while closed or waiting | Remembered only | none |
| Same value again | No-op | none |
| No call left while waiting | Idle close after ~1 s | CLOSED |
| Device change (`dg_audio_set_devices`) while waiting | Remembered for the next open | none |
| `dg_engine_destroy` in any phase | 6a shutdown (bounded wait for a running open) | - |
| AUTOMATIC mode | `set_active` returns `DG_ERR_INVALID_STATE` | - |

Why a new state value instead of no event: an app must be able to tell "no audio because CallKit has not activated
the session yet" (normal, transient, show "connecting audio...") from FAILED (an error). Without an event the UI
would see nothing at all between the call becoming ACTIVE and `didActivate`, and could not tell it from a lost event.
The value is only ever sent when the app opted into APP_CONTROLLED, so bindings that do not know it never see it.

Tests (fake PJMEDIA driver, no real device; `core/tests/test_audio_open.cpp`, "audio session ..."): no open before
activation while RTP flows; activation opens off-thread and attaches; deactivation detaches with the call continuing;
reactivation resumes; a held call stays held across a restart; activation before any call opens only on the call;
deactivation during a slow open discards the late device; destroy is bounded in every phase; AUTOMATIC mode, bad
values and an old `struct_size` (=> AUTOMATIC).

## 7. Level meters

Core polls PJSUA2 port levels (`AudioMedia::getTxLevel/getRxLevel`) on the engine thread on a timer
(`threading-model.md` rule 7); nothing runs in the audio callback. Timer period, delivery as events and
scale (0-255 PJSIP linear vs dBFS) are open (M-9). Not in the header.

## 8. Mute and hold semantics

| Operation | Effect | Signalling |
|---|---|---|
| Mute (`dg_call_set_mute`) | Stop transmitting mic into the call (disconnect capture to the call port); RTP continues (silence/comfort) so NAT and the remote jitter buffer are undisturbed | none |
| Hold (`dg_call_set_hold`) | SDP direction change; media both ways stopped | re-INVITE |
| Mute while held | State preserved; resume restores the previous mute state | |
| Remote mute | Not observable | |

## 9. Null-audio mode and tests

`null_audio = 1` installs the null sound device so the conference-bridge clock still runs. Integration tests
(ADR 0008) use it with Asterisk/FreeSWITCH echo and tone applications; audio quality is not judged by unit
tests. Injecting a file or tone source for deterministic media tests is open (M-10).

## Open questions

| ID | Question |
|---|---|
| M-1 | Per-account codec reorder/disable exposure. |
| M-2 | Opus parameters (bitrate, FEC, DTX, bandwidth). |
| M-3 | Allowed SRTP crypto suites and order. |
| M-4 | VAD/silence suppression default. |
| M-5 | Default echo canceller, tail length, interplay with platform AEC. |
| M-6 | Android backend: Oboe vs OpenSL ES. |
| M-7 | Linux PulseAudio/PipeWire path (existence of PJSIP backend vs ALSA compatibility). |
| M-8 | Behaviour when no audio device exists: core behaviour defined by CORE-038 (FAILED, call continues); UI wording open. |
| M-9 | Level meter period, scale, event shape. |
| M-10 | File/tone injection source for tests. |
| M-11 | DTLS-SRTP validation outcome (supported or deferred). |
