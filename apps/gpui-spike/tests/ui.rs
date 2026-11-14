//! Headless UI tests of the production `PhoneView` (GPUI `TestAppContext` +
//! GPUI Kit's `test-support` helpers): real layout, hit-tested clicks on the
//! gpui-component Buttons, keyboard/text input into the Input, AccessKit
//! properties of the status lines. No core, no window on screen, no network:
//! the engine is replaced by `FakePhone`, events are pushed through the same
//! channel + `cx.spawn` path the app uses.
use std::{cell::RefCell, rc::Rc};

use dringg::{AccountId, CallDirection, CallId, CallState, Event, MediaState, RegistrationState};
use dringg_gpui_spike::{Appearance, Phone, PhoneView};
use futures::channel::mpsc::{UnboundedSender, unbounded};
use gpui_kit::component::ActiveTheme;
use gpui_kit::test::TestWindowExt;
use gpui_kit::{AnyWindowHandle, AppContext, Bounds, Entity, Point, Role, TestAppContext, WindowBounds, WindowOptions, px, size};

#[derive(Default)]
struct FakePhone {
    log: RefCell<Vec<String>>,
}

impl Phone for FakePhone {
    fn make_call(&self, destination: &str) -> Result<CallId, String> {
        self.log.borrow_mut().push(format!("call {destination}"));
        Ok(CallId(7))
    }
    fn hang_up(&self, call: CallId) -> Result<(), String> {
        self.log.borrow_mut().push(format!("hang_up {}", call.0));
        Ok(())
    }
}

struct Harness {
    window: AnyWindowHandle,
    view: Entity<PhoneView>,
    phone: Rc<FakePhone>,
    events: UnboundedSender<Event>,
}

fn open(cx: &mut TestAppContext, appearance: Appearance) -> Harness {
    cx.update(gpui_kit::init);
    let phone = Rc::new(FakePhone::default());
    let (tx, rx) = unbounded();
    let p: Rc<dyn Phone> = phone.clone();
    let (window, view) = cx.update(|cx| {
        gpui_kit::open_window(
            WindowOptions {
                window_bounds: Some(WindowBounds::Windowed(Bounds {
                    origin: Point::default(),
                    size: size(px(420.), px(320.)),
                })),
                ..Default::default()
            },
            cx,
            |window, cx| {
                cx.new(|cx| {
                    let mut v = PhoneView::new(p, appearance, window, cx);
                    v.attach_events(rx, cx);
                    v
                })
            },
        )
        .expect("open test window")
    });
    Harness { window, view, phone, events: tx }
}

fn reg(state: RegistrationState) -> Event {
    Event::Registration { account: AccountId(1), state, sip_status: 200, reason: "OK".into() }
}
fn call(state: CallState) -> Event {
    Event::CallState {
        account: AccountId(1),
        call: CallId(7),
        state,
        direction: CallDirection::Outgoing,
        remote_uri: "sip:600@127.0.0.1".into(),
        sip_status: if state == CallState::Ended { 200 } else { 0 },
        reason: if state == CallState::Ended { "Normal call clearing".into() } else { String::new() },
    }
}

fn label(h: &Harness, cx: &mut TestAppContext, id: &'static str) -> String {
    cx.update_window(h.window, |_, window, cx| {
        window.render_frame(cx);
        window.find(id).label().map(str::to_owned).unwrap_or_default()
    })
    .unwrap()
}

/// The whole flow through the UI: registration event -> Call click -> call and
/// media events (media BEFORE active, as seen live) -> Hang up click -> ended.
#[gpui_kit::test]
fn click_call_and_hang_up_through_the_ui(cx: &mut TestAppContext) {
    let h = open(cx, Appearance::Light);
    assert_eq!(label(&h, cx, "account-status"), "Account 1002: Not configured");

    // Disabled before registration: a click must not reach the phone.
    cx.update_window(h.window, |_, window, cx| window.click("call", cx)).unwrap();
    assert!(h.phone.log.borrow().is_empty(), "Call is disabled while unregistered");

    h.events.unbounded_send(reg(RegistrationState::Registered)).unwrap();
    cx.run_until_parked();
    assert_eq!(label(&h, cx, "account-status"), "Account 1002: Registered");

    cx.update_window(h.window, |_, window, cx| window.click("call", cx)).unwrap();
    assert_eq!(*h.phone.log.borrow(), vec!["call 600".to_string()]);

    for e in [
        call(CallState::Dialing),
        call(CallState::Connecting),
        Event::CallMedia { call: CallId(7), state: MediaState::Active, srtp_active: false, codec: "opus/48000".into() },
        call(CallState::Active),
    ] {
        h.events.unbounded_send(e).unwrap();
    }
    cx.run_until_parked();
    assert_eq!(label(&h, cx, "call-state"), "Call: Active, media flowing (opus/48000)");
    assert_eq!(label(&h, cx, "media"), "Media: opus/48000");

    cx.update_window(h.window, |_, window, cx| window.click("hang-up", cx)).unwrap();
    assert_eq!(h.phone.log.borrow().last().unwrap(), "hang_up 7");

    h.events.unbounded_send(call(CallState::Ended)).unwrap();
    cx.run_until_parked();
    assert_eq!(label(&h, cx, "call-state"), "Call: Ended: 200 Normal call clearing");
    cx.update(|cx| assert!(h.view.read(cx).model.can_call()));
}

/// Keyboard and text input into the gpui-component Input, then a click.
#[gpui_kit::test]
fn typed_destination_is_dialled(cx: &mut TestAppContext) {
    let h = open(cx, Appearance::Light);
    h.events.unbounded_send(reg(RegistrationState::Registered)).unwrap();
    cx.run_until_parked();
    cx.update_window(h.window, |_, window, cx| {
        window.click("destination", cx);
        for _ in 0..3 {
            window.press("backspace", cx);
        }
        window.input("sip:601@127.0.0.1", cx);
        let field = window.find("destination");
        assert_eq!(field.label(), Some("Destination"));
        assert_eq!(field.value(), Some("sip:601@127.0.0.1"));
        assert_eq!(field.focused(), Some(true));
        window.click("call", cx);
    })
    .unwrap();
    assert_eq!(*h.phone.log.borrow(), vec!["call sip:601@127.0.0.1".to_string()]);
}

/// AccessKit semantics GPUI produces for the status lines (headless tree only:
/// says nothing about what Narrator/NVDA/Orca announce).
#[gpui_kit::test]
fn status_lines_have_roles_and_names(cx: &mut TestAppContext) {
    let h = open(cx, Appearance::Light);
    cx.update_window(h.window, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("call-state").role(), Some(Role::Status));
        assert_eq!(window.find("call").label(), Some("Call"));
        assert_eq!(window.find("hang-up").label(), Some("Hang up"));
        assert!(window.find("hang-up").bounds().left() > window.find("call").bounds().right());
    })
    .unwrap();
}

/// Run-time Light/Dark switch (System follows the window appearance; the test
/// platform reports Light).
#[gpui_kit::test]
fn theme_switches_at_run_time(cx: &mut TestAppContext) {
    let h = open(cx, Appearance::Dark);
    cx.update(|cx| assert!(cx.theme().is_dark()));
    cx.update_window(h.window, |_, window, cx| {
        h.view.update(cx, |v, cx| v.set_appearance(Appearance::Light, window, cx));
    })
    .unwrap();
    cx.update(|cx| assert!(!cx.theme().is_dark()));
    cx.update_window(h.window, |_, window, cx| {
        h.view.update(cx, |v, cx| v.set_appearance(Appearance::System, window, cx));
    })
    .unwrap();
    cx.update(|cx| assert!(!cx.theme().is_dark()));
}
