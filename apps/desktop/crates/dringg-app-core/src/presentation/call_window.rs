use crate::domain::CallId;
use crate::state::AppState;
use std::collections::HashSet;

#[derive(Default)]
pub struct CallWindowPolicy {
    live: HashSet<CallId>,
    had_cards: bool,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct CallWindowChange {
    pub show: bool,
    pub close: bool,
}

impl CallWindowPolicy {
    pub fn observe(&mut self, state: &AppState) -> CallWindowChange {
        let live: HashSet<_> = state.live_calls().iter().map(|c| c.id).collect();
        let change = CallWindowChange {
            show: live.difference(&self.live).next().is_some(),
            close: self.had_cards && state.calls.is_empty(),
        };
        self.live = live;
        self.had_cards = !state.calls.is_empty();
        change
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::domain::*;
    use crate::intents::testkit::Rig;
    #[test]
    fn pops_once_per_new_live_call_then_closes_only_after_last_card_is_dismissed() {
        let rig = Rig::new();
        let mut policy = CallWindowPolicy::default();
        assert_eq!(
            policy.observe(&rig.store.state()),
            CallWindowChange {
                show: false,
                close: false
            }
        );
        let event = |id, state| Event::CallState {
            call: CallId(id),
            account: AccountId(1),
            state,
            direction: CallDirection::Incoming,
            remote_uri: "sip:600@pbx.test".into(),
            sip_status: 0,
            reason: String::new(),
        };
        rig.send(event(1, CallState::Incoming));
        assert!(policy.observe(&rig.store.state()).show);
        assert!(!policy.observe(&rig.store.state()).show);
        rig.send(event(1, CallState::Active));
        assert!(!policy.observe(&rig.store.state()).show);
        rig.send(event(2, CallState::Dialing));
        assert!(policy.observe(&rig.store.state()).show);
        rig.send(event(1, CallState::Ended));
        rig.send(event(2, CallState::Ended));
        assert!(!policy.observe(&rig.store.state()).close);
        rig.store.dismiss_call(CallId(1));
        rig.store.dismiss_call(CallId(2));
        assert!(policy.observe(&rig.store.state()).close);
    }
}
