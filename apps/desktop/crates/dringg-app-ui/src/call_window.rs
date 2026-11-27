use crate::app::{self, intents, AppModel};
use crate::calls::{CallsEvent, CallsView};
use crate::transfer::{TransferEvent, TransferSheet};
use crate::widgets::{self, text};
use dringg_app_core::design::{space, typography};
use dringg_app_core::domain::CallId;
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::presentation::settings::AppTab;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::ActiveTheme;
use gpui_kit::*;

pub const KEY_CONTEXT: &str = "DringgCall";
pub const CALL_WINDOW_TITLE: &str = "Dringg Phone · Calls";

pub struct CallWindow {
    model: Entity<AppModel>,
    pub calls: Entity<CallsView>,
    pub transfer: Option<Entity<TransferSheet>>,
    transfer_sub: Option<Subscription>,
    return_focus: Option<FocusHandle>,
    focus: FocusHandle,
    audio_open: bool,
    _subs: Vec<Subscription>,
}

impl CallWindow {
    pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let model = cx.global::<app::DringgApp>().model.clone();
        let calls = cx.new(CallsView::new_window);
        let focus = cx.focus_handle();
        focus.focus(window, cx);
        let subs = vec![
            cx.observe_in(&model, window, |_, _, window, cx| {
                if window.is_window_active()
                    && !cx
                        .global::<app::DringgApp>()
                        .model
                        .read(cx)
                        .state
                        .missed_calls
                        .is_empty()
                {
                    intents::submit(cx, |store| store.clear_missed_calls());
                }
                cx.notify();
            }),
            cx.subscribe_in(
                &calls,
                window,
                |this: &mut Self, _, event, window, cx| match event {
                    CallsEvent::Transfer { call, name } => {
                        this.open_transfer(*call, name, window, cx)
                    }
                    },
            ),
            cx.observe_window_activation(window, |_, window, cx| {
                app::set_call_foreground(window.is_window_active(), cx);
                if window.is_window_active()
                    && !cx
                        .global::<app::DringgApp>()
                        .model
                        .read(cx)
                        .state
                        .missed_calls
                        .is_empty()
                {
                    intents::submit(cx, |store| store.clear_missed_calls());
                }
            }),
            crate::theme::follow_system(window, cx, |cx| {
                cx.global::<app::DringgApp>().prefs.appearance()
            }),
        ];
        Self {
            model,
            calls,
            transfer: None,
            transfer_sub: None,
            return_focus: None,
            focus,
            audio_open: false,
            _subs: subs,
        }
    }

    pub fn open_transfer(
        &mut self,
        call: CallId,
        name: &str,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) {
        if self.transfer.is_some() {
            return;
        }
        self.return_focus = window.focused(cx);
        let sheet = cx.new(|cx| TransferSheet::new(call, name, window, cx));
        self.transfer_sub = Some(cx.subscribe_in(
            &sheet,
            window,
            |this: &mut Self, _, _: &TransferEvent, window, cx| this.close_transfer(window, cx),
        ));
        self.transfer = Some(sheet);
        cx.notify();
    }

    fn close_transfer(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if self.transfer.take().is_none() {
            return;
        }
        self.transfer_sub = None;
        self.return_focus
            .take()
            .unwrap_or_else(|| self.focus.clone())
            .focus(window, cx);
        cx.notify();
    }

    fn key_down(&mut self, event: &KeyDownEvent, _: &mut Window, cx: &mut Context<Self>) {
        if self.transfer.is_some()
            || self.audio_open
            || event.keystroke.modifiers.control
            || event.keystroke.modifiers.platform
            || event.keystroke.modifiers.alt
        {
            return;
        }
        if let Some(call) = self.calls.read(cx).keypad_call {
            let typed = event.keystroke.key_char.as_deref().unwrap_or(&event.keystroke.key);
            if typed.len() == 1 && typed.chars().all(dringg_app_core::presentation::dial::is_dtmf_character) {
                let digits = typed.to_string();
                intents::submit(cx, move |store| {
                    let _ = store.send_dtmf_to(call, &digits);
                });
                cx.stop_propagation();
            }
        }
    }
}

impl Render for CallWindow {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let mut body = div()
            .id("call-window-content")
            .flex_1()
            .min_h_0()
            .overflow_y_scroll()
            .flex()
            .flex_col();
        if let Some(sheet) = &self.transfer {
            body = body.child(sheet.clone());
        } else {
            if !self.model.read(cx).state.live_calls().is_empty() {
                body = body.child(
                    Button::new("call-audio-toggle")
                        .label(t(Msg::CallAudioDevices))
                        .secondary()
                        .on_click(cx.listener(|this, _, _, cx| {
                            this.audio_open = !this.audio_open;
                            cx.notify();
                        })),
                );
                if self.audio_open {
                    body = body.child(crate::settings::audio::render(&self.model, window, cx));
                }
            }
            body = body.child(self.calls.clone());
        }
        let error = self
            .model
            .read(cx)
            .state
            .last_error
            .clone()
            .or_else(|| self.model.read(cx).consultation_error.clone());
        let model = self.model.clone();
        div()
            .id("call-window")
            .role(Role::Window)
            .aria_label(t(Msg::CallWindowTitle))
            .key_context(KEY_CONTEXT)
            .track_focus(&self.focus)
            .on_key_down(cx.listener(Self::key_down))
            .on_action(
                cx.listener(|this, _: &app::CloseSheet, window, cx| {
                    this.close_transfer(window, cx)
                }),
            )
            .on_action(|_: &app::ShowCalls, _, cx| cx.stop_propagation())
            .size_full()
            .flex()
            .flex_col()
            .bg(cx.theme().background)
            .text_color(cx.theme().foreground)
            .child(
                div()
                    .flex()
                    .items_center()
                    .justify_between()
                    .p(px(space::S3))
                    .child(text(typography::TITLE, t(Msg::TabCalls)))
                    .child(
                        Button::new("call-new-call")
                            .label(t(Msg::DialNewCall))
                            .secondary()
                            .on_click(|_, _, cx| {
                                app::show_main_window(cx);
                                app::with_main(cx, |main, window, cx| {
                                    main.show_tab(AppTab::Dial, window, cx)
                                });
                            }),
                    ),
            )
            .children(error.map(|error| {
                div()
                    .flex()
                    .items_start()
                    .gap(px(space::S2))
                    .child(widgets::notice_line(
                        "call-window-error",
                        dringg_app_core::design::color::STATE_ERROR,
                        widgets::IconName::TriangleAlert,
                        format!(
                            "{}: {}",
                            error.title,
                            dringg_app_core::presentation::text::sanitize(&error.detail, 300)
                        ),
                        Role::Alert,
                        cx,
                    ))
                    .child(
                        Button::new("call-dismiss-error")
                            .label(t(Msg::Dismiss))
                            .ghost()
                            .on_click(move |_, _, cx| {
                                model.update(cx, |model, cx| {
                                    model.consultation_error = None;
                                    cx.notify();
                                });
                                intents::submit(cx, |store| store.dismiss_error());
                            }),
                    )
            }))
            .child(body)
            .test_support()
    }
}
