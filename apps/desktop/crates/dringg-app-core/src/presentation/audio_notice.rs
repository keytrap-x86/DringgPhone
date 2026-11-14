//! The notice about the sound device ("Connecting audio...", "Audio could not be started: ...") derived from
//! `AppState::audio` and the live calls (the Swift app's `AudioNotice` shows the same texts).
//!
//! Design: the device is only relevant while a call is live, so no notice is shown without one (a stale `Failed` would
//! otherwise linger after the call; the core retries on the next call). A failure never ends a call: the notice says
//! the call goes on without sound.

use super::text::sanitize;
use crate::state::{AppState, AudioStatus};

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum AudioNoticeKind {
    /// Neutral progress.
    Connecting,
    /// Error colour, with the reason.
    Failed,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AudioNotice {
    pub kind: AudioNoticeKind,
    pub text: String,
    pub detail: Option<String>,
}

impl AudioNotice {
    pub const CONNECTING_TEXT: &'static str = "Connecting audio\u{2026}";
    pub const FAILED_DETAIL: &'static str =
        "The call continues, but you cannot hear or be heard until the audio device works. Check Settings \u{25B8} Audio, or place the next call again.";

    pub fn make(s: &AppState) -> Option<AudioNotice> {
        if s.live_calls().is_empty() {
            return None;
        }
        match &s.audio {
            AudioStatus::Idle | AudioStatus::Open => None,
            AudioStatus::Opening | AudioStatus::WaitingForSession => Some(AudioNotice { kind: AudioNoticeKind::Connecting, text: Self::CONNECTING_TEXT.into(), detail: None }),
            AudioStatus::Failed { reason } => {
                let r = sanitize(reason, 120);
                let text = if r.is_empty() { "Audio could not be started".to_string() } else { format!("Audio could not be started: {r}") };
                Some(AudioNotice { kind: AudioNoticeKind::Failed, text, detail: Some(Self::FAILED_DETAIL.into()) })
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::domain::*;
    use crate::reducer::reduce;

    const T0: Timestamp = Timestamp(1_000_000);
    fn fold(events: &[Event]) -> AppState {
        events.iter().fold(AppState::new(), |s, e| reduce(&s, e, T0))
    }
    fn ringing() -> Event {
        Event::CallState {
            call: CallId(1),
            account: AccountId(1),
            state: CallState::Ringing,
            direction: CallDirection::Outgoing,
            remote_uri: "sip:600@x".into(),
            sip_status: 0,
            reason: String::new(),
        }
    }
    fn audio(state: AudioState, reason: &str) -> Event {
        Event::AudioState { state, reason: reason.into() }
    }

    // NEW (audio-state event).
    #[test]
    fn opening_failed_open_closed_transitions() {
        let s = fold(&[ringing(), audio(AudioState::Opening, "")]);
        assert_eq!(s.audio, AudioStatus::Opening);
        let n = AudioNotice::make(&s).unwrap();
        assert_eq!((n.kind, n.text.as_str()), (AudioNoticeKind::Connecting, "Connecting audio\u{2026}"));
        let s = reduce(&s, &audio(AudioState::Open, ""), T0);
        assert_eq!((s.audio.clone(), AudioNotice::make(&s)), (AudioStatus::Open, None));
        let s = reduce(&s, &audio(AudioState::Opening, ""), T0); // other devices selected: OPEN -> OPENING
        assert_eq!(AudioNotice::make(&s).unwrap().kind, AudioNoticeKind::Connecting);
        let s = reduce(&s, &audio(AudioState::Failed, "device busy"), T0);
        let n = AudioNotice::make(&s).unwrap();
        assert_eq!((n.kind, n.text.as_str()), (AudioNoticeKind::Failed, "Audio could not be started: device busy"));
        assert!(n.detail.unwrap().contains("continues"));
        let s = reduce(&s, &audio(AudioState::Opening, ""), T0); // FAILED -> OPENING (retry)
        assert_eq!(s.audio, AudioStatus::Opening);
        let s = reduce(&s, &audio(AudioState::Closed, ""), T0);
        assert_eq!((s.audio.clone(), AudioNotice::make(&s)), (AudioStatus::Idle, None));
    }

    #[test]
    fn waiting_for_session_shows_connecting_only_while_a_call_is_live() {
        let s = fold(&[ringing(), audio(AudioState::WaitingForSession, "")]);
        assert_eq!(s.audio, AudioStatus::WaitingForSession);
        let n = AudioNotice::make(&s).unwrap();
        assert_eq!((n.kind, n.text.as_str(), n.detail), (AudioNoticeKind::Connecting, "Connecting audio\u{2026}", None));
        assert_eq!(AudioNotice::make(&fold(&[audio(AudioState::WaitingForSession, "")])), None);
        let s = reduce(&s, &audio(AudioState::Opening, ""), T0); // the session became active
        assert_eq!(AudioNotice::make(&s).unwrap().kind, AudioNoticeKind::Connecting);
    }

    #[test]
    fn no_notice_without_a_live_call_and_calls_are_untouched() {
        let s = fold(&[audio(AudioState::Failed, "x")]);
        assert_eq!(AudioNotice::make(&s), None, "no call: nothing to say");
        let with_call = fold(&[ringing(), audio(AudioState::Failed, "x")]);
        assert!(AudioNotice::make(&with_call).is_some());
        assert_eq!(with_call.calls.len(), 1);
        assert_eq!(with_call.calls[&CallId(1)].state, CallState::Ringing, "a failed device never ends the call");
        let ended = reduce(&with_call, &Event::CallState {
            call: CallId(1), account: AccountId(1), state: CallState::Ended, direction: CallDirection::Outgoing,
            remote_uri: String::new(), sip_status: 0, reason: String::new(),
        }, T0);
        assert_eq!(AudioNotice::make(&ended), None, "stale failure does not linger after the call");
    }

    #[test]
    fn unknown_and_none_audio_states_are_ignored_and_reason_is_untrusted() {
        let s = fold(&[ringing(), audio(AudioState::Opening, "")]);
        assert_eq!(reduce(&s, &audio(AudioState::NotAnAudioState, ""), T0), s);
        assert_eq!(reduce(&s, &audio(AudioState::Unknown(42), ""), T0), s);
        let hostile = fold(&[ringing(), audio(AudioState::Failed, "bad\u{202E}\u{7}\nreason")]);
        assert_eq!(AudioNotice::make(&hostile).unwrap().text, "Audio could not be started: bad reason");
        let empty = fold(&[ringing(), audio(AudioState::Failed, "")]);
        assert_eq!(AudioNotice::make(&empty).unwrap().text, "Audio could not be started");
    }
}
