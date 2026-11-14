//! Settings ▸ General: appearance System / Light / Dark (applies immediately to every window, stored per identity),
//! then the OS-integration rows that have real behaviour on this OS (`crate::os::OsIntegration`): tray icon and
//! close-to-tray, start at login, call-link handler (status + "Make Dringg Phone the handler for call links"),
//! notification status. A row the OS could support but cannot now (no tray host) is shown disabled with the reason;
//! rows for things this OS does not offer are not shown. Texts come from `dringg-app-platform` / the core crate.

use crate::app::DringgApp;
use crate::widgets::Density;
use crate::os::{self, OsIntegration, OsIntegrationDisabled, TrayAvailability};
use crate::widgets::{caption, choice_group, notice_line, section_title, Choice, IconName};
use dringg_app_core::design::{color, space};
use dringg_app_core::presentation::settings::AppearanceMode;
use dringg_app_platform::autostart::AutostartState;
use dringg_app_platform::url_handler::HandlerStatus;
use gpui_kit::component::button::Button;
use gpui_kit::component::switch::Switch;
use gpui_kit::component::{Disableable};
use gpui_kit::*;

pub fn set_appearance(mode: AppearanceMode, window: Option<&mut Window>, cx: &mut App) {
    cx.global::<DringgApp>().prefs.set_appearance(mode);
    crate::theme::apply(mode, window, cx);
}

/// A status line with an id, role Status and its text as name.
fn status_line(id: &'static str, text: impl Into<SharedString>, cx: &App) -> AnyElement {
    let text: SharedString = text.into();
    div().id(id).role(Role::Status).aria_label(text.clone()).child(caption(text, cx)).test_support().into_any_element()
}

fn switch(id: &'static str, label: &'static str, checked: bool, enabled: bool, on: impl Fn(bool, &mut App) + 'static) -> AnyElement {
    Switch::new(id)
        .label(label)
        .checked(checked)
        .disabled(!enabled)
        .dense()
        .on_click(move |v: &bool, window, cx| {
            on(*v, cx);
            window.refresh();
        })
        .into_any_element()
}

fn os_rows(cx: &App) -> Vec<AnyElement> {
    let mut rows = Vec::new();
    if cx.has_global::<OsIntegrationDisabled>() {
        rows.push(section_title("System integration", cx).into_any_element());
        rows.push(status_line("os-disabled", "Turned off for this run (--no-os-integration): no tray icon, notifications, start at login or call-link handling.", cx));
        return rows;
    }
    let Some(o) = cx.try_global::<OsIntegration>() else { return rows };
    let keep = cx.global::<DringgApp>().prefs.keep_running_in_tray();

    match &o.tray_availability {
        TrayAvailability::NotOffered => {}
        TrayAvailability::Shown | TrayAvailability::Hidden => {
            let shown = o.tray_availability == TrayAvailability::Shown;
            rows.push(section_title("Tray", cx).into_any_element());
            rows.push(switch("tray-show", "Show tray icon", shown, true, os::set_show_tray));
            rows.push(switch("tray-keep-running", "Keep running in the tray when the window is closed", shown && keep, shown, os::set_keep_running));
            if !shown {
                rows.push(status_line("tray-note", "Without the tray icon, closing the window quits Dringg Phone.", cx));
            }
        }
        TrayAvailability::NoHost(why) | TrayAvailability::Failed(why) => {
            rows.push(section_title("Tray", cx).into_any_element());
            rows.push(switch("tray-show", "Show tray icon", false, false, |_, _| {}));
            rows.push(switch("tray-keep-running", "Keep running in the tray when the window is closed", false, false, |_, _| {}));
            let hint = if cfg!(target_os = "linux") { " On GNOME, the AppIndicator extension provides one." } else { "" };
            rows.push(status_line("tray-note", format!("No system tray is available ({why}), so closing the window quits Dringg Phone.{hint}"), cx));
        }
    }

    if let Some(st) = o.autostart_state.as_ref().filter(|s| **s != AutostartState::Unsupported) {
        rows.push(section_title("Start at login", cx).into_any_element());
        rows.push(switch("autostart", "Start Dringg Phone when you sign in", st.is_on(), true, os::set_autostart));
        if let Some(c) = st.caption() {
            rows.push(status_line("autostart-note", c, cx));
        }
        if let Some(("autostart", e)) = o.last_error.as_ref().map(|(k, e)| (*k, e)) {
            rows.push(notice_line("autostart-error", color::STATE_ERROR, IconName::TriangleAlert, e.clone(), Role::Alert, cx).into_any_element());
        }
    }

    if let Some(st) = o.handler_status.as_ref().filter(|s| **s != HandlerStatus::Unsupported) {
        rows.push(section_title("Call links", cx).into_any_element());
        if let Some(t) = st.text() {
            rows.push(status_line("call-links-status", t, cx));
        }
        rows.push(
            Button::new("call-links-register")
                .label("Make Dringg Phone the handler for call links")
                .dense()
                .on_click(|_, window, cx| {
                    os::register_handler(cx);
                    window.refresh();
                })
                .into_any_element(),
        );
        if *st != HandlerStatus::Registered {
            if let Some(uri) = os::handler_settings_uri(cx) {
                rows.push(status_line("call-links-confirm", "Windows keeps the app you chose before: pick Dringg Phone in Default apps.", cx));
                rows.push(Button::new("call-links-system").label("Open Default apps\u{2026}").dense().on_click(move |_, _, cx| cx.open_url(uri)).into_any_element());
            }
        }
        rows.push(status_line("call-links-note", "A link only fills in the number; you always press Call.", cx));
        if let Some(("handler", e)) = o.last_error.as_ref().map(|(k, e)| (*k, e)) {
            rows.push(notice_line("call-links-error", color::STATE_ERROR, IconName::TriangleAlert, e.clone(), Role::Alert, cx).into_any_element());
        }
    }

    if let Some(t) = os::notification_status(cx).and_then(dringg_app_platform::notify::status_text) {
        rows.push(section_title("Notifications", cx).into_any_element());
        rows.push(status_line("notifications-status", t, cx));
    }
    rows
}

pub fn render(window: &Window, cx: &App) -> impl IntoElement {
    let current = cx.global::<DringgApp>().prefs.appearance();
    let choices = AppearanceMode::ALL
        .iter()
        .map(|m| Choice { id: format!("appearance-{}", m.as_str()).into(), title: m.title().into(), selected: *m == current, enabled: true })
        .collect();
    div()
        .id("pane-general-content")
        .flex()
        .flex_col()
        .gap(px(space::S2))
        .child(section_title("Appearance", cx))
        .child(choice_group("appearance", "Appearance", choices, window, cx, |i, window, cx| set_appearance(AppearanceMode::ALL[i], Some(window), cx)))
        .child(caption("System follows the light or dark setting of the operating system.", cx))
        .children(os_rows(cx))
}
