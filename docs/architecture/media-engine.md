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
| iOS | AudioUnit (VoiceProcessingIO / RemoteIO) | Present (CoreAudio module on iOS) | Session owned by the app (CallKit); validate activation ordering |
| Android | Oboe | PJSIP ships OpenSL ES and an Oboe backend (Oboe added in a 2.1x release; **needs validation** for 2.17) | Choice Oboe vs OpenSL ES is open (M-6) |
| Android | AAudio | No separate PJSIP backend assumed; via Oboe | n/a |
| Linux | ALSA | Present | Baseline |
| Linux | PulseAudio | Not a stock PJSIP backend as understood; **needs validation** (PulseAudio/PipeWire commonly reached via ALSA plug-ins or an out-of-tree device) | Open (M-7) |
| Linux | PipeWire | No native PJSIP backend assumed; via PulseAudio/ALSA compat | Open (M-7) |
| All | Null device (`null_audio = 1`) | Present (`Endpoint::audDevManager().setNullDev()`) | Tests, headless |

Platform split: the app owns session/route policy; the core opens the device through PJMEDIA (see
`platform-integrations.md`).

## 6. Device enumeration, selection, hot-plug

Implemented by CORE-034 (`core/src/audio_devices.*`, `api_audio.cpp`).

| Capability | Behaviour | ABI |
|---|---|---|
| Enumerate | `AudDevManager::enumDev2` on the engine thread, cached; names/drivers sanitised to valid UTF-8 and truncated on a code-point boundary on copy-out. "Default" flags are what PJSIP itself opens for its default ids (`getDevInfo(-1/-2)`) | `dg_audio_device_count/get` |
| Select capture/playback | By list index; the core remembers the selection as (name, driver, ordinal) and re-resolves it after every refresh. `DG_AUDIO_DEVICE_DEFAULT` (-1) follows the default. Both ids are validated, then applied with a single `pjsua_set_snd_dev2`; a failed apply changes nothing | `dg_audio_set_devices/get_devices` |
| Refresh | `AudDevManager::refreshDevs` + re-enumeration; `DG_EVENT_AUDIO_DEVICES_CHANGED` only when the list (ids, names, channels, default flags) changed. A selected device that vanished falls back to the default (selection cleared) | `dg_audio_refresh_devices`, event |
| No device present | Empty list; selecting the default is a no-op. PJSIP tries to open the sound device with the first call's media, so a failure surfaces on that call (M-8 stays open) | |
| `null_audio = 1` | The real device list is still enumerated and selection is validated and remembered, but PJSUA is not touched: the null device stays in use | |

Selection while a call is active: PJSUA closes the sound port and opens a new one on the new devices, then
connects it to the conference bridge's master port (port 0) again (`open_snd_dev`, `pjsua_aud.c`). The call's
conference slots and their connections (call <-> port 0, including the mute disconnect) belong to the bridge and are not
touched, so the call survives with a short audio gap. If the open fails, the previous ids are restored best-effort
and the call returns `DG_ERR_MEDIA`. When the sound device is closed (no call, or auto-closed) only the ids are
updated; enumeration and selection never open the microphone.

Hot-plug detection per backend (PJSIP 2.17, verified in the source under `pjmedia/src/pjmedia-audiodev`):

| Backend | Can the core detect a change itself? |
|---|---|
| CoreAudio (macOS) | No. `coreaudio_dev.m` registers no `AudioObjectAddPropertyListener` and PJSIP 2.17 has no device observer API (PJSUA2 only has `AudDevErrorEvent` for stream failures). The list is re-read only by `refreshDevs`. macOS apps call `dg_audio_refresh_devices` from their own CoreAudio property listener (`kAudioHardwarePropertyDevices`, default input/output device) |
| ALSA (Linux) | No. `alsa_factory_refresh` re-runs `snd_device_name_hint` on demand only; there is no udev/inotify watcher. Apps may poll `dg_audio_refresh_devices` (cheap) or watch `/dev/snd` |
| iOS CoreAudio | `refresh` is a no-op (one fixed device); the route belongs to the app / AVAudioSession |
| WASAPI / Android | Not verified here; assume no notification until validated |

Quirk of PJSIP's CoreAudio list: it moves the default input/output devices to the front, so indices shift when the
system default changes. This is why selections are remembered by (name, driver) and not by index.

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
| M-8 | Behaviour when no audio device exists. |
| M-9 | Level meter period, scale, event shape. |
| M-10 | File/tone injection source for tests. |
| M-11 | DTLS-SRTP validation outcome (supported or deferred). |
