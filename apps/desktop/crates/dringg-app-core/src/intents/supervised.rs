use super::{IntentResult, Store};
use crate::domain::{CallId, CallInfo, CallState, PresentableError, TransferPhase};
use crate::engine::MAX_CALLS;
use crate::i18n::{t, Msg};
use crate::presentation::transfer::TransferPresentation;
use crate::state::AppState;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ConsultationPhase {
    Calling,
    Ready,
    Completing,
    Failed,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Consultation {
    pub source: CallId,
    pub call: CallId,
    pub destination: String,
    pub phase: ConsultationPhase,
}

#[derive(Default)]
pub struct SupervisedTransferModel {
    session: Option<Consultation>,
}

fn failure(message: Msg) -> PresentableError {
    PresentableError::new(
        PresentableError::failed_title(Msg::ActionTransfer),
        t(message),
    )
}

impl SupervisedTransferModel {
    pub fn snapshot(&self, state: &AppState) -> Option<Consultation> {
        let mut session = self.session.clone()?;
        if !matches!(
            session.phase,
            ConsultationPhase::Completing | ConsultationPhase::Failed
        ) {
            session.phase = match state.calls.get(&session.call) {
                Some(call) if call.is_ended() => ConsultationPhase::Failed,
                Some(call) if call.state == CallState::Active => ConsultationPhase::Ready,
                _ => ConsultationPhase::Calling,
            };
        }
        Some(session)
    }

    pub fn begin(&mut self, store: &Store, source: CallId, destination: &str) -> IntentResult {
        if self.session.is_some() {
            return Err(failure(Msg::FinishConsultationFirst));
        }
        let destination = destination.trim();
        if destination.is_empty()
            || destination.len() > 4096
            || destination.chars().any(char::is_control)
        {
            return Err(failure(Msg::EnterNumberOrAddress));
        }
        let state = store.state();
        let call = state
            .calls
            .get(&source)
            .ok_or_else(|| failure(Msg::CallNoLongerActive))?;
        if call.state != CallState::Active
            || !TransferPresentation::can_start(call.transfer.as_ref())
        {
            return Err(failure(Msg::CallNoLongerActive));
        }
        if state.live_calls().len() >= MAX_CALLS {
            return Err(failure(Msg::ConsultationLimit));
        }
        let account = call
            .account
            .ok_or_else(|| failure(Msg::CallNoLongerActive))?;
        let was_held = call.is_locally_held();
        if !was_held {
            store.hold(source)?;
        }
        if !store
            .state()
            .calls
            .get(&source)
            .is_some_and(|call| call.state == CallState::Active && call.account == Some(account))
        {
            return Err(failure(Msg::CallNoLongerActive));
        }
        match store.place_call_on(account, destination) {
            Ok(call) => {
                self.session = Some(Consultation {
                    source,
                    call,
                    destination: destination.into(),
                    phase: ConsultationPhase::Calling,
                });
                Ok(())
            }
            Err(error) => {
                if !was_held {
                    store.switch_to(source)?;
                }
                Err(error)
            }
        }
    }

    pub fn complete(&mut self, store: &Store, source: CallId) -> IntentResult {
        let session = self
            .snapshot(&store.state())
            .filter(|s| s.source == source)
            .ok_or_else(|| failure(Msg::NoConsultation))?;
        if session.phase != ConsultationPhase::Ready {
            return Err(failure(Msg::WaitForConsultation));
        }
        store.transfer_attended(source, session.call)?;
        if let Some(session) = &mut self.session {
            session.phase = ConsultationPhase::Completing;
        }
        Ok(())
    }

    pub fn cancel(&mut self, store: &Store, source: CallId) -> IntentResult {
        let session = self
            .session
            .as_ref()
            .filter(|s| s.source == source)
            .cloned()
            .ok_or_else(|| failure(Msg::NoConsultation))?;
        if session.phase == ConsultationPhase::Completing {
            return Err(failure(Msg::WaitForTransferOutcome));
        }
        let state = store.state();
        if state
            .calls
            .get(&session.call)
            .map_or(session.phase != ConsultationPhase::Failed, |call| {
                !call.is_ended()
            })
        {
            store.hang_up(session.call)?;
        }
        if state
            .calls
            .get(&source)
            .is_some_and(|call| call.state == CallState::Active)
        {
            store.switch_to(source)?;
        }
        self.session = None;
        Ok(())
    }

    pub fn reconcile(&mut self, store: &Store) -> IntentResult {
        let Some(session) = self.session.clone() else {
            return Ok(());
        };
        let state = store.state();
        let source = state.calls.get(&session.source);
        let succeeded = source
            .and_then(|c| c.transfer.as_ref())
            .is_some_and(|p| p.phase == TransferPhase::Succeeded);
        if succeeded || source.is_none_or(CallInfo::is_ended) {
            if (succeeded || session.phase != ConsultationPhase::Completing)
                && state
                    .calls
                    .get(&session.call)
                    .map_or(session.phase != ConsultationPhase::Failed, |call| {
                        !call.is_ended()
                    })
            {
                store.hang_up(session.call)?;
            }
            self.session = None;
        } else if session.phase == ConsultationPhase::Completing
            && source
                .and_then(|c| c.transfer.as_ref())
                .is_some_and(|p| p.phase == TransferPhase::Failed)
            || session.phase != ConsultationPhase::Completing
                && state
                    .calls
                    .get(&session.call)
                    .is_some_and(CallInfo::is_ended)
        {
            if let Some(session) = &mut self.session {
                session.phase = ConsultationPhase::Failed;
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::domain::*;
    use crate::intents::testkit::Rig;

    fn call(rig: &Rig, id: i32, state: CallState) {
        rig.send(Event::CallState {
            call: CallId(id),
            account: AccountId(7),
            state,
            direction: CallDirection::Outgoing,
            remote_uri: "sip:600@pbx.test".into(),
            sip_status: 0,
            reason: String::new(),
        });
    }

    #[test]
    fn begin_holds_uses_same_account_and_early_cancel_returns_original() {
        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut model = SupervisedTransferModel::default();
        model.begin(&rig.store, CallId(1), " 601 ").unwrap();
        assert!(model.begin(&rig.store, CallId(1), "602").is_err());
        assert!(model.complete(&rig.store, CallId(1)).is_err());
        model.cancel(&rig.store, CallId(1)).unwrap();
        assert!(model.snapshot(&rig.store.state()).is_none());
        assert_eq!(
            rig.engine.calls(),
            ["hold:1:true", "makeCall:7:601", "hangUp:10", "hold:1:false"]
        );
    }

    #[test]
    fn invalid_destination_and_dial_failure_do_not_strand_original_on_hold() {
        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut model = SupervisedTransferModel::default();
        assert!(model.begin(&rig.store, CallId(1), "\n").is_err());
        assert!(rig.engine.calls().is_empty());
        rig.engine.fail_next(
            "makeCall",
            EngineError::new(ErrorKind::InvalidState, "failed"),
            1,
        );
        assert!(model.begin(&rig.store, CallId(1), "601").is_err());
        assert_eq!(rig.engine.calls(), ["hold:1:true", "hold:1:false"]);
    }

    #[test]
    fn answered_completion_waits_for_outcome_and_success_cleans_consultation() {
        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut model = SupervisedTransferModel::default();
        model.begin(&rig.store, CallId(1), "601").unwrap();
        call(&rig, 10, CallState::Active);
        assert_eq!(
            model.snapshot(&rig.store.state()).unwrap().phase,
            ConsultationPhase::Ready
        );
        model.complete(&rig.store, CallId(1)).unwrap();
        assert!(model.complete(&rig.store, CallId(1)).is_err());
        assert!(model.cancel(&rig.store, CallId(1)).is_err());
        rig.send(Event::CallTransfer {
            call: CallId(1),
            account: AccountId(7),
            state: TransferState::Succeeded,
            sip_status: 200,
            reason: String::new(),
        });
        model.reconcile(&rig.store).unwrap();
        assert!(model.snapshot(&rig.store.state()).is_none());
        assert!(rig.engine.calls().contains(&"transferAttended:1:10".into()));
        assert!(rig.engine.calls().contains(&"hangUp:10".into()));
    }

    #[test]
    fn ended_dismissed_consultation_keeps_return_available_without_invalid_hangup() {
        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut model = SupervisedTransferModel::default();
        model.begin(&rig.store, CallId(1), "601").unwrap();
        call(&rig, 10, CallState::Ended);
        model.reconcile(&rig.store).unwrap();
        rig.store.dismiss_call(CallId(10));
        assert_eq!(
            model.snapshot(&rig.store.state()).unwrap().phase,
            ConsultationPhase::Failed
        );
        model.cancel(&rig.store, CallId(1)).unwrap();
        assert!(!rig.engine.calls().contains(&"hangUp:10".into()));
        assert!(rig.engine.calls().contains(&"hold:1:false".into()));
    }

    #[test]
    fn failed_refer_retains_calls_and_unknown_outcome_does_not_hangup_consultation() {
        let rig = Rig::new();
        call(&rig, 1, CallState::Active);
        let mut model = SupervisedTransferModel::default();
        model.begin(&rig.store, CallId(1), "601").unwrap();
        call(&rig, 10, CallState::Active);
        model.complete(&rig.store, CallId(1)).unwrap();
        rig.send(Event::CallTransfer {
            call: CallId(1),
            account: AccountId(7),
            state: TransferState::Failed,
            sip_status: 403,
            reason: "Forbidden".into(),
        });
        model.reconcile(&rig.store).unwrap();
        assert_eq!(
            model.snapshot(&rig.store.state()).unwrap().phase,
            ConsultationPhase::Failed
        );
        assert!(!rig.engine.calls().contains(&"hangUp:10".into()));
        model.cancel(&rig.store, CallId(1)).unwrap();
        model.begin(&rig.store, CallId(1), "602").unwrap();
        call(&rig, 11, CallState::Active);
        model.complete(&rig.store, CallId(1)).unwrap();
        call(&rig, 1, CallState::Ended);
        model.reconcile(&rig.store).unwrap();
        assert!(model.snapshot(&rig.store.state()).is_none());
        assert!(!rig.engine.calls().contains(&"hangUp:11".into()));
    }
}
