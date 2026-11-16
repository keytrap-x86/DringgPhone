//! Incoming-call sound is independent of window focus, notifications and the selected tab.

use crate::domain::CallState;
use crate::state::{AppState, EngineStatus};

pub fn should_ring(state: &AppState) -> bool {
    state.engine == EngineStatus::Running && state.calls.values().any(|call| call.state == CallState::Incoming && !call.user_handled)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::domain::{AccountId, CallDirection, CallId, Event, Timestamp};
    use crate::reducer::reduce;

    fn call(state: &AppState, id: i32, next: CallState) -> AppState {
        reduce(state, &Event::CallState {
            call: CallId(id), account: AccountId(1), state: next,
            direction: if next == CallState::Ringing { CallDirection::Outgoing } else { CallDirection::Incoming },
            remote_uri: "sip:caller@example.com".into(), sip_status: 0, reason: String::new(),
        }, Timestamp(0))
    }

    #[test]
    fn rings_until_the_last_incoming_call_leaves_incoming_state() {
        let mut state = AppState::new();
        state.engine = EngineStatus::Running;
        assert!(!should_ring(&state));
        state = call(&state, 1, CallState::Ringing);
        assert!(!should_ring(&state), "outgoing ringback is not an incoming ringtone");
        state = call(&state, 2, CallState::Incoming);
        state = call(&state, 3, CallState::Incoming);
        assert!(should_ring(&state));
        state.mark_user_handled(CallId(2));
        assert!(should_ring(&state), "answering one caller must not silence another");
        state = call(&state, 2, CallState::Connecting);
        assert!(should_ring(&state), "another caller still rings");
        state = call(&state, 3, CallState::Ended);
        assert!(!should_ring(&state));
        state = call(&state, 4, CallState::Incoming);
        assert!(should_ring(&state));
        state.mark_user_handled(CallId(4));
        assert!(!should_ring(&state), "answer/decline silences the call before its next SIP event");
        state = call(&state, 5, CallState::Incoming);
        assert!(should_ring(&state));
        state.engine = EngineStatus::Stopped;
        assert!(!should_ring(&state), "shutdown can leave stale call entries");
    }
}
