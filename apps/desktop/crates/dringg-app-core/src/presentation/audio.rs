//! Audio device choice: a saved preference (by name and driver, never by the core's index) mapped onto the core's
//! current device list. Ported from `AudioPreference.swift`.

use super::text::sanitize;
use crate::domain::*;
use crate::platform::{AppIdentity, Preferences};

/// A device as the user chose it: by name and driver, never by the core's index (indices change on every refresh).
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub struct AudioDeviceKey {
    pub name: String,
    pub driver: String,
}

impl AudioDeviceKey {
    pub fn new(name: impl Into<String>, driver: impl Into<String>) -> Self {
        AudioDeviceKey { name: name.into(), driver: driver.into() }
    }
    pub fn of(d: &AudioDevice) -> Self {
        Self::new(d.name.clone(), d.driver.clone())
    }
    pub fn matches(&self, d: &AudioDevice) -> bool {
        d.name == self.name && d.driver == self.driver
    }
    /// "driver<US>name" (U+001F cannot appear in a device name the core returns: control characters are repaired).
    fn encode(&self) -> String {
        format!("{}\u{1F}{}", self.driver, self.name)
    }
    fn decode(s: &str) -> Option<AudioDeviceKey> {
        let (driver, name) = s.split_once('\u{1F}')?;
        (!name.is_empty()).then(|| AudioDeviceKey::new(name, driver))
    }
}

/// The saved choice. `None` = "System default". A saved device that is currently absent is kept, so it is used again as
/// soon as it is plugged back in.
#[derive(Clone, Debug, PartialEq, Eq, Default)]
pub struct AudioPreference {
    pub input: Option<AudioDeviceKey>,
    pub output: Option<AudioDeviceKey>,
}

impl AudioPreference {
    const INPUT_KEY: &'static str = "audioInput";
    const OUTPUT_KEY: &'static str = "audioOutput";

    /// An unreadable value is "System default".
    pub fn load(prefs: &dyn Preferences, identity: &AppIdentity) -> AudioPreference {
        let read = |k: &str| prefs.get_string(&identity.pref_key(k)).and_then(|s| AudioDeviceKey::decode(&s));
        AudioPreference { input: read(Self::INPUT_KEY), output: read(Self::OUTPUT_KEY) }
    }

    pub fn save(&self, prefs: &dyn Preferences, identity: &AppIdentity) {
        for (k, v) in [(Self::INPUT_KEY, &self.input), (Self::OUTPUT_KEY, &self.output)] {
            match v {
                Some(key) => prefs.set_string(&identity.pref_key(k), &key.encode()),
                None => prefs.remove(&identity.pref_key(k)),
            }
        }
    }
}

/// What to ask the core for, given the saved preference and the current device list.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SelectionPlan {
    pub capture: AudioDeviceSelection,
    pub playback: AudioDeviceSelection,
    /// Saved devices that are not in the list now (the system default is used meanwhile).
    pub missing_input: Option<AudioDeviceKey>,
    pub missing_output: Option<AudioDeviceKey>,
}

pub fn resolve(p: &AudioPreference, devices: &[AudioDevice]) -> SelectionPlan {
    let pick = |key: &Option<AudioDeviceKey>, usable: &dyn Fn(&AudioDevice) -> bool| match key {
        None => (AudioDeviceSelection::SystemDefault, None),
        Some(k) => match devices.iter().find(|d| usable(d) && k.matches(d)) {
            Some(d) => (AudioDeviceSelection::Device(d.id), None),
            None => (AudioDeviceSelection::SystemDefault, Some(k.clone())),
        },
    };
    let i = pick(&p.input, &|d| d.input_channels > 0);
    let o = pick(&p.output, &|d| d.output_channels > 0);
    SelectionPlan { capture: i.0, playback: o.0, missing_input: i.1, missing_output: o.1 }
}

/// Visible notices for saved devices that are absent. Device names are untrusted: sanitised.
pub fn notices(plan: &SelectionPlan) -> Vec<String> {
    let mut n = Vec::new();
    if let Some(k) = &plan.missing_input {
        n.push(format!("Microphone \u{201C}{}\u{201D} is not connected. The system default is used until it is back.", sanitize(&k.name, 128)));
    }
    if let Some(k) = &plan.missing_output {
        n.push(format!("Speaker \u{201C}{}\u{201D} is not connected. The system default is used until it is back.", sanitize(&k.name, 128)));
    }
    n
}

/// One entry of a picker.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AudioChoice {
    /// `None` = "System default".
    pub key: Option<AudioDeviceKey>,
    pub title: String,
    /// False for a saved device that is not connected now (shown struck-through with a hint).
    pub connected: bool,
}

impl AudioChoice {
    pub fn id(&self) -> String {
        self.key.as_ref().map(|k| format!("{}\u{1F}{}", k.driver, k.name)).unwrap_or_else(|| "default".to_string())
    }

    /// "System default (current name)" first, then the connected devices, then the saved-but-absent device.
    pub fn choices(devices: &[AudioDevice], saved: Option<&AudioDeviceKey>, input: bool) -> Vec<AudioChoice> {
        let usable: Vec<&AudioDevice> = devices.iter().filter(|d| if input { d.input_channels > 0 } else { d.output_channels > 0 }).collect();
        let current = usable.iter().find(|d| if input { d.is_default_input } else { d.is_default_output });
        let title = |n: &str| sanitize(n, 128);
        let mut out = vec![AudioChoice {
            key: None,
            title: current.map(|d| format!("System default ({})", title(&d.name))).unwrap_or_else(|| "System default".to_string()),
            connected: true,
        }];
        for d in &usable {
            out.push(AudioChoice { key: Some(AudioDeviceKey::of(d)), title: title(&d.name), connected: true });
        }
        if let Some(s) = saved {
            if !usable.iter().any(|d| s.matches(d)) {
                out.push(AudioChoice { key: Some(s.clone()), title: format!("{} (not connected)", title(&s.name)), connected: false });
            }
        }
        out
    }
}

#[cfg(test)]
pub(crate) mod tests {
    use super::*;
    use crate::platform::InMemoryPreferences;

    pub fn dev(id: i32, name: &str, driver: &str, inp: i32, out: i32, di: bool, d_out: bool) -> AudioDevice {
        AudioDevice { id, name: name.into(), driver: driver.into(), input_channels: inp, output_channels: out, is_default_input: di, is_default_output: d_out }
    }
    pub fn devices() -> Vec<AudioDevice> {
        vec![
            dev(0, "Built-in Mic", "WASAPI", 2, 0, true, false),
            dev(1, "Built-in Speakers", "WASAPI", 0, 2, false, true),
            dev(2, "USB Headset", "WASAPI", 1, 2, false, false),
        ]
    }

    // From AudioTests.testResolveByNameAndDriverNotIndex.
    #[test]
    fn resolve_by_name_and_driver_not_index() {
        let p = AudioPreference { input: Some(AudioDeviceKey::new("USB Headset", "WASAPI")), output: Some(AudioDeviceKey::new("USB Headset", "WASAPI")) };
        let plan = resolve(&p, &devices());
        assert_eq!((plan.capture, plan.playback), (AudioDeviceSelection::Device(2), AudioDeviceSelection::Device(2)));
        // The same device at another index after a refresh.
        let shuffled = vec![devices()[2].clone(), AudioDevice { id: 1, ..devices()[0].clone() }];
        let shuffled: Vec<AudioDevice> = shuffled.into_iter().enumerate().map(|(i, d)| AudioDevice { id: i as i32 + 5, ..d }).collect();
        assert_eq!(resolve(&p, &shuffled).capture, AudioDeviceSelection::Device(5));
        // Another driver with the same name is a different device.
        let other = AudioPreference { input: Some(AudioDeviceKey::new("USB Headset", "ALSA")), output: None };
        assert_eq!(resolve(&other, &devices()).capture, AudioDeviceSelection::SystemDefault);
        assert_eq!(resolve(&AudioPreference::default(), &devices()).capture, AudioDeviceSelection::SystemDefault);
    }

    // From testMissingDeviceFallsBackToDefaultWithNoticeAndKeepsPreference.
    #[test]
    fn missing_device_falls_back_to_default_with_notice() {
        let p = AudioPreference { input: Some(AudioDeviceKey::new("Gone Mic", "WASAPI")), output: Some(AudioDeviceKey::new("Gone \u{202E}Speaker", "WASAPI")) };
        let plan = resolve(&p, &devices());
        assert_eq!((plan.capture, plan.playback), (AudioDeviceSelection::SystemDefault, AudioDeviceSelection::SystemDefault));
        let n = notices(&plan);
        assert_eq!(n.len(), 2);
        assert!(n[0].contains("Gone Mic") && n[0].contains("not connected"));
        assert!(n[1].contains("Gone Speaker") && !n[1].contains('\u{202E}'), "device names are untrusted");
        assert!(notices(&resolve(&AudioPreference::default(), &devices())).is_empty());
    }

    // From testDirectionIsRespected.
    #[test]
    fn direction_is_respected() {
        let speaker_as_input = AudioPreference { input: Some(AudioDeviceKey::new("Built-in Speakers", "WASAPI")), output: None };
        let plan = resolve(&speaker_as_input, &devices());
        assert_eq!(plan.capture, AudioDeviceSelection::SystemDefault, "an output-only device cannot be the microphone");
        assert!(plan.missing_input.is_some());
    }

    // From testChoicesListDefaultFirstAndStrikesMissing.
    #[test]
    fn choices_list_default_first_and_strikes_missing() {
        let c = AudioChoice::choices(&devices(), None, true);
        let titles: Vec<_> = c.iter().map(|c| c.title.as_str()).collect();
        assert_eq!(titles, ["System default (Built-in Mic)", "Built-in Mic", "USB Headset"], "only input-capable devices");
        assert!(c[0].key.is_none() && c[0].connected);
        let o = AudioChoice::choices(&devices(), None, false);
        assert_eq!(o[0].title, "System default (Built-in Speakers)");
        let gone = AudioDeviceKey::new("Gone", "WASAPI");
        let with_missing = AudioChoice::choices(&devices(), Some(&gone), true);
        let last = with_missing.last().unwrap();
        assert_eq!((last.title.as_str(), last.connected, last.key.clone()), ("Gone (not connected)", false, Some(gone)));
        assert_eq!(AudioChoice::choices(&[], None, true)[0].title, "System default");
        assert_eq!(c[0].id(), "default");
        assert_ne!(c[1].id(), c[2].id());
    }

    // From testPreferencePersistenceUsesBundleDerivedKey.
    #[test]
    fn preference_persistence_uses_identity_derived_keys() {
        let m = InMemoryPreferences::new();
        let dev_id = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
        assert_eq!(AudioPreference::load(&m, &dev_id), AudioPreference::default());
        let p = AudioPreference { input: Some(AudioDeviceKey::new("Mic: one", "WASAPI")), output: None };
        p.save(&m, &dev_id);
        assert_eq!(AudioPreference::load(&m, &dev_id), p);
        assert_eq!(AudioPreference::load(&m, &AppIdentity::production()), AudioPreference::default(), "other ids do not share it");
        AudioPreference::default().save(&m, &dev_id);
        assert_eq!(AudioPreference::load(&m, &dev_id), AudioPreference::default());
        assert!(m.is_empty(), "system default stores nothing");
        m.set_string(&dev_id.pref_key("audioInput"), "garbage-without-separator");
        assert_eq!(AudioPreference::load(&m, &dev_id).input, None, "unreadable value = system default");
    }
}
