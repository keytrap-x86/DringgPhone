//! Headless GPUI tests of the real views (`#[gpui_kit::test]`, GPUI Kit test-support): real layout, hit-tested clicks
//! on the real buttons, typing into the real inputs, key presses, AccessKit role/name/value/focus assertions. The engine
//! is the core crate's `FakeEngine` behind `EngineClient`; secrets and preferences are the in-memory fakes. No window
//! on screen, no network, no core.

use dringg_app_core::design::{color, ColorScheme};
use dringg_app_core::domain::*;
use dringg_app_core::intents::testkit::Rig;
use dringg_app_core::platform::{Preferences, SecretStore, SequentialIds};
use dringg_app_core::presentation::settings::{AppTab, SettingsPane};
use dringg_app_ui::app::{self, AppServices, DringgApp};
use dringg_app_ui::main_window::MainWindow;
use dringg_app_ui::widgets::Probes;
use gpui_kit::component::ActiveTheme;
use gpui_kit::test::TestWindowExt;
use gpui_kit::{AnyWindowHandle, AppContext, Entity, Role, TestAppContext};
use std::sync::Arc;

struct H {
    rig: Rig,
    main: AnyWindowHandle,
    view: Entity<MainWindow>,
}

fn launch_with(cx: &mut TestAppContext, rig: Rig) -> H {
    let store = rig.store.clone();
    let prefs: Arc<dyn Preferences> = rig.prefs.clone();
    let (main, view) = cx.update(|cx| {
        gpui_kit::init(cx);
        cx.set_global(Probes::default());
        app::init(AppServices { store, raw_prefs: prefs, identity: rig.store.identity().clone(), ids: Arc::new(SequentialIds::default()) }, cx);
        app::open_main_window(cx).expect("main window")
    });
    cx.run_until_parked();
    H { rig, main, view }
}

fn launch(cx: &mut TestAppContext) -> H {
    launch_with(cx, Rig::new())
}

fn label(cx: &mut TestAppContext, w: AnyWindowHandle, id: &'static str) -> String {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.find(id).label().map(str::to_owned).unwrap_or_default()
    })
    .unwrap()
}

fn exists(cx: &mut TestAppContext, w: AnyWindowHandle, id: &'static str) -> bool {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.try_find(id).is_some()
    })
    .unwrap()
}

fn click(cx: &mut TestAppContext, w: AnyWindowHandle, id: &'static str) {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.click(id, cx)
    })
    .unwrap();
    cx.run_until_parked();
}

fn type_into(cx: &mut TestAppContext, w: AnyWindowHandle, id: &'static str, text: &str) {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.click(id, cx);
        window.input(text, cx);
    })
    .unwrap();
    cx.run_until_parked();
}

fn settings_window(cx: &mut TestAppContext) -> Option<AnyWindowHandle> {
    cx.update(|cx| cx.global::<DringgApp>().settings_window.as_ref().map(|(h, _)| *h))
}

fn settings_pane(cx: &mut TestAppContext) -> Option<SettingsPane> {
    cx.update(|cx| cx.global::<DringgApp>().settings_window.as_ref().map(|(_, v)| v.read(cx).pane))
}

fn tab(h: &H, cx: &mut TestAppContext) -> AppTab {
    cx.update(|cx| h.view.read(cx).nav.tab)
}

fn send(h: &H, cx: &mut TestAppContext, e: Event) {
    h.rig.send(e);
    cx.run_until_parked();
}

fn reg(account: i32, state: RegistrationState, sip: i32, reason: &str) -> Event {
    Event::Registration { account: AccountId(account), state, sip_status: sip, reason: reason.into() }
}

fn call_ev(call: i32, state: CallState, dir: CallDirection, uri: &str) -> Event {
    Event::CallState { call: CallId(call), account: AccountId(1), state, direction: dir, remote_uri: uri.into(), sip_status: 0, reason: String::new() }
}

fn media(call: i32, state: MediaState, srtp: bool) -> Event {
    Event::CallMedia { call: CallId(call), state, srtp_active: srtp, codec: "opus/48000".into() }
}

/// Adds an account through the Settings form (clicks + typing) and returns the settings window.
fn add_account_via_ui(h: &H, cx: &mut TestAppContext, user: &str, password: &str) -> AnyWindowHandle {
    click(cx, h.main, "open-settings");
    let s = settings_window(cx).expect("settings window");
    click(cx, s, "pane-accounts");
    click(cx, s, "accounts-add");
    type_into(cx, s, "field-username", user);
    type_into(cx, s, "field-domain", "pbx.example");
    type_into(cx, s, "field-password", password);
    click(cx, s, "form-save");
    s
}

fn registered_account(cx: &mut TestAppContext) -> H {
    let h = launch(cx);
    add_account_via_ui(&h, cx, "1003", "pw");
    send(&h, cx, reg(1, RegistrationState::Registered, 200, "OK"));
    h
}

fn connected_call(h: &H, cx: &mut TestAppContext) {
    type_into(cx, h.main, "dial-field", "600");
    click(cx, h.main, "call");
    // Media ACTIVE before CALL_STATE ACTIVE, as seen live.
    for e in [
        call_ev(10, CallState::Dialing, CallDirection::Outgoing, "sip:600@pbx.example"),
        call_ev(10, CallState::Connecting, CallDirection::Outgoing, "sip:600@pbx.example"),
        media(10, MediaState::Active, true),
        call_ev(10, CallState::Active, CallDirection::Outgoing, "sip:600@pbx.example"),
    ] {
        send(h, cx, e);
    }
}

#[gpui_kit::test]
fn launch_shows_empty_state_and_add_account_opens_settings_on_accounts(cx: &mut TestAppContext) {
    let h = launch(cx);
    assert_eq!(label(cx, h.main, "add-account"), "Add account");
    assert_eq!(label(cx, h.main, "engine-status"), "Engine ready");
    assert!(!exists(cx, h.main, "tab-history"), "no History tab before the History task");
    click(cx, h.main, "add-account");
    assert!(settings_window(cx).is_some());
    assert_eq!(settings_pane(cx), Some(SettingsPane::Accounts));
    assert_eq!(h.rig.prefs.get_string(&h.rig.store.identity().pref_key("settingsPane")).as_deref(), Some("accounts"), "remembered");
}

#[gpui_kit::test]
fn settings_window_opens_once_and_remembers_the_pane(cx: &mut TestAppContext) {
    let h = launch(cx);
    click(cx, h.main, "open-settings");
    let s = settings_window(cx).unwrap();
    click(cx, s, "pane-audio");
    click(cx, h.main, "open-settings");
    cx.update(|cx| app::open_settings(None, cx));
    cx.run_until_parked();
    assert_eq!(cx.update(|cx| cx.windows().len()), 2, "main + ONE settings window");
    assert_eq!(settings_window(cx), Some(s));
    assert_eq!(settings_pane(cx), Some(SettingsPane::Audio));
    cx.update_window(s, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("pane-audio").role(), Some(Role::Tab));
        assert_eq!(window.find("pane-audio").selected(), Some(true));
    })
    .unwrap();
}

#[gpui_kit::test]
fn account_form_validates_tls_and_srtp_and_saves_password_only_to_the_secret_store(cx: &mut TestAppContext) {
    let rig = Rig::unstarted();
    rig.engine.set_tls(TlsStatus::Unavailable { reason: "no trust store.".into() });
    rig.store.start();
    let h = launch_with(cx, rig);
    click(cx, h.main, "add-account");
    let s = settings_window(cx).unwrap();
    click(cx, s, "accounts-add");
    // Save with nothing: inline problems from the core form rules.
    click(cx, s, "form-save");
    assert_eq!(label(cx, s, "field-username-problem"), "Enter the user name.");
    assert_eq!(label(cx, s, "field-domain-problem"), "Enter the server (domain).");
    // TLS unavailable: disabled choice and the reason, never a verification bypass.
    cx.update_window(s, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("transport-tls").disabled(), Some(true));
        assert_eq!(window.find("transport-udp").checked(), Some(true));
    })
    .unwrap();
    assert!(label(cx, s, "tls-unavailable").contains("TLS is unavailable: no trust store."));
    // SRTP without TLS: the opt-in appears and is required.
    assert!(!exists(cx, s, "srtp-optin"));
    click(cx, s, "srtp-mandatory");
    assert!(exists(cx, s, "srtp-optin"));
    type_into(cx, s, "field-username", "1003");
    type_into(cx, s, "field-domain", "pbx.example");
    type_into(cx, s, "field-password", "s3cret");
    click(cx, s, "form-save");
    assert!(label(cx, s, "srtp-problem").contains("Allow SRTP keys over unencrypted signalling"));
    assert!(h.rig.engine.added_configs().is_empty(), "nothing saved while invalid");
    click(cx, s, "srtp-optin");
    click(cx, s, "form-save");
    // Saved: the list shows it; the password went to the engine (transiently) and the secret store, nowhere else.
    assert!(exists(cx, s, "accounts-pill-0"));
    let cfg = h.rig.engine.added_configs();
    assert_eq!((cfg[0].username.as_str(), cfg[0].srtp, cfg[0].srtp_allow_insecure_signaling), ("1003", SrtpMode::Mandatory, true));
    assert_eq!(h.rig.engine.passwords(), vec![Some("s3cret".to_string())]);
    let id = h.rig.store.state().profiles[0].id();
    assert_eq!(h.rig.secrets.password(id).unwrap().as_deref(), Some("s3cret"));
    assert!(!format!("{:?}", h.rig.store.state()).contains("s3cret"));
    assert!(!format!("{:?}", h.rig.engine.saved()).contains("s3cret"));
    assert!(!format!("{:?}", h.rig.engine.db_calls()).contains("s3cret"));
    assert_eq!(h.rig.prefs.get_string(&h.rig.store.identity().pref_key(&format!("hasPassword.{id}"))).as_deref(), Some("true"), "only the has-password hint");
    // Edit: the password field is never pre-filled.
    click(cx, s, "account-edit-0");
    cx.update_window(s, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("field-password").value().unwrap_or(""), "");
        assert_eq!(window.find("field-username").value(), Some("1003"));
    })
    .unwrap();
}

#[gpui_kit::test]
fn registration_events_change_the_pill_and_notice(cx: &mut TestAppContext) {
    let h = launch(cx);
    add_account_via_ui(&h, cx, "1003", "pw");
    assert_eq!(label(cx, h.main, "account-pill-0"), "Not registered");
    send(&h, cx, reg(1, RegistrationState::InProgress, 0, ""));
    assert_eq!(label(cx, h.main, "account-pill-0"), "Registering\u{2026}");
    send(&h, cx, reg(1, RegistrationState::Failed, 403, "Forbidden"));
    assert_eq!(label(cx, h.main, "account-pill-0"), "Failed: 403");
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("account-notice-0").role(), Some(Role::Alert));
        assert!(window.try_find("notice-edit-0").is_some() && window.try_find("notice-retry-0").is_some());
    })
    .unwrap();
    click(cx, h.main, "notice-retry-0");
    assert!(h.rig.engine.calls().contains(&"setRegistered:1:true".to_string()));
    send(&h, cx, reg(1, RegistrationState::Registered, 200, "OK"));
    assert_eq!(label(cx, h.main, "account-pill-0"), "Registered");
    assert!(!exists(cx, h.main, "account-notice-0"));
}

#[gpui_kit::test]
fn dial_by_pad_and_by_typing_with_disabled_reasons(cx: &mut TestAppContext) {
    let h = launch(cx);
    add_account_via_ui(&h, cx, "1003", "pw");
    assert_eq!(label(cx, h.main, "call-disabled-reason"), "No account is registered.");
    send(&h, cx, reg(1, RegistrationState::Registered, 200, "OK"));
    assert_eq!(label(cx, h.main, "call-disabled-reason"), "Enter a number or address.");
    click(cx, h.main, "call");
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("makeCall")), "disabled Call does nothing");
    for k in ["key-6", "key-0", "key-0"] {
        click(cx, h.main, k);
    }
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("dial-field").value(), Some("600"));
        assert_eq!(window.find("key-2").label(), Some("2, A B C"));
        assert_eq!(window.find("key-star").label(), Some("star"));
    })
    .unwrap();
    assert!(!exists(cx, h.main, "call-disabled-reason"));
    click(cx, h.main, "dial-backspace");
    type_into(cx, h.main, "dial-field", "1");
    cx.update_window(h.main, |_, window, _| assert_eq!(window.find("dial-field").value(), Some("601"))).unwrap();
    click(cx, h.main, "call");
    assert!(h.rig.engine.calls().contains(&"makeCall:1:601".to_string()));
    assert_eq!(tab(&h, cx), AppTab::Calls, "a placed call shows the Calls tab");
    click(cx, h.main, "tab-dial");
    cx.update_window(h.main, |_, window, _| assert_eq!(window.find("dial-field").value(), Some(""))).unwrap();
}

#[gpui_kit::test]
fn calls_tab_card_follows_states_incl_media_before_active_and_buttons_call_intents(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    type_into(cx, h.main, "dial-field", "600");
    click(cx, h.main, "call");
    send(&h, cx, call_ev(10, CallState::Dialing, CallDirection::Outgoing, "sip:600@pbx.example"));
    assert_eq!(label(cx, h.main, "card-state"), "Calling\u{2026}");
    assert!(!exists(cx, h.main, "card-security"), "no lock before media");
    send(&h, cx, call_ev(10, CallState::Connecting, CallDirection::Outgoing, "sip:600@pbx.example"));
    send(&h, cx, media(10, MediaState::Active, true)); // media first
    assert_eq!(label(cx, h.main, "card-state"), "Connecting\u{2026}");
    send(&h, cx, call_ev(10, CallState::Active, CallDirection::Outgoing, "sip:600@pbx.example"));
    assert_eq!(label(cx, h.main, "card-state"), "Connected");
    assert_eq!(label(cx, h.main, "card-security"), "Encrypted (SRTP)");
    assert_eq!(label(cx, h.main, "card-duration"), "Duration 00:00");
    assert_eq!(label(cx, h.main, "tab-calls"), "Calls (1)");
    assert!(!exists(cx, h.main, "card-transfer"), "no Transfer button in this slice");
    // The duration ticks with the 1 s ticker (no busy redraw: one timer).
    h.rig.clock.advance_secs(5);
    cx.executor().advance_clock(std::time::Duration::from_secs(1));
    cx.run_until_parked();
    assert_eq!(label(cx, h.main, "card-duration"), "Duration 00:05");
    click(cx, h.main, "card-mute");
    assert_eq!(label(cx, h.main, "card-mute"), "Mute, on");
    click(cx, h.main, "card-hold");
    let calls = h.rig.engine.calls();
    assert!(calls.contains(&"mute:10:true".to_string()) && calls.contains(&"hold:10:true".to_string()), "{calls:?}");
    send(&h, cx, media(10, MediaState::LocalHold, true));
    assert_eq!(label(cx, h.main, "call-row-0"), "Call with 600@pbx.example, On hold");
    click(cx, h.main, "row-0-hang-up");
    assert!(h.rig.engine.calls().contains(&"hangUp:10".to_string()));
    send(&h, cx, Event::CallState { call: CallId(10), account: AccountId(1), state: CallState::Ended, direction: CallDirection::Outgoing, remote_uri: "sip:600@pbx.example".into(), sip_status: 200, reason: "OK".into() });
    assert_eq!(label(cx, h.main, "card-state"), "Call ended");
    // Ended normally: collapses after 3 s.
    cx.executor().advance_clock(std::time::Duration::from_secs(3));
    cx.run_until_parked();
    assert!(exists(cx, h.main, "calls-empty"));
}

#[gpui_kit::test]
fn ended_failure_reason_stays_until_dismissed(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    type_into(cx, h.main, "dial-field", "699");
    click(cx, h.main, "call");
    send(&h, cx, Event::CallState { call: CallId(10), account: AccountId(1), state: CallState::Ended, direction: CallDirection::Outgoing, remote_uri: "sip:699@pbx".into(), sip_status: 404, reason: "Not Found".into() });
    assert_eq!(label(cx, h.main, "card-state"), "Failed: 404 Not Found");
    cx.executor().advance_clock(std::time::Duration::from_secs(10));
    cx.run_until_parked();
    assert!(exists(cx, h.main, "card-state"), "a failure is never hidden by a timer");
    click(cx, h.main, "card-dismiss");
    assert!(exists(cx, h.main, "calls-empty"));
}

#[gpui_kit::test]
fn second_call_shows_rows_with_switch(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    connected_call(&h, cx);
    click(cx, h.main, "tab-dial");
    type_into(cx, h.main, "dial-field", "601");
    // The pad is in tone mode while call 10 is on the speaker: switch to "Dial a new call" for the field? Typing in the
    // field always edits the number.
    click(cx, h.main, "call");
    assert!(h.rig.engine.calls().contains(&"makeCall:1:601".to_string()));
    for e in [call_ev(11, CallState::Active, CallDirection::Outgoing, "sip:601@pbx.example"), media(11, MediaState::Active, false), media(10, MediaState::LocalHold, true)] {
        send(&h, cx, e);
    }
    assert_eq!(label(cx, h.main, "card-state"), "Connected");
    assert_eq!(label(cx, h.main, "card-security"), "Not encrypted");
    assert_eq!(label(cx, h.main, "call-row-0"), "Call with 600@pbx.example, On hold");
    click(cx, h.main, "row-0-switch");
    assert!(h.rig.engine.calls().contains(&"hold:10:false".to_string()));
}

#[gpui_kit::test]
fn incoming_call_banner_is_announced_focused_and_answers(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    send(&h, cx, call_ev(20, CallState::Incoming, CallDirection::Incoming, "\"Bob\" <sip:200@pbx.example>"));
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        let b = window.find("incoming-banner");
        assert_eq!(b.role(), Some(Role::Alert));
        assert_eq!(b.label(), Some("Incoming call from Bob"));
        assert_eq!(b.focused(), Some(true), "initial focus on the banner, not on Answer");
        assert_eq!(window.find("banner-answer").label(), Some("Answer call from Bob"));
        window.press("tab", cx);
        assert_eq!(window.find("banner-answer").focused(), Some(true), "Answer is one Tab away");
    })
    .unwrap();
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("answer")), "focus alone does not answer");
    click(cx, h.main, "banner-answer");
    assert!(h.rig.engine.calls().contains(&"answer:20".to_string()));
}

#[gpui_kit::test]
fn dtmf_mode_sends_tones_or_dials(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    connected_call(&h, cx);
    click(cx, h.main, "card-keypad");
    assert_eq!(tab(&h, cx), AppTab::Dial);
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("pad-tones").checked(), Some(true));
    })
    .unwrap();
    click(cx, h.main, "key-5");
    assert!(h.rig.engine.calls().contains(&"dtmf:10:5".to_string()));
    assert_eq!(label(cx, h.main, "dtmf-status"), "Keys are sent as tones to the call on the speaker: 5");
    // A digit typed while no text field has focus also goes to the call (focus on the Dial tab, not in the field).
    click(cx, h.main, "tab-dial");
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("dial-field").focused(), Some(false));
        window.press("7", cx);
    })
    .unwrap();
    cx.run_until_parked();
    assert!(h.rig.engine.calls().contains(&"dtmf:10:7".to_string()));
    click(cx, h.main, "pad-dial");
    click(cx, h.main, "key-5");
    cx.update_window(h.main, |_, window, _| assert_eq!(window.find("dial-field").value(), Some("5"))).unwrap();
    assert_eq!(h.rig.engine.calls().iter().filter(|c| c.starts_with("dtmf")).count(), 2);
}

#[gpui_kit::test]
fn theme_switch_changes_theme_colours_and_is_stored(cx: &mut TestAppContext) {
    let h = launch(cx);
    let bg = |cx: &mut TestAppContext| cx.update(|cx| cx.theme().background);
    assert_eq!(bg(cx), dringg_app_ui::theme::hsla(color::BG, ColorScheme::Light), "test platform reports Light; System follows it");
    click(cx, h.main, "open-settings");
    let s = settings_window(cx).unwrap();
    click(cx, s, "pane-general");
    click(cx, s, "appearance-dark");
    assert_eq!(bg(cx), dringg_app_ui::theme::hsla(color::BG, ColorScheme::Dark));
    assert!(cx.update(|cx| cx.theme().is_dark()));
    assert_eq!(h.rig.prefs.get_string(&h.rig.store.identity().pref_key("appearance")).as_deref(), Some("dark"));
    click(cx, s, "appearance-light");
    assert_eq!(bg(cx), dringg_app_ui::theme::hsla(color::BG, ColorScheme::Light));
    cx.update_window(s, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("appearance-light").role(), Some(Role::RadioButton));
        assert_eq!(window.find("appearance-light").checked(), Some(true));
    })
    .unwrap();
}

#[gpui_kit::test]
fn theme_key_colours_equal_the_tokens(cx: &mut TestAppContext) {
    let _h = launch(cx);
    for (mode, scheme) in [(dringg_app_core::presentation::settings::AppearanceMode::Dark, ColorScheme::Dark), (dringg_app_core::presentation::settings::AppearanceMode::Light, ColorScheme::Light)] {
        cx.update(|cx| dringg_app_ui::theme::apply(mode, None, cx));
        cx.update(|cx| {
            let t = cx.theme();
            let tok = |c| dringg_app_ui::theme::hsla(c, scheme);
            assert_eq!(t.background, tok(color::BG));
            assert_eq!(t.foreground, tok(color::TEXT));
            assert_eq!(t.primary, tok(color::ACCENT));
            assert_eq!(t.primary_foreground, tok(color::ON_ACCENT));
            assert_eq!(t.danger, tok(color::DESTRUCTIVE));
            assert_eq!(t.ring, tok(color::FOCUS));
            assert_eq!(t.border, tok(color::BORDER_SUBTLE));
            assert_eq!(t.success, tok(color::STATE_OK));
            assert_eq!(t.radius, gpui_kit::px(dringg_app_core::design::radius::MD));
        });
    }
}

#[gpui_kit::test]
fn tab_order_names_and_shortcuts(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    type_into(cx, h.main, "dial-field", "6");
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("call").label(), Some("Call"));
        assert_eq!(window.find("open-settings").label(), Some("Settings"));
        assert_eq!(window.find("dial-field").label(), Some("Number or SIP address"));
        assert_eq!(window.find("tab-dial").role(), Some(Role::Tab));
        assert_eq!(window.find("tab-dial").selected(), Some(true));
        assert_eq!(window.find("engine-status").role(), Some(Role::Status));
        assert_eq!(window.find("account-pill-0").role(), Some(Role::Status));
        // Tab order: field, backspace, the 12 keys in pad order, Call, Dial, Calls, Settings. (A disabled Call is
        // skipped, so enter a number first.)
        window.click("dial-field", cx);
        let mut order = vec!["dial-field"];
        for _ in 0..17 {
            window.press("tab", cx);
            for id in ["dial-backspace", "key-1", "key-2", "key-3", "key-4", "key-5", "key-6", "key-7", "key-8", "key-9", "key-star", "key-0", "key-pound", "call", "tab-dial", "tab-calls", "open-settings"] {
                if window.find(id).focused() == Some(true) {
                    order.push(id);
                }
            }
        }
        assert_eq!(
            order,
            vec!["dial-field", "dial-backspace", "key-1", "key-2", "key-3", "key-4", "key-5", "key-6", "key-7", "key-8", "key-9", "key-star", "key-0", "key-pound", "call", "tab-dial", "tab-calls", "open-settings"]
        );
        // Enter on a focused pad key activates it.
        window.click("dial-field", cx);
        window.press("tab", cx);
        window.press("tab", cx);
        window.press("enter", cx);
    })
    .unwrap();
    cx.run_until_parked();
    cx.update_window(h.main, |_, window, _| assert_eq!(window.find("dial-field").value(), Some("61"))).unwrap();
    // Mod+2 / Mod+1.
    cx.update_window(h.main, |_, window, cx| window.press("secondary-2", cx)).unwrap();
    cx.run_until_parked();
    assert_eq!(tab(&h, cx), AppTab::Calls);
    cx.update_window(h.main, |_, window, cx| window.press("secondary-1", cx)).unwrap();
    cx.run_until_parked();
    assert_eq!(tab(&h, cx), AppTab::Dial);
    cx.update_window(h.main, |_, window, cx| window.press("secondary-,", cx)).unwrap();
    cx.run_until_parked();
    assert!(settings_window(cx).is_some());
}

#[gpui_kit::test]
fn escape_closes_the_account_form_and_delete_needs_confirmation(cx: &mut TestAppContext) {
    let h = launch(cx);
    let s = add_account_via_ui(&h, cx, "1003", "pw");
    let id = h.rig.store.state().profiles[0].id();
    click(cx, s, "account-edit-0");
    assert!(exists(cx, s, "account-form"));
    cx.update_window(s, |_, window, cx| {
        window.render_frame(cx);
        window.press("escape", cx);
    })
    .unwrap();
    cx.run_until_parked();
    assert!(!exists(cx, s, "account-form"));
    click(cx, s, "account-delete-0");
    assert_eq!(cx.update_window(s, |_, w, cx| { w.render_frame(cx); w.find("delete-confirmation").role() }).unwrap(), Some(Role::AlertDialog));
    assert_eq!(h.rig.store.state().profiles.len(), 1, "not deleted before confirming");
    click(cx, s, "confirm-delete");
    assert!(h.rig.store.state().profiles.is_empty());
    assert!(!h.rig.secrets.contains(id), "the credential item is deleted with the account");
}
