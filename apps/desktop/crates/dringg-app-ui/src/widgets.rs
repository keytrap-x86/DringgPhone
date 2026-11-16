//! Small reusable view pieces. They render what they are given (a `StatePresentation`, a list of choices) and report
//! clicks; no decisions. Every interactive or status element gets an element id, an AccessKit role and name, and is
//! registered for headless test observation (`test_support`, inert in release builds).

use crate::theme::tokens;
use dringg_app_core::design::{color, size, space, typography, ColorToken, TypeStyle};
use dringg_app_core::presentation::state_view::{Icon as StateIconName, StateIcon, StatePresentation};
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{Disableable, Icon, Selectable, Sizable};
use gpui_kit::*;
use std::cell::RefCell;
use std::collections::HashMap;
use std::rc::Rc;

gpui_kit::assets::icon_assets!(
    pub DringgIcons,
    [
        Phone, PhoneOff, PhoneIncoming, PhoneOutgoing, PhoneForwarded, PhoneCall, CircleCheck, TriangleAlert,
        CircleQuestionMark, WifiOff, Pause, MicOff, Mic, VolumeX, Lock, LockOpen, LoaderCircle, Settings, Delete, Grid3x3,
        Plus, PhoneMissed, Copy, Trash, Clock, User, Volume2
    ]
);

/// Asset source of the app: the icons above plus GPUI Kit's default assets.
pub struct AppAssets;

impl AssetSource for AppAssets {
    fn load(&self, path: &str) -> Result<Option<std::borrow::Cow<'static, [u8]>>> {
        if let Some(b) = DringgIcons.load(path)? {
            return Ok(Some(b));
        }
        gpui_kit::assets::Assets.load(path)
    }
    fn list(&self, path: &str) -> Result<Vec<SharedString>> {
        let mut v = gpui_kit::assets::Assets.list(path)?;
        v.extend(DringgIcons.list(path)?);
        v.sort();
        v.dedup();
        Ok(v)
    }
}

pub use gpui_kit::assets::IconName;

/// The Lucide glyph for a semantic icon of the core crate (spec 6: semantic names, platform glyphs).
pub fn icon_name(i: StateIconName) -> IconName {
    match i {
        StateIconName::Phone | StateIconName::PhoneFilled => IconName::Phone,
        StateIconName::PhoneDown | StateIconName::PhoneDownFilled => IconName::PhoneOff,
        StateIconName::PhoneIncoming => IconName::PhoneIncoming,
        StateIconName::PhoneOutgoing => IconName::PhoneOutgoing,
        StateIconName::PhoneForwarded => IconName::PhoneForwarded,
        StateIconName::CheckCircleFilled => IconName::CircleCheck,
        StateIconName::WarningFilled => IconName::TriangleAlert,
        StateIconName::QuestionCircle => IconName::CircleQuestionMark,
        StateIconName::WifiOff | StateIconName::WifiWarning => IconName::WifiOff,
        StateIconName::Pause => IconName::Pause,
        StateIconName::MicOff => IconName::MicOff,
        StateIconName::SpeakerOff => IconName::VolumeX,
        StateIconName::Lock => IconName::Lock,
    }
}

pub fn state_icon_name(i: StateIcon) -> IconName {
    match i {
        StateIcon::Static(i) | StateIcon::Ringing(i) => icon_name(i),
        StateIcon::Spinner => IconName::LoaderCircle,
    }
}

/// Platform density (spec 3, amendment 2026-11-14). The type scale and the compact control sizes were drawn for macOS
/// (13 px body, small controls). Windows and Linux desktops use a 14 px body and taller controls, and the macOS values
/// read as undersized there, so off macOS every text role below the heading grows by 1 px and controls go up one size.
pub const COMFORTABLE: bool = !cfg!(target_os = "macos");

/// Font size of a type-scale role on this platform.
pub fn type_size(style: TypeStyle) -> f32 {
    if COMFORTABLE && style.size < typography::HEADING.size {
        style.size + 1.0
    } else {
        style.size
    }
}

/// Line height of a type-scale role on this platform (grows with the font size).
pub fn type_line_height(style: TypeStyle) -> f32 {
    style.line_height + (type_size(style) - style.size) * 2.0
}

/// Control sizes by role instead of by fixed size, so the density is chosen in one place.
pub trait Density: Sizable + Sized {
    /// Standard control of a form or toolbar: small on macOS, medium elsewhere.
    fn dense(self) -> Self {
        if COMFORTABLE {
            self.with_size(gpui_kit::component::Size::Medium)
        } else {
            self.small()
        }
    }
    /// Secondary control inside a row or card: extra small on macOS, small elsewhere.
    fn tight(self) -> Self {
        if COMFORTABLE {
            self.small()
        } else {
            self.xsmall()
        }
    }
}
impl<T: Sizable + Sized> Density for T {}

/// Text in a type-scale role (spec 3).
pub fn text(style: TypeStyle, s: impl Into<SharedString>) -> Div {
    let d = div().text_size(px(type_size(style))).line_height(px(type_line_height(style))).child(s.into());
    match style.weight {
        dringg_app_core::design::FontWeight::Regular => d,
        dringg_app_core::design::FontWeight::Medium => d.font_weight(FontWeight::MEDIUM),
        dringg_app_core::design::FontWeight::Semibold => d.font_weight(FontWeight::SEMIBOLD),
    }
}

pub fn caption(s: impl Into<SharedString>, cx: &App) -> Div {
    text(typography::CAPTION, s).text_color(tokens(color::TEXT_SECONDARY, cx))
}

/// A status line with role Status and its text as accessible name.
pub fn status_line(id: impl Into<ElementId>, label: impl Into<SharedString>, content: impl IntoElement) -> impl IntoElement {
    let label = label.into();
    div().id(id).role(Role::Status).aria_label(label).child(content).test_support()
}

/// State pill (spec 7): 8 px dot in the state colour + icon + `label` text; never colour alone. Role Status; the SIP
/// detail is the accessible description.
pub fn state_pill(id: impl Into<ElementId>, p: &StatePresentation, cx: &App) -> impl IntoElement {
    let c = tokens(p.color, cx);
    let mut d = div()
        .id(id)
        .role(Role::Status)
        .aria_label(SharedString::from(p.text.clone()))
        .flex()
        .flex_row()
        .flex_none()
        .items_center()
        .gap(px(6.))
        .h(px(size::PILL_HEIGHT + 4.0))
        .pl(px(space::S2))
        .pr(px(space::S2 + 2.0))
        .rounded(px(dringg_app_core::design::radius::PILL))
        .bg(c.opacity(0.14))
        .child(Icon::from(state_icon_name(p.icon)).size(px(12.)).text_color(c))
        .child(text(typography::LABEL, p.text.clone()).text_color(c));
    if let Some(detail) = &p.detail {
        d = d.aria_description(SharedString::from(detail.clone()));
    }
    d.test_support()
}

/// The quietest form of a state: a small dot and tertiary text (window footer). Same role and names as [`state_pill`].
pub fn status_dot(id: impl Into<ElementId>, p: &StatePresentation, cx: &App) -> impl IntoElement {
    let mut d = div()
        .id(id)
        .role(Role::Status)
        .aria_label(SharedString::from(p.text.clone()))
        .flex()
        .flex_row()
        .items_center()
        .gap(px(6.))
        .child(div().size(px(6.)).rounded_full().bg(tokens(p.color, cx)))
        .child(text(typography::CAPTION, p.text.clone()).text_color(tokens(color::TEXT_TERTIARY, cx)));
    if let Some(detail) = &p.detail {
        d = d.aria_description(SharedString::from(detail.clone()));
    }
    d.test_support()
}

/// One option of a choice group.
pub struct Choice {
    pub id: SharedString,
    pub title: SharedString,
    pub selected: bool,
    pub enabled: bool,
}

/// A row of mutually exclusive options (segmented control): buttons with role RadioButton and the checked state as
/// `toggled`, inside a RadioGroup named `label`. Each button is a Tab stop; Enter/Space activate.
pub fn choice_group(
    id: impl Into<SharedString>,
    label: impl Into<SharedString>,
    choices: Vec<Choice>,
    window: &Window,
    cx: &App,
    on_select: impl Fn(usize, &mut Window, &mut App) + 'static,
) -> impl IntoElement {
    let id: SharedString = id.into();
    let on_select = Rc::new(on_select);
    let mut row = div().flex().flex_row().flex_wrap().gap(px(space::S1));
    for (i, c) in choices.into_iter().enumerate() {
        let f = on_select.clone();
        let mut b = Button::new(ElementId::Name(c.id.clone()))
            .label(c.title.clone())
            .dense()
            .role(Role::RadioButton)
            .toggled(c.selected)
            .selected(c.selected)
            .disabled(!c.enabled)
            .on_click(move |_, window, cx| f(i, window, cx));
        if c.selected {
            b = b.primary();
        }
        row = row.child(probed(c.id.clone(), b, window, cx));
    }
    div().id(ElementId::Name(id)).role(Role::RadioGroup).aria_label(label.into()).child(row).test_support()
}

/// A navigation tab (role Tab, `aria_selected`, its own focus stop, Enter/Space activate, focus ring from the theme):
/// icon above its label, the selected one carried by an accent-tinted pill. Built from a div because gpui-component's
/// `Button` cannot expose "selected" (only "toggled") and its `TabBar` ids tabs by index.
#[allow(clippy::too_many_arguments)]
pub fn tab(
    id: impl Into<SharedString>,
    title: impl Into<SharedString>,
    icon: IconName,
    selected: bool,
    focus: &FocusHandle,
    tooltip_text: Option<SharedString>,
    cx: &App,
    on_activate: impl Fn(&mut Window, &mut App) + 'static,
) -> impl IntoElement {
    use gpui_kit::component::ActiveTheme;
    let title: SharedString = title.into();
    let on_activate = Rc::new(on_activate);
    let f2 = on_activate.clone();
    let ring = cx.theme().ring;
    let accent = tokens(color::ACCENT, cx);
    let fg = if selected { accent } else { tokens(color::TEXT_SECONDARY, cx) };
    let hover = tokens(color::SURFACE_SUNKEN, cx);
    let mut d = div()
        .id(ElementId::Name(id.into()))
        .role(Role::Tab)
        .aria_label(title.clone())
        .aria_selected(selected)
        .test_support()
        .track_focus(&focus.clone().tab_stop(true))
        .flex_1()
        .min_w_0()
        .h(px(size::BOTTOM_NAV - 12.0))
        .flex()
        .flex_col()
        .items_center()
        .justify_center()
        .gap(px(2.))
        .rounded(px(dringg_app_core::design::radius::LG))
        .border_2()
        .border_color(gpui_kit::transparent_black())
        .focus(move |s| s.border_color(ring))
        .cursor_pointer()
        .text_color(fg)
        .on_click(move |_, window, cx| on_activate(window, cx))
        .on_key_down(move |e: &KeyDownEvent, window, cx| {
            if matches!(e.keystroke.key.as_str(), "enter" | "space") {
                f2(window, cx);
                cx.stop_propagation();
            }
        })
        .child(Icon::from(icon).size(px(18.)).text_color(fg))
        .child(text(typography::CAPTION, title).max_w_full().overflow_hidden().text_ellipsis().font_weight(if selected { FontWeight::SEMIBOLD } else { FontWeight::MEDIUM }));
    d = if selected { d.bg(tokens(color::ACCENT_SUBTLE, cx)) } else { d.hover(move |s| s.bg(hover)) };
    if let Some(t) = tooltip_text {
        d = d.aria_description(t);
    }
    d
}

/// The standard content card: raised surface, large radius, hairline border, soft shadow.
pub fn card_surface(d: Div, cx: &App) -> Div {
    d.rounded(px(dringg_app_core::design::radius::XL))
        .bg(tokens(color::SURFACE, cx))
        .border_1()
        .border_color(tokens(color::BORDER_SUBTLE, cx).opacity(0.7))
        .shadow_sm()
}

/// Up to two initials of `name` ("Elodie Ca" -> "EC"; accented and non-ASCII letters count), "#" when there is no letter.
fn initials(name: &str) -> String {
    let mut initials: String = name
        .split(|c: char| !c.is_alphanumeric())
        .filter(|w| !w.is_empty())
        .take(2)
        .filter_map(|w| w.chars().next())
        .flat_map(|c| c.to_uppercase())
        .collect();
    if initials.is_empty() {
        initials.push('#');
    }
    initials
}

/// A round badge with up to two initials of `name` on the accent tint (decorative: the name is always shown next to it).
pub fn avatar(name: &str, diameter: f32, cx: &App) -> Div {
    let initials = initials(name);
    div()
        .flex_none()
        .size(px(diameter))
        .rounded_full()
        .bg(tokens(color::ACCENT_SUBTLE, cx))
        .flex()
        .items_center()
        .justify_center()
        .child(
            div()
                .text_size(px((diameter * 0.38).round()))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(tokens(color::ACCENT, cx))
                .child(SharedString::from(initials)),
        )
}

/// A labelled section heading (`label` role style).
pub fn section_title(s: impl Into<SharedString>, cx: &App) -> Div {
    let s: SharedString = s.into();
    text(typography::CAPTION, SharedString::from(s.to_uppercase())).font_weight(FontWeight::SEMIBOLD).text_color(tokens(color::TEXT_TERTIARY, cx)).mt(px(space::S2))
}

/// Inline error/notice text with an icon (never colour alone).
pub fn notice_line(id: impl Into<ElementId>, token: ColorToken, icon: IconName, msg: impl Into<SharedString>, role: Role, cx: &App) -> impl IntoElement {
    let msg = msg.into();
    let c = tokens(token, cx);
    div()
        .id(id)
        .role(role)
        .aria_label(msg.clone())
        .flex()
        .flex_row()
        .gap(px(space::S1))
        .items_start()
        .child(Icon::from(icon).size(px(14.)).text_color(c).mt(px(3.)))
        .child(text(typography::CAPTION, msg).text_color(c).flex_1().min_w_0())
        .min_w_0()
        .test_support()
}

// ---- autopilot probes ----

/// Laid-out bounds of the controls the autopilot clicks (window-local, last painted frame), by name. Recorded only while
/// probes are enabled (autopilot); otherwise the probe paints nothing and records nothing.
/// Probe bounds by (window, control name).
pub type ProbeMap = Rc<RefCell<HashMap<(WindowId, SharedString), Bounds<Pixels>>>>;

#[derive(Default)]
pub struct Probes {
    pub enabled: bool,
    pub bounds: ProbeMap,
}

impl Global for Probes {}

/// Wraps `child` so its bounds are recorded under `name` when probes are enabled.
pub fn probed(name: impl Into<SharedString>, child: impl IntoElement, window: &Window, cx: &App) -> AnyElement {
    let Some(p) = cx.try_global::<Probes>().filter(|p| p.enabled) else {
        return child.into_any_element();
    };
    let slot = p.bounds.clone();
    let name: SharedString = name.into();
    let wid = window.window_handle().window_id();
    div()
        .relative()
        .child(child)
        .child(
            canvas(move |bounds, _, _| {
                slot.borrow_mut().insert((wid, name.clone()), bounds);
            }, |_, _, _, _| {})
            .absolute()
            .top_0()
            .left_0()
            .size_full(),
        )
        .into_any_element()
}

#[cfg(test)]
mod tests {
    use super::initials;

    #[test]
    fn initials_keep_accents() {
        assert_eq!(initials("BALL Eug\u{e8}ne"), "BE");
        assert_eq!(initials("\u{c9}lodie \u{c7}a"), "\u{c9}\u{c7}");
        assert_eq!(initials("\u{e9}lodie \u{e7}a"), "\u{c9}\u{c7}");
        assert_eq!(initials("Zo\u{eb}"), "Z");
        assert_eq!(initials("Alice Smith"), "AS");
        assert_eq!(initials("\u{1F4DE}"), "#");
        assert_eq!(initials(""), "#");
    }
}
