//! State and actions of the Dial screen and of the transfer sheet. All rules are in `presentation::dial`; this wires
//! them to the store. Ported from `DialPadModel.swift` and `TransferSheetModel.swift`.

use super::Store;
use crate::domain::*;
use crate::presentation::dial;
use crate::presentation::text::sanitize_default;
use crate::presentation::transfer::TransferPresentation;
use crate::state::{AccountProfile, AppState};

/// What the pad keys do while a call is on the speaker: send tones to it, or build the number of a second call.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum PadMode {
    Tones,
    Dial,
}

#[derive(Debug)]
pub struct DialPadModel {
    pub text: String,
    /// Chosen account (profile id); falls back to the first registered one.
    pub selected_profile: Option<Uuid>,
    pub pad_mode: PadMode,
    error: Option<PresentableError>,
    placing: bool,
    /// DTMF digits sent during the current call (display only).
    sent_tones: String,
    suppress_next_zero: bool,
}

impl Default for DialPadModel {
    fn default() -> Self {
        Self::new()
    }
}

impl DialPadModel {
    pub fn new() -> Self {
        DialPadModel { text: String::new(), selected_profile: None, pad_mode: PadMode::Tones, error: None, placing: false, sent_tones: String::new(), suppress_next_zero: false }
    }
    pub fn error(&self) -> Option<&PresentableError> {
        self.error.as_ref()
    }
    pub fn sent_tones(&self) -> &str {
        &self.sent_tones
    }
    pub fn placing(&self) -> bool {
        self.placing
    }

    pub fn dialable<'a>(&self, s: &'a AppState) -> Vec<&'a AccountProfile> {
        s.dialable_profiles()
    }
    /// The account a call would use now.
    pub fn effective_profile<'a>(&self, s: &'a AppState) -> Option<&'a AccountProfile> {
        let d = s.dialable_profiles();
        d.iter().copied().find(|p| Some(p.id()) == self.selected_profile).or(d.first().copied())
    }
    pub fn shows_account_selector(&self, s: &AppState) -> bool {
        s.dialable_profiles().len() > 1
    }
    /// Pad keys send tones now (a call is on the speaker and the user did not choose to dial a new number).
    pub fn pad_sends_tones(&self, s: &AppState) -> bool {
        dial::dtmf_target(s.audio_focus_call()).is_some() && self.pad_mode == PadMode::Tones
    }
    pub fn disabled_reason(&self, s: &AppState) -> Option<String> {
        dial::call_disabled_reason(&s.engine, !s.profiles.is_empty(), !s.dialable_profiles().is_empty(), &self.text, self.placing, s.live_calls().len())
    }

    pub fn text_changed(&mut self, old: &str, new: &str) {
        let s = dial::sanitise_change(old, new);
        self.text = s;
        self.error = None;
    }

    /// A pad key press: DTMF to the focused call while one is connected, otherwise appended to the field.
    pub fn press(&mut self, store: &Store, key: char) {
        if key == '0' && self.suppress_next_zero {
            self.suppress_next_zero = false;
            return;
        }
        let s = store.state();
        if self.pad_sends_tones(&s) {
            if !dial::is_dtmf_character(key) {
                return;
            }
            self.sent_tones.push(key);
            let _ = store.send_dtmf(&key.to_string()); // a failure is shown by the global banner
            return;
        }
        self.sent_tones.clear();
        self.text.push(key);
        self.error = None;
    }

    /// Long-press on 0 yields "+" (field only; "+" is not a DTMF character). The release of the key that follows must not
    /// type "0": the GUI calls `clear_zero_suppression` about a second later in case the release never arrives.
    pub fn long_press_zero(&mut self, store: &Store) {
        self.suppress_next_zero = true;
        if self.pad_sends_tones(&store.state()) {
            return;
        }
        self.text.push('+');
    }
    pub fn clear_zero_suppression(&mut self) {
        self.suppress_next_zero = false;
    }

    pub fn backspace(&mut self) {
        self.text.pop();
    }
    pub fn clear(&mut self) {
        self.text.clear();
        self.error = None;
    }

    /// Places the call. The core validates the destination; its error is shown inline (`error`), not as a banner.
    /// Returns the new call id on success (the field is cleared; the GUI switches to the Calls view).
    pub fn call(&mut self, store: &Store) -> Option<CallId> {
        let s = store.state();
        if self.disabled_reason(&s).is_some() {
            return None;
        }
        let account = self.effective_profile(&s)?.engine_id?;
        let dest = dial::destination(&self.text);
        self.placing = true;
        self.error = None;
        let r = store.place_call_on(account, &dest);
        self.placing = false;
        match r {
            Ok(id) => {
                self.text.clear();
                self.sent_tones.clear();
                Some(id)
            }
            Err(e) => {
                self.error = Some(e);
                None
            }
        }
    }
}

/// State of the blind-transfer sheet. The destination follows the dial field's input rules; the core validates it and its
/// error is shown inline in the sheet.
#[derive(Debug)]
pub struct TransferSheetModel {
    pub call: CallId,
    pub remote_name: String,
    pub destination: String,
    error: Option<PresentableError>,
    submitting: bool,
}

impl TransferSheetModel {
    pub fn new(call: CallId, remote_name: &str) -> Self {
        TransferSheetModel { call, remote_name: sanitize_default(remote_name), destination: String::new(), error: None, submitting: false }
    }
    pub fn error(&self) -> Option<&PresentableError> {
        self.error.as_ref()
    }

    /// Why Transfer is disabled, `None` when it can be submitted.
    pub fn disabled_reason(&self, s: &AppState) -> Option<String> {
        let Some(call) = s.calls.get(&self.call).filter(|c| c.state == CallState::Active) else {
            return Some("The call is no longer active.".into());
        };
        if !TransferPresentation::can_start(call.transfer.as_ref()) {
            return Some("A transfer of this call is already in progress.".into());
        }
        if dial::destination(&self.destination).is_empty() {
            return Some("Enter a number or address.".into());
        }
        if self.submitting {
            return Some("Transferring\u{2026}".into());
        }
        None
    }

    pub fn destination_changed(&mut self, old: &str, new: &str) {
        self.destination = dial::sanitise_change(old, new);
        self.error = None;
    }

    /// Asks the core to transfer. `true` when it accepted the request (the sheet closes; progress shows on the call). The
    /// core's error (bad destination, wrong state) stays in `error`.
    pub fn submit(&mut self, store: &Store) -> bool {
        if self.disabled_reason(&store.state()).is_some() {
            return false;
        }
        self.submitting = true;
        self.error = None;
        let r = store.transfer(self.call, &dial::destination(&self.destination));
        self.submitting = false;
        match r {
            Ok(()) => true,
            Err(e) => {
                self.error = Some(e);
                false
            }
        }
    }
}
