//! Settings ▸ General: appearance System / Light / Dark (applies immediately to every window, stored per identity).
//! Nothing else yet: tray / autostart / notification settings arrive with those features (no placeholder controls).

use crate::app::DringgApp;
use crate::widgets::{caption, choice_group, section_title, Choice};
use dringg_app_core::design::space;
use dringg_app_core::presentation::settings::AppearanceMode;
use gpui_kit::*;

pub fn set_appearance(mode: AppearanceMode, window: Option<&mut Window>, cx: &mut App) {
    cx.global::<DringgApp>().prefs.set_appearance(mode);
    crate::theme::apply(mode, window, cx);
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
}
