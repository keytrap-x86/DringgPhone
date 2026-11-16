//! The gpui-component `Theme` generated from `dringg_app_core::design` tokens (light and dark): colours, radii, base font
//! size, focus ring colour. Nothing else in the app hard-codes a colour; views take colours from [`tokens`] or from the
//! component theme built here.
//!
//! Appearance (System / Light / Dark, `presentation::settings::AppearanceMode`) is applied BEFORE the first window opens
//! ([`install`]) and at run time ([`apply`]); in System mode every window follows the OS live
//! ([`follow_system`] = `observe_window_appearance`).

use dringg_app_core::design::{color, radius, typography, ColorScheme, ColorToken};
use dringg_app_core::presentation::settings::AppearanceMode;
use gpui_kit::component::{Theme, ThemeConfig, ThemeConfigColors, ThemeMode};
use gpui_kit::{rgb, App, Context, Hsla, SharedString, Subscription, Window, WindowAppearance};
use std::rc::Rc;

/// `#RRGGBB` of a token in a scheme.
pub fn hex(t: ColorToken, s: ColorScheme) -> SharedString {
    t.hex(s).into()
}

/// A token as a GPUI colour.
pub fn hsla(t: ColorToken, s: ColorScheme) -> Hsla {
    rgb(t.value(s)).into()
}

/// Linear mix of two sRGB hex colours (`f` = share of `b`), for hover/active shades the spec does not name.
fn mix(a: u32, b: u32, f: f32) -> u32 {
    let ch = |v: u32, sh: u32| ((v >> sh) & 0xFF) as f32;
    let m = |sh: u32| ((ch(a, sh) * (1.0 - f) + ch(b, sh) * f).round() as u32) << sh;
    m(16) | m(8) | m(0)
}

fn mixed(a: ColorToken, b: ColorToken, f: f32, s: ColorScheme) -> Option<SharedString> {
    Some(format!("#{:06X}", mix(a.value(s), b.value(s), f)).into())
}

/// Mix of two tokens in the current scheme (`f` = share of `b`): hover and pressed shades of custom controls.
pub fn mix_tokens(a: ColorToken, b: ColorToken, f: f32, cx: &App) -> Hsla {
    let s = current_scheme(cx);
    rgb(mix(a.value(s), b.value(s), f)).into()
}

/// The component theme for one scheme, built only from design tokens.
pub fn theme_config(s: ColorScheme) -> ThemeConfig {
    let h = |t: ColorToken| Some(hex(t, s));
    let mut c = ThemeConfigColors::default();
    // Surfaces and text (spec 5.1).
    c.background = h(color::BG);
    c.foreground = h(color::TEXT);
    c.border = h(color::BORDER_SUBTLE);
    c.input = h(color::BORDER_STRONG);
    c.muted = h(color::SURFACE_SUNKEN);
    c.muted_foreground = h(color::TEXT_SECONDARY);
    c.popover = h(color::SURFACE_RAISED);
    c.popover_foreground = h(color::TEXT);
    c.accent = h(color::ACCENT_SUBTLE);
    c.accent_foreground = h(color::TEXT);
    c.ring = h(color::FOCUS);
    c.caret = h(color::ACCENT);
    c.selection = h(color::ACCENT_SUBTLE);
    c.link = h(color::ACCENT);
    c.title_bar = h(color::SURFACE);
    c.title_bar_border = h(color::BORDER_SUBTLE);
    c.status_bar = h(color::SURFACE);
    c.status_bar_border = h(color::BORDER_SUBTLE);
    c.list = h(color::SURFACE);
    c.list_hover = h(color::SURFACE_SUNKEN);
    c.list_active = h(color::ACCENT_SUBTLE);
    c.list_active_border = h(color::FOCUS);
    c.tab_bar = h(color::SURFACE);
    c.tab = h(color::SURFACE);
    c.tab_active = h(color::ACCENT_SUBTLE);
    c.tab_foreground = h(color::TEXT_SECONDARY);
    c.tab_active_foreground = h(color::TEXT);
    c.group_box = h(color::SURFACE);
    c.group_box_foreground = h(color::TEXT);
    c.window_border = h(color::BORDER_SUBTLE);
    c.switch = h(color::BORDER_STRONG);
    c.switch_thumb = h(color::SURFACE);
    // Primary = accent fill (spec 7 "Buttons").
    c.primary = h(color::ACCENT);
    c.primary_foreground = h(color::ON_ACCENT);
    c.primary_hover = mixed(color::ACCENT, color::TEXT, 0.12, s);
    c.primary_active = mixed(color::ACCENT, color::TEXT, 0.24, s);
    // Secondary = surface + strong border.
    c.secondary = h(color::SURFACE);
    c.secondary_foreground = h(color::TEXT);
    c.secondary_hover = h(color::SURFACE_SUNKEN);
    c.secondary_active = mixed(color::SURFACE_SUNKEN, color::TEXT, 0.08, s);
    c.button_secondary = h(color::SURFACE_SUNKEN);
    c.button_secondary_foreground = h(color::TEXT);
    c.button_secondary_hover = mixed(color::SURFACE_SUNKEN, color::TEXT, 0.04, s);
    c.button_secondary_active = c.secondary_active.clone();
    // Destructive (spec 5.2).
    c.danger = h(color::DESTRUCTIVE);
    c.danger_foreground = h(color::ON_DESTRUCTIVE);
    c.danger_hover = mixed(color::DESTRUCTIVE, color::TEXT, 0.12, s);
    c.danger_active = mixed(color::DESTRUCTIVE, color::TEXT, 0.24, s);
    // Semantic states.
    c.success = h(color::STATE_OK);
    c.success_foreground = h(color::ON_ACCENT);
    c.success_hover = mixed(color::STATE_OK, color::TEXT, 0.12, s);
    c.success_active = mixed(color::STATE_OK, color::TEXT, 0.24, s);
    // GPUI's semantic button slots otherwise default to translucent fills. Call actions need
    // an unambiguous, high-contrast surface in both schemes.
    c.button_success = c.success.clone();
    c.button_success_foreground = c.success_foreground.clone();
    c.button_success_hover = c.success_hover.clone();
    c.button_success_active = c.success_active.clone();
    c.button_danger = c.danger.clone();
    c.button_danger_foreground = c.danger_foreground.clone();
    c.button_danger_hover = c.danger_hover.clone();
    c.button_danger_active = c.danger_active.clone();
    c.warning = h(color::STATE_WARN);
    c.warning_foreground = h(color::ON_ACCENT);
    c.warning_hover = mixed(color::STATE_WARN, color::TEXT, 0.12, s);
    c.warning_active = mixed(color::STATE_WARN, color::TEXT, 0.24, s);
    c.info = h(color::STATE_INCOMING);
    c.info_foreground = h(color::ON_ACCENT);

    let mut t = ThemeConfig::default();
    t.name = match s {
        ColorScheme::Light => "Dringg Light".into(),
        ColorScheme::Dark => "Dringg Dark".into(),
    };
    t.mode = match s {
        ColorScheme::Light => ThemeMode::Light,
        ColorScheme::Dark => ThemeMode::Dark,
    };
    t.is_default = true;
    t.font_size = Some(crate::widgets::type_size(typography::BODY));
    t.radius = Some(radius::MD as usize);
    t.radius_lg = Some(radius::LG as usize);
    t.shadow = Some(true);
    t.colors = c;
    t
}

pub fn scheme_of(a: WindowAppearance) -> ColorScheme {
    match a {
        WindowAppearance::Dark | WindowAppearance::VibrantDark => ColorScheme::Dark,
        WindowAppearance::Light | WindowAppearance::VibrantLight => ColorScheme::Light,
    }
}

/// The scheme in use right now (what views pass to [`tokens`]).
pub fn current_scheme(cx: &App) -> ColorScheme {
    if Theme::global(cx).is_dark() {
        ColorScheme::Dark
    } else {
        ColorScheme::Light
    }
}

/// Token values for the current scheme, for the few things the component theme has no slot for (state colours).
pub fn tokens(t: ColorToken, cx: &App) -> Hsla {
    hsla(t, current_scheme(cx))
}

/// Registers the Dringg light and dark themes and applies `mode`. Call after `gpui_kit::init` and BEFORE opening the
/// first window, so no window ever paints with another theme.
pub fn install(mode: AppearanceMode, cx: &mut App) {
    let light = Rc::new(theme_config(ColorScheme::Light));
    let dark = Rc::new(theme_config(ColorScheme::Dark));
    Theme::update(cx, |t| {
        t.light_theme = light;
        t.dark_theme = dark;
    });
    apply(mode, None, cx);
}

/// Applies the appearance to every window (System: what the OS reports, from `window` when given — GPUI Kit issue #104).
pub fn apply(mode: AppearanceMode, window: Option<&mut Window>, cx: &mut App) {
    let system = window.as_ref().map(|w| w.appearance()).unwrap_or_else(|| cx.window_appearance());
    let scheme = mode.resolve(scheme_of(system));
    Theme::change(
        match scheme {
            ColorScheme::Light => ThemeMode::Light,
            ColorScheme::Dark => ThemeMode::Dark,
        },
        window,
        cx,
    );
}

/// Follows OS light/dark changes of `window` while the stored appearance is System. `mode` reads the current choice.
pub fn follow_system<V: 'static>(window: &mut Window, cx: &mut Context<V>, mode: impl Fn(&App) -> AppearanceMode + 'static) -> Subscription {
    cx.observe_window_appearance(window, move |_, window, cx| {
        let m = mode(cx);
        if m == AppearanceMode::System {
            apply(m, Some(window), cx);
        }
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn mix_is_linear_per_channel() {
        assert_eq!(mix(0x000000, 0xFFFFFF, 0.5), 0x808080);
        assert_eq!(mix(0x2B5FD9, 0x2B5FD9, 0.3), 0x2B5FD9);
        assert_eq!(mix(0x102030, 0x000000, 0.0), 0x102030);
    }

    #[test]
    fn config_uses_only_tokens_for_key_slots() {
        for s in [ColorScheme::Light, ColorScheme::Dark] {
            let t = theme_config(s);
            assert_eq!(t.colors.background.as_deref(), Some(color::BG.hex(s).as_str()));
            assert_eq!(t.colors.primary.as_deref(), Some(color::ACCENT.hex(s).as_str()));
            assert_eq!(t.colors.ring.as_deref(), Some(color::FOCUS.hex(s).as_str()));
            assert_eq!(t.colors.danger.as_deref(), Some(color::DESTRUCTIVE.hex(s).as_str()));
            assert_eq!(t.radius, Some(radius::MD as usize));
        }
    }
}
