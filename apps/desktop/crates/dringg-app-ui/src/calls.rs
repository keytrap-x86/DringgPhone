//! Calls tab: the focused call as an expanded card (remote party, state badge, live duration, SRTP lock only when
//! active, codec, Mute / Hold / Transfer… / Keypad / Hang up, transfer progress), other calls as rows (Switch /
//! Hold / Transfer… / Hang up), hints, ended-call reason then dismissal (`CallCardPresentation::auto_dismiss_after_secs`).
//! The audio notice ("Connecting audio…" / failure) is shown at the top of the tab exactly while a call is live
//! (`AudioNotice::make` returns `None` otherwise). Transfer… asks the shell to open the transfer sheet
//! (`CallsEvent::Transfer`, see `transfer.rs`); progress and outcome come from `presentation::transfer`.

use crate::app::{intents, AppModel};
use crate::widgets::Density;
use crate::theme::tokens;
use crate::widgets::{self, caption, probed, state_pill, text, IconName};
use dringg_app_core::design::{color, radius, space, typography};
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::tr;
use dringg_app_core::domain::{CallId, CallInfo};
use dringg_app_core::engine::MAX_CALLS;
use dringg_app_core::intents::account_title_in;
use dringg_app_core::presentation::app_status::call_duration_text;
use dringg_app_core::presentation::audio_notice::{AudioNotice, AudioNoticeKind};
use dringg_app_core::presentation::call_card::{CallCardPresentation, CardAction, Security};
use dringg_app_core::presentation::call_list::{self, CallRowAction, CallRowPresentation};
use dringg_app_core::presentation::text::sanitize;
use dringg_app_core::presentation::transfer::{TransferKind, TransferPresentation};
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{ActiveTheme, Disableable, Icon, Selectable};
use gpui_kit::*;
use std::collections::HashSet;
use std::time::Duration;

pub enum CallsEvent {
    /// Transfer… on the card or a row: the shell opens the transfer sheet for `call`.
    Transfer { call: CallId, name: String },
}

pub struct CallsView {
    model: Entity<AppModel>,
    /// Ended calls whose dismissal timer is running.
    dismissing: HashSet<CallId>,
    pub keypad_call: Option<CallId>,
    dedicated: bool,
    _sub: Subscription,
}

impl EventEmitter<CallsEvent> for CallsView {}

impl CallsView {
    pub fn new(cx: &mut Context<Self>) -> Self {
        let model = cx.global::<crate::app::DringgApp>().model.clone();
        let sub = cx.observe(&model, |this: &mut Self, _, cx| {
            this.schedule_dismissals(cx);
            cx.notify();
        });
        CallsView { model, dismissing: HashSet::new(), keypad_call: None, dedicated: false, _sub: sub }
    }

    pub fn new_window(cx: &mut Context<Self>) -> Self {
        let mut view = Self::new(cx);
        view.dedicated = true;
        view
    }

    /// Ended calls whose card says "collapse after N s" are dismissed after N s (failures and missed calls stay).
    fn schedule_dismissals(&mut self, cx: &mut Context<Self>) {
        let ended: Vec<(CallId, f64)> = self
            .model
            .read(cx)
            .state
            .calls
            .values()
            .filter(|c| c.is_ended())
            .filter_map(|c| CallCardPresentation::make(c, None).auto_dismiss_after_secs.map(|t| (c.id, t)))
            .collect();
        for (id, secs) in ended {
            if self.dismissing.insert(id) {
                cx.spawn(async move |this, cx| {
                    cx.background_executor().timer(Duration::from_secs_f64(secs)).await;
                    let _ = this.update(cx, |this, cx| {
                        this.dismissing.remove(&id);
                        intents::submit(cx, move |s| s.dismiss_call(id));
                    });
                })
                .detach();
            }
        }
    }

    fn act(&mut self, id: CallId, name: &str, a: CardAction, cx: &mut Context<Self>) {
        match a {
            CardAction::Answer => intents::submit(cx, move |s| { let _ = s.answer(id); }),
            CardAction::Decline | CardAction::HangUp => intents::submit(cx, move |s| { let _ = s.hang_up(id); }),
            CardAction::Mute => intents::submit(cx, move |s| { let _ = s.toggle_mute(id); }),
            CardAction::Hold => {
                let supervision = self.model.read(cx).supervision.clone();
                intents::submit(cx, move |s| {
                    if !supervision.lock().unwrap_or_else(|p| p.into_inner()).snapshot(&s.state()).is_some_and(|session| session.source == id) { let _ = s.toggle_hold(id); }
                });
            },
            CardAction::Dismiss => intents::submit(cx, move |s| s.dismiss_call(id)),
            CardAction::Keypad => { self.keypad_call = if self.keypad_call == Some(id) { None } else { Some(id) }; cx.notify(); },
            CardAction::Transfer => cx.emit(CallsEvent::Transfer { call: id, name: name.to_string() }),
        }
    }

    fn card(&self, c: &CallInfo, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let m = self.model.read(cx);
        let p = CallCardPresentation::make(c, account_title_in(&m.state, c));
        let now = m.now();
        let name = p.remote_name.clone();
        let id = c.id;
        let mut actions = div().id("card-actions").role(Role::Toolbar).aria_label(t(Msg::CallActions)).grid().grid_cols(2).gap(px(space::S2));
        let mut end_action = None;
        for a in p.actions.iter().copied() {
            let (bid, label, aria): (&str, String, String) = match a {
                CardAction::Answer => ("card-answer", t(Msg::Answer), tr!(Msg::AnswerCallFrom, name = name)),
                CardAction::Decline => ("card-decline", t(Msg::Decline), tr!(Msg::DeclineCallFrom, name = name)),
                CardAction::Mute => ("card-mute", t(if p.muted { Msg::Unmute } else { Msg::Mute }), t(if p.muted { Msg::MuteOn } else { Msg::MuteOff })),
                CardAction::Hold => ("card-hold", t(if p.hold_is_resume { Msg::Resume } else { Msg::Hold }), t(if p.hold_is_resume { Msg::ResumeCall } else { Msg::HoldCall })),
                CardAction::Transfer => ("card-transfer", t(Msg::TransferEllipsis), tr!(Msg::TransferCallWith, name = name)),
                CardAction::Keypad => ("card-keypad", t(Msg::Keypad), t(Msg::ShowKeypad)),
                CardAction::HangUp => ("hang-up", t(Msg::HangUp), tr!(Msg::HangUpCallWith, name = name)),
                CardAction::Dismiss => ("card-dismiss", t(Msg::Dismiss), t(Msg::Dismiss)),
            };
            let n = name.clone();
            let icon = match a {
                CardAction::Answer => IconName::Phone,
                CardAction::Decline | CardAction::HangUp => IconName::PhoneOff,
                CardAction::Mute => if p.muted { IconName::MicOff } else { IconName::Mic },
                CardAction::Hold => IconName::Pause,
                CardAction::Transfer => IconName::PhoneForwarded,
                CardAction::Keypad => IconName::Grid3x3,
                CardAction::Dismiss => IconName::CircleCheck,
            };
            let terminal = matches!(a, CardAction::HangUp | CardAction::Dismiss);
            let mut b = Button::new(bid)
                .dense()
                .w_full()
                .min_w_0()
                .h(px(if terminal { space::S10 } else { 52. }))
                .px(px(space::S1))
                .rounded(px(radius::MD))
                .secondary()
                .accessibility_label(aria)
                .on_click(cx.listener(move |this, _, _, cx| this.act(id, &n, a, cx)));
            if terminal {
                b = b.label(label).icon(icon);
            } else {
                b = b.child(
                    div().flex().flex_col().items_center().gap(px(space::S1)).min_w_0()
                        .child(Icon::from(icon).size(px(18.)))
                        .child(text(typography::LABEL, label).max_w_full().overflow_hidden().text_ellipsis()),
                );
            }
            if a == CardAction::Transfer {
                // A second transfer is disabled while one is in progress (the core refuses it as well).
                b = b.disabled(!p.transfer_enabled || m.consultation.is_some());
            }
            if a == CardAction::Hold { b = b.disabled(m.consultation.as_ref().is_some_and(|session| session.source == id)); }
            if a == CardAction::Keypad { b = b.disabled(dringg_app_core::presentation::dial::dtmf_target(m.state.audio_focus_call()) != Some(id)); }
            b = match a {
                CardAction::HangUp | CardAction::Decline => b.danger(),
                CardAction::Answer => b.success(),
                CardAction::Mute => b.toggled(p.muted).selected(p.muted),
                CardAction::Hold => b.toggled(p.hold_is_resume).selected(p.hold_is_resume),
                _ => b,
            };
            if terminal {
                end_action = Some(if a == CardAction::HangUp { probed("hang-up", b, window, cx) } else { b.into_any_element() });
            } else {
                actions = actions.child(b);
            }
        }
        let mut info_row = div().flex().flex_row().flex_wrap().gap(px(space::S2)).items_center();
        if let Some(codec) = &p.codec {
            info_row = info_row.child(caption(sanitize(codec, 40), cx));
        }
        if let Some(sec) = p.security_text() {
            let (icon, tok) = match p.security {
                Security::Encrypted => (IconName::Lock, color::STATE_OK),
                _ => (IconName::LockOpen, color::STATE_WARN),
            };
            info_row = info_row.child(
                div()
                    .id("card-security")
                    .role(Role::Status)
                    .aria_label(sec.clone())
                    .flex()
                    .flex_row()
                    .gap(px(space::S1))
                    .items_center()
                    .child(Icon::from(icon).size(px(14.)).text_color(tokens(tok, cx)))
                    .child(caption(sec, cx))
                    .test_support(),
            );
        }
        let mut card = div()
            .id("call-card")
            .role(Role::Group)
            .aria_label(tr!(Msg::CallWithState, name = name, state = p.state.text))
            .flex()
            .flex_col()
            .gap(px(space::S2))
            .p(px(space::S4))
            .min_w_0()
            .rounded(px(radius::LG))
            .bg(tokens(color::SURFACE, cx))
            .border_1()
            .border_color(tokens(color::BORDER_SUBTLE, cx))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .justify_between()
                    .gap(px(space::S2))
                    .child(state_pill("card-state", &p.state, cx))
                    .children(if p.shows_duration { call_duration_text(c, now) } else { None }.map(|d| {
                        widgets::status_line("card-duration", tr!(Msg::DurationValue, duration = d), text(typography::TITLE, d))
                    })),
            )
            .child(
                text(typography::HEADING, name.clone())
                    .id("card-caller")
                    .aria_label(name.clone())
                    .min_w_0()
                    .overflow_hidden()
                    .text_ellipsis()
                    .test_support(),
            );
        if let Some(a) = &p.account_title {
            card = card.child(caption(tr!(Msg::ToAccount, account = sanitize(a, 120)), cx).overflow_hidden().text_ellipsis());
        }
        card = card.child(info_row);
        if self.dedicated {
            let address = c.remote_uri.clone();
            card = card.child(caption(sanitize(&c.remote_uri, 256), cx))
                .child(Button::new("card-copy-address").label(t(Msg::CopyNumber)).accessibility_label(t(Msg::CopyNumber)).ghost().on_click(move |_, _, cx| cx.write_to_clipboard(ClipboardItem::new_string(address.clone()))));
        }
        if let Some(t) = &p.transfer {
            card = card.child(transfer_status("transfer", t, id, cx));
        }
        let mut card = card.child(actions.test_support()).children(end_action);
        if self.keypad_call == Some(id) && dringg_app_core::presentation::dial::dtmf_target(m.state.audio_focus_call()) == Some(id) {
            let mut pad = div().id("in-call-keypad").role(Role::Group).aria_label(t(Msg::Keypad)).grid().grid_cols(3).gap(px(space::S2));
            for digit in ["1", "2", "3", "4", "5", "6", "7", "8", "9", "*", "0", "#"] {
                pad = pad.child(Button::new(format!("call-tone-{digit}")).label(digit).accessibility_label(digit).secondary().h(px(42.)).on_click(move |_, _, cx| {
                    intents::submit(cx, move |store| { let _ = store.send_dtmf_to(id, digit); });
                }));
            }
            card = card.child(caption(t(Msg::CallKeypadHint), cx)).child(pad.test_support());
        }
        card.test_support().into_any_element()
    }

    fn row(&self, r: &CallRowPresentation, c: &CallInfo, idx: usize, cx: &mut Context<Self>) -> AnyElement {
        let m = self.model.read(cx);
        let now = m.now();
        let name = r.remote_name.clone();
        let id = r.id;
        let mut actions = div().grid().grid_cols(2).gap(px(space::S2));
        for a in r.actions.iter().copied() {
            // The element id is the English slug of the action, never the (translated) label.
            let (slug, label, aria) = match a {
                CallRowAction::Answer => ("answer", t(Msg::Answer), tr!(Msg::AnswerCallFrom, name = name)),
                CallRowAction::Decline => ("decline", t(Msg::Decline), tr!(Msg::DeclineCallFrom, name = name)),
                CallRowAction::SwitchTo => ("switch", t(Msg::Switch), tr!(Msg::SwitchToCallWith, name = name)),
                CallRowAction::Hold => ("hold", t(Msg::Hold), tr!(Msg::HoldCallWith, name = name)),
                CallRowAction::HangUp => ("hang-up", t(Msg::HangUp), tr!(Msg::HangUpCallWith, name = name)),
                CallRowAction::Dismiss => ("dismiss", t(Msg::Dismiss), t(Msg::Dismiss)),
                CallRowAction::Transfer => ("transfer", t(Msg::TransferEllipsis), tr!(Msg::TransferCallWith, name = name)),
            };
            let bid = format!("row-{idx}-{slug}");
            let n = name.clone();
            let supervision = m.supervision.clone();
            let mut b = Button::new(ElementId::Name(bid.into())).label(label).dense().w_full().min_w_0().h(px(36.)).rounded(px(radius::MD)).secondary().accessibility_label(aria).on_click(cx.listener(move |_, _, _, cx| match a {
                CallRowAction::Answer => intents::submit(cx, move |s| { let _ = s.answer(id); }),
                CallRowAction::Decline | CallRowAction::HangUp => intents::submit(cx, move |s| { let _ = s.hang_up(id); }),
                CallRowAction::SwitchTo => { let supervision = supervision.clone(); intents::submit(cx, move |s| {
                    if !supervision.lock().unwrap_or_else(|p| p.into_inner()).snapshot(&s.state()).is_some_and(|session| session.source == id) { let _ = s.switch_to(id); }
                }); },
                CallRowAction::Hold => { let supervision = supervision.clone(); intents::submit(cx, move |s| {
                    if !supervision.lock().unwrap_or_else(|p| p.into_inner()).snapshot(&s.state()).is_some_and(|session| session.source == id) { let _ = s.hold(id); }
                }); },
                CallRowAction::Dismiss => intents::submit(cx, move |s| s.dismiss_call(id)),
                CallRowAction::Transfer => cx.emit(CallsEvent::Transfer { call: id, name: n.clone() }),
            }));
            if a == CallRowAction::Transfer {
                b = b.disabled(!r.transfer_enabled || m.consultation.is_some());
            }
            if matches!(a, CallRowAction::Hold | CallRowAction::SwitchTo) { b = b.disabled(m.consultation.as_ref().is_some_and(|session| session.source == id)); }
            b = match a {
                CallRowAction::HangUp | CallRowAction::Decline => b.danger(),
                CallRowAction::Answer => b.success(),
                _ if r.prominent == Some(a) => b.primary(),
                _ => b,
            };
            actions = actions.child(b);
        }
        let mut top = div()
            .flex()
            .flex_col()
            .items_start()
            .gap(px(space::S2))
            .child(text(typography::TITLE, name.clone()).w_full().overflow_hidden().text_ellipsis())
            .child(state_pill(ElementId::Name(format!("row-{idx}-state").into()), &r.state, cx));
        if r.shows_duration {
            if let Some(d) = call_duration_text(c, now) {
                top = top.child(caption(d, cx));
            }
        }
        div()
            .id(ElementId::Name(format!("call-row-{idx}").into()))
            .role(Role::Group)
            .aria_label(tr!(Msg::CallWithState, name = name, state = r.state.text))
            .flex()
            .flex_col()
            .gap(px(space::S3))
            .p(px(space::S3))
            .rounded(px(radius::LG))
            .bg(tokens(color::SURFACE, cx))
            .border_1()
            .border_color(cx.theme().border)
            .child(top)
            .children(r.transfer.as_ref().map(|t| transfer_status(format!("row-{idx}-transfer"), t, id, cx)))
            .child(actions)
            .test_support()
            .into_any_element()
    }
}

impl Render for CallsView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let s = self.model.read(cx).state.clone();
        let rows = if self.dedicated { call_list::rows(&s) } else { call_list::rows_below_incoming_banner(&s) };
        if self.keypad_call.is_some_and(|id| dringg_app_core::presentation::dial::dtmf_target(s.audio_focus_call()) != Some(id)) { self.keypad_call = None; }
        if s.calls.is_empty() {
            return div()
                .id("calls-empty")
                .role(Role::Status)
                .aria_label(t(Msg::NoCalls))
                .flex()
                .flex_col()
                .items_center()
                .justify_center()
                .gap(px(space::S2))
                .p(px(space::S6))
                .child(Icon::from(IconName::Phone).size(px(28.)).text_color(tokens(color::TEXT_SECONDARY, cx)))
                .child(text(typography::TITLE, t(Msg::NoCalls)))
                .child(caption(t(Msg::CallsAppearHere), cx))
                .test_support()
                .into_any_element();
        }
        let expanded = call_list::expanded_call_id(&s);
        let mut col = div().id("calls-view").flex().flex_col().gap(px(space::S2)).p(px(space::S3));
        if let Some(session) = self.model.read(cx).consultation.clone() {
            use dringg_app_core::intents::ConsultationPhase;
            let source = session.source;
            let message = match session.phase {
                ConsultationPhase::Calling => Msg::ConsultationCalling,
                ConsultationPhase::Ready => Msg::ConsultationReady,
                ConsultationPhase::Completing => Msg::Transferring,
                ConsultationPhase::Failed => Msg::ConsultationFailed,
            };
            let model = self.model.clone();
            let return_model = model.clone();
            col = col.child(div().id("call-consultation").role(Role::Group).aria_label(t(Msg::SupervisedTransfer)).flex().flex_col().gap(px(space::S2)).p(px(space::S3)).bg(tokens(color::SURFACE, cx))
                .child(text(typography::TITLE, t(Msg::SupervisedTransfer)))
                .child(caption(sanitize(&session.destination, 256), cx))
                .child(widgets::status_line("consultation-status", t(message), caption(t(message), cx)))
                .child(Button::new("consultation-complete").label(t(Msg::CompleteTransfer)).primary().disabled(session.phase != ConsultationPhase::Ready || self.model.read(cx).supervision_busy).on_click(move |_, _, cx| {
                    model.update(cx, |m, cx| m.supervision_job(cx, move |model, store| model.complete(store, source)));
                }))
                .child(Button::new("consultation-return").label(t(Msg::ReturnToCaller)).secondary().disabled(session.phase == ConsultationPhase::Completing || self.model.read(cx).supervision_busy).on_click(move |_, _, cx| {
                    return_model.update(cx, |m, cx| m.supervision_job(cx, move |model, store| model.cancel(store, source)));
                })).test_support());
        }
        if let Some(n) = AudioNotice::make(&s) {
            col = col.child(audio_notice(&n, cx));
        }
        if let Some(h) = call_list::nothing_on_speaker_hint(&s) {
            col = col.child(widgets::notice_line("speaker-hint", color::TEXT_SECONDARY, IconName::VolumeX, h, Role::Status, cx));
        }
        for (i, r) in rows.iter().enumerate() {
            let Some(c) = s.calls.get(&r.id) else { continue };
            col = col.child(if Some(r.id) == expanded { self.card(c, window, cx) } else { self.row(r, c, i, cx) });
        }
        if s.live_calls().len() >= MAX_CALLS {
            col = col.child(caption(tr!(Msg::MaxCallsNote, max = MAX_CALLS), cx));
        }
        col.into_any_element()
    }
}

/// "Connecting audio…" / "Audio could not be started: …" (role Status): shown by the caller only while a call is live.
fn audio_notice(n: &AudioNotice, cx: &App) -> AnyElement {
    let (tok, icon) = match n.kind {
        AudioNoticeKind::Connecting => (color::TEXT_SECONDARY, IconName::LoaderCircle),
        AudioNoticeKind::Failed => (color::STATE_ERROR, IconName::TriangleAlert),
    };
    let mut col = div().flex().flex_col().gap(px(space::S1)).child(widgets::notice_line("audio-notice", tok, icon, n.text.clone(), Role::Status, cx));
    if let Some(d) = &n.detail {
        col = col.child(widgets::status_line("audio-notice-detail", d.clone(), caption(d.clone(), cx)));
    }
    col.into_any_element()
}

/// Blind-transfer progress or outcome of a call: in progress / transferred / "Transfer failed (status reason)" /
/// "Transfer outcome unknown" (neutral, never an error). Failures and unknown outcomes can be dismissed; a failure can
/// simply be retried with Transfer… again.
fn transfer_status(prefix: impl Into<SharedString>, progress: &TransferPresentation, call: CallId, cx: &App) -> AnyElement {
    let prefix: SharedString = prefix.into();
    let (tok, icon, role) = match progress.kind {
        TransferKind::InProgress => (color::TEXT_SECONDARY, IconName::LoaderCircle, Role::Status),
        TransferKind::Succeeded => (color::STATE_OK, IconName::CircleCheck, Role::Status),
        TransferKind::Failed => (color::STATE_ERROR, IconName::TriangleAlert, Role::Alert),
        TransferKind::OutcomeUnknown => (color::TEXT_SECONDARY, IconName::CircleQuestionMark, Role::Status),
    };
    let mut line = div().flex().flex_row().items_start().justify_between().gap(px(space::S2)).child(
        div().flex_1().min_w_0().child(widgets::notice_line(ElementId::Name(format!("{prefix}-status").into()), tok, icon, progress.text.clone(), role, cx)),
    );
    if progress.is_dismissible() {
        line = line.child(
            Button::new(ElementId::Name(format!("{prefix}-dismiss").into()))
                .label(t(Msg::Dismiss))
                .ghost()
                .tight()
                .accessibility_label(t(Msg::DismissTransferMessage))
                .on_click(move |_, _, cx| intents::submit(cx, move |s| s.dismiss_transfer_message(call))),
        );
    }
    let mut col = div().flex().flex_col().gap(px(space::S1)).child(line);
    if let Some(d) = &progress.detail {
        col = col.child(widgets::status_line(ElementId::Name(format!("{prefix}-detail").into()), d.clone(), caption(d.clone(), cx)));
    }
    col.into_any_element()
}
