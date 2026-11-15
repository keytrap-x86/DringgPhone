//! The blind-transfer sheet: a compact dialog that replaces the main content area while it is open (role Dialog, Escape
//! and Cancel close it, Enter in the field submits). Destination field with the dial field's input rules, Transfer /
//! Cancel, the core's validation error inline (the sheet stays open on an error and closes when the core accepted the
//! request: progress and outcome then show on the call card/row, `calls.rs`).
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
use dringg_app_core::intents::TransferSheetModel;
use dringg_app_core::presentation::text::sanitize;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::input::{Input, InputEvent, InputState};
use gpui_kit::component::{ActiveTheme, Disableable};
use gpui_kit::*;
use std::sync::{Arc, Mutex};

pub enum TransferEvent {
    /// Cancelled, or the core accepted the transfer request.
    Closed,
}

#[derive(Clone, Debug, Default)]
pub struct TransferSnapshot {
    pub destination: String,
    pub error: Option<PresentableError>,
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
    _subs: Vec<Subscription>,
}

impl EventEmitter<TransferEvent> for TransferSheet {}

impl TransferSheet {
    pub fn new(call: CallId, remote_name: &str, window: &mut Window, cx: &mut Context<Self>) -> Self {
        let model = cx.global::<DringgApp>().model.clone();
        let input = cx.new(|cx| InputState::new(window, cx).placeholder(t(Msg::NumberOrSipAddress)));
        let subs = vec![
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
        TransferSheet {
            model,
            call,
            name: sheet.remote_name.clone(),
            sheet: Arc::new(Mutex::new(sheet)),
            snap: TransferSnapshot::default(),
            pending: 0,
            submitting: false,
            input,
            _subs: subs,
        }
    }

    fn snapshot(m: &TransferSheetModel) -> TransferSnapshot {
        TransferSnapshot { destination: m.destination.clone(), error: m.error().cloned() }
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
        let mut probe = TransferSheetModel::new(self.call, &self.name);
        probe.destination = self.snap.destination.clone();
        probe.disabled_reason(&self.model.read(cx).state)
    }

    pub fn submit(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.submitting {
            return;
        }
        self.submitting = true;
        let sheet = self.sheet.clone();
        self.pending += 1;
        intents::run_in(
            window,
            cx,
            move |store| {
                let mut m = sheet.lock().unwrap_or_else(|p| p.into_inner());
                let accepted = m.submit(store);
                (accepted, Self::snapshot(&m))
            },
            |this: &mut Self, (accepted, snap), window, cx| {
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

    pub fn cancel(&mut self, cx: &mut Context<Self>) {
        cx.emit(TransferEvent::Closed);
    }
}

impl Render for TransferSheet {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let reason = self.disabled_reason(cx);
        let field = Input::new(&self.input).id("transfer-destination").aria_label(t(Msg::TransferDestination));
        let cancel = Button::new("transfer-cancel").label(t(Msg::Cancel)).accessibility_label(t(Msg::CancelTransfer)).on_click(cx.listener(|this, _, _, cx| this.cancel(cx)));
        let go = Button::new("transfer-confirm")
            .label(t(Msg::Transfer))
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
            .child(caption(tr!(Msg::TransferHandedOver, name = self.name), cx))
            .child(probed("transfer-destination", field, window, cx));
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
