//! The transfer sheet (blind or supervised, to a typed destination or a saved contact): a compact dialog that replaces the main content area while it is open (role Dialog, Escape
//! and Cancel close it, Enter in the field submits). Destination field with the dial field's input rules, Transfer /
//! Cancel, the core's validation error inline (the sheet stays open on an error and closes when the core accepted the
//! request: progress and outcome then show on the call card/row, `calls.rs`). Contacts come from the app's address
//! book (`DringgApp::contacts`); entries sharing a name are one row, and a second radio group picks the number.
//!
//! Rules are `TransferSheetModel` (core crate). It blocks on the engine, so it lives behind a mutex that ONLY intent
//! jobs touch (same pattern as the dial view); the view renders a snapshot.

use crate::app::{intents, AppModel, DringgApp};
use crate::theme::tokens;
use crate::widgets::{self, caption, probed, text, IconName};
use dringg_app_core::design::{color, radius, space, typography};
use dringg_app_core::domain::{CallId, PresentableError};
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::tr;
use dringg_app_core::intents::{TransferContact, TransferSheetModel};
use dringg_app_core::presentation::text::sanitize;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputEvent, InputState};
use gpui_kit::component::{ActiveTheme, Disableable, Selectable};
use gpui_kit::*;
use std::sync::{Arc, Mutex};

/// Rows listed under the contact search; the user refines the search beyond that.
const PEOPLE_SHOWN: usize = 8;

pub enum TransferEvent {
    /// Cancelled, or the core accepted the transfer request.
    Closed,
}

#[derive(Clone, Debug, Default)]
pub struct TransferSnapshot {
    pub destination: String,
    pub error: Option<PresentableError>,
    pub selected_contact: Option<TransferContact>,
    pub selected_number: Option<dringg_app_core::domain::Uuid>,
}

pub struct TransferSheet {
    model: Entity<AppModel>,
    pub call: CallId,
    name: String,
    sheet: Arc<Mutex<TransferSheetModel>>,
    pub snap: TransferSnapshot,
    /// Jobs in flight; the field is reconciled with the model only when none is pending.
    pending: usize,
    submitting: bool,
    pub input: Entity<InputState>,
    pub contact_input: Entity<InputState>,
    pub supervised: bool,
    /// People matching the contact search (at most `PEOPLE_SHOWN`).
    people: Vec<TransferContact>,
    contact_error: Option<dringg_app_core::contacts::ContactsError>,
    _subs: Vec<Subscription>,
}

impl EventEmitter<TransferEvent> for TransferSheet {}

impl TransferSheet {
    pub fn new(call: CallId, remote_name: &str, window: &mut Window, cx: &mut Context<Self>) -> Self {
        let model = cx.global::<DringgApp>().model.clone();
        let input = cx.new(|cx| InputState::new(window, cx).placeholder(t(Msg::NumberOrSipAddress)));
        let contact_input = cx.new(|cx| InputState::new(window, cx).placeholder(t(Msg::ContactsSearch)));
        let subs = vec![
            cx.subscribe_in(&contact_input, window, |this: &mut Self, _, event: &InputEvent, _, cx| {
                if matches!(event, InputEvent::Change) { this.search_contacts(cx); }
            }),
            cx.observe(&model, |_, _, cx| cx.notify()),
            cx.subscribe_in(&input, window, |this: &mut Self, _, e: &InputEvent, window, cx| match e {
                InputEvent::Change => {
                    let new = this.input.read(cx).value().to_string();
                    this.job(window, cx, move |m, _| {
                        let old = m.destination.clone();
                        m.destination_changed(&old, &new);
                    });
                }
                InputEvent::PressEnter { .. } => this.submit(window, cx),
                _ => {}
            }),
        ];
        input.update(cx, |i, cx| i.focus(window, cx));
        let sheet = TransferSheetModel::new(call, remote_name);
        let contacts = cx.global::<DringgApp>().contacts.clone();
        intents::run(cx, move |_| {
            let mut contacts = contacts.lock().unwrap_or_else(|p| p.into_inner());
            let result = if contacts.loaded() { Ok(()) } else { contacts.load() };
            (Self::people(&contacts, ""), result.err())
        }, |this: &mut TransferSheet, (people, error), cx| {
            this.people = people;
            this.contact_error = error;
            cx.notify();
        });
        TransferSheet {
            model,
            call,
            name: sheet.remote_name.clone(),
            sheet: Arc::new(Mutex::new(sheet)),
            snap: TransferSnapshot::default(),
            pending: 0,
            submitting: false,
            input,
            contact_input,
            supervised: false,
            people: Vec::new(),
            contact_error: None,
            _subs: subs,
        }
    }

    fn search_contacts(&mut self, cx: &mut Context<Self>) {
        let contacts = cx.global::<DringgApp>().contacts.clone();
        let query = self.contact_input.read(cx).value().to_string();
        let current = query.clone();
        intents::run(cx, move |_| Self::people(&contacts.lock().unwrap_or_else(|p| p.into_inner()), &query), move |this: &mut TransferSheet, people, cx| {
            if this.contact_input.read(cx).value().as_ref() == current { this.people = people; cx.notify(); }
        });
    }

    /// The people matching `query`, each with every number the address book holds for them.
    fn people(contacts: &dringg_app_core::contacts::ContactsModel, query: &str) -> Vec<TransferContact> {
        TransferContact::group(&contacts.search(query), contacts.contacts(), PEOPLE_SHOWN)
    }

    fn snapshot(m: &TransferSheetModel) -> TransferSnapshot {
        TransferSnapshot {
            destination: m.destination.clone(),
            error: m.error().cloned(),
            selected_contact: m.selected_contact.clone(),
            selected_number: m.selected_number,
        }
    }

    /// Runs `f` on the sheet model on the intent queue, then renders the snapshot and reconciles the field.
    fn job(&mut self, window: &mut Window, cx: &mut Context<Self>, f: impl FnOnce(&mut TransferSheetModel, &dringg_app_core::intents::Store) + Send + 'static) {
        let sheet = self.sheet.clone();
        self.pending += 1;
        intents::run_in(
            window,
            cx,
            move |store| {
                let mut m = sheet.lock().unwrap_or_else(|p| p.into_inner());
                f(&mut m, store);
                Self::snapshot(&m)
            },
            |this: &mut Self, snap, window, cx| {
                this.pending -= 1;
                this.apply(snap, window, cx);
            },
        );
    }

    fn apply(&mut self, snap: TransferSnapshot, window: &mut Window, cx: &mut Context<Self>) {
        if self.pending == 0 && self.input.read(cx).value().as_ref() != snap.destination {
            let t = snap.destination.clone();
            self.input.update(cx, |i, cx| i.set_value(t, window, cx));
        }
        self.snap = snap;
        cx.notify();
    }

    /// Why Transfer is disabled (the core rule over the shown destination), `None` when it can be submitted.
    pub fn disabled_reason(&self, cx: &App) -> Option<String> {
        if self.submitting {
            return Some(t(Msg::Transferring));
        }
        if self.model.read(cx).consultation.is_some() { return Some(t(Msg::FinishConsultationFirst)); }
        let mut probe = TransferSheetModel::new(self.call, &self.name);
        probe.destination = self.snap.destination.clone();
        probe.selected_contact = self.snap.selected_contact.clone();
        probe.selected_number = self.snap.selected_number;
        probe.disabled_reason(&self.model.read(cx).state)
    }

    pub fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.submitting || self.model.read(cx).supervision_busy {
            return;
        }
        self.submitting = true;
        if self.supervised {
            self.submit_supervised(window, cx);
            return;
        }
        let sheet = self.sheet.clone();
        let supervision = self.model.read(cx).supervision.clone();
        let supervised = self.supervised;
        self.pending += 1;
        intents::run_in(
            window,
            cx,
            move |store| {
                let mut m = sheet.lock().unwrap_or_else(|p| p.into_inner());
                let mut supervisor = supervision.lock().unwrap_or_else(|p| p.into_inner());
                let mut snap = Self::snapshot(&m);
                let accepted = if supervised {
                    match supervisor.begin(store, m.call, &m.destination) {
                        Ok(()) => true,
                        Err(error) => { snap.error = Some(error); false }
                    }
                } else if supervisor.snapshot(&store.state()).is_some() {
                    snap.error = Some(PresentableError::new(t(Msg::TransferCall), t(Msg::FinishConsultationFirst)));
                    false
                } else {
                    let accepted = m.submit(store);
                    snap = Self::snapshot(&m);
                    accepted
                };
                (accepted, snap, supervisor.snapshot(&store.state()))
            },
            |this: &mut Self, (accepted, snap, session), window, cx| {
                this.model.update(cx, |model, cx| { model.consultation = session; model.refresh(cx); });
                this.pending -= 1;
                this.submitting = false;
                this.apply(snap, window, cx);
                if accepted {
                    cx.emit(TransferEvent::Closed);
                }
            },
        );
        cx.notify();
    }

    fn submit_supervised(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let sheet = self.sheet.clone();
        let (tx, rx) = futures::channel::oneshot::channel();
        self.model.update(cx, |model, cx| model.supervision_job(cx, move |supervisor, store| {
            let sheet = sheet.lock().unwrap_or_else(|p| p.into_inner());
            let result = supervisor.begin(store, sheet.call, &sheet.destination).and_then(|()| supervisor.reconcile(store));
            let mut snap = Self::snapshot(&sheet);
            snap.error = result.as_ref().err().cloned();
            let _ = tx.send((result.is_ok(), snap));
            result
        }));
        cx.spawn_in(window, async move |this, cx| {
            if let Ok((accepted, snap)) = rx.await {
                let _ = this.update_in(cx, |this, window, cx| {
                    this.submitting = false;
                    this.apply(snap, window, cx);
                    if accepted { cx.emit(TransferEvent::Closed); }
                });
            }
        }).detach();
        cx.notify();
    }

    pub fn cancel(&mut self, cx: &mut Context<Self>) {
        if self.submitting { return; }
        cx.emit(TransferEvent::Closed);
    }
}

impl Render for TransferSheet {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let reason = self.disabled_reason(cx);
        let field = Input::new(&self.input).id("transfer-destination").aria_label(t(Msg::TransferDestination));
        let cancel = Button::new("transfer-cancel").label(t(Msg::Cancel)).accessibility_label(t(Msg::CancelTransfer)).disabled(self.submitting).on_click(cx.listener(|this, _, _, cx| this.cancel(cx)));
        let go = Button::new("transfer-confirm")
            .label(t(if self.supervised { Msg::CallToConsult } else { Msg::Transfer }))
            .primary()
            .disabled(reason.is_some())
            .accessibility_label(tr!(Msg::TransferCallWith, name = self.name))
            .on_click(cx.listener(|this, _, window, cx| this.submit(window, cx)));
        let mut panel = div()
            .id("transfer-sheet")
            .role(Role::Dialog)
            .aria_label(tr!(Msg::TransferCallWith, name = self.name))
            .flex()
            .flex_col()
            .gap(px(space::S2))
            .m(px(space::S3))
            .p(px(space::S4))
            .rounded(px(radius::XL))
            .bg(tokens(color::SURFACE_RAISED, cx))
            .border_1()
            .border_color(cx.theme().border)
            .shadow_md()
            .child(text(typography::TITLE, t(Msg::TransferCall)))
            .child(caption(t(Msg::ChooseTransferContact), cx));
        let choices = vec![
            widgets::Choice { id: "transfer-blind".into(), title: t(Msg::BlindTransfer).into(), selected: !self.supervised, enabled: !self.submitting },
            widgets::Choice { id: "transfer-supervised".into(), title: t(Msg::SupervisedTransfer).into(), selected: self.supervised, enabled: !self.submitting },
        ];
        let view = cx.entity().downgrade();
        panel = panel.child(widgets::choice_group("transfer-mode", t(Msg::TransferMode), choices, window, cx, move |index, _, cx| {
            let _ = view.update(cx, |this, cx| { this.supervised = index == 1; cx.notify(); });
        })).child(Input::new(&self.contact_input).id("transfer-contact-search").aria_label(t(Msg::ContactsSearch)));
        for (index, person) in self.people.iter().enumerate() {
            let label = person.label();
            let picked = self.snap.selected_contact.as_ref().is_some_and(|p| p.id == person.id);
            let person = person.clone();
            panel = panel.child(Button::new(format!("transfer-contact-{index}")).label(label.clone()).accessibility_label(label).ghost().selected(picked).disabled(self.submitting).on_click(cx.listener(move |this, _, window, cx| {
                let person = person.clone();
                this.job(window, cx, move |model, _| model.select_contact(person));
            })));
        }
        if let Some(person) = self.snap.selected_contact.as_ref().filter(|p| p.needs_number_choice()) {
            let numbers = person.numbers.iter().enumerate().map(|(index, entry)| widgets::Choice {
                id: format!("transfer-number-{index}").into(),
                title: TransferContact::number_label(entry).into(),
                selected: self.snap.selected_number == Some(entry.id),
                enabled: !self.submitting,
            }).collect();
            let ids: Vec<_> = person.numbers.iter().map(|entry| entry.id).collect();
            let view = cx.entity().downgrade();
            panel = panel.child(widgets::choice_group("transfer-number", t(Msg::TransferNumber), numbers, window, cx, move |index, window, cx| {
                let Some(id) = ids.get(index).copied() else { return };
                let _ = view.update(cx, |this, cx| this.job(window, cx, move |model, _| model.select_number(id)));
            }));
        }
        if let Some(error) = &self.contact_error {
            panel = panel.child(widgets::notice_line("transfer-contact-error", color::STATE_ERROR, IconName::TriangleAlert, crate::contacts::error_text(error), Role::Alert, cx));
        }
        panel = panel.child(probed("transfer-destination", field, window, cx));
        if let Some(e) = &self.snap.error {
            panel = panel.child(widgets::notice_line(
                "transfer-error",
                color::STATE_ERROR,
                IconName::TriangleAlert,
                tr!(Msg::ErrorLine, title = e.title, detail = sanitize(&e.detail, 300)),
                Role::Alert,
                cx,
            ));
        }
        if let Some(r) = reason {
            panel = panel.child(widgets::status_line("transfer-disabled-reason", r.clone(), caption(r, cx)));
        }
        panel
            .child(div().flex().flex_row().justify_end().gap(px(space::S2)).child(cancel).child(probed("transfer-confirm", go, window, cx)))
            .test_support()
    }
}
