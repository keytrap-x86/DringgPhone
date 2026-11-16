//! Bundled incoming-call audio, independent of notification banners and call media.
//! Windows: WinMM `PlaySoundW`, asynchronous looping over an embedded PCM WAV.
//! Linux: a worker feeds raw PCM to an installed `pw-play`, `paplay`, or `aplay`; no temporary files.
//! Stop kills the Linux player immediately; its supervisor reaps it and joins the pipe writer off the UI thread.
//! Other desktop hosts are silent (the native Apple apps provide their own playback).
//! Verification: platform-independent WAV tests; OS playback requires a real audio device.

#[cfg(any(windows, target_os = "linux", test))]
const RINGTONE: &[u8] = include_bytes!("../../../../../assets/audio/ringtone.wav");

/// A single looping ringtone. Callers decide whether any incoming call still needs it.
pub trait RingtonePlayer {
    fn start(&mut self) -> Result<(), String>;
    fn stop(&mut self);
}

pub fn system_ringtone() -> Box<dyn RingtonePlayer> {
    #[cfg(windows)]
    return Box::new(windows::Player::default());
    #[cfg(target_os = "linux")]
    return Box::new(linux::Player::default());
    #[cfg(not(any(windows, target_os = "linux")))]
    return Box::new(SilentPlayer);
}

#[cfg(not(any(windows, target_os = "linux")))]
struct SilentPlayer;

#[cfg(not(any(windows, target_os = "linux")))]
impl RingtonePlayer for SilentPlayer {
    fn start(&mut self) -> Result<(), String> {
        Ok(())
    }
    fn stop(&mut self) {}
}

#[cfg(windows)]
mod windows {
    use super::{RingtonePlayer, RINGTONE};
    use windows_sys::Win32::Media::Audio::{PlaySoundW, SND_ASYNC, SND_LOOP, SND_MEMORY, SND_NODEFAULT};

    #[derive(Default)]
    pub struct Player {
        playing: bool,
    }

    impl RingtonePlayer for Player {
        fn start(&mut self) -> Result<(), String> {
            if self.playing {
                return Ok(());
            }
            // SAFETY: SND_MEMORY interprets the pointer as WAV bytes, not UTF-16. The embedded
            // buffer has static lifetime, including the entire asynchronous playback period.
            let ok = unsafe {
                PlaySoundW(
                    RINGTONE.as_ptr().cast(),
                    std::ptr::null_mut(),
                    SND_MEMORY | SND_ASYNC | SND_LOOP | SND_NODEFAULT,
                )
            };
            if ok == 0 {
                return Err("Windows could not play the incoming-call ringtone".into());
            }
            self.playing = true;
            Ok(())
        }

        fn stop(&mut self) {
            if self.playing {
                // SAFETY: a null sound pointer is the documented way to stop this process's PlaySound.
                unsafe {
                    PlaySoundW(std::ptr::null(), std::ptr::null_mut(), 0);
                }
                self.playing = false;
            }
        }
    }

    impl Drop for Player {
        fn drop(&mut self) {
            self.stop();
        }
    }
}

#[cfg(any(target_os = "linux", test))]
#[derive(Clone, Copy, Debug)]
struct Pcm<'a> {
    samples: &'a [u8],
    rate: u32,
    channels: u16,
}

/// Accept the bundled PCM16 WAVE format, skipping metadata chunks and their odd-byte padding.
#[cfg(any(target_os = "linux", test))]
fn pcm(wav: &[u8]) -> Result<Pcm<'_>, &'static str> {
    let bad = "the bundled ringtone is not a valid PCM16 WAV";
    if wav.get(..4) != Some(b"RIFF") || wav.get(8..12) != Some(b"WAVE") {
        return Err(bad);
    }
    let length = u32::from_le_bytes(wav[4..8].try_into().map_err(|_| bad)?) as usize;
    let wav = wav.get(..length.checked_add(8).ok_or(bad)?).ok_or(bad)?;
    let (mut format, mut samples) = (None, None);
    let mut offset = 12usize;
    while let Some(header) = wav.get(offset..offset.saturating_add(8)) {
        let size = u32::from_le_bytes(header[4..8].try_into().map_err(|_| bad)?) as usize;
        let start = offset.checked_add(8).ok_or(bad)?;
        let end = start.checked_add(size).ok_or(bad)?;
        let data = wav.get(start..end).ok_or(bad)?;
        match &header[..4] {
            b"fmt " if data.len() >= 16 => {
                let tag = u16::from_le_bytes([data[0], data[1]]);
                let channels = u16::from_le_bytes([data[2], data[3]]);
                let rate = u32::from_le_bytes(data[4..8].try_into().map_err(|_| bad)?);
                let align = u16::from_le_bytes([data[12], data[13]]);
                let bits = u16::from_le_bytes([data[14], data[15]]);
                if tag != 1 || bits != 16 || channels == 0 || rate == 0 || channels.checked_mul(2) != Some(align) {
                    return Err(bad);
                }
                format = Some((rate, channels, align));
            }
            b"data" => samples = Some(data),
            _ => {}
        }
        offset = end.checked_add(size % 2).ok_or(bad)?;
    }
    let (rate, channels, align) = format.ok_or(bad)?;
    let samples = samples.ok_or(bad)?;
    if samples.is_empty() || samples.len() % usize::from(align) != 0 {
        return Err(bad);
    }
    Ok(Pcm { samples, rate, channels })
}

#[cfg(any(target_os = "linux", test))]
mod process {
    use std::process::{Child, ExitStatus};
    use std::sync::atomic::{AtomicBool, Ordering};
    use std::sync::Mutex;

    /// The mutex is held only across nonblocking process operations, never spawn, pipe I/O, or wait.
    #[derive(Default)]
    pub struct Run {
        cancelled: AtomicBool,
        child: Mutex<Option<Child>>,
    }

    impl Run {
        pub fn stopped(&self) -> bool {
            self.cancelled.load(Ordering::Acquire)
        }

        /// Register before feeding any samples. A stop during spawn leaves the late child silent.
        pub fn register(&self, mut child: Child) -> bool {
            let mut slot = self.child.lock().unwrap_or_else(|e| e.into_inner());
            let active = !self.stopped();
            if !active {
                let _ = child.kill();
            }
            *slot = Some(child);
            active
        }

        pub fn running(&self) -> bool {
            self.child
                .lock()
                .unwrap_or_else(|e| e.into_inner())
                .as_mut()
                .is_some_and(|child| matches!(child.try_wait(), Ok(None)))
        }

        pub fn stop(&self) {
            self.cancelled.store(true, Ordering::Release);
            if let Some(child) = self.child.lock().unwrap_or_else(|e| e.into_inner()).as_mut() {
                // Sends SIGKILL on Linux, without waiting. Do this before stop returns: quit may
                // immediately call process::exit, leaving no opportunity for a supervisor tick.
                let _ = child.kill();
            }
        }

        /// Only the worker calls this. Kill before removing the handle so stop cannot miss a live player.
        pub fn reap(&self) -> Option<ExitStatus> {
            let mut child = {
                let mut slot = self.child.lock().unwrap_or_else(|e| e.into_inner());
                if let Some(child) = slot.as_mut() {
                    let _ = child.kill();
                }
                slot.take()
            }?;
            child.wait().ok()
        }
    }
}

#[cfg(target_os = "linux")]
mod linux {
    use super::process::Run;
    use super::{pcm, Pcm, RingtonePlayer, RINGTONE};
    use std::io::Write;
    use std::process::{Command, Stdio};
    use std::sync::atomic::{AtomicBool, Ordering};
    use std::sync::Arc;
    use std::thread::{self, JoinHandle};
    use std::time::Duration;

    #[derive(Default)]
    pub struct Player {
        run: Option<(Arc<Run>, JoinHandle<()>)>,
        warned: Arc<AtomicBool>,
    }

    impl RingtonePlayer for Player {
        fn start(&mut self) -> Result<(), String> {
            if self.run.is_some() {
                return Ok(());
            }
            let audio = pcm(RINGTONE).map_err(str::to_owned)?;
            let cancelled = Arc::new(Run::default());
            let cancel = cancelled.clone();
            let warned = self.warned.clone();
            let worker = thread::Builder::new()
                .name("dringg-ringtone".into())
                .spawn(move || {
                    for player in ["pw-play", "paplay", "aplay"] {
                        if cancel.stopped() {
                            return;
                        }
                        play(player, audio, &cancel);
                    }
                    if !cancel.stopped() && !warned.swap(true, Ordering::AcqRel) {
                        eprintln!("[dringg] ringtone unavailable: install pw-play, paplay, or aplay and check the default audio output");
                    }
                })
                .map_err(|e| format!("could not start the ringtone worker: {e}"))?;
            self.run = Some((cancelled, worker));
            Ok(())
        }

        fn stop(&mut self) {
            if let Some((cancel, worker)) = self.run.take() {
                cancel.stop();
                worker.thread().unpark();
                // Detach; the supervisor reaps the killed child. Never join an audio process on the UI thread.
            }
        }
    }

    impl Drop for Player {
        fn drop(&mut self) {
            self.stop();
        }
    }

    fn play(program: &str, audio: Pcm<'static>, cancel: &Arc<Run>) {
        let rate = audio.rate.to_string();
        let channels = audio.channels.to_string();
        let mut command = Command::new(program);
        match program {
            "pw-play" => {
                command.args(["--format=s16", "--rate", &rate, "--channels", &channels, "-"]);
            }
            "paplay" => {
                command.args([
                    "--raw",
                    "--format=s16le",
                    "--rate",
                    &rate,
                    "--channels",
                    &channels,
                    "--client-name=Dringg Phone",
                    "--stream-name=Incoming call",
                ]);
            }
            _ => {
                command.args(["-q", "-t", "raw", "-f", "S16_LE", "-r", &rate, "-c", &channels]);
            }
        }
        let Ok(mut child) = command.stdin(Stdio::piped()).stdout(Stdio::null()).stderr(Stdio::null()).spawn() else {
            return;
        };
        let Some(mut input) = child.stdin.take() else {
            let _ = child.kill();
            let _ = child.wait();
            return;
        };
        if !cancel.register(child) {
            cancel.reap();
            return;
        }
        let stopped = cancel.clone();
        let writer = thread::Builder::new().name("dringg-ringtone-pcm".into()).spawn(move || loop {
            for chunk in audio.samples.chunks(8192) {
                if stopped.stopped() || input.write_all(chunk).is_err() {
                    return;
                }
            }
        });
        let Ok(writer) = writer else {
            cancel.reap();
            return;
        };
        loop {
            if cancel.stopped() || writer.is_finished() || !cancel.running() {
                break;
            }
            thread::park_timeout(Duration::from_millis(20));
        }
        // Kill also unblocks a pipe write if the audio server stopped consuming samples.
        cancel.reap();
        let _ = writer.join();
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sleeping_child() -> std::process::Child {
        let mut command = std::process::Command::new(std::env::current_exe().unwrap());
        command.args(["--ignored", "--exact", "ringtone::tests::sleeping_player"]);
        command
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null());
        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt;
            command.creation_flags(0x0800_0000); // CREATE_NO_WINDOW: the test child has no visible console.
        }
        command.spawn().unwrap()
    }

    fn assert_killed_without_supervisor(run: &process::Run) {
        let deadline = std::time::Instant::now() + std::time::Duration::from_secs(2);
        while run.running() && std::time::Instant::now() < deadline {
            std::thread::sleep(std::time::Duration::from_millis(10));
        }
        let still_running = run.running();
        // Always clean up, including a failing assertion; this is the worker's eventual reaping step.
        let status = run.reap().unwrap();
        assert!(!still_running, "stop must kill the player before its supervisor runs again");
        assert!(!status.success());
    }

    #[test]
    fn stop_kills_player_without_waiting_for_supervisor() {
        let run = process::Run::default();
        assert!(run.register(sleeping_child()));
        run.stop();
        assert_killed_without_supervisor(&run);
    }

    #[test]
    fn stop_during_spawn_kills_child_before_audio_is_written() {
        let run = process::Run::default();
        run.stop();
        assert!(!run.register(sleeping_child()));
        assert_killed_without_supervisor(&run);
    }

    #[test]
    #[ignore = "subprocess fixture for ringtone cancellation tests"]
    fn sleeping_player() {
        std::thread::sleep(std::time::Duration::from_secs(30));
    }

    #[test]
    fn embedded_ringtone_is_nonempty_pcm16() {
        let audio = pcm(RINGTONE).unwrap();
        assert!(audio.rate >= 8000 && audio.rate <= 192_000);
        assert!((1..=2).contains(&audio.channels));
        assert!(audio.samples.len() > audio.rate as usize * usize::from(audio.channels) * 2);
    }

    #[test]
    fn wave_reader_rejects_truncated_and_non_pcm_audio() {
        for n in [0, 4, 11, 12, RINGTONE.len() - 1] {
            assert!(pcm(&RINGTONE[..n]).is_err());
        }
        let mut wav = RINGTONE.to_vec();
        let fmt = wav.windows(4).position(|w| w == b"fmt ").unwrap();
        wav[fmt + 8] = 3; // IEEE float, which must not be streamed as PCM16.
        assert!(pcm(&wav).is_err());
    }

    #[test]
    fn wave_reader_skips_padded_metadata() {
        let mut wav = RINGTONE.to_vec();
        wav.splice(12..12, *b"JUNK\x01\x00\x00\x00x\x00");
        let length = (wav.len() as u32 - 8).to_le_bytes();
        wav[4..8].copy_from_slice(&length);
        let original = pcm(RINGTONE).unwrap();
        let with_metadata = pcm(&wav).unwrap();
        assert_eq!(original.samples, with_metadata.samples);
        assert_eq!(original.rate, with_metadata.rate);
        assert_eq!(original.channels, with_metadata.channels);
    }
}
