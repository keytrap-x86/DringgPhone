/// Choice of audio device for capture or playback.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum AudioDeviceSelection {
    /// Follow the system default (re-evaluated on refresh).
    SystemDefault,
    /// A device id from the core's list; valid only until the next device-list change.
    Device(i32),
}

/// An audio device of the core's cached list.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub struct AudioDevice {
    /// Index into the list; stable only until the next `Event::AudioDevicesChanged`.
    pub id: i32,
    pub name: String,
    /// Backend name, e.g. "CoreAudio", "WASAPI", "ALSA".
    pub driver: String,
    pub input_channels: i32,
    pub output_channels: i32,
    pub is_default_input: bool,
    pub is_default_output: bool,
}

/// RTP counters of a live call.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Default)]
pub struct CallStatistics {
    pub duration_ms: u32,
    pub rx_packets: u64,
    pub tx_packets: u64,
    pub rx_lost: u64,
    pub rx_jitter_microseconds: u32,
    pub rtt_microseconds: u32,
}
