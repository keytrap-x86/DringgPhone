use std::sync::Mutex;

/// OS notifications that audio hardware was plugged or unplugged (WASAPI `IMMNotificationClient`, PipeWire/ALSA/udev).
/// The platform crate debounces a burst into one callback; the app then asks the engine to re-enumerate.
pub trait AudioHardwareSource: Send + Sync {
    fn start(&self, callback: Box<dyn Fn() + Send + Sync>);
    fn stop(&self);
}

#[derive(Default)]
pub struct FakeAudioHardwareSource {
    cb: Mutex<Option<Box<dyn Fn() + Send + Sync>>>,
}

impl FakeAudioHardwareSource {
    pub fn new() -> Self {
        Self::default()
    }
    pub fn fire(&self) {
        if let Ok(g) = self.cb.lock() {
            if let Some(cb) = g.as_ref() {
                cb();
            }
        }
    }
    pub fn is_started(&self) -> bool {
        self.cb.lock().map(|g| g.is_some()).unwrap_or(false)
    }
}

impl AudioHardwareSource for FakeAudioHardwareSource {
    fn start(&self, callback: Box<dyn Fn() + Send + Sync>) {
        if let Ok(mut g) = self.cb.lock() {
            *g = Some(callback);
        }
    }
    fn stop(&self) {
        if let Ok(mut g) = self.cb.lock() {
            *g = None;
        }
    }
}
