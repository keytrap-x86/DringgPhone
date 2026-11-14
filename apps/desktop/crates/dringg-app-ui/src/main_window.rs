//! The compact main window (spec amendment 2026-11-14): account status area, incoming-call banner, Dial / Calls
//! content, bottom navigation (Dial, Calls, trailing Settings button), status bar. History is a later task: no tab.
//!
//! Thin view: renders `view_model` / `presentation` models from `AppModel::state`, forwards clicks to intents.

use crate::app::{self, intents, AppModel};
use crate::calls::{CallsEvent, CallsView};
use crate::dial::{DialEvent, DialView};
use crate::theme::tokens;
use crate::view_model::{self, IncomingBanner};
use crate::widgets::{self, caption, probed, state_pill, text, IconName};
use dringg_app_core::design::{color, size, space, typography};
use dringg_app_core::domain::CallId;
use dringg_app_core::presentation::registration::NoticeAction;
use dringg_app_core::presentation::settings::{AppTab, Navigation, SettingsPane};
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{ActiveTheme, Icon, Sizable};
use gpui_kit::*;

pub const KEY_CONTEXT: &str = "DringgMain";

pub struct MainWindow {
    model: Entity<AppModel>,
    pub nav: Navigation,
    pub dial: Entity<DialView>,
    pub calls: Entity<CallsView>,
    focus: FocusHandle,
    banner_focus: FocusHandle,
    banner_call: Option<CallId>,
    tab_focus: [FocusHandle; 2],
    /// Painted-frame facts for drivers (a click hits the last painted frame).
    pub renders: u64,
    _subs: Vec<Subscription>,
}

impl MainWindow {
    pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let model = cx.global::<app::DringgApp>().model.clone();
        let dial = cx.new(|cx| DialView::new(window, cx));
        let calls = cx.new(CallsView::new);
        let mut subs = vec![
            cx.observe_in(&model, window, |this: &mut Self, _, window, cx| this.model_changed(window, cx)),
            cx.subscribe_in(&dial, window, |this: &mut Self, _, e: &DialEvent, window, cx| match e {
                DialEvent::CallPlaced => this.show_tab(AppTab::Calls, window, cx),
            }),
            cx.subscribe_in(&calls, window, |this: &mut Self, _, e: &CallsEvent, window, cx| match e {
                CallsEvent::ShowKeypad => this.show_tab(AppTab::Dial, window, cx),
            }),
        ];
        subs.push(crate::theme::follow_system(window, cx, |cx| cx.global::<app::DringgApp>().prefs.appearance()));
        let focus = cx.focus_handle();
        focus.focus(window, cx);
        MainWindow { model, nav: Navigation::default(), dial, calls, focus, banner_focus: cx.focus_handle().tab_stop(true), banner_call: None, tab_focus: [cx.focus_handle(), cx.focus_handle()], renders: 0, _subs: subs }
    }

    fn model_changed(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        // Spec 7: when an incoming call appears, focus goes to the banner container (a stray key cannot answer;
        // Answer is one Tab away).
        let banner = view_model::incoming_banner(&self.model.read(cx).state).map(|b| b.call);
        if banner.is_some() && banner != self.banner_call {
            self.banner_focus.focus(window, cx);
        }
        self.banner_call = banner;
        cx.notify();
    }

    pub fn show_tab(&mut self, tab: AppTab, window: &mut Window, cx: &mut Context<Self>) {
        if tab == AppTab::History {
            return; // later task: no History tab yet
        }
        self.nav.tab = tab;
        // The previous content (and whatever had focus in it) goes away: focus the selected tab, so keyboard users
        // keep their place and window shortcuts keep a dispatch path.
        let ix = if tab == AppTab::Calls { 1 } else { 0 };
        self.tab_focus[ix].focus(window, cx);
        if tab == AppTab::Calls {
            intents::submit(cx, |s| s.clear_missed_calls());
        }
        cx.notify();
    }

    pub fn focus_dial_field(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.nav.focus_dial_field();
        self.dial.update(cx, |d, cx| d.focus_field(window, cx));
        cx.notify();
    }

    /// Digits, * and # typed while no text field has focus: tones to the call on the speaker, else into the dial field.
    fn key_down(&mut self, e: &KeyDownEvent, window: &mut Window, cx: &mut Context<Self>) {
        let k = &e.keystroke;
        if k.modifiers.alt || k.modifiers.control || k.modifiers.platform {
            return;
        }
        let typed = k.key_char.as_deref().unwrap_or(k.key.as_str());
        let Some(ch) = (typed.chars().count() == 1).then(|| typed.chars().next()).flatten() else { return };
        if !dringg_app_core::presentation::dial::is_dtmf_character(ch) {
            return;
        }
        if self.dial.read(cx).field_focused(window, cx) {
            return; // the text field handles its own typing
        }
        let on_dial = self.nav.tab == AppTab::Dial;
        self.dial.update(cx, |d, cx| d.key_typed(ch, on_dial, window, cx));
        cx.stop_propagation();
    }

    fn header(&self, window: &Window, cx: &App) -> AnyElement {
        let s = &self.model.read(cx).state;
        let statuses = view_model::account_statuses(s);
        let mut col = div()
            .id("account-status")
            .role(Role::Group)
            .aria_label("Accounts")
            .flex()
            .flex_col()
            .gap(px(space::S1))
            .px(px(space::S3))
            .py(px(space::S2))
            .min_h(px(size::TOP_BAR))
            .bg(cx.theme().title_bar)
            .border_b_1()
            .border_color(cx.theme().border);
        if statuses.is_empty() {
            col = col.child(caption("No accounts", cx));
        }
        for (i, a) in statuses.iter().enumerate() {
            let title_row = div()
                .flex()
                .flex_row()
                .items_center()
                .justify_between()
                .gap(px(space::S2))
                .child(text(typography::CAPTION, a.title.clone()).overflow_hidden().text_ellipsis())
                .child(state_pill(ElementId::Name(format!("account-pill-{i}").into()), &a.pill, cx));
            col = col.child(title_row);
            if let Some(n) = &a.notice {
                let profile = a.profile;
                col = col.child(widgets::notice_line(
                        ElementId::Name(format!("account-notice-{i}").into()),
                        color::STATE_WARN,
                        IconName::TriangleAlert,
                        n.text.clone(),
                        Role::Alert,
                        cx,
                    ));
                let mut line = div().flex().flex_row().justify_end().gap(px(space::S1));
                for act in &n.actions {
                    line = line.child(match act {
                        NoticeAction::Edit => Button::new(ElementId::Name(format!("notice-edit-{i}").into()))
                            .label("Edit\u{2026}")
                            .ghost()
                            .xsmall()
                            .accessibility_label(format!("Edit account {}", a.title))
                            .on_click(move |_, _, cx| app::edit_account(profile, cx)),
                        NoticeAction::TryAgain => Button::new(ElementId::Name(format!("notice-retry-{i}").into()))
                            .label("Try again")
                            .ghost()
                            .xsmall()
                            .accessibility_label(format!("Try again to register {}", a.title))
                            .on_click(move |_, _, cx| {
                                intents::submit(cx, move |s| {
                                    let st = s.state();
                                    if let Some(id) = st.profiles.iter().find(|p| p.id() == profile).and_then(|p| p.engine_id) {
                                        let _ = s.set_registered(true, id);
                                    }
                                })
                            }),
                    });
                }
                col = col.child(line);
            }
        }
        let _ = window;
        col.test_support().into_any_element()
    }

    fn banner(&self, b: &IncomingBanner, window: &Window, cx: &App) -> AnyElement {
        let call = b.call;
        let mut info = div().flex().flex_col().flex_1().min_w_0().child(text(typography::TITLE, b.caller.clone())).child(caption(b.uri.clone(), cx));
        if let Some(a) = &b.account {
            info = info.child(caption(format!("to {a}"), cx));
        }
        let answer = Button::new("banner-answer")
            .label("Answer")
            .success()
            .accessibility_label(format!("Answer call from {}", b.caller))
            .on_click(move |_, _, cx| intents::submit(cx, move |s| { let _ = s.answer(call); }));
        let decline = Button::new("banner-decline")
            .label("Decline")
            .danger()
            .accessibility_label(format!("Decline call from {}", b.caller))
            .on_click(move |_, _, cx| intents::submit(cx, move |s| { let _ = s.hang_up(call); }));
        div()
            .id("incoming-banner")
            // Role Alert: the closest GPUI offers to an assertive announcement (GPUI 0.3.12 cannot set a live region).
            .role(Role::Alert)
            .aria_label(b.announcement.clone())
            .test_support()
            .track_focus(&self.banner_focus)
            .m(px(space::S2))
            .p(px(space::S3))
            .rounded(px(dringg_app_core::design::radius::XL))
            .bg(tokens(color::SURFACE_RAISED, cx))
            .border_1()
            .border_color(tokens(color::STATE_INCOMING, cx))
            .shadow_md()
            .flex()
            .flex_col()
            .gap(px(space::S2))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .gap(px(space::S2))
                    .items_center()
                    .child(Icon::from(IconName::PhoneIncoming).size(px(20.)).text_color(tokens(color::STATE_INCOMING, cx)))
                    .child(info),
            )
            .child(div().flex().flex_row().gap(px(space::S2)).child(probed("banner-answer", answer, window, cx)).child(decline))
            .into_any_element()
    }

    fn nav_bar(&self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let calls_title = view_model::calls_tab_title(&self.model.read(cx).state);
        let view = cx.entity().downgrade();
        let tab_button = |tab: AppTab, title: String, id: &'static str, focus: &FocusHandle| {
            let selected = self.nav.tab == tab;
            let v = view.clone();
            let shortcut = format!("{}{}", if cfg!(target_os = "macos") { "\u{2318}" } else { "Ctrl+" }, tab.shortcut_key());
            widgets::tab(id, title, selected, focus, Some(shortcut.into()), cx, move |window, cx| {
                if let Some(v) = v.upgrade() {
                    v.update(cx, |m, cx| m.show_tab(tab, window, cx));
                }
            })
        };
        let dial_tab = tab_button(AppTab::Dial, AppTab::Dial.title().into(), "tab-dial", &self.tab_focus[0]);
        let calls_tab = tab_button(AppTab::Calls, calls_title, "tab-calls", &self.tab_focus[1]);
        let settings = Button::new("open-settings")
            .icon(IconName::Settings)
            .ghost()
            .accessibility_label("Settings")
            .tooltip(if cfg!(target_os = "macos") { "Settings (\u{2318},)" } else { "Settings (Ctrl+,)" })
            .on_click(|_, _, cx| app::open_settings(None, cx));
        div()
            .id("main-nav")
            .role(Role::Navigation)
            .aria_label("Sections")
            .flex()
            .flex_row()
            .items_center()
            .h(px(size::BOTTOM_NAV))
            .px(px(space::S2))
            .gap(px(space::S1))
            .border_t_1()
            .border_color(cx.theme().border)
            .bg(cx.theme().tab_bar)
            .child(
                div()
                    .id("tabs")
                    .role(Role::TabList)
                    .aria_label("Sections")
                    .flex()
                    .flex_row()
                    .gap(px(space::S1))
                    .child(probed("tab-dial", dial_tab, window, cx))
                    .child(probed("tab-calls", calls_tab, window, cx))
                    .test_support(),
            )
            .child(div().flex_1())
            .child(probed("open-settings", settings, window, cx))
            .test_support()
            .into_any_element()
    }

    fn status_bar(&self, cx: &App) -> AnyElement {
        let m = self.model.read(cx);
        let p = view_model::engine_status(&m.state.engine);
        let mut bar = div()
            .flex()
            .flex_col()
            .px(px(space::S3))
            .py(px(space::S1))
            .gap(px(space::S1))
            .bg(cx.theme().status_bar)
            .border_t_1()
            .border_color(cx.theme().border)
            .child(state_pill("engine-status", &p, cx));
        if let Some(issue) = m.meta.storage_issues.first() {
            bar = bar.child(widgets::notice_line("storage-issue", color::STATE_WARN, IconName::TriangleAlert, format!("{}: {}", issue.title, issue.detail), Role::Status, cx));
        }
        bar.into_any_element()
    }

    fn error_banner(&self, cx: &App) -> Option<AnyElement> {
        let e = self.model.read(cx).state.last_error.clone()?;
        let msg = format!("{}: {}", e.title, dringg_app_core::presentation::text::sanitize(&e.detail, 300));
        Some(
            div()
                .flex()
                .flex_row()
                .items_start()
                .gap(px(space::S2))
                .mx(px(space::S2))
                .mt(px(space::S2))
                .p(px(space::S2))
                .rounded(px(dringg_app_core::design::radius::LG))
                .border_1()
                .border_color(tokens(color::STATE_ERROR, cx))
                .child(div().flex_1().child(widgets::notice_line("last-error", color::STATE_ERROR, IconName::TriangleAlert, msg, Role::Alert, cx)))
                .child(Button::new("dismiss-error").label("Dismiss").ghost().xsmall().on_click(|_, _, cx| intents::submit(cx, |s| s.dismiss_error())))
                .into_any_element(),
        )
    }
}

impl Render for MainWindow {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        self.renders += 1;
        let banner = view_model::incoming_banner(&self.model.read(cx).state);
        let content: AnyElement = match self.nav.tab {
            AppTab::Calls => self.calls.clone().into_any_element(),
            _ => self.dial.clone().into_any_element(),
        };
        div()
            .id("main-window")
            .key_context(KEY_CONTEXT)
            .track_focus(&self.focus)
            .on_key_down(cx.listener(Self::key_down))
            .on_action(cx.listener(|this, _: &app::ShowDial, window, cx| this.show_tab(AppTab::Dial, window, cx)))
            .on_action(cx.listener(|this, _: &app::ShowCalls, window, cx| this.show_tab(AppTab::Calls, window, cx)))
            .on_action(cx.listener(|this, _: &app::FocusDialField, window, cx| this.focus_dial_field(window, cx)))
            .size_full()
            .flex()
            .flex_col()
            .bg(cx.theme().background)
            .text_color(cx.theme().foreground)
            .text_size(px(typography::BODY.size))
            .child(self.header(window, cx))
            .children(self.error_banner(cx))
            .children(banner.map(|b| self.banner(&b, window, cx)))
            .child(div().id("main-content").flex_1().min_h_0().overflow_y_scroll().child(content))
            .child(self.nav_bar(window, cx))
            .child(self.status_bar(cx))
    }
}

/// Which pane "Add account…" opens.
pub const ADD_ACCOUNT_PANE: SettingsPane = SettingsPane::Accounts;
