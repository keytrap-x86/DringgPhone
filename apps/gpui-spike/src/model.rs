//! The spike's UI state as a pure projection of core events (no NSH types):
//! tested with plain `cargo test`, and mirrored into NSH signals by `lib.rs`.
use dringg::{CallId, CallState, Event, MediaState, RegistrationState};

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Model {
    /// "Not configured", "Registering…", "Registered", "Failed: 403 Forbidden", ...
    pub account_status: String,
    pub registered: bool,
    /// The one call this spike tracks.
    pub call: Option<CallId>,
    /// "Idle", "Dialing", "Ringing", "Active, media flowing (opus/48000)", "Ended: 200 OK", ...
    pub call_line: String,
    /// Codec of the tracked call once its media is ACTIVE. The core may report
    /// CALL_MEDIA before CALL_STATE ACTIVE (seen live): the line combines both.
    pub media: Option<String>,
}

impl Default for Model {
    fn default() -> Self {
        Self { account_status: "Not configured".into(), registered: false, call: None, call_line: "Idle".into(), media: None }
    }
}

impl Model {
    pub fn apply(&mut self, event: &Event) {
        match event {
            Event::Registration { state, sip_status, reason, .. } => {
                self.registered = *state == RegistrationState::Registered;
                self.account_status = match state {
                    RegistrationState::InProgress => "Registering…".into(),
                    RegistrationState::Registered => "Registered".into(),
                    RegistrationState::Failed => format!("Failed: {sip_status} {reason}").trim_end().into(),
                    RegistrationState::None => "Not registered".into(),
                    RegistrationState::Unknown(v) => format!("Unknown state {v}"),
                };
            }
            Event::CallState { call, state, sip_status, reason, .. } if Some(*call) == self.call || self.call.is_none() => {
                self.call = Some(*call);
                self.call_line = match state {
                    CallState::Dialing => "Dialing".into(),
                    CallState::Ringing => "Ringing".into(),
                    CallState::Connecting => "Connecting".into(),
                    CallState::Active => match &self.media {
                        Some(codec) => format!("Active, media flowing ({codec})"),
                        None => "Active".into(),
                    },
                    CallState::Incoming => "Incoming".into(),
                    CallState::Ended => {
                        self.call = None;
                        self.media = None;
                        format!("Ended: {sip_status} {reason}").trim_end().into()
                    }
                    other => format!("{other:?}"),
                };
            }
            Event::CallMedia { call, state, codec, .. } if Some(*call) == self.call => {
                self.media = (*state == MediaState::Active).then(|| codec.clone());
                if self.call_line.starts_with("Active") {
                    self.call_line = match &self.media {
                        Some(codec) => format!("Active, media flowing ({codec})"),
                        None => format!("Active, media {state:?}"),
                    };
                }
            }
            _ => {}
        }
    }

    pub fn can_call(&self) -> bool {
        self.registered && self.call.is_none()
    }

    pub fn can_hang_up(&self) -> bool {
        self.call.is_some()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg::{AccountId, CallDirection};

    fn reg(state: RegistrationState, status: i32, reason: &str) -> Event {
        Event::Registration { account: AccountId(1), state, sip_status: status, reason: reason.into() }
    }
    fn call(id: i32, state: CallState) -> Event {
        Event::CallState {
            account: AccountId(1),
            call: CallId(id),
            state,
            direction: CallDirection::Outgoing,
            remote_uri: "sip:600@x".into(),
            sip_status: if state == CallState::Ended { 200 } else { 0 },
            reason: String::new(),
        }
    }

    #[test]
    fn registration_and_call_lifecycle() {
        let mut m = Model::default();
        assert!(!m.can_call());
        m.apply(&reg(RegistrationState::InProgress, 0, ""));
        assert_eq!(m.account_status, "Registering…");
        m.apply(&reg(RegistrationState::Registered, 200, "OK"));
        assert!(m.can_call());
        m.apply(&call(3, CallState::Dialing));
        assert_eq!((m.call, m.call_line.as_str()), (Some(CallId(3)), "Dialing"));
        assert!(!m.can_call() && m.can_hang_up());
        m.apply(&call(3, CallState::Active));
        m.apply(&Event::CallMedia { call: CallId(3), state: MediaState::Active, srtp_active: false, codec: "opus/48000".into() });
        assert_eq!(m.call_line, "Active, media flowing (opus/48000)");
        m.apply(&call(3, CallState::Ended));
        assert_eq!((m.call, m.call_line.as_str()), (None, "Ended: 200"));
        assert_eq!(m.media, None);
        assert!(m.can_call());
    }

    /// Order seen live against Asterisk: CONNECTING, CALL_MEDIA ACTIVE, then CALL_STATE ACTIVE.
    #[test]
    fn media_before_active_is_kept() {
        let mut m = Model::default();
        m.apply(&call(1, CallState::Connecting));
        m.apply(&Event::CallMedia { call: CallId(1), state: MediaState::Active, srtp_active: false, codec: "opus/48000".into() });
        assert_eq!(m.call_line, "Connecting");
        m.apply(&call(1, CallState::Active));
        assert_eq!(m.call_line, "Active, media flowing (opus/48000)");
    }

    #[test]
    fn failure_text() {
        let mut m = Model::default();
        m.apply(&reg(RegistrationState::Failed, 403, "Forbidden"));
        assert_eq!(m.account_status, "Failed: 403 Forbidden");
        assert!(!m.registered);
    }

    #[test]
    fn other_calls_are_ignored_while_one_is_tracked() {
        let mut m = Model::default();
        m.apply(&call(3, CallState::Dialing));
        m.apply(&call(4, CallState::Incoming));
        assert_eq!((m.call, m.call_line.as_str()), (Some(CallId(3)), "Dialing"));
    }
}
