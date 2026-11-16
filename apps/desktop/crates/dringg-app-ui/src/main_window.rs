//! The compact main window (spec amendment 2026-11-14): account status area, incoming-call banner, Dial / Calls /
//! History content, bottom navigation (Dial, Calls, History, trailing Settings button), status bar. The blind-transfer
//! sheet replaces the content area while it is open.
//!
//! Thin view: renders `presentation` models from `AppModel::state`, forwards clicks to intents.

use crate::app::{self, intents, AppModel};
use crate::widgets::Density as _;
use crate::calls::{CallsEvent, CallsView};
use crate::contacts::{ContactsEvent, ContactsView};
use crate::dial::{DialEvent, DialView};
use crate::history::{HistoryEvent, HistoryView};
use crate::theme::tokens;
use crate::transfer::{TransferEvent, TransferSheet};
use dringg_app_core::presentation::app_status::{self, IncomingBanner};
use crate::widgets::{self, caption, probed, text, IconName};
use dringg_app_core::design::{color, size, space, typography};
use dringg_app_core::domain::CallId;
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::tr;
use dringg_app_core::presentation::registration::NoticeAction;
use dringg_app_core::presentation::settings::{AppTab, Navigation, SettingsPane};
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{ActiveTheme, Icon};
use gpui_kit::*;

pub const KEY_CONTEXT: &str = "DringgMain";

pub struct MainWindow {
    model: Entity<AppModel>,
    pub nav: Navigation,
    pub dial: Entity<DialView>,
    pub calls: Entity<CallsView>,
    pub history: Entity<HistoryView>,
    pub contacts: Entity<ContactsView>,
    /// The open blind-transfer sheet and what had focus before it opened.
    pub transfer: Option<Entity<TransferSheet>>,
    transfer_sub: Option<Subscription>,
    transfer_return_focus: Option<FocusHandle>,
    focus: FocusHandle,
    banner_focus: FocusHandle,
    banner_call: Option<CallId>,
    tab_focus: [FocusHandle; 4],
    /// "Quit with N live calls?" (tray Quit), with the focus of its Cancel button.
    pub quit_confirm: Option<usize>,
    quit_focus: FocusHandle,
    /// Painted-frame facts for drivers (a click hits the last painted frame).
    pub renders: u64,
    _subs: Vec<Subscription>,
}

impl MainWindow {
    pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let model = cx.global::<app::DringgApp>().model.clone();
        let dial = cx.new(|cx| DialView::new(window, cx));
        let calls = cx.new(CallsView::new);
        let history = cx.new(HistoryView::new);
        let contacts = cx.new(|cx| ContactsView::new(window, cx));
        let mut subs = vec![
            cx.observe(&dial, |this: &mut Self, _, cx| this.refresh_contacts_presence(cx)),
            cx.observe_in(&model, window, |this: &mut Self, _, window, cx| this.model_changed(window, cx)),
            cx.subscribe_in(&dial, window, |this: &mut Self, _, e: &DialEvent, window, cx| match e {
                DialEvent::CallPlaced => this.show_tab(AppTab::Calls, window, cx),
            }),
            cx.subscribe_in(&calls, window, |this: &mut Self, _, e: &CallsEvent, window, cx| match e {
                CallsEvent::ShowKeypad => this.show_tab(AppTab::Dial, window, cx),
                CallsEvent::Transfer { call, name } => this.open_transfer(*call, name, window, cx),
            }),
            cx.subscribe_in(&history, window, |this: &mut Self, _, e: &HistoryEvent, window, cx| match e {
                HistoryEvent::CallPlaced => this.show_tab(AppTab::Calls, window, cx),
            }),
            cx.subscribe_in(&contacts, window, |this: &mut Self, _, e: &ContactsEvent, window, cx| match e {
                ContactsEvent::Call(destination) => {
                    let contacts = this.contacts.clone();
                    this.dial.update(cx, |dial, cx| dial.call_destination(destination.clone(), window, cx, move |result, _, cx| {
                        contacts.update(cx, |contacts, cx| contacts.finish_call(result, cx));
                    }));
                }
                ContactsEvent::CallPlaced => this.show_tab(AppTab::Calls, window, cx),
            }),
        ];
        subs.push(crate::theme::follow_system(window, cx, |cx| cx.global::<app::DringgApp>().prefs.appearance()));
        // Incoming-call notifications are suppressed while this window is focused (the banner shows the call).
        subs.push(cx.observe_window_activation(window, |_, window, cx| crate::os::set_foreground(window.is_window_active(), cx)));
        let focus = cx.focus_handle();
        focus.focus(window, cx);
        MainWindow {
            model,
            nav: Navigation::default(),
            dial,
            calls,
            history,
            contacts,
            transfer: None,
            transfer_sub: None,
            transfer_return_focus: None,
            focus,
            banner_focus: cx.focus_handle().tab_stop(true),
            banner_call: None,
            tab_focus: [cx.focus_handle(), cx.focus_handle(), cx.focus_handle(), cx.focus_handle()],
            quit_confirm: None,
            quit_focus: cx.focus_handle().tab_stop(true),
            renders: 0,
            _subs: subs,
        }
    }

    fn model_changed(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        // Spec 7: when an incoming call appears, focus goes to the banner container (a stray key cannot answer;
        // Answer is one Tab away).
        let banner = app_status::incoming_banner(&self.model.read(cx).state).map(|b| b.call);
        if banner.is_some() && banner != self.banner_call {
            self.banner_focus.focus(window, cx);
        }
        self.banner_call = banner;
        cx.notify();
    }

    pub fn show_tab(&mut self, tab: AppTab, window: &mut Window, cx: &mut Context<Self>) {
        self.close_transfer(false, window, cx);
        self.nav.tab = tab;
        self.refresh_contacts_presence(cx);
        // The previous content (and whatever had focus in it) goes away: focus the selected tab, so keyboard users
        // keep their place and window shortcuts keep a dispatch path.
        let ix = match tab {
            AppTab::Dial => 0,
            AppTab::Calls => 1,
            AppTab::History => 2,
            AppTab::Contacts => 3,
        };
        self.tab_focus[ix].focus(window, cx);
        if tab == AppTab::Calls {
            intents::submit(cx, |s| s.clear_missed_calls());
        }
        cx.notify();
    }

    fn refresh_contacts_presence(&mut self, cx: &mut Context<Self>) {
        let active = self.nav.tab == AppTab::Contacts;
        let selected = self.dial.read(cx).snap.selected_profile;
        self.contacts.update(cx, |contacts, cx| contacts.set_presence_context(active, selected, cx));
    }

    /// Opens the blind-transfer sheet for `call` (one at a time); the focus goes to its destination field.
    pub fn open_transfer(&mut self, call: CallId, name: &str, window: &mut Window, cx: &mut Context<Self>) {
        if self.transfer.is_some() {
            return;
        }
        self.transfer_return_focus = window.focused(cx);
        let sheet = cx.new(|cx| TransferSheet::new(call, name, window, cx));
        self.transfer_sub = Some(cx.subscribe_in(&sheet, window, |this: &mut Self, _, e: &TransferEvent, window, cx| match e {
            TransferEvent::Closed => this.close_transfer(true, window, cx),
        }));
        self.transfer = Some(sheet);
        cx.notify();
    }

    /// Closes the transfer sheet; `restore` gives the focus back to what had it before.
    pub fn close_transfer(&mut self, restore: bool, window: &mut Window, cx: &mut Context<Self>) {
        if self.transfer.take().is_none() {
            return;
        }
        self.transfer_sub = None;
        match self.transfer_return_focus.take() {
            Some(f) if restore => f.focus(window, cx),
            _ => self.focus.focus(window, cx),
        }
        cx.notify();
    }

    /// A call link (or a forwarded launch): the Dial tab with the destination in the field and the focus there. The
    /// user presses Call; nothing is dialled here.
    pub fn prefill_dial(&mut self, destination: String, window: &mut Window, cx: &mut Context<Self>) {
        self.show_tab(AppTab::Dial, window, cx);
        self.dial.update(cx, |d, cx| d.prefill(destination, window, cx));
        cx.notify();
    }

    /// Asks before quitting with `live` calls (tray Quit).
    pub fn confirm_quit(&mut self, live: usize, window: &mut Window, cx: &mut Context<Self>) {
        self.quit_confirm = Some(live);
        self.quit_focus.focus(window, cx);
        cx.notify();
    }

    fn quit_panel(&self, live: usize, cx: &mut Context<Self>) -> AnyElement {
        let (message, confirm) = dringg_app_core::presentation::menu_bar::QuitPolicy::confirmation(live);
        div()
            .id("quit-confirmation")
            .role(Role::AlertDialog)
            .aria_label(message.clone())
            .test_support()
            .track_focus(&self.quit_focus)
            .m(px(space::S2))
            .p(px(space::S3))
            .rounded(px(dringg_app_core::design::radius::XL))
            .border_1()
            .border_color(tokens(color::STATE_ERROR, cx))
            .bg(tokens(color::SURFACE_RAISED, cx))
            .flex()
            .flex_col()
            .gap(px(space::S2))
            .child(text(typography::BODY, message))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .justify_end()
                    .gap(px(space::S2))
                    .child(Button::new("quit-cancel").label(t(Msg::Cancel)).ghost().on_click(cx.listener(|this, _, _, cx| {
                        this.quit_confirm = None;
                        cx.notify();
                    })))
                    .child(Button::new("quit-confirm").label(confirm).danger().on_click(|_, _, cx| app::request_quit(cx))),
            )
            .into_any_element()
    }

    /// Escape: the quit confirmation, the transfer sheet, else the clear-history confirmation.
    fn close_sheet(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.quit_confirm.take().is_some() {
            cx.notify();
        } else if self.transfer.is_some() {
            self.close_transfer(true, window, cx);
        } else if self.nav.tab == AppTab::Contacts {
            self.contacts.update(cx, |contacts, cx| contacts.close_sheet(window, cx));
        } else {
            self.history.update(cx, |h, cx| h.cancel_confirm(cx));
        }
    }

    pub fn focus_dial_field(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.nav.focus_dial_field();
        self.dial.update(cx, |d, cx| d.focus_field(window, cx));
        cx.notify();
    }

    /// Digits, * and # typed while no text field has focus: tones to the call on the speaker, else into the dial field.
    fn key_down(&mut self, e: &KeyDownEvent, window: &mut Window, cx: &mut Context<Self>) {
        if self.transfer.is_some() || self.nav.tab == AppTab::Contacts {
            return; // the transfer sheet's field takes the typing; tones go to calls only from the pad
        }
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
        let statuses = app_status::account_statuses(s);
        let mut col = div()
            .id("account-status")
            .role(Role::Group)
            .aria_label(t(Msg::MenuAccounts))
            .flex()
            .flex_col()
            .gap(px(space::S2))
            .px(px(space::S4))
            .pt(px(space::S2))
            .pb(px(space::S2))
            .min_h(px(size::TOP_BAR));
        if statuses.is_empty() {
            col = col.child(caption(t(Msg::NoAccounts), cx));
        }
        for (i, a) in statuses.iter().enumerate() {
            let title_row = div()
                .flex()
                .flex_row()
                .items_center()
                .gap(px(space::S3))
                .child(widgets::avatar(&a.title, size::AVATAR, cx))
                .child(
                    div().flex_1().min_w_0().flex().flex_col()
                        .child(text(typography::BODY, a.title.clone()).font_weight(FontWeight::SEMIBOLD).overflow_hidden().text_ellipsis())
                        .child(widgets::status_dot(ElementId::Name(format!("account-pill-{i}").into()), &a.pill, cx)),
                );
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
                            .label(t(Msg::EditEllipsis))
                            .ghost()
                            .tight()
                            .accessibility_label(tr!(Msg::EditAccountNamed, name = a.title))
                            .on_click(move |_, _, cx| app::edit_account(profile, cx)),
                        NoticeAction::TryAgain => Button::new(ElementId::Name(format!("notice-retry-{i}").into()))
                            .label(t(Msg::TryAgain))
                            .ghost()
                            .tight()
                            .accessibility_label(tr!(Msg::TryAgainRegister, name = a.title))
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
        let mut info = div().flex().flex_col().min_w_0().gap(px(space::S1))
            .child(text(typography::HEADING, b.caller.clone())
                .id("banner-caller").aria_label(b.caller.clone())
                .overflow_hidden().text_ellipsis().test_support());
        if b.uri != b.caller {
            info = info.child(caption(b.uri.clone(), cx).overflow_hidden().text_ellipsis());
        }
        if let Some(a) = &b.account {
            info = info.child(caption(tr!(Msg::ToAccount, account = a), cx).overflow_hidden().text_ellipsis());
        }
        let answer = Button::new("banner-answer")
            .label(t(Msg::Answer))
            .icon(IconName::Phone)
            .h(px(space::S10))
            .rounded(px(dringg_app_core::design::radius::MD))
            .success()
            .accessibility_label(tr!(Msg::AnswerCallFrom, name = b.caller))
            .on_click(move |_, _, cx| intents::submit(cx, move |s| { let _ = s.answer(call); }));
        let decline = Button::new("banner-decline")
            .label(t(Msg::Decline))
            .icon(IconName::PhoneOff)
            .h(px(space::S10))
            .rounded(px(dringg_app_core::design::radius::MD))
            .danger()
            .outline()
            .accessibility_label(tr!(Msg::DeclineCallFrom, name = b.caller))
            .on_click(move |_, _, cx| intents::submit(cx, move |s| { let _ = s.hang_up(call); }));
        div()
            .id("incoming-banner")
            // Role Alert: the closest GPUI offers to an assertive announcement (GPUI 0.3.12 cannot set a live region).
            .role(Role::Alert)
            .aria_label(b.announcement.clone())
            .test_support()
            .track_focus(&self.banner_focus)
            .flex_none()
            .my(px(space::S2))
            .mx(px(space::S3))
            .p(px(space::S3))
            .rounded(px(dringg_app_core::design::radius::LG))
            .bg(tokens(color::SURFACE, cx))
            .border_1()
            .border_color(tokens(color::STATE_INCOMING, cx).opacity(0.3))
            .flex()
            .flex_col()
            .gap(px(space::S2))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(space::S2))
                    .text_color(tokens(color::STATE_INCOMING, cx))
                    .child(Icon::from(IconName::PhoneIncoming).size(px(16.)))
                    .child(text(typography::LABEL, t(Msg::IncomingCall))),
            )
            .child(info)
            .child(
                div()
                    .flex()
                    .flex_row()
                    .gap(px(space::S2))
                    .child(div().flex_1().child(probed("banner-answer", answer.w_full(), window, cx)))
                    .child(div().flex_1().child(decline.w_full())),
            )
            .into_any_element()
    }

    fn nav_bar(&self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let calls_title = app_status::calls_tab_title(&self.model.read(cx).state);
        let view = cx.entity().downgrade();
        let tab_button = |tab: AppTab, title: String, icon: IconName, id: &'static str, focus: &FocusHandle| {
            let selected = self.nav.tab == tab;
            let v = view.clone();
            let shortcut = format!("{}{}", if cfg!(target_os = "macos") { "\u{2318}" } else { "Ctrl+" }, tab.shortcut_key());
            widgets::tab(id, title, icon, selected, focus, Some(shortcut.into()), cx, move |window, cx| {
                if let Some(v) = v.upgrade() {
                    v.update(cx, |m, cx| m.show_tab(tab, window, cx));
                }
            })
        };
        let dial_tab = tab_button(AppTab::Dial, AppTab::Dial.title(), IconName::Grid3x3, "tab-dial", &self.tab_focus[0]);
        let calls_tab = tab_button(AppTab::Calls, calls_title, IconName::PhoneCall, "tab-calls", &self.tab_focus[1]);
        let history_tab = tab_button(AppTab::History, AppTab::History.title(), IconName::Clock, "tab-history", &self.tab_focus[2]);
        let contacts_tab = tab_button(AppTab::Contacts, AppTab::Contacts.title(), IconName::User, "tab-contacts", &self.tab_focus[3]);
        let settings = Button::new("open-settings")
            .icon(IconName::Settings)
            .ghost()
            .rounded(px(dringg_app_core::design::radius::PILL))
            .accessibility_label(t(Msg::Settings))
            .tooltip(tr!(Msg::SettingsTooltip, shortcut = if cfg!(target_os = "macos") { "\u{2318}," } else { "Ctrl+," }))
            .on_click(|_, _, cx| app::open_settings(None, cx));
        div()
            .id("main-nav")
            .role(Role::Navigation)
            .aria_label(t(Msg::Sections))
            .flex()
            .flex_row()
            .items_center()
            .h(px(size::BOTTOM_NAV))
            .flex_none()
            .px(px(space::S3))
            .gap(px(space::S2))
            .border_t_1()
            .border_color(tokens(color::BORDER_SUBTLE, cx).opacity(0.6))
            .bg(tokens(color::SURFACE, cx))
            .child(
                div()
                    .id("tabs")
                    .role(Role::TabList)
                    .aria_label(t(Msg::Sections))
                    .flex_1()
                    .flex()
                    .flex_row()
                    .gap(px(space::S1))
                    .child(div().flex_1().min_w_0().flex().child(probed("tab-dial", dial_tab, window, cx)))
                    .child(div().flex_1().min_w_0().flex().child(probed("tab-calls", calls_tab, window, cx)))
                    .child(div().flex_1().min_w_0().flex().child(probed("tab-history", history_tab, window, cx)))
                    .child(div().flex_1().min_w_0().flex().child(probed("tab-contacts", contacts_tab, window, cx)))
                    .test_support(),
            )
            .child(probed("open-settings", settings, window, cx))
            .test_support()
            .into_any_element()
    }

    fn status_bar(&self, cx: &App) -> AnyElement {
        let m = self.model.read(cx);
        let p = app_status::engine_status(&m.state.engine);
        let mut bar = div()
            .flex_none()
            .flex()
            .flex_col()
            .items_center()
            .px(px(space::S3))
            .pt(px(2.))
            .pb(px(space::S2))
            .gap(px(space::S1))
            .bg(tokens(color::SURFACE, cx))
            .child(widgets::status_dot("engine-status", &p, cx));
        if let Some(issue) = m.meta.storage_issues.first() {
            bar = bar.child(widgets::notice_line("storage-issue", color::STATE_WARN, IconName::TriangleAlert, tr!(Msg::ErrorLine, title = issue.title, detail = issue.detail), Role::Status, cx));
        }
        bar.into_any_element()
    }

    fn error_banner(&self, cx: &App) -> Option<AnyElement> {
        let e = self.model.read(cx).state.last_error.clone()?;
        let msg = tr!(Msg::ErrorLine, title = e.title, detail = dringg_app_core::presentation::text::sanitize(&e.detail, 300));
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
                .bg(tokens(color::STATE_ERROR, cx).opacity(0.10))
                .child(div().flex_1().child(widgets::notice_line("last-error", color::STATE_ERROR, IconName::TriangleAlert, msg, Role::Alert, cx)))
                .child(Button::new("dismiss-error").label(t(Msg::Dismiss)).ghost().tight().on_click(|_, _, cx| intents::submit(cx, |s| s.dismiss_error())))
                .into_any_element(),
        )
    }
}

impl Render for MainWindow {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        self.renders += 1;
        let banner = app_status::incoming_banner(&self.model.read(cx).state);
        // The history list scrolls by itself (paging on scroll); the other tabs scroll as a whole.
        let own_scroll = self.nav.tab == AppTab::History && self.transfer.is_none();
        let content: AnyElement = match (&self.transfer, self.nav.tab) {
            (Some(sheet), _) => sheet.clone().into_any_element(),
            (None, AppTab::Calls) => self.calls.clone().into_any_element(),
            (None, AppTab::History) => self.history.clone().into_any_element(),
            (None, AppTab::Contacts) => self.contacts.clone().into_any_element(),
            (None, AppTab::Dial) => self.dial.clone().into_any_element(),
        };
        let content_box = div().id("main-content").flex_1().min_h_0();
        let content_box = if own_scroll { content_box.overflow_hidden() } else { content_box.overflow_y_scroll() };
        div()
            .id("main-window")
            .key_context(KEY_CONTEXT)
            .track_focus(&self.focus)
            .on_key_down(cx.listener(Self::key_down))
            .on_action(cx.listener(|this, _: &app::ShowDial, window, cx| this.show_tab(AppTab::Dial, window, cx)))
            .on_action(cx.listener(|this, _: &app::ShowCalls, window, cx| this.show_tab(AppTab::Calls, window, cx)))
            .on_action(cx.listener(|this, _: &app::ShowContacts, window, cx| this.show_tab(AppTab::Contacts, window, cx)))
            .on_action(cx.listener(|this, _: &app::ShowHistory, window, cx| this.show_tab(AppTab::History, window, cx)))
            .on_action(cx.listener(|this, _: &app::CloseSheet, window, cx| this.close_sheet(window, cx)))
            .on_action(cx.listener(|this, _: &app::FocusDialField, window, cx| this.focus_dial_field(window, cx)))
            .size_full()
            .flex()
            .flex_col()
            .bg(cx.theme().background)
            .text_color(cx.theme().foreground)
            .text_size(px(crate::widgets::type_size(typography::BODY)))
            .child(self.header(window, cx))
            .children(self.error_banner(cx))
            .children(self.quit_confirm.map(|n| self.quit_panel(n, cx)))
            .children(banner.map(|b| self.banner(&b, window, cx)))
            .child(content_box.child(content))
            .child(self.nav_bar(window, cx))
            .child(self.status_bar(cx))
    }
}

/// Which pane "Add account…" opens.
pub const ADD_ACCOUNT_PANE: SettingsPane = SettingsPane::Accounts;
