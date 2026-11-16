//! Enums whose values originate from the core. Each has `Unknown(i32)` so a newer core never panics the app.

macro_rules! raw_enum {
    ($(#[$m:meta])* $name:ident { $($(#[$vm:meta])* $v:ident = $n:expr),* $(,)? }) => {
        $(#[$m])*
        #[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
        pub enum $name { $($(#[$vm])* $v,)* /** A value from a newer core, passed through unchanged. */ Unknown(i32) }
        impl $name {
            /// Decodes the core's integer; unknown values are kept.
            pub fn from_raw(raw: i32) -> Self { match raw { $($n => Self::$v,)* other => Self::Unknown(other) } }
            /// The core's integer.
            pub fn raw(self) -> i32 { match self { $(Self::$v => $n,)* Self::Unknown(v) => v } }
        }
    };
}

raw_enum!(Transport { Udp = 0, Tcp = 1, Tls = 2 });
raw_enum!(SrtpMode { Disabled = 0, Optional = 1, Mandatory = 2 });
raw_enum!(RegistrationState { Unregistered = 0, InProgress = 1, Registered = 2, Failed = 3 });
raw_enum!(CallState { Idle = 0, Dialing = 1, Incoming = 2, Ringing = 3, Connecting = 4, Active = 5, Ended = 6 });
raw_enum!(CallDirection { Outgoing = 0, Incoming = 1 });
raw_enum!(MediaState { Inactive = 0, Active = 1, LocalHold = 2, RemoteHold = 3, Error = 4 });
raw_enum!(
    /// Progress of a blind transfer (`dg_transfer_state`). Per transfer the states only move forward.
    TransferState {
        /// Not a transfer event.
        NotATransfer = 0, Requested = 1, Accepted = 2, Progress = 3, Succeeded = 4, Failed = 5
    }
);
raw_enum!(
    /// State of the sound device (`dg_audio_state`), reported by `Event::AudioState`.
    AudioState {
        /// Not an audio-state event (also what an older core decodes to).
        NotAnAudioState = 0, Opening = 1, Open = 2, Failed = 3, Closed = 4, WaitingForSession = 5
    }
);

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn raw_round_trip_keeps_unknown_values() {
        for r in -3..12 {
            assert_eq!(CallState::from_raw(r).raw(), r);
            assert_eq!(MediaState::from_raw(r).raw(), r);
            assert_eq!(TransferState::from_raw(r).raw(), r);
            assert_eq!(AudioState::from_raw(r).raw(), r);
            assert_eq!(Transport::from_raw(r).raw(), r);
        }
        assert_eq!(CallState::from_raw(5), CallState::Active);
        assert_eq!(CallState::from_raw(99), CallState::Unknown(99));
        assert_eq!(AudioState::from_raw(3), AudioState::Failed);
        assert_eq!(TransferState::from_raw(5), TransferState::Failed);
    }
}

/// Global own SIP presence and local incoming-call policy, explicitly opted into by the app.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Hash)]
pub enum Availability {
    #[default]
    Available,
    Busy,
    Away,
    DoNotDisturb,
}
