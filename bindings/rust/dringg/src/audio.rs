//! Audio devices (`dg_audio_*`).

use dringg_sys::*;
use std::ffi::c_char;

use crate::{
    engine::Engine,
    error::{check, Error, ErrorCode, Result},
    fixed::get_fixed,
};

/// Choice of audio device for capture or playback.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum DeviceSelection {
    /// Follow the system default (re-evaluated on refresh): `DG_AUDIO_DEVICE_DEFAULT`.
    SystemDefault,
    /// A device id from [`Engine::audio_devices`]; valid only until the next
    /// `Event::AudioDevicesChanged` (the core remembers a selection by name and driver, but
    /// ids are list indices).
    Device(i32),
}

impl DeviceSelection {
    pub(crate) fn from_raw(v: i32) -> Self {
        if v == DG_AUDIO_DEVICE_DEFAULT {
            Self::SystemDefault
        } else {
            Self::Device(v)
        }
    }
    pub(crate) fn raw(self) -> i32 {
        match self {
            Self::SystemDefault => DG_AUDIO_DEVICE_DEFAULT,
            Self::Device(v) => v,
        }
    }
}

/// An audio device of the core's cached list.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AudioDevice {
    /// Index into the list; stable only until the next `Event::AudioDevicesChanged`.
    pub id: i32,
    /// Complete UTF-8 name, not limited by the legacy ABI name[128] field.
    pub name: String,
    /// Backend name, e.g. `"CoreAudio"`, `"ALSA"`.
    pub driver: String,
    /// > 0 => usable as capture device.
    pub input_channels: i32,
    /// > 0 => usable as playback device.
    pub output_channels: i32,
    /// The one device used when capture is `SystemDefault`.
    pub is_default_input: bool,
    pub is_default_output: bool,
}

impl AudioDevice {
    /// The selection that picks this device.
    pub fn selection(&self) -> DeviceSelection {
        DeviceSelection::Device(self.id)
    }
}

impl From<&dg_audio_device> for AudioDevice {
    fn from(c: &dg_audio_device) -> Self {
        Self {
            id: c.id,
            name: get_fixed(&c.name),
            driver: get_fixed(&c.driver),
            input_channels: c.input_channels,
            output_channels: c.output_channels,
            is_default_input: c.is_default_input != 0,
            is_default_output: c.is_default_output != 0,
        }
    }
}

fn read_full_device(mut read: impl FnMut(&mut dg_audio_device, &mut [c_char], &mut u32) -> Result<()>) -> Result<AudioDevice> {
    let mut name = vec![0; 256];
    // Hotplug can change the required size between retries; keep the read bounded.
    for _ in 0..4 {
        let mut d = dg_audio_device::default();
        let mut required = 0;
        match read(&mut d, &mut name, &mut required) {
            Ok(()) => {
                let mut device = AudioDevice::from(&d);
                device.name = get_fixed(&name);
                return Ok(device);
            }
            Err(e) if e.code == ErrorCode::Limit && required as usize > name.len() => name.resize(required as usize, 0),
            Err(e) => return Err(e),
        }
    }
    Err(Error::binding(ErrorCode::Limit, "audio device name kept changing during enumeration"))
}

impl Engine {
    /// The core's cached device list (taken at engine start and after each
    /// [`refresh_audio_devices`](Engine::refresh_audio_devices) that changed it). Enumeration
    /// never opens a microphone. With `null_audio` the list is still the system's real device
    /// list (possibly empty). Tolerates the list shrinking while it is read: a not-found
    /// mid-way ends the list.
    pub fn audio_devices(&self) -> Result<Vec<AudioDevice>> {
        let mut count: u32 = 0;
        self.with(|h| check(unsafe { dg_audio_device_count(h, &mut count) }))?;
        let mut out = Vec::with_capacity(count.min(1024) as usize);
        for index in 0..count {
            let device = read_full_device(|d, name, required| self.with(|h| check(unsafe {
                dg_audio_device_get_full(h, index, d, name.as_mut_ptr(), name.len() as u32, required)
            })));
            match device {
                Ok(device) => out.push(device),
                Err(e) if e.code == ErrorCode::NotFound => break,
                Err(e) => return Err(e),
            }
        }
        Ok(out)
    }

    /// Alias of [`Engine::audio_devices`].
    pub fn devices(&self) -> Result<Vec<AudioDevice>> {
        self.audio_devices()
    }

    /// Selects capture and playback device together; both are validated first and on failure
    /// nothing changes. A capture id needs `input_channels > 0`, a playback id
    /// `output_channels > 0` (`InvalidArgument` otherwise, as for ids below -1); ids beyond
    /// the list are `NotFound`.
    ///
    /// Applies immediately: while the sound device is open (or opening, or failed) the core
    /// closes it and reopens the new devices off the engine thread (brief audio gap;
    /// `Event::AudioState` Opening, then Open or Failed; a failed reopen is reported by that
    /// event, not by the return value). With `null_audio` the selection is validated and
    /// remembered but no sound device is opened. The selection lasts for the engine's
    /// lifetime.
    pub fn set_audio_devices(&self, capture: DeviceSelection, playback: DeviceSelection) -> Result<()> {
        self.with(|h| check(unsafe { dg_audio_set_devices(h, capture.raw(), playback.raw()) }))
    }

    /// Alias of [`Engine::set_audio_devices`].
    pub fn set_devices(&self, capture: DeviceSelection, playback: DeviceSelection) -> Result<()> {
        self.set_audio_devices(capture, playback)
    }

    /// The current `(capture, playback)` selection; `SystemDefault` when following the default.
    pub fn selected_audio_devices(&self) -> Result<(DeviceSelection, DeviceSelection)> {
        let (mut cap, mut play) = (0i32, 0i32);
        self.with(|h| check(unsafe { dg_audio_get_devices(h, &mut cap, &mut play) }))?;
        Ok((DeviceSelection::from_raw(cap), DeviceSelection::from_raw(play)))
    }

    /// Alias of [`Engine::selected_audio_devices`].
    pub fn selected_devices(&self) -> Result<(DeviceSelection, DeviceSelection)> {
        self.selected_audio_devices()
    }

    /// Re-enumerates the system's devices and re-resolves the selection. The core has no
    /// device-change notification on any backend: call this when the OS reports a change (it
    /// is cheap and may be called at any time). A selected device that disappeared falls back
    /// to the system default. Emits `Event::AudioDevicesChanged` when the list or the
    /// effective devices changed, and not otherwise. While the core is opening the sound
    /// device the re-enumeration is deferred until that open returned (the event follows
    /// then); until then [`audio_devices`](Engine::audio_devices) returns the previous list.
    pub fn refresh_audio_devices(&self) -> Result<()> {
        self.with(|h| check(unsafe { dg_audio_refresh_devices(h) }))
    }

    /// Alias of [`Engine::refresh_audio_devices`].
    pub fn refresh_devices(&self) -> Result<()> {
        self.refresh_audio_devices()
    }

    /// Tells the core whether the app's audio session is active. Only for an engine created with
    /// [`AudioSessionMode::AppControlled`](crate::AudioSessionMode::AppControlled); in `Automatic`
    /// mode it fails with `InvalidState`. The session starts inactive.
    ///
    /// iOS rule (docs/architecture/mobile-lifecycle.md): create the engine with `AppControlled`;
    /// call `set_audio_session_active(true)` ONLY from CallKit's `didActivate` and `(false)` from
    /// `didDeactivate`; never in `Automatic` mode. A restart (interruption ended, media services
    /// reset) is `false` followed by `true`.
    ///
    /// `true` lets the core open the sound device; if a call needs it now
    /// (`AudioState::WaitingForSession` was reported) the open starts at once, off the engine
    /// thread (`Opening`, then `Open` or `Failed`). `false` detaches the device from the calls
    /// at once; calls continue on the core's internal clock (RTP keeps flowing, held calls stay
    /// held, no SIP message) and `WaitingForSession` is reported while a call still needs
    /// audio. Idempotent; never blocks on the device. With `null_audio` it succeeds and has no
    /// effect.
    pub fn set_audio_session_active(&self, active: bool) -> Result<()> {
        self.with(|h| check(unsafe { dg_audio_session_set_active(h, active as i32) }))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn full_name_survives_buffer_growth_and_comes_with_matching_metadata() {
        let expected = format!("Sortie audio de l’ordinateur distant — {} USB", "Écouteurs ".repeat(40));
        let mut calls = 0;
        let device = read_full_device(|d, name, required| {
            calls += 1;
            *required = (expected.len() + 1) as u32;
            if name.len() < *required as usize {
                d.id = 99; // An unsuccessful read's metadata must not escape.
                return Err(Error::binding(ErrorCode::Limit, "buffer too small"));
            }
            d.id = 7;
            d.output_channels = 2;
            for (slot, byte) in name.iter_mut().zip(expected.bytes().chain(std::iter::once(0))) {
                *slot = byte as c_char;
            }
            Ok(())
        }).unwrap();
        assert_eq!(calls, 2);
        assert_eq!(device.id, 7);
        assert_eq!(device.output_channels, 2);
        assert_eq!(device.name, expected);
    }

    #[test]
    fn a_disconnected_device_is_not_returned_with_a_stale_name() {
        let error = read_full_device(|_, _, _| Err(Error::binding(ErrorCode::NotFound, "disconnected"))).unwrap_err();
        assert_eq!(error.code, ErrorCode::NotFound);
    }
}
