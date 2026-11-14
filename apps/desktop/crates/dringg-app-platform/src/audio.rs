//! Audio hot-plug (`AudioHardwareSource`) and the microphone-permission probe.
//!
//! Hot-plug, decided: POLLING on every OS. A Windows `IMMNotificationClient` is a COM object we would have to
//! implement by hand with windows-sys (vtable, reference counting, apartment rules) — not reasonable for this slice;
//! PipeWire/ALSA/udev on Linux would need more crates. Instead [`PollingAudioHardwareSource`] fires every ~3 s, but
//! ONLY while armed (`set_active(true)`: the Audio settings pane is open or a call is live); the app then calls
//! `AudioDeviceModel::hardware_changed` = the core's `dg_audio_refresh_devices` ("cheap and may be called at any time";
//! it emits `AUDIO_DEVICES_CHANGED` only when something changed) + a re-read. Idle: the thread sleeps on a condvar.
//! Verification: RUN on macOS and in the Linux container (unit tests); TYPE-CHECKED for windows-msvc.
//!
//! Microphone access ([`microphone_access`]):
//! | OS | Probe | Verification |
//! |---|---|---|
//! | Windows | registry `…\CapabilityAccessManager\ConsentStore\microphone` value `Value` in HKLM (device switch) and HKCU (user switch), and `…\microphone\NonPackaged` in HKCU ("Let desktop apps access your microphone"); "Deny" in any = off → notice with a button opening `ms-settings:privacy-microphone` | decision RUN (unit tests); registry read TYPE-CHECKED, UNVERIFIED AT RUNTIME |
//! | Linux | nothing to probe: no OS-level microphone permission for unsandboxed apps (a Flatpak would go through the portal) | – |
//! | macOS (development) | not probed: the engine runs with `--null-audio` in development runs and must never trigger the owner's permission prompt | – |

use dringg_app_core::platform::AudioHardwareSource;
use std::sync::{Arc, Condvar, Mutex};
use std::time::Duration;

type Cb = Arc<dyn Fn() + Send + Sync>;

#[derive(Default)]
struct State {
    callback: Option<Cb>,
    active: bool,
    stopped: bool,
    thread: bool,
}

/// Fires its callback every `period` while active (see the module docs).
pub struct PollingAudioHardwareSource {
    period: Duration,
    state: Arc<(Mutex<State>, Condvar)>,
}

impl PollingAudioHardwareSource {
    pub fn new(period: Duration) -> Self {
        PollingAudioHardwareSource { period, state: Arc::default() }
    }

    /// Arms (the Audio pane is open or a call is live) or disarms polling.
    pub fn set_active(&self, active: bool) {
        let (m, cv) = &*self.state;
        if let Ok(mut s) = m.lock() {
            if s.active != active {
                s.active = active;
                cv.notify_all();
            }
        }
    }

    pub fn is_active(&self) -> bool {
        self.state.0.lock().map(|s| s.active && s.callback.is_some()).unwrap_or(false)
    }

    fn spawn(&self) {
        let state = self.state.clone();
        let period = self.period;
        let _ = std::thread::Builder::new().name("dringg-audio-poll".into()).spawn(move || {
            let (m, cv) = &*state;
            let Ok(mut s) = m.lock() else { return };
            loop {
                if s.stopped {
                    s.thread = false;
                    return;
                }
                if !(s.active && s.callback.is_some()) {
                    s = match cv.wait(s) {
                        Ok(g) => g,
                        Err(_) => return,
                    };
                    continue;
                }
                let (g, _) = match cv.wait_timeout(s, period) {
                    Ok(r) => r,
                    Err(_) => return,
                };
                s = g;
                if s.active && !s.stopped {
                    if let Some(cb) = s.callback.clone() {
                        drop(s);
                        cb();
                        s = match m.lock() {
                            Ok(g) => g,
                            Err(_) => return,
                        };
                    }
                }
            }
        });
    }
}

impl AudioHardwareSource for PollingAudioHardwareSource {
    fn start(&self, callback: Box<dyn Fn() + Send + Sync>) {
        let need_thread = {
            let Ok(mut s) = self.state.0.lock() else { return };
            s.callback = Some(Arc::from(callback));
            s.stopped = false;
            !std::mem::replace(&mut s.thread, true)
        };
        if need_thread {
            self.spawn();
        }
        self.state.1.notify_all();
    }
    fn stop(&self) {
        if let Ok(mut s) = self.state.0.lock() {
            s.callback = None;
            s.stopped = true;
        }
        self.state.1.notify_all();
    }
}

impl Drop for PollingAudioHardwareSource {
    fn drop(&mut self) {
        self.stop();
    }
}

/// What the Audio pane says about microphone access.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum MicrophoneAccess {
    Allowed,
    /// Off in the OS privacy settings: a notice and a button opening `settings_uri`.
    Denied { notice: &'static str, detail: &'static str, settings_uri: &'static str },
    /// Nothing to probe on this OS.
    NotApplicable,
}

pub const WINDOWS_MIC_SETTINGS: &str = "ms-settings:privacy-microphone";

/// Windows decision from the three `Value` strings (None = missing).
pub fn decide_windows_microphone(device: Option<&str>, user: Option<&str>, desktop_apps: Option<&str>) -> MicrophoneAccess {
    let deny = |v: Option<&str>| v.map(|s| s.trim().eq_ignore_ascii_case("Deny")).unwrap_or(false);
    let detail = if deny(device) {
        "Microphone access for this device is turned off."
    } else if deny(user) {
        "Microphone access is turned off for your account."
    } else if deny(desktop_apps) {
        "\u{201C}Let desktop apps access your microphone\u{201D} is turned off."
    } else {
        return MicrophoneAccess::Allowed;
    };
    MicrophoneAccess::Denied { notice: "Microphone access is off in Windows settings", detail, settings_uri: WINDOWS_MIC_SETTINGS }
}

/// The probe of this OS.
pub fn microphone_access() -> MicrophoneAccess {
    #[cfg(windows)]
    {
        use crate::registry_model::{MIC_CONSENT_KEY, MIC_CONSENT_NONPACKAGED_KEY};
        use crate::win::{read_string, Hive};
        decide_windows_microphone(
            read_string(Hive::LocalMachine, MIC_CONSENT_KEY, Some("Value")).as_deref(),
            read_string(Hive::CurrentUser, MIC_CONSENT_KEY, Some("Value")).as_deref(),
            read_string(Hive::CurrentUser, MIC_CONSENT_NONPACKAGED_KEY, Some("Value")).as_deref(),
        )
    }
    #[cfg(not(windows))]
    {
        MicrophoneAccess::NotApplicable
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::time::Instant;

    #[test]
    fn polls_only_while_active() {
        let src = PollingAudioHardwareSource::new(Duration::from_millis(10));
        let n = Arc::new(AtomicUsize::new(0));
        let n2 = n.clone();
        src.start(Box::new(move || {
            n2.fetch_add(1, Ordering::SeqCst);
        }));
        std::thread::sleep(Duration::from_millis(80));
        assert_eq!(n.load(Ordering::SeqCst), 0, "idle: no polling");
        src.set_active(true);
        let t = Instant::now();
        while n.load(Ordering::SeqCst) < 3 && t.elapsed() < Duration::from_secs(5) {
            std::thread::sleep(Duration::from_millis(5));
        }
        assert!(n.load(Ordering::SeqCst) >= 3);
        src.set_active(false);
        std::thread::sleep(Duration::from_millis(30));
        let after = n.load(Ordering::SeqCst);
        std::thread::sleep(Duration::from_millis(80));
        assert_eq!(n.load(Ordering::SeqCst), after, "disarmed");
        src.stop();
        assert!(!src.is_active());
    }

    #[test]
    fn windows_microphone_decision_table() {
        assert_eq!(decide_windows_microphone(None, None, None), MicrophoneAccess::Allowed);
        assert_eq!(decide_windows_microphone(Some("Allow"), Some("Allow"), Some("Allow")), MicrophoneAccess::Allowed);
        for (d, u, n, detail) in [
            (Some("Deny"), Some("Allow"), None, "for this device"),
            (Some("Allow"), Some("deny"), None, "for your account"),
            (None, None, Some("Deny"), "desktop apps"),
        ] {
            match decide_windows_microphone(d, u, n) {
                MicrophoneAccess::Denied { notice, detail: got, settings_uri } => {
                    assert_eq!(notice, "Microphone access is off in Windows settings");
                    assert!(got.contains(detail), "{got}");
                    assert_eq!(settings_uri, "ms-settings:privacy-microphone");
                }
                other => panic!("{other:?}"),
            }
        }
    }

    #[test]
    #[cfg(not(windows))]
    fn nothing_to_probe_here() {
        assert_eq!(microphone_access(), MicrophoneAccess::NotApplicable);
    }
}
