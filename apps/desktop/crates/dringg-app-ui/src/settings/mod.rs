//! The settings window (separate GPUI window, one instance; Mod+, or the Settings button open/focus it): panes General,
//! Accounts, Audio (`presentation::settings::SettingsPane`), the last selected pane is remembered (`SettingsModel`).

pub mod accounts;
pub mod audio;
pub mod general;

use crate::app::{self, AppModel};
use accounts::AccountsPane;
use dringg_app_core::design::{space, typography};
use dringg_app_core::domain::Uuid;
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::presentation::settings::SettingsPane;
use gpui_kit::component::ActiveTheme;
use gpui_kit::*;

pub const KEY_CONTEXT: &str = "DringgSettings";

pub struct SettingsWindow {
    model: Entity<AppModel>,
    pub pane: SettingsPane,
    pub accounts: Entity<AccountsPane>,
    focus: FocusHandle,
    pane_focus: [FocusHandle; 3],
    pub renders: u64,
    _subs: Vec<Subscription>,
}

impl SettingsWindow {
    pub fn new(pane: SettingsPane, edit: Option<Uuid>, window: &mut Window, cx: &mut Context<Self>) -> Self {
        let model = cx.global::<app::DringgApp>().model.clone();
        let accounts = cx.new(|cx| AccountsPane::new(window, cx));
        let subs = vec![
            cx.observe(&model, |_, _, cx| cx.notify()),
            crate::theme::follow_system(window, cx, |cx| cx.global::<app::DringgApp>().prefs.appearance()),
        ];
        let focus = cx.focus_handle();
        focus.focus(window, cx);
        let mut s = SettingsWindow { model, pane, accounts, focus, pane_focus: [cx.focus_handle(), cx.focus_handle(), cx.focus_handle()], renders: 0, _subs: subs };
        s.show(pane, edit, window, cx);
        s
    }

    /// Shows `pane` (and opens the editor of `edit`).
    pub fn show(&mut self, pane: SettingsPane, edit: Option<Uuid>, window: &mut Window, cx: &mut Context<Self>) {
        self.pane = pane;
        crate::os::settings_pane_shown(Some(pane), cx);
        if let Some(id) = edit {
            let taken = cx.global::<app::DringgApp>().settings.borrow_mut().take_account_to_edit();
            self.accounts.update(cx, |a, cx| a.edit(taken.unwrap_or(id), window, cx));
        } else if cx.global::<app::DringgApp>().settings.borrow_mut().take_add_account_request() {
            self.accounts.update(cx, |a, cx| a.add(window, cx));
        }
        cx.notify();
    }

    fn select(&mut self, pane: SettingsPane, cx: &mut Context<Self>) {
        cx.global::<app::DringgApp>().settings.borrow_mut().select(pane);
        self.pane = pane;
        crate::os::settings_pane_shown(Some(pane), cx);
        cx.notify();
    }

    fn close_sheet(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        self.accounts.update(cx, |a, cx| a.close_sheet(window, cx));
    }
}

impl Render for SettingsWindow {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        self.renders += 1;
        let mut tabs = div().id("settings-panes").role(Role::TabList).aria_label(t(Msg::Settings)).flex().flex_row().gap(px(space::S1));
        let view = cx.entity().downgrade();
        for (i, p) in SettingsPane::ALL.into_iter().enumerate() {
            let v = view.clone();
            let t = crate::widgets::tab(format!("pane-{}", p.as_str()), p.title(), match p {
                SettingsPane::General => crate::widgets::IconName::Settings,
                SettingsPane::Accounts => crate::widgets::IconName::User,
                SettingsPane::Audio => crate::widgets::IconName::Volume2,
            }, self.pane == p, &self.pane_focus[i], None, cx, move |_, cx| {
                if let Some(v) = v.upgrade() {
                    v.update(cx, |s, cx| s.select(p, cx));
                }
            });
            tabs = tabs.child(crate::widgets::probed(format!("pane-{}", p.as_str()), t, window, cx));
        }
        let content: AnyElement = match self.pane {
            SettingsPane::General => general::render(window, cx).into_any_element(),
            SettingsPane::Accounts => self.accounts.clone().into_any_element(),
            SettingsPane::Audio => audio::render(&self.model, window, cx).into_any_element(),
        };
        div()
            .id("settings-window")
            .key_context(KEY_CONTEXT)
            .track_focus(&self.focus)
            .on_action(cx.listener(|this, _: &app::CloseSheet, window, cx| this.close_sheet(window, cx)))
            // Mod+, inside this window: it is already the settings window (keeps the global handler from re-entering).
            .on_action(|_: &app::OpenSettings, _, _| {})
            .size_full()
            .flex()
            .flex_col()
            .bg(cx.theme().background)
            .text_color(cx.theme().foreground)
            .text_size(px(crate::widgets::type_size(typography::BODY)))
            .child(div().px(px(space::S3)).py(px(space::S2)).bg(crate::theme::tokens(dringg_app_core::design::color::SURFACE, cx)).border_b_1().border_color(cx.theme().border).child(tabs.test_support()))
            .child(div().id("settings-content").flex_1().min_h_0().overflow_y_scroll().p(px(space::S3)).child(content))
    }
}
