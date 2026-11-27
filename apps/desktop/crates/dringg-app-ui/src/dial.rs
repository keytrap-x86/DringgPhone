//! Dial tab: destination field, 12-key pad with letters, account selector (several registered accounts), Call button
//! with its disabled reason, DTMF mode during a call ("Send tones" / "Dial a new call"), empty state with
//! "Add account…".
//!
//! The rules are `DialPadModel` (core crate). It may block (DTMF, placing a call), so it lives behind a mutex that ONLY
//! intent jobs touch; after each job the view copies a `DialSnapshot` and renders that. Jobs run in submission order, so
//! key presses and typing are never reordered.

use crate::app::{self, intents, AppModel};
use gpui_kit::component::Sizable as _;
use crate::theme::tokens;
use crate::widgets::{self, caption, choice_group, probed, text, Choice, IconName};
use dringg_app_core::design::{color, size, space, typography};
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::tr;
use dringg_app_core::domain::{CallId, PresentableError, Uuid};
use dringg_app_core::intents::{DialPadModel, PadMode};
use dringg_app_core::presentation::dial;
use dringg_app_core::state::EngineStatus;
use gpui_kit::component::button::{Button, ButtonCustomVariant, ButtonVariants};
use gpui_kit::component::input::{Input, InputEvent, InputState};
use gpui_kit::component::menu::{DropdownMenu, PopupMenuItem};
use gpui_kit::component::{ActiveTheme, Disableable, Icon};
use gpui_kit::*;
use std::sync::{Arc, Mutex};

pub enum DialEvent {
    /// A call was placed: the main window shows the Calls tab.
    CallPlaced,
}

/// What the view renders from the dial model.
#[derive(Clone, Debug, Default)]
pub struct DialSnapshot {
    pub text: String,
    pub error: Option<PresentableError>,
    pub pad_mode: Option<PadMode>,
    pub selected_profile: Option<Uuid>,
    pub sent_tones: String,
}

impl DialSnapshot {
    fn of(m: &DialPadModel) -> Self {
        DialSnapshot { text: m.text.clone(), error: m.error().cloned(), pad_mode: Some(m.pad_mode), selected_profile: m.selected_profile, sent_tones: m.sent_tones().to_string() }
    }
}

pub struct DialView {
    model: Entity<AppModel>,
    dial: Arc<Mutex<DialPadModel>>,
    pub snap: DialSnapshot,
    /// Dial jobs in flight; the field is reconciled with the model only when none is pending.
    pending: usize,
    placing: bool,
    /// The pad key shown as pressed right now (clicked or typed), and the generation that clears it.
    flash: Option<char>,
    flash_gen: u64,
    /// Field text at the last change, to tell which character was typed.
    last_field: String,
    pub input: Entity<InputState>,
    _subs: Vec<Subscription>,
}

impl EventEmitter<DialEvent> for DialView {}

impl DialView {
    pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let model = cx.global::<app::DringgApp>().model.clone();
        let input = cx.new(|cx| InputState::new(window, cx).placeholder(t(Msg::NumberOrSipAddress)));
        let subs = vec![
            cx.observe(&model, |_, _, cx| cx.notify()),
            cx.subscribe_in(&input, window, |this: &mut Self, _, e: &InputEvent, window, cx| match e {
                InputEvent::Change => {
                    let new = this.input.read(cx).value().to_string();
                    // One pad character appended by typing: light its key up like a click would.
                    if let Some(rest) = new.strip_prefix(this.last_field.as_str()) {
                        let mut cs = rest.chars();
                        if let (Some(ch), None) = (cs.next(), cs.next()) {
                            this.flash_key(ch, cx);
                        }
                    }
                    this.last_field = new.clone();
                    this.job(window, cx, move |m, _| {
                        let old = m.text.clone();
                        m.text_changed(&old, &new);
                    });
                }
                InputEvent::PressEnter { .. } => this.call(window, cx),
                _ => {}
            }),
        ];
        DialView { model, dial: Arc::new(Mutex::new(DialPadModel::new())), snap: DialSnapshot { pad_mode: Some(PadMode::Tones), ..Default::default() }, pending: 0, placing: false, flash: None, flash_gen: 0, last_field: String::new(), input, _subs: subs }
    }

    /// Runs `f` on the dial model on the intent queue, then renders the new snapshot and reconciles the field.
    fn job(&mut self, window: &mut Window, cx: &mut Context<Self>, f: impl FnOnce(&mut DialPadModel, &dringg_app_core::intents::Store) + Send + 'static) {
        let dial = self.dial.clone();
        self.pending += 1;
        intents::run_in(
            window,
            cx,
            move |store| {
                let mut m = dial.lock().unwrap_or_else(|p| p.into_inner());
                f(&mut m, store);
                DialSnapshot::of(&m)
            },
            |this: &mut Self, snap, window, cx| {
                this.pending -= 1;
                this.apply(snap, window, cx);
            },
        );
    }

    fn apply(&mut self, snap: DialSnapshot, window: &mut Window, cx: &mut Context<Self>) {
        if self.pending == 0 && self.input.read(cx).value().as_ref() != snap.text {
            let t = snap.text.clone();
            self.input.update(cx, |i, cx| i.set_value(t, window, cx));
        }
        if self.pending == 0 {
            self.last_field = snap.text.clone();
        }
        self.snap = snap;
        cx.notify();
    }

    /// Shows `key`'s pad button as pressed for a moment (typing gives the same feedback as clicking).
    fn flash_key(&mut self, key: char, cx: &mut Context<Self>) {
        let key = key.to_ascii_uppercase();
        if !dial::KEYS.iter().any(|(d, _)| *d == key) {
            return;
        }
        self.flash = Some(key);
        self.flash_gen += 1;
        let generation = self.flash_gen;
        cx.notify();
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(std::time::Duration::from_millis(180)).await;
            let _ = this.update(cx, |this, cx| {
                if this.flash_gen == generation {
                    this.flash = None;
                    cx.notify();
                }
            });
        })
        .detach();
    }

    pub fn field_focused(&self, window: &Window, cx: &App) -> bool {
        self.input.read(cx).focus_handle(cx).is_focused(window)
    }

    /// Puts `text` into the field as a paste (the core's paste sanitising applies) and focuses it. Never dials.
    pub fn prefill(&mut self, text: String, window: &mut Window, cx: &mut Context<Self>) {
        self.job(window, cx, move |m, _| {
            let old = m.text.clone();
            m.text_changed(&old, &text);
        });
        self.focus_field(window, cx);
    }

    pub fn focus_field(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.input.update(cx, |i, cx| i.focus(window, cx));
    }

    /// A pad key (click, or a typed digit while the field has no focus): tones while a call is on the speaker and the
    /// mode is "Send tones", else appended to the field (the core model decides).
    pub fn press(&mut self, key: char, window: &mut Window, cx: &mut Context<Self>) {
        self.flash_key(key, cx);
        self.job(window, cx, move |m, s| m.press(s, key));
    }

    /// A digit typed outside text fields. On the Calls tab only tones are sent (nothing is typed into a hidden field).
    pub fn key_typed(&mut self, key: char, on_dial_tab: bool, window: &mut Window, cx: &mut Context<Self>) {
        let tones = self.pad_sends_tones(cx);
        if tones || on_dial_tab {
            self.press(key, window, cx);
        }
        if !tones && on_dial_tab {
            self.focus_field(window, cx);
        }
    }

    pub fn pad_sends_tones(&self, cx: &App) -> bool {
        let s = &self.model.read(cx).state;
        dial::dtmf_target(s.audio_focus_call()).is_some() && self.snap.pad_mode == Some(PadMode::Tones)
    }

    fn set_pad_mode(&mut self, mode: PadMode, window: &mut Window, cx: &mut Context<Self>) {
        self.job(window, cx, move |m, _| m.pad_mode = mode);
    }

    fn select_profile(&mut self, id: Uuid, window: &mut Window, cx: &mut Context<Self>) {
        self.job(window, cx, move |m, _| m.selected_profile = Some(id));
    }

    fn backspace(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.job(window, cx, |m, _| m.backspace());
    }

    /// Why Call is disabled (the core rule with this view's in-flight flag).
    pub fn disabled_reason(&self, cx: &App) -> Option<String> {
        let s = &self.model.read(cx).state;
        dial::call_disabled_reason(&s.engine, !s.profiles.is_empty(), !s.dialable_profiles().is_empty(), &self.snap.text, self.placing, s.live_calls().len())
    }

    pub fn call(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.disabled_reason(cx).is_some() {
            return;
        }
        self.placing = true;
        let dial = self.dial.clone();
        self.pending += 1;
        intents::run_in(
            window,
            cx,
            move |store| {
                let mut m = dial.lock().unwrap_or_else(|p| p.into_inner());
                let placed = m.call(store);
                (placed, DialSnapshot::of(&m))
            },
            |this: &mut Self, (placed, snap), window, cx| {
                this.pending -= 1;
                this.placing = false;
                this.apply(snap, window, cx);
                if placed.is_some() {
                    cx.emit(DialEvent::CallPlaced);
                }
            },
        );
        cx.notify();
    }

    /// Calls a saved destination using the current account without replacing the user's keypad draft or sending tones.
    /// Account selection and availability are resolved on the same queue as every other dial intent.
    pub fn call_destination(
        &mut self,
        destination: String,
        window: &mut Window,
        cx: &mut Context<Self>,
        done: impl FnOnce(Result<CallId, PresentableError>, &mut Window, &mut Context<Self>) + 'static,
    ) {
        if self.placing {
            done(Err(PresentableError::new(PresentableError::failed_title(Msg::ActionPlaceCall), t(Msg::CallCalling))), window, cx);
            return;
        }
        self.placing = true;
        let dial = self.dial.clone();
        intents::run_in(window, cx, move |store| {
            let selected = dial.lock().unwrap_or_else(|p| p.into_inner()).selected_profile;
            store.place_call(&destination, selected)
        }, move |this, result, window, cx| {
            this.placing = false;
            done(result, window, cx);
            cx.notify();
        });
        cx.notify();
    }

    fn empty_state(&self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let add = Button::new("add-account")
            .label(t(Msg::AddAccountEllipsis))
            .primary()
            .accessibility_label(t(Msg::AddAccount))
            .on_click(|_, _, cx| app::add_account(cx));
        div()
            .id("dial-empty")
            .flex()
            .flex_col()
            .items_center()
            .justify_center()
            .gap(px(space::S2))
            .p(px(space::S6))
            .size_full()
            .child(text(typography::TITLE, t(Msg::NoAccounts)))
            .child(caption(t(Msg::AddSipAccountHint), cx))
            .child(probed("add-account", add, window, cx))
            .into_any_element()
    }

    fn pad(&self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let mut grid = div().id("dial-pad").role(Role::Group).aria_label(t(Msg::DialPad)).flex().flex_col().items_center().gap(px(space::S3));
        let hover = crate::theme::mix_tokens(color::SURFACE_SUNKEN, color::ACCENT, 0.16, cx);
        let pressed = crate::theme::mix_tokens(color::SURFACE_SUNKEN, color::ACCENT, 0.38, cx);
        for row in dial::KEYS.chunks(3) {
            let mut r = div().flex().flex_row().justify_center().gap(px(space::S6));
            for &(digit, letters) in row {
                let id = match digit {
                    '*' => "key-star".to_string(),
                    '#' => "key-pound".to_string(),
                    d => format!("key-{d}"),
                };
                let probe_name: &'static str = match digit {
                    '6' => "key-6",
                    '0' => "key-0",
                    _ => "key",
                };
                let flashed = self.flash == Some(digit);
                let b = Button::new(ElementId::Name(id.into()))
                    .accessibility_label(dial::accessibility_label(digit, letters))
                    .custom(
                        ButtonCustomVariant::new(cx)
                            .color(if flashed { pressed } else { tokens(color::SURFACE_SUNKEN, cx) })
                            .foreground(tokens(color::TEXT, cx))
                            .hover(hover)
                            .active(pressed),
                    )
                    .rounded(px(dringg_app_core::design::radius::PILL))
                    .size(px(dringg_app_core::design::size::DIAL_KEY))
                    .child(
                        div()
                            .flex()
                            .flex_col()
                            .items_center()
                            .child(text(typography::HEADING, digit.to_string()).font_weight(FontWeight::MEDIUM).line_height(px(24.)))
                            .child(
                                div()
                                    .text_size(px(9.))
                                    .line_height(px(12.))
                                    .font_weight(FontWeight::SEMIBOLD)
                                    .text_color(tokens(color::TEXT_TERTIARY, cx))
                                    .child(if letters.is_empty() { " ".to_string() } else { letters.chars().map(|c| c.to_string()).collect::<Vec<_>>().join(" ") }),
                            ),
                    )
                    .on_click(cx.listener(move |this, _, window, cx| this.press(digit, window, cx)));
                // Custom buttons tint their idle fill with transparency; keep an opaque circle behind each key.
                r = r.child(
                    div()
                        .flex_none()
                        .rounded(px(dringg_app_core::design::radius::PILL))
                        .bg(tokens(color::SURFACE_SUNKEN, cx))
                        .child(if probe_name == "key" { b.into_any_element() } else { probed(probe_name, b, window, cx) }),
                );
            }
            grid = grid.child(r);
        }
        grid.test_support().into_any_element()
    }
}

impl Render for DialView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let s = self.model.read(cx).state.clone();
        if s.profiles.is_empty() && matches!(s.engine, EngineStatus::Running | EngineStatus::Starting) {
            return self.empty_state(window, cx);
        }
        let dialable: Vec<(Uuid, String)> = s.dialable_profiles().iter().map(|p| (p.id(), dringg_app_core::presentation::text::sanitize(&p.settings.title(), 120))).collect();
        let effective = dialable.iter().find(|(id, _)| Some(*id) == self.snap.selected_profile).or(dialable.first()).cloned();
        let mut col = div().id("dial-view").flex().flex_col().gap(px(space::S3)).px(px(space::S4)).py(px(space::S3));

        if dialable.len() > 1 {
            let ids: Vec<Uuid> = dialable.iter().map(|(id, _)| *id).collect();
            let choices = dialable
                .iter()
                .enumerate()
                .map(|(i, (id, t))| Choice { id: format!("call-from-{i}").into(), title: t.clone().into(), selected: effective.as_ref().map(|e| e.0) == Some(*id), enabled: true })
                .collect();
            let view = cx.entity().downgrade();
            col = col.child(widgets::section_title(t(Msg::CallFrom), cx)).child(choice_group("call-from", t(Msg::CallFromAccount), choices, window, cx, move |i, window, cx| {
                if let (Some(v), Some(id)) = (view.upgrade(), ids.get(i).copied()) {
                    v.update(cx, |d, cx| d.select_profile(id, window, cx));
                }
            }));
        } else if let Some((_, t)) = &effective {
            col = col.child(caption(tr!(Msg::CallingFrom, account = t), cx));
        }

        let realtime = self.model.read(cx).realtime.clone();
        let notice_id = effective.as_ref().map(|e| e.0).or_else(|| s.profiles.first().map(|p| p.id()));
        if let Some((id, link)) = notice_id.and_then(|id| realtime.links.iter().find(|l| l.client_account_id == id.to_string()).map(|l| (id, l))) {
            let account = realtime.observation.as_ref().and_then(|o| o.accounts.iter().find(|a| a.account_id == link.id));
            let known = realtime.connected && account.is_some();
            let master = account.and_then(|a| a.master.as_ref());
            let here = known && master.is_some_and(|m| Some(&m.installation_id) == realtime.installation_id.as_ref());
            let busy = realtime.selection.as_ref().is_some_and(|s| s.pending);
            let pending = realtime.selection.as_ref().is_some_and(|s| s.pending && s.local_account_id == id.to_string());
            let title = if !known { t(Msg::RealtimeReconnecting) } else if here { t(Msg::CallsRingHere) } else if let Some(master) = master {
                tr!(Msg::CallsRingOn, name = dringg_app_core::presentation::text::sanitize(&master.name, 120))
            } else { t(Msg::MasterNone) };
            let accessible_title = if known { title.clone() } else { t(Msg::RealtimeDisconnected) };
            let status = if pending { format!("{accessible_title} · {}", t(Msg::SwitchingDevices)) } else { accessible_title };
            let mut row = div().id("master-notice-row").w_full().min_w_0().flex().flex_row().items_center().gap(px(space::S1)).min_h(px(size::CONTROL_HEIGHT))
                .child(Icon::new(if pending { IconName::LoaderCircle } else if !known { IconName::WifiOff } else { IconName::PhoneIncoming })
                    .size(px(14.)).text_color(tokens(color::TEXT_SECONDARY, cx)))
                .child(div().flex_1().min_w_0().overflow_hidden().child(widgets::status_line("master-device-status", status,
                    caption(title, cx).w_full().overflow_hidden().text_ellipsis().whitespace_nowrap())));
            if known && !here && !busy && dialable.iter().any(|(profile, _)| *profile == id) {
                let model = self.model.clone();
                row = row.child(Button::new("receive-calls-here").label(t(Msg::ReceiveCallsHereShort))
                    .accessibility_label(t(Msg::ReceiveCallsHere)).tooltip(t(Msg::ReceiveCallsHere)).ghost().small().h(px(size::CONTROL_HEIGHT))
                    .on_click(move |_, _, cx| model.update(cx, |m, cx| {
                        let mode = dringg_app_realtime::SelectionMode::ThisDevice;
                        if let Some(client) = &m.realtime_client {
                            match client.select(id, mode) {
                                Ok(view) => m.realtime = view,
                                Err(error) => m.realtime.selection = Some(dringg_app_realtime::Selection { local_account_id: id.to_string(), pending: false, error: Some(error), mode }),
                            }
                        }
                        cx.notify();
                    })));
            }
            if known && !busy {
                let model = self.model.clone();
                row = row.child(Button::new("automatic-master").label("⋯")
                    .accessibility_label(t(Msg::CallReceptionOptions)).tooltip(t(Msg::CallReceptionOptions)).ghost().small()
                    .w(px(size::CONTROL_HEIGHT)).h(px(size::CONTROL_HEIGHT))
                    .dropdown_menu_with_anchor(Anchor::TopRight, move |menu, _, _| {
                        let model = model.clone();
                        menu.item(PopupMenuItem::new(t(Msg::AutomaticSelection)).on_click(move |_, _, cx| model.update(cx, |m, cx| {
                            let mode = dringg_app_realtime::SelectionMode::Automatic;
                            if let Some(client) = &m.realtime_client {
                                match client.select(id, mode) {
                                    Ok(view) => m.realtime = view,
                                    Err(error) => m.realtime.selection = Some(dringg_app_realtime::Selection { local_account_id: id.to_string(), pending: false, error: Some(error), mode }),
                                }
                            }
                            cx.notify();
                        })))
                    }));
            }
            let mut notice = div().id("master-notice").w_full().min_w_0().flex().flex_col().gap(px(space::S1)).child(row.test_support());
            if known && !pending && realtime.selection.as_ref().is_some_and(|s| s.local_account_id == id.to_string() && s.error.is_some()) {
                let error = t(Msg::DeviceSelectionFailed);
                notice = notice.child(div().id("master-selection-error").role(Role::Alert).aria_label(error.clone())
                    .child(caption(error, cx).text_color(tokens(color::STATE_ERROR, cx))).test_support());
            }
            col = col.child(notice.test_support());
        }

        let field = Input::new(&self.input).id("dial-field").aria_label(t(Msg::NumberOrSipAddress)).appearance(false).bordered(false).with_size(gpui_kit::component::Size::Large);
        let back = Button::new("dial-backspace")
            .icon(IconName::Delete)
            .ghost()
            .rounded(px(dringg_app_core::design::radius::PILL))
            .accessibility_label(t(Msg::DeleteLastCharacter))
            .on_click(cx.listener(|this, _, window, cx| this.backspace(window, cx)));
        col = col.child(
            div()
                .flex()
                .flex_row()
                .gap(px(space::S1))
                .items_center()
                .h(px(52.))
                .pl(px(space::S2))
                .pr(px(space::S2))
                .rounded(px(dringg_app_core::design::radius::LG))
                .bg(tokens(color::SURFACE, cx))
                .border_1()
                .border_color(tokens(color::BORDER_SUBTLE, cx).opacity(0.7))
                .child(div().flex_1().min_w_0().child(probed("dial-field", field, window, cx)))
                .child(back),
        );

        if dial::dtmf_target(s.audio_focus_call()).is_some() {
            let mode = self.snap.pad_mode.unwrap_or(PadMode::Tones);
            let view = cx.entity().downgrade();
            let choices = vec![
                Choice { id: "pad-tones".into(), title: t(Msg::SendTones).into(), selected: mode == PadMode::Tones, enabled: true },
                Choice { id: "pad-dial".into(), title: t(Msg::DialNewCall).into(), selected: mode == PadMode::Dial, enabled: true },
            ];
            col = col.child(choice_group("pad-mode", t(Msg::PadKeysDo), choices, window, cx, move |i, window, cx| {
                if let Some(v) = view.upgrade() {
                    v.update(cx, |d, cx| d.set_pad_mode(if i == 0 { PadMode::Tones } else { PadMode::Dial }, window, cx));
                }
            }));
            if mode == PadMode::Tones {
                let status = if self.snap.sent_tones.is_empty() {
                    t(Msg::KeysSentAsTones)
                } else {
                    tr!(Msg::KeysSentAsTonesList, tones = self.snap.sent_tones)
                };
                col = col.child(widgets::status_line("dtmf-status", status.clone(), caption(status, cx)));
            }
        }

        col = col.child(self.pad(window, cx));

        if let Some(e) = &self.snap.error {
            col = col.child(widgets::notice_line(
                "dial-error",
                color::STATE_ERROR,
                IconName::TriangleAlert,
                tr!(Msg::ErrorLine, title = e.title, detail = dringg_app_core::presentation::text::sanitize(&e.detail, 300)),
                Role::Alert,
                cx,
            ));
        }
        let reason = self.disabled_reason(cx);
        let call = Button::new("call")
            .label(t(Msg::Call))
            .icon(IconName::Phone)
            .success()
            .with_size(gpui_kit::component::Size::Large)
            .rounded(px(dringg_app_core::design::radius::PILL))
            .h(px(56.))
            .w(px(dringg_app_core::design::size::DIAL_KEY * 3.0 + space::S6 * 2.0))
            .disabled(reason.is_some())
            .accessibility_label(t(Msg::Call))
            .on_click(cx.listener(|this, _, window, cx| this.call(window, cx)));
        col = col.child(div().flex().flex_row().justify_center().pt(px(space::S2)).child(probed("call", call, window, cx)));
        if let Some(r) = reason {
            col = col.child(div().flex().flex_row().justify_center().child(widgets::status_line("call-disabled-reason", r.clone(), caption(r, cx))));
        }
        col.bg(cx.theme().background).into_any_element()
    }
}
