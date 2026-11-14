//! SPIKE-002: the smallest DringgPhone UI on GPUI (gpui-pre 0.3.12) with
//! gpui-component 0.9.1 widgets, through GPUI Kit 0.9.1.
//!
//! One window: account status, a destination field, Call / Hang up, a
//! call-state + media line.
//!
//! Threading (the point of the spike):
//! * The core calls `dringg`'s event handler on ITS event thread. The handler
//!   only forwards the owned `Event` into a `futures` unbounded channel
//!   (`UnboundedSender: Send`, never blocks). Nothing else crosses threads.
//! * GPUI owns the main thread. `PhoneView::attach_events` starts a foreground
//!   task with `cx.spawn` that awaits the receiver and applies each event to the
//!   view through its `WeakEntity` + `cx.notify()`. This is GPUI's documented
//!   way to bring async results into entity state (gpui-kit `website/docs/task.md`:
//!   "`cx.spawn(...)` in `Context<T>` — Foreground thread — `WeakEntity<T>`,
//!   `&mut AsyncApp` — Awaiting I/O, timers, then updating an Entity"; gpui
//!   `app/context.rs` `Context::spawn`). The task is owned by the view: dropping
//!   the view cancels it.
//! * Button handlers call the engine directly: `dg_*` functions never wait on
//!   the network, only on the core's engine thread (see dringg.h).
pub mod model;

use std::{cell::Cell, rc::Rc};

use dringg::{CallId, Event};
use futures::{StreamExt, channel::mpsc::UnboundedReceiver};
use gpui_kit::component::{
    ActiveTheme, Disableable, Theme, ThemeMode,
    button::{Button, ButtonVariants},
    h_flex,
    input::{Input, InputState},
    v_flex,
};
use gpui_kit::*;

use crate::model::Model;

/// What the view needs from the engine. `CorePhone` (main.rs) wraps
/// `dringg::Engine`; tests use a fake, so the view can be tested headless
/// without the core.
pub trait Phone: 'static {
    fn make_call(&self, destination: &str) -> Result<CallId, String>;
    fn hang_up(&self, call: CallId) -> Result<(), String>;
}

/// System / Light / Dark, as the design system's 2026-11-14 amendment asks.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Appearance {
    System,
    Light,
    Dark,
}

pub struct PhoneView {
    pub model: Model,
    pub destination: Entity<InputState>,
    pub error: SharedString,
    phone: Rc<dyn Phone>,
    pub appearance: Appearance,
    /// Number of `render` calls: shows whether GPUI redraws only on change.
    pub renders: usize,
    /// `can_call()` / `can_hang_up()` as of the last render, i.e. the enabled
    /// state of the buttons actually on screen (a click hits the last painted
    /// frame, not the model).
    pub painted_can_call: bool,
    pub painted_can_hang_up: bool,
    pub trace: bool,
    /// Laid-out bounds of the two buttons (window coordinates), recorded at
    /// prepaint so the autopilot can click them through GPUI's real hit testing.
    pub call_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    pub hang_up_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    events: Option<Task<()>>,
    _appearance: Option<Subscription>,
}

impl PhoneView {
    pub fn new(phone: Rc<dyn Phone>, appearance: Appearance, window: &mut Window, cx: &mut Context<Self>) -> Self {
        let destination = cx.new(|cx| {
            let mut s = InputState::new(window, cx).placeholder("Number or SIP URI");
            s.set_value("600", window, cx);
            s
        });
        let mut this = Self {
            model: Model::default(),
            destination,
            error: SharedString::default(),
            phone,
            appearance,
            renders: 0,
            painted_can_call: false,
            painted_can_hang_up: false,
            trace: false,
            call_bounds: Rc::default(),
            hang_up_bounds: Rc::default(),
            events: None,
            _appearance: None,
        };
        this.set_appearance(appearance, window, cx);
        this
    }

    /// Core events -> view state, on GPUI's foreground (main) thread.
    pub fn attach_events(&mut self, mut rx: UnboundedReceiver<Event>, cx: &mut Context<Self>) {
        self.events = Some(cx.spawn(async move |this, cx| {
            while let Some(event) = rx.next().await {
                let alive = this.update(cx, |view, cx| view.apply(&event, cx));
                if alive.is_err() {
                    break; // view dropped
                }
            }
        }));
    }

    pub fn apply(&mut self, event: &Event, cx: &mut Context<Self>) {
        self.model.apply(event);
        if self.trace {
            eprintln!(
                "[gpui-spike] event {event:?} => status={:?} line={:?}",
                self.model.account_status, self.model.call_line
            );
        }
        cx.notify();
    }

    /// System follows the OS live (window appearance observer); Light/Dark fix it.
    pub fn set_appearance(&mut self, appearance: Appearance, window: &mut Window, cx: &mut Context<Self>) {
        self.appearance = appearance;
        self._appearance = None;
        match appearance {
            Appearance::Light => Theme::change(ThemeMode::Light, Some(window), cx),
            Appearance::Dark => Theme::change(ThemeMode::Dark, Some(window), cx),
            Appearance::System => {
                Theme::sync_system_appearance(Some(window), cx);
                self._appearance = Some(cx.observe_window_appearance(window, |_, window, cx| {
                    Theme::sync_system_appearance(Some(window), cx);
                }));
            }
        }
        cx.notify();
    }

    /// The Call button's handler.
    pub fn call(&mut self, cx: &mut Context<Self>) {
        if !self.model.can_call() {
            return;
        }
        let destination = self.destination.read(cx).value().trim().to_string();
        if destination.is_empty() {
            self.error = "Enter a number or SIP URI".into();
        } else {
            match self.phone.make_call(&destination) {
                Ok(id) => {
                    self.error = SharedString::default();
                    if self.trace {
                        eprintln!("[gpui-spike] action: call {destination} -> {id:?}");
                    }
                }
                Err(e) => self.error = format!("Call failed: {e}").into(),
            }
        }
        cx.notify();
    }

    /// The Hang up button's handler.
    pub fn hang_up(&mut self, cx: &mut Context<Self>) {
        let Some(call) = self.model.call else { return };
        if self.trace {
            eprintln!("[gpui-spike] action: hang up {call:?}");
        }
        if let Err(e) = self.phone.hang_up(call) {
            self.error = format!("Hang up failed: {e}").into();
        }
        cx.notify();
    }
}

/// Records an element's laid-out bounds (an absolutely positioned canvas that
/// covers its parent and paints nothing).
fn bounds_probe(slot: Rc<Cell<Option<Bounds<Pixels>>>>) -> impl IntoElement {
    canvas(move |bounds, _, _| slot.set(Some(bounds)), |_, _, _, _| {})
        .absolute()
        .top_0()
        .left_0()
        .size_full()
}

impl Render for PhoneView {
    fn render(&mut self, _window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        self.renders += 1;
        self.painted_can_call = self.model.can_call();
        self.painted_can_hang_up = self.model.can_hang_up();
        if self.trace {
            eprintln!("[gpui-spike] render #{}", self.renders);
        }
        let theme = cx.theme();
        let media = match (&self.model.media, self.model.call) {
            (Some(codec), Some(_)) => format!("Media: {codec}"),
            (None, Some(_)) => "Media: none".to_string(),
            _ => "Media: —".to_string(),
        };
        v_flex()
            .size_full()
            .p_6()
            .gap_4()
            .bg(theme.background)
            .text_color(theme.foreground)
            .child(
                div()
                    .id("account-status")
                    .role(Role::Status)
                    .test_support()
                    .aria_label(format!("Account 1002: {}", self.model.account_status))
                    .child(format!("Account 1002: {}", self.model.account_status)),
            )
            .child(
                Input::new(&self.destination)
                    .id("destination")
                    .aria_label("Destination"),
            )
            .child(
                h_flex()
                    .gap_3()
                    .child(
                        div().relative().child(bounds_probe(self.call_bounds.clone())).child(
                            Button::new("call")
                                .primary()
                                .label("Call")
                                .disabled(!self.model.can_call())
                                .on_click(cx.listener(|this, _, _, cx| this.call(cx))),
                        ),
                    )
                    .child(
                        div().relative().child(bounds_probe(self.hang_up_bounds.clone())).child(
                            Button::new("hang-up")
                                .danger()
                                .label("Hang up")
                                .disabled(!self.model.can_hang_up())
                                .on_click(cx.listener(|this, _, _, cx| this.hang_up(cx))),
                        ),
                    ),
            )
            .child(
                div()
                    .id("call-state")
                    .role(Role::Status)
                    .test_support()
                    .aria_label(format!("Call: {}", self.model.call_line))
                    .child(format!("Call: {}", self.model.call_line)),
            )
            .child(
                div()
                    .id("media")
                    .role(Role::Status)
                    .test_support()
                    .aria_label(media.clone())
                    .child(media),
            )
            .child(div().text_color(theme.danger).child(self.error.clone()))
    }
}

/// Clicks a recorded bounds' centre through `Window::dispatch_event`: the same
/// hit testing and listeners a real pointer click reaches (not an OS-level click).
pub fn click_at(bounds: Bounds<Pixels>, window: &mut Window, cx: &mut App) {
    let position = bounds.center();
    let modifiers = Modifiers::default();
    window.dispatch_event(PlatformInput::MouseMove(MouseMoveEvent { position, pressed_button: None, modifiers }), cx);
    window.dispatch_event(
        PlatformInput::MouseDown(MouseDownEvent {
            button: MouseButton::Left,
            position,
            modifiers,
            click_count: 1,
            first_mouse: false,
        }),
        cx,
    );
    window.dispatch_event(
        PlatformInput::MouseUp(MouseUpEvent { button: MouseButton::Left, position, modifiers, click_count: 1 }),
        cx,
    );
}
