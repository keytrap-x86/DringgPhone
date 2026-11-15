//! What the audio picker shows and does. Reads the core's device list, applies the saved preference (by name and driver)
//! at start and after every refresh, reloads when the core reports `AudioDevicesChanged`, and asks the core to refresh
//! when the OS reports a hardware change (`platform::AudioHardwareSource`). No sound is handled here. Ported from
//! `AudioDeviceModel.swift`.

use super::Store;
use crate::i18n::Msg;
use crate::domain::*;
use crate::presentation::audio::{notices, resolve, AudioChoice, AudioDeviceKey, AudioPreference};
use crate::state::AppState;

#[derive(Debug)]
pub struct AudioDeviceModel {
    devices: Vec<AudioDevice>,
    capture: AudioDeviceSelection,
    playback: AudioDeviceSelection,
    preference: AudioPreference,
    notices: Vec<String>,
    error: Option<PresentableError>,
    started: bool,
}

impl AudioDeviceModel {
    pub fn new(store: &Store) -> Self {
        AudioDeviceModel {
            devices: vec![],
            capture: AudioDeviceSelection::SystemDefault,
            playback: AudioDeviceSelection::SystemDefault,
            preference: AudioPreference::load(store.cfg.prefs.as_ref(), &store.cfg.identity),
            notices: vec![],
            error: None,
            started: false,
        }
    }
    pub fn devices(&self) -> &[AudioDevice] {
        &self.devices
    }
    pub fn capture(&self) -> AudioDeviceSelection {
        self.capture
    }
    pub fn playback(&self) -> AudioDeviceSelection {
        self.playback
    }
    pub fn preference(&self) -> &AudioPreference {
        &self.preference
    }
    /// Saved devices that are currently absent (visible notice; the system default is in use).
    pub fn notices(&self) -> &[String] {
        &self.notices
    }
    pub fn error(&self) -> Option<&PresentableError> {
        self.error.as_ref()
    }
    pub fn dismiss_error(&mut self) {
        self.error = None;
    }
    pub fn input_choices(&self) -> Vec<AudioChoice> {
        AudioChoice::choices(&self.devices, self.preference.input.as_ref(), true)
    }
    pub fn output_choices(&self) -> Vec<AudioChoice> {
        AudioChoice::choices(&self.devices, self.preference.output.as_ref(), false)
    }

    /// The engine exists: load devices and apply the saved choice. The caller then starts its hardware source and calls
    /// `hardware_changed` from its callback. Idempotent.
    pub fn engine_started(&mut self, store: &Store) {
        if self.started {
            return;
        }
        self.started = true;
        self.reload(store, false);
    }

    /// Called before the engine is shut down.
    pub fn will_shutdown(&mut self) {
        self.started = false;
    }

    /// Follows `AppState::audio_devices_revision` (the core emitted `AudioDevicesChanged`).
    pub fn needs_reload(&self, old: &AppState, new: &AppState) -> bool {
        self.started && old.audio_devices_revision != new.audio_devices_revision
    }

    /// The OS reported a hardware change: re-enumerate in the core, then reload.
    pub fn hardware_changed(&mut self, store: &Store) {
        if self.started {
            self.reload(store, true);
        }
    }

    fn read_snapshot(store: &Store) -> IntentResult3 {
        store.perform_result(Msg::ActionReadAudioDevices, |c| Ok((c.audio_devices()?, c.selected_audio_devices()?)))
    }

    /// Re-reads the device list (after asking the core to re-enumerate when `refresh_core`), re-applies the saved
    /// preference, publishes the result.
    pub fn reload(&mut self, store: &Store, refresh_core: bool) {
        if refresh_core {
            let _ = store.perform_result(Msg::ActionRefreshAudioDevices, |c| c.refresh_audio_devices()); // best effort
        }
        let Ok((devices, (cap, play))) = Self::read_snapshot(store) else { return };
        let (mut devices, mut cap, mut play) = (devices, cap, play);
        // The core clears a vanished selection to the system default; the saved preference decides what we want.
        let plan = resolve(&self.preference, &devices);
        if plan.capture != cap || plan.playback != play {
            let (c, p) = (plan.capture, plan.playback);
            match store.perform_result(Msg::ActionApplyAudioDevices, |e| e.set_audio_devices(c, p)) {
                Ok(()) => {
                    if let Ok((d, (c2, p2))) = Self::read_snapshot(store) {
                        devices = d;
                        cap = c2;
                        play = p2;
                    }
                }
                Err(e) => self.error = Some(e),
            }
        }
        self.notices = notices(&resolve(&self.preference, &devices));
        self.devices = devices;
        self.capture = cap;
        self.playback = play;
    }

    pub fn select_input(&mut self, store: &Store, key: Option<AudioDeviceKey>) {
        let p = AudioPreference { input: key, output: self.preference.output.clone() };
        self.select(store, p);
    }
    pub fn select_output(&mut self, store: &Store, key: Option<AudioDeviceKey>) {
        let p = AudioPreference { input: self.preference.input.clone(), output: key };
        self.select(store, p);
    }

    /// Applies immediately (also mid-call; the core makes a brief gap) and saves only if the core accepted it.
    fn select(&mut self, store: &Store, p: AudioPreference) {
        self.error = None;
        let plan = resolve(&p, &self.devices);
        let (cap, play) = (plan.capture, plan.playback);
        match store.perform_result(Msg::ActionSelectAudioDevice, |e| e.set_audio_devices(cap, play)) {
            Ok(()) => {
                p.save(store.cfg.prefs.as_ref(), &store.cfg.identity);
                self.preference = p;
                self.reload(store, false);
            }
            Err(e) => {
                self.error = Some(e);
                self.reload(store, false); // the lists may have changed under us
            }
        }
    }
}

type IntentResult3 = Result<(Vec<AudioDevice>, (AudioDeviceSelection, AudioDeviceSelection)), PresentableError>;
