//! Settings ▸ Audio: microphone and speaker pickers from the engine's device list ("System default" first), the saved
//! preference via `AudioDeviceModel` (core crate), notices for saved devices that are absent. Selecting applies
//! immediately (also mid-call). Dropdown triggers and options wrap complete device names.

use crate::app::AppModel;
use crate::theme::tokens;
use crate::widgets::{caption, notice_line, section_title, IconName};
use dringg_app_core::design::{color, space};
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::tr;
use dringg_app_core::presentation::audio::{AudioChoice, AudioDeviceKey};
use gpui_kit::base::{actions::{SelectDown, SelectUp}, Popup, Select};
use gpui_kit::component::{select::Caret, ActiveTheme, ElementExt, Size};
use gpui_kit::*;

// The styled component Select forces a one-line ellipsis. Use the same toolkit's
// controlled Select and Popup primitives so both the trigger and options can wrap.
struct AudioPicker {
    model: Entity<AppModel>,
    input: bool,
    open: bool,
    highlighted: Option<AudioDeviceKey>,
    focus: FocusHandle,
    bounds: Bounds<Pixels>,
    scroll: ScrollHandle,
    _subs: Vec<Subscription>,
}

impl AudioPicker {
    fn new(model: Entity<AppModel>, input: bool, window: &mut Window, cx: &mut Context<Self>) -> Self {
        let focus = cx.focus_handle();
        let subs = vec![
            cx.observe(&model, |_, _, cx| cx.notify()),
            cx.on_blur(&focus, window, |this, _, cx| {
                if this.open { this.open = false; cx.notify(); }
            }),
        ];
        Self { model, input, open: false, highlighted: None, focus, bounds: Bounds::default(), scroll: ScrollHandle::new(), _subs: subs }
    }

    fn choices(&self, cx: &App) -> (Vec<AudioChoice>, Option<AudioDeviceKey>) {
        let a = &self.model.read(cx).audio;
        if self.input { (a.input_choices.clone(), a.preference.input.clone()) }
        else { (a.output_choices.clone(), a.preference.output.clone()) }
    }

    fn set_open(&mut self, open: bool, window: &mut Window, cx: &mut Context<Self>) {
        if open && !self.open {
            let (choices, selected) = self.choices(cx);
            self.highlighted = selected;
            if let Some(i) = choices.iter().position(|c| c.key == self.highlighted) { self.scroll.scroll_to_item(i); }
        }
        self.open = open;
        self.focus.focus(window, cx);
        cx.notify();
    }

    fn navigate(&mut self, down: bool, cx: &mut Context<Self>) {
        if !self.open { return; }
        let (choices, selected) = self.choices(cx);
        if choices.is_empty() { return; }
        let current = choices.iter().position(|c| c.key == self.highlighted).unwrap_or(0);
        for offset in 1..=choices.len() {
            let i = if down { (current + offset) % choices.len() } else { (current + choices.len() - offset) % choices.len() };
            if choices[i].connected || choices[i].key == selected {
                self.highlighted = choices[i].key.clone();
                self.scroll.scroll_to_item(i);
                cx.notify();
                break;
            }
        }
        cx.stop_propagation();
    }

    fn select(&mut self, key: Option<AudioDeviceKey>, window: &mut Window, cx: &mut Context<Self>) {
        let (choices, selected) = self.choices(cx);
        // A refresh may have removed an option since its click handler was rendered.
        if !choices.iter().any(|c| c.key == key && (c.connected || c.key == selected)) { return; }
        let input = self.input;
        self.model.update(cx, |m, cx| m.audio_job(cx, move |am, s| {
            if input { am.select_input(s, key); } else { am.select_output(s, key); }
        }));
        self.set_open(false, window, cx);
    }
}

impl Render for AudioPicker {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let prefix = if self.input { "mic" } else { "speaker" };
        let id = if self.input { "microphone" } else { "speaker" };
        let label = t(if self.input { Msg::Microphone } else { Msg::Speaker });
        let (choices, selected) = self.choices(cx);
        if !choices.iter().any(|c| c.key == self.highlighted) { self.highlighted = selected.clone(); }
        let title = choices.iter().find(|c| c.key == selected).map(|c| c.title.clone()).unwrap_or_else(|| t(Msg::SystemDefault));
        let focused = self.focus.is_focused(window);
        let trigger = div()
            .id(format!("{prefix}-trigger"))
            .w_full().min_w_0().flex().items_center().gap(px(space::S2))
            .px(px(space::S2)).py(px(space::S2)).border_1().rounded(cx.theme().radius)
            .bg(cx.theme().background)
            .border_color(if focused || self.open { cx.theme().ring } else { cx.theme().input })
            .cursor_pointer()
            .on_prepaint({ let entity = cx.entity(); move |bounds, _, cx| entity.update(cx, |this, _| this.bounds = bounds) })
            .on_click(cx.listener(|this, _, window, cx| this.set_open(!this.open, window, cx)))
            .child(div().id(format!("{prefix}-selected-name")).flex_1().min_w_0().whitespace_normal().aria_label(title.clone()).child(title.clone()).test_support())
            .child(Caret::new(Size::Medium).text_color(cx.theme().muted_foreground))
            .test_support();
        let mut popup = Popup::new(format!("{prefix}-popup"), trigger).w_full().offset(px(4.));
        if self.open {
            let mut menu = div().id(format!("{prefix}-options")).role(Role::ListBox).aria_label(label.clone())
                .w(self.bounds.size.width.max(px(1.))).max_h(px(260.)).overflow_y_scroll().track_scroll(&self.scroll)
                .flex().flex_col().p(px(space::S1)).border_1().border_color(cx.theme().border)
                .rounded(cx.theme().radius).bg(cx.theme().popover).text_color(cx.theme().popover_foreground)
                .occlude()
                .on_mouse_down_out(cx.listener(|this, event: &MouseDownEvent, _, cx| {
                    if !this.bounds.contains(&event.position) { this.open = false; cx.notify(); }
                }));
            for (i, choice) in choices.into_iter().enumerate() {
                let enabled = choice.connected || choice.key == selected;
                let highlighted = choice.key == self.highlighted;
                let key = choice.key.clone();
                let hover_key = key.clone();
                let mut row = div().id(format!("{prefix}-{i}")).role(Role::ListBoxOption)
                    .aria_label(choice.title.clone()).aria_selected(choice.key == selected)
                    .w_full().min_w_0().flex_none().px(px(space::S2)).py(px(space::S2)).rounded(px(4.))
                    .whitespace_normal().child(choice.title)
                    .bg(if highlighted { tokens(color::SURFACE_SUNKEN, cx) } else { cx.theme().popover });
                if highlighted { row = row.aria_active_descendant(); }
                if enabled {
                    row = row.cursor_pointer()
                        .on_mouse_move(cx.listener(move |this, _, _, cx| {
                            if this.highlighted != hover_key { this.highlighted = hover_key.clone(); cx.notify(); }
                        }))
                        .on_click(cx.listener(move |this, _, window, cx| this.select(key.clone(), window, cx)));
                } else { row = row.opacity(0.5); }
                menu = menu.child(row.test_support());
            }
            popup = popup.content(menu.test_support());
        }
        let open_entity = cx.entity().downgrade();
        let confirm_entity = cx.entity().downgrade();
        div().w_full().min_w_0()
            .on_action(cx.listener(|this, _: &SelectDown, _, cx| this.navigate(true, cx)))
            .on_action(cx.listener(|this, _: &SelectUp, _, cx| this.navigate(false, cx)))
            .child(Select::new(id).open(self.open).focus_handle(&self.focus).content_focus_handle(&self.focus)
                .accessibility_label(label).accessibility_value(title).w_full().min_w_0()
                .on_open_change(move |open, window, cx| { let _ = open_entity.update(cx, |this, cx| this.set_open(open, window, cx)); })
                .on_confirm(move |window, cx| { let _ = confirm_entity.update(cx, |this, cx| this.select(this.highlighted.clone(), window, cx)); })
                .child(popup))
    }
}

pub fn render(model: &Entity<AppModel>, window: &mut Window, cx: &mut App) -> impl IntoElement {
    let m = model.read(cx);
    let a = m.audio.clone();
    let mut col = div().id("pane-audio-content").flex().flex_col().gap(px(space::S2));
    if !a.loaded {
        return col.child(caption(t(Msg::AudioDevicesAppear), cx));
    }
    let mic = window.use_keyed_state("audio-microphone-picker", cx, |window, cx| AudioPicker::new(model.clone(), true, window, cx));
    let spk = window.use_keyed_state("audio-speaker-picker", cx, |window, cx| AudioPicker::new(model.clone(), false, window, cx));
    col = col
        .child(section_title(t(Msg::Microphone), cx))
        .child(mic)
        .child(section_title(t(Msg::Speaker), cx))
        .child(spk);
    for (i, n) in a.notices.iter().enumerate() {
        col = col.child(notice_line(ElementId::Name(format!("audio-notice-{i}").into()), color::STATE_WARN, IconName::TriangleAlert, n.clone(), Role::Status, cx));
    }
    // Windows: microphone access off in the privacy settings (dringg-app-platform `audio::microphone_access`).
    if let Some(dringg_app_platform::audio::MicrophoneAccess::Denied { notice, detail, settings_uri }) = cx.try_global::<crate::os::OsIntegration>().map(|o| o.microphone.clone()) {
        col = col
            .child(notice_line("microphone-access", color::STATE_WARN, IconName::TriangleAlert, tr!(Msg::TitleAndDetail, title = notice, detail = detail), Role::Alert, cx))
            .child(
                gpui_kit::component::button::Button::new("microphone-settings")
                    .label(t(Msg::OpenMicrophoneSettings))
                    .on_click(move |_, _, cx| cx.open_url(settings_uri)),
            );
    }
    if let Some(e) = &a.error {
        col = col.child(notice_line("audio-error", color::STATE_ERROR, IconName::TriangleAlert, tr!(Msg::ErrorLine, title = e.title, detail = e.detail), Role::Alert, cx));
    }
    col.child(caption(t(Msg::AudioChangeAppliesImmediately), cx))
}
