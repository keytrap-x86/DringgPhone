//! `WakeSource` implementations ("the machine resumed from sleep" -> `NetworkCoordinator::receive_wake`).
//!
//! | OS | Source | Verification |
//! |---|---|---|
//! | Windows | `PowerRegisterSuspendResumeNotification(DEVICE_NOTIFY_CALLBACK)` (powrprof; a callback, no window needed — GPUI exposes no `WM_POWERBROADCAST` hook), fires on `PBT_APMRESUMEAUTOMATIC` / `PBT_APMRESUMESUSPEND` | TYPE-CHECKED for x86_64-pc-windows-msvc, UNVERIFIED AT RUNTIME |
//! | Linux, macOS (development) | [`ClockJumpWakeSource`]: a thread compares the wall clock with `Instant` every 5 s; `Instant` (CLOCK_MONOTONIC on Linux, mach absolute time on macOS) does not advance while suspended, so a wall-clock jump well beyond the monotonic step means the machine slept. logind's `PrepareForSleep` (D-Bus) was not used: `zbus` is in the lock file but not an approved direct dependency. A manual clock change also fires (harmless: one extra network re-check) | decision logic RUN (unit tests); the thread itself not observed across a real suspend |

use dringg_app_core::platform::WakeSource;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant, SystemTime};

/// True when the wall clock advanced more than `threshold` beyond the monotonic clock during one period.
pub fn is_wake_jump(wall_delta: Duration, mono_delta: Duration, threshold: Duration) -> bool {
    wall_delta.saturating_sub(mono_delta) > threshold
}

pub struct ClockJumpWakeSource {
    period: Duration,
    threshold: Duration,
    stop: Mutex<Option<Arc<AtomicBool>>>,
}

impl ClockJumpWakeSource {
    pub fn new() -> Self {
        ClockJumpWakeSource { period: Duration::from_secs(5), threshold: Duration::from_secs(15), stop: Mutex::new(None) }
    }
}

impl Default for ClockJumpWakeSource {
    fn default() -> Self {
        Self::new()
    }
}

impl WakeSource for ClockJumpWakeSource {
    fn start(&self, callback: Box<dyn Fn() + Send + Sync>) {
        let stop = Arc::new(AtomicBool::new(false));
        if let Ok(mut g) = self.stop.lock() {
            if let Some(old) = g.replace(stop.clone()) {
                old.store(true, Ordering::SeqCst);
            }
        }
        let (period, threshold) = (self.period, self.threshold);
        let _ = std::thread::Builder::new().name("dringg-wake".into()).spawn(move || {
            let (mut wall, mut mono) = (SystemTime::now(), Instant::now());
            loop {
                std::thread::sleep(period);
                if stop.load(Ordering::SeqCst) {
                    break;
                }
                let (w, m) = (SystemTime::now(), Instant::now());
                let wd = w.duration_since(wall).unwrap_or_default();
                if is_wake_jump(wd, m - mono, threshold) {
                    callback();
                }
                wall = w;
                mono = m;
            }
        });
    }
    fn stop(&self) {
        if let Ok(mut g) = self.stop.lock() {
            if let Some(s) = g.take() {
                s.store(true, Ordering::SeqCst);
            }
        }
    }
}

#[cfg(windows)]
pub use self::windows::PowerResumeSource;

#[cfg(windows)]
mod windows {
    //! OS APIs: `PowerRegisterSuspendResumeNotification` / `PowerUnregisterSuspendResumeNotification` (powrprof).
    //! TYPE-CHECKED only, UNVERIFIED AT RUNTIME.
    use dringg_app_core::platform::WakeSource;
    use std::sync::Mutex;
    use windows_sys::Win32::System::Power::{PowerRegisterSuspendResumeNotification, PowerUnregisterSuspendResumeNotification, DEVICE_NOTIFY_SUBSCRIBE_PARAMETERS};
    use windows_sys::Win32::UI::WindowsAndMessaging::{DEVICE_NOTIFY_CALLBACK, PBT_APMRESUMEAUTOMATIC, PBT_APMRESUMESUSPEND};

    type Cb = Box<dyn Fn() + Send + Sync>;

    struct Reg {
        handle: *mut core::ffi::c_void,
        params: *mut DEVICE_NOTIFY_SUBSCRIBE_PARAMETERS,
        cb: *mut Cb,
    }
    // SAFETY: the registration handle and the boxed pointers are only used under the mutex and freed once in `stop`.
    unsafe impl Send for Reg {}

    unsafe extern "system" fn on_power(ctx: *const core::ffi::c_void, kind: u32, _setting: *const core::ffi::c_void) -> u32 {
        if kind == PBT_APMRESUMEAUTOMATIC || kind == PBT_APMRESUMESUSPEND {
            // SAFETY: `ctx` is the boxed callback registered in `start`, alive until unregistered.
            let cb = unsafe { &*(ctx as *const Cb) };
            cb();
        }
        0
    }

    #[derive(Default)]
    pub struct PowerResumeSource {
        reg: Mutex<Option<Reg>>,
    }

    impl WakeSource for PowerResumeSource {
        fn start(&self, callback: Cb) {
            self.stop();
            let cb = Box::into_raw(Box::new(callback));
            let params = Box::into_raw(Box::new(DEVICE_NOTIFY_SUBSCRIBE_PARAMETERS { Callback: Some(on_power), Context: cb.cast() }));
            let mut handle: *mut core::ffi::c_void = std::ptr::null_mut();
            // SAFETY: with DEVICE_NOTIFY_CALLBACK the recipient is a pointer to the parameters, kept alive until stop.
            let r = unsafe { PowerRegisterSuspendResumeNotification(DEVICE_NOTIFY_CALLBACK, params.cast(), &mut handle) };
            if r != 0 {
                // SAFETY: registration failed: nothing references the boxes.
                unsafe {
                    drop(Box::from_raw(params));
                    drop(Box::from_raw(cb));
                }
                return;
            }
            if let Ok(mut g) = self.reg.lock() {
                *g = Some(Reg { handle, params, cb });
            }
        }
        fn stop(&self) {
            let Some(reg) = self.reg.lock().ok().and_then(|mut g| g.take()) else { return };
            // SAFETY: unregistering the handle from `start`; afterwards no callback runs and the boxes can be freed.
            unsafe {
                PowerUnregisterSuspendResumeNotification(reg.handle as isize);
                drop(Box::from_raw(reg.params));
                drop(Box::from_raw(reg.cb));
            }
        }
    }
}

/// The wake source of this OS.
pub fn system_wake_source() -> Box<dyn WakeSource> {
    #[cfg(windows)]
    {
        Box::new(PowerResumeSource::default())
    }
    #[cfg(not(windows))]
    {
        Box::new(ClockJumpWakeSource::new())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn jump_decision() {
        let s = Duration::from_secs;
        assert!(!is_wake_jump(s(5), s(5), s(15)), "normal tick");
        assert!(!is_wake_jump(s(6), s(5), s(15)), "small drift / NTP slew");
        assert!(is_wake_jump(s(3600), s(5), s(15)), "an hour asleep");
        assert!(!is_wake_jump(s(0), s(5), s(15)), "clock set back");
        assert!(is_wake_jump(s(21), s(5), s(15)));
    }

    #[test]
    fn start_and_stop_do_not_fire_without_a_jump() {
        let src = ClockJumpWakeSource { period: Duration::from_millis(5), threshold: Duration::from_secs(15), stop: Mutex::new(None) };
        let fired = Arc::new(AtomicBool::new(false));
        let f = fired.clone();
        src.start(Box::new(move || f.store(true, Ordering::SeqCst)));
        std::thread::sleep(Duration::from_millis(50));
        src.stop();
        assert!(!fired.load(Ordering::SeqCst));
    }
}
