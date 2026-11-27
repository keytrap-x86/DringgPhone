use super::store::{lock, Store};
use super::IntentResult;
use crate::domain::*;
use crate::i18n::{t, Msg};
use crate::presentation::dial;
use crate::presentation::transfer::TransferPresentation;
use crate::state::AppState;

impl Store {
    /// Places a call on `account` and returns the core's error for inline display. Events for the new call may have been
    /// folded already (the reducer creates the entry from them).
    pub fn place_call_on(&self, account: AccountId, destination: &str) -> IntentResult<CallId> {
        self.perform_result(Msg::ActionPlaceCall, |e| e.make_call(account, destination))
    }

    /// Places a call with the dial rules: engine running, an account, a registered account, fewer than 4 live calls and a
    /// non-empty destination (the reason is the error). The account is `selected` when it is dialable, else the first
    /// registered one. The destination is trimmed; the core validates the rest.
    pub fn place_call(&self, destination: &str, selected: Option<Uuid>) -> IntentResult<CallId> {
        let s = self.state();
        let dialable = s.dialable_profiles();
        if let Some(reason) = dial::call_disabled_reason(&s.engine, !s.profiles.is_empty(), !dialable.is_empty(), destination, false, s.live_calls().len()) {
            return Err(PresentableError::new(PresentableError::failed_title(Msg::ActionPlaceCall), reason));
        }
        let profile = dialable.iter().find(|p| Some(p.id()) == selected).or(dialable.first());
        let Some(account) = profile.and_then(|p| p.engine_id) else {
            return Err(PresentableError::new(PresentableError::failed_title(Msg::ActionPlaceCall), t(Msg::NoAccountRegistered)));
        };
        self.place_call_on(account, &dial::destination(destination))
    }

    /// Answers a ringing call. A second answer (button and notification, double click) while one is running is ignored;
    /// a call that is no longer ringing is not answered.
    pub fn answer(&self, id: CallId) -> IntentResult {
        if !lock(&self.answering).insert(id) {
            return Ok(());
        }
        self.update(|s| s.mark_user_handled(id));
        let still_ringing = self.state().calls.get(&id).map(|c| c.state == CallState::Incoming).unwrap_or(true);
        let r = if still_ringing { self.perform(Msg::ActionAnswer, |e| e.answer(id)) } else { Ok(()) };
        lock(&self.answering).remove(&id);
        r
    }

    /// Hangs up, or declines a ringing call (declining is not "missed").
    pub fn hang_up(&self, id: CallId) -> IntentResult {
        self.update(|s| s.mark_user_handled(id));
        self.perform(Msg::ActionHangUp, |e| e.hang_up(id))
    }

    pub fn toggle_hold(&self, id: CallId) -> IntentResult {
        let Some(hold) = self.state().calls.get(&id).map(|c| !c.is_locally_held()) else { return Ok(()) };
        if hold { self.hold(id) } else { self.switch_to(id) }
    }

    /// Puts an ACTIVE call on local hold. Nothing else is resumed (the core never does).
    pub fn hold(&self, id: CallId) -> IntentResult {
        self.perform(Msg::ActionHold, |e| e.set_hold(id, true))?;
        self.update(|s| s.set_hold_requested(id, true));
        Ok(())
    }

    /// "Switch to this call": `set_hold(false)` resumes it and makes it the focused call; the core then puts the other
    /// ACTIVE calls on hold. The reducer follows the resulting media events; the focus is also moved here because
    /// resuming a call whose media is already ACTIVE (automatic hold refused) may not produce an event.
    pub fn switch_to(&self, id: CallId) -> IntentResult {
        self.perform(Msg::ActionSwitchCall, |e| e.set_hold(id, false))?;
        self.update(|s| {
            s.set_hold_requested(id, false);
            s.set_audio_focus(id);
        });
        Ok(())
    }

    pub fn toggle_mute(&self, id: CallId) -> IntentResult {
        let Some(mute) = self.state().calls.get(&id).map(|c| !c.mute_requested) else { return Ok(()) };
        self.perform(if mute { Msg::ActionMute } else { Msg::ActionUnmute }, |e| e.set_mute(id, mute))?;
        self.update(|s| s.set_mute_requested(id, mute));
        Ok(())
    }

    /// Sends keypad tones to the call that may receive them: the audio-focus call with ACTIVE media, never another call.
    pub fn send_dtmf(&self, digits: &str) -> IntentResult {
        let Some(target) = self.dtmf_target() else {
            return Err(PresentableError::new(PresentableError::failed_title(Msg::ActionSendTone), t(Msg::NoCallOnSpeaker)));
        };
        self.send_dtmf_to(target, digits)
    }

    pub fn send_dtmf_to(&self, call: CallId, digits: &str) -> IntentResult {
        if digits.is_empty() || digits.len() > 32 || !digits.chars().all(dial::is_dtmf_character) {
            return Err(PresentableError::new(PresentableError::failed_title(Msg::ActionSendTone), t(Msg::OnlyDtmfCharacters)));
        }
        let s: AppState = self.state();
        if dial::dtmf_target(s.audio_focus_call()) != Some(call) {
            return Err(PresentableError::new(PresentableError::failed_title(Msg::ActionSendTone), t(Msg::NoCallOnSpeaker)));
        }
        self.perform(Msg::ActionSendTone, |e| e.send_dtmf(call, digits))
    }

    /// The only call keypad tones may go to.
    pub fn dtmf_target(&self) -> Option<CallId> {
        dial::dtmf_target(self.state().audio_focus_call())
    }

    /// Starts a blind transfer of `call` to `destination` (trimmed). The core validates the destination; its error is
    /// returned for inline display. Nothing is sent when the call is not active or a transfer is already in flight.
    /// Progress arrives as `Event::CallTransfer` and is folded into `CallInfo::transfer`.
    pub fn transfer(&self, call: CallId, destination: &str) -> IntentResult {
        let s = self.state();
        match s.calls.get(&call) {
            Some(c) if c.state == CallState::Active => {
                if !TransferPresentation::can_start(c.transfer.as_ref()) {
                    return Err(PresentableError::new(PresentableError::failed_title(Msg::ActionTransfer), t(Msg::TransferAlreadyInProgress)));
                }
            }
            _ => return Err(PresentableError::new(PresentableError::failed_title(Msg::ActionTransfer), t(Msg::CallNoLongerActive))),
        }
        self.perform_result(Msg::ActionTransfer, |e| e.transfer(call, &dial::destination(destination)))
    }

    pub fn transfer_attended(&self, call: CallId, consultation: CallId) -> IntentResult {
        let s = self.state();
        let (Some(source), Some(target)) = (s.calls.get(&call), s.calls.get(&consultation)) else {
            return Err(PresentableError::new(PresentableError::failed_title(Msg::ActionTransfer), t(Msg::CallNoLongerActive)));
        };
        if call == consultation || source.account.is_none() || source.account != target.account || source.state != CallState::Active || target.state != CallState::Active {
            return Err(PresentableError::new(PresentableError::failed_title(Msg::ActionTransfer), t(Msg::CallNoLongerActive)));
        }
        if !TransferPresentation::can_start(source.transfer.as_ref()) || !TransferPresentation::can_start(target.transfer.as_ref()) {
            return Err(PresentableError::new(PresentableError::failed_title(Msg::ActionTransfer), t(Msg::TransferAlreadyInProgress)));
        }
        let previous = source.transfer.clone();
        let requested = crate::domain::TransferProgress::new(crate::domain::TransferPhase::Requested);
        self.update(|state| {
            if let Some(source) = state.calls.get_mut(&call) {
                source.transfer = Some(requested.clone());
            }
        });
        let result = self.perform_result(Msg::ActionTransfer, |e| e.transfer_attended(call, consultation));
        if result.is_err() {
            self.update(|state| {
                if let Some(source) = state.calls.get_mut(&call) {
                    if source.transfer.as_ref() == Some(&requested) {
                        source.transfer = previous;
                    }
                }
            });
        }
        result
    }
}

/// What the GUI must do after a notification action was routed.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum NotificationRoute {
    /// Nothing more to do (the intent ran).
    Done,
    /// Bring the window forward and select the Calls view.
    ShowCalls,
}

impl Store {
    /// Routes what the user did with a notification: Answer / Decline run the intents, a click on the body asks the GUI to
    /// show the Calls view. (The platform's `Notifier` delivers the action.)
    pub fn handle_notification_action(&self, action: crate::platform::NotificationAction) -> NotificationRoute {
        use crate::platform::NotificationAction::*;
        match action {
            Answer(id) => {
                let _ = self.answer(id);
                NotificationRoute::Done
            }
            Decline(id) => {
                let _ = self.hang_up(id);
                NotificationRoute::Done
            }
            Open => NotificationRoute::ShowCalls,
        }
    }
}
