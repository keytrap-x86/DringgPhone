# ADR 0015: Bundled incoming-call ringtone

Status: accepted for implementation, 2026-11-16.

## Context

The owner supplied `universfield-ringtone-088-496414.mp3` and requested it as the incoming-call ringtone
on every app platform. Ringtone playback must not open a microphone or enter the SIP media path.
The desktop Rust workspace has a fixed dependency set; adding a decoding/audio crate is unnecessary.

## Decision

Keep the original MP3 and a decoded PCM WAV in `assets/audio`. Use native platform playback:
Windows `PlaySoundW`, macOS `NSSound`, Android's ringtone audio usage, and the iOS CallKit provider's
bundled ringtone. Windows embeds the WAV; mobile and macOS app resources carry their required copy.

Linux uses an installed audio utility (`pw-play`, `paplay`, or `aplay`) on a background worker,
streaming the bundled PCM without a temporary audio file. This explicitly introduces a runtime
requirement for at least one of these standard PipeWire, PulseAudio, or ALSA utilities. No Rust crate
or shared-core ABI dependency is added. A playback failure is logged and does not block call handling.

Desktop, Android, and macOS track all unanswered incoming calls as one ringtone session. The loop stops
when no such calls remain or the app shuts down. The ringtone is independent of window focus and
notification permission; incoming notification sounds are suppressed where the app owns playback.
iOS delegates ringtone timing, silent-mode policy, and stopping to CallKit.

## Consequences

Desktop ringing uses the operating system's default playback device, independently of the SIP speaker
selection. Android and iOS retain system ringtone/silent-mode policy. Headless and null-audio desktop
runs do not play the ringtone. Real-device playback and platform packaging need native verification;
state tests alone cannot verify audibility. This change does not add Android background call delivery.
