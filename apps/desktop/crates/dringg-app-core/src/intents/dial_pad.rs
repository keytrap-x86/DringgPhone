//! State and actions of the Dial screen and of the transfer sheet. All rules are in `presentation::dial`; this wires
//! them to the store. Ported from `DialPadModel.swift` and `TransferSheetModel.swift`.

use super::Store;
use crate::i18n::{t, Msg};
use crate::domain::*;
use crate::presentation::dial;
use crate::contacts::Contact;
use crate::presentation::text::{sanitize, sanitize_default};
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

/// One person in the transfer sheet's contact picker. The address book stores one number per entry, so entries that
/// share a name (ignoring case and surrounding spaces) are shown as one person with several numbers to choose from.
/// Same rule as `TransferContact` in the Apple apps.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct TransferContact {
    /// The first entry's id: stable while the book is unchanged.
    pub id: Uuid,
    pub name: String,
    /// The person's entries, in address-book order. Never empty.
    pub numbers: Vec<Contact>,
}

impl TransferContact {
    pub fn needs_number_choice(&self) -> bool {
        self.numbers.len() > 1
    }

    fn key(name: &str) -> String {
        name.trim().to_lowercase()
    }

    /// Groups `matches` (a search result) by name, keeping at most `limit` people. A person appears when any of their
    /// entries matches, with every number `book` holds for them, so the choice is never silently narrowed by the
    /// search text. One pass over each list: the book may hold 10,000 entries and this runs on the intent queue.
    pub fn group(matches: &[Contact], book: &[Contact], limit: usize) -> Vec<TransferContact> {
        let mut order: Vec<String> = Vec::new();
        let mut seen = std::collections::HashSet::new();
        for contact in matches {
            if order.len() == limit {
                break;
            }
            let key = Self::key(&contact.name);
            if seen.insert(key.clone()) {
                order.push(key);
            }
        }
        let mut numbers: std::collections::HashMap<String, Vec<Contact>> = std::collections::HashMap::new();
        for contact in book {
            let key = Self::key(&contact.name);
            if seen.contains(&key) {
                numbers.entry(key).or_default().push(contact.clone());
            }
        }
        order
            .into_iter()
            .filter_map(|key| {
                let numbers = numbers.remove(&key)?;
                let first = numbers.first()?;
                Some(TransferContact { id: first.id, name: first.name.clone(), numbers })
            })
            .collect()
    }

    /// "602" or "602 · Mobile": the first line of the entry's notes tells two numbers of one person apart.
    pub fn number_label(entry: &Contact) -> String {
        let note = sanitize(entry.notes.lines().next().unwrap_or(""), 40);
        let address = sanitize(&entry.address, 160);
        if note.is_empty() { address } else { format!("{address} \u{00B7} {note}") }
    }

    /// The picker row: "Bob · 602", or "Alice · 2 numbers" when a number must be chosen.
    pub fn label(&self) -> String {
        let name = sanitize(&self.name, 120);
        if self.needs_number_choice() {
            crate::tn!(Msg::TransferContactNumbers, self.numbers.len(), name = name)
        } else {
            format!("{name} \u{00B7} {}", Self::number_label(&self.numbers[0]))
        }
    }
}

/// State of the transfer sheet: a typed destination or a picked contact (the blind/supervised choice is the view's,
/// which routes the destination to `Store::transfer` or the supervisor). The destination follows the dial field's
/// input rules; the core validates it and its error is shown inline in the sheet.
#[derive(Debug)]
pub struct TransferSheetModel {
    pub call: CallId,
    pub remote_name: String,
    pub destination: String,
    /// The picked person, `None` while the destination is typed by hand.
    pub selected_contact: Option<TransferContact>,
    /// The entry of `selected_contact` whose number is the destination. `None` until chosen when there are several.
    pub selected_number: Option<Uuid>,
    error: Option<PresentableError>,
    submitting: bool,
}

impl TransferSheetModel {
    pub fn new(call: CallId, remote_name: &str) -> Self {
        TransferSheetModel {
            call,
            remote_name: sanitize_default(remote_name),
            destination: String::new(),
            selected_contact: None,
            selected_number: None,
            error: None,
            submitting: false,
        }
    }
    pub fn error(&self) -> Option<&PresentableError> {
        self.error.as_ref()
    }

    /// Picks a person. One number becomes the destination at once; with several the destination stays empty until
    /// `select_number`.
    pub fn select_contact(&mut self, person: TransferContact) {
        if person.numbers.is_empty() || self.selected_contact.as_ref() == Some(&person) {
            return;
        }
        self.error = None;
        if person.needs_number_choice() {
            self.selected_number = None;
            self.destination.clear();
        } else {
            self.selected_number = Some(person.numbers[0].id);
            self.destination = person.numbers[0].address.clone();
        }
        self.selected_contact = Some(person);
    }

    /// Chooses which number of the picked person to transfer to. An id of another person is ignored.
    pub fn select_number(&mut self, id: Uuid) {
        let Some(entry) = self.selected_contact.as_ref().and_then(|p| p.numbers.iter().find(|c| c.id == id)) else {
            return;
        };
        self.destination = entry.address.clone();
        self.selected_number = Some(id);
        self.error = None;
    }

    /// Back to a typed destination.
    pub fn clear_contact(&mut self) {
        if self.selected_contact.take().is_some() {
            self.selected_number = None;
            self.destination.clear();
            self.error = None;
        }
    }

    fn selected_address(&self) -> Option<&str> {
        let person = self.selected_contact.as_ref()?;
        person.numbers.iter().find(|c| Some(c.id) == self.selected_number).map(|c| c.address.as_str())
    }

    /// Why Transfer is disabled, `None` when it can be submitted.
    pub fn disabled_reason(&self, s: &AppState) -> Option<String> {
        let Some(call) = s.calls.get(&self.call).filter(|c| c.state == CallState::Active) else {
            return Some(t(Msg::CallNoLongerActive));
        };
        if !TransferPresentation::can_start(call.transfer.as_ref()) {
            return Some(t(Msg::TransferAlreadyInProgress));
        }
        if dial::destination(&self.destination).is_empty() {
            let awaiting = self.selected_contact.as_ref().is_some_and(|p| p.needs_number_choice()) && self.selected_number.is_none();
            return Some(t(if awaiting { Msg::ChooseTransferNumber } else { Msg::EnterNumberOrAddress }));
        }
        if self.submitting {
            return Some(t(Msg::Transferring));
        }
        None
    }

    /// The destination field changed. A picked contact's address is kept exactly as saved; anything else is the user
    /// typing or pasting, which ends the contact selection.
    pub fn destination_changed(&mut self, old: &str, new: &str) {
        if self.selected_contact.is_some() {
            if new == self.selected_address().unwrap_or("") {
                self.error = None;
                return;
            }
            self.selected_contact = None;
            self.selected_number = None;
        }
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
