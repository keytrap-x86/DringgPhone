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
        Plus, PhoneMissed, Copy, Trash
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
    fn compact(self) -> Self {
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
        .items_center()
        .gap(px(space::S1))
        .h(px(size::PILL_HEIGHT))
        .px(px(space::S2))
        .rounded(px(dringg_app_core::design::radius::PILL))
        .border_1()
        .border_color(tokens(color::BORDER_SUBTLE, cx))
        .child(div().size(px(size::PILL_DOT)).rounded_full().bg(c))
        .child(Icon::from(state_icon_name(p.icon)).size(px(12.)).text_color(c))
        .child(text(typography::LABEL, p.text.clone()));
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

/// A tab (role Tab, `aria_selected`, its own focus stop, Enter/Space activate, focus ring from the theme). Built from a
/// div because gpui-component's `Button` cannot expose "selected" (only "toggled") and its `TabBar` ids tabs by index.
pub fn tab(
    id: impl Into<SharedString>,
    title: impl Into<SharedString>,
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
    let mut d = div()
        .id(ElementId::Name(id.into()))
        .role(Role::Tab)
        .aria_label(title.clone())
        .aria_selected(selected)
        .test_support()
        .track_focus(&focus.clone().tab_stop(true))
        .px(px(space::S3))
        .h(px(size::CONTROL_HEIGHT))
        .flex()
        .items_center()
        .rounded(px(dringg_app_core::design::radius::MD))
        .border_2()
        .border_color(gpui_kit::transparent_black())
        .focus(move |s| s.border_color(ring))
        .cursor_pointer()
        .on_click(move |_, window, cx| on_activate(window, cx))
        .on_key_down(move |e: &KeyDownEvent, window, cx| {
            if matches!(e.keystroke.key.as_str(), "enter" | "space") {
                f2(window, cx);
                cx.stop_propagation();
            }
        })
        .child(text(typography::LABEL, title));
    if selected {
        d = d.bg(cx.theme().tab_active).text_color(cx.theme().tab_active_foreground);
    } else {
        d = d.text_color(cx.theme().tab_foreground);
    }
    if let Some(t) = tooltip_text {
        d = d.aria_description(t);
    }
    d
}

/// A labelled section heading (`label` role style).
pub fn section_title(s: impl Into<SharedString>, cx: &App) -> Div {
    text(typography::LABEL, s).text_color(tokens(color::TEXT_SECONDARY, cx)).mt(px(space::S2))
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
