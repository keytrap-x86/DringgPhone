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
    assert_eq!(label(cx, h.main, "tab-history"), "History");
    click(cx, h.main, "add-account");
    assert!(settings_window(cx).is_some());
    assert_eq!(settings_pane(cx), Some(SettingsPane::Accounts));
    let sw = settings_window(cx).unwrap();
    assert!(exists(cx, sw, "account-form"), "Add account… opens the empty form right away");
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
    assert_eq!(label(cx, h.main, "card-transfer"), "Transfer call with 600@pbx.example");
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
        for _ in 0..18 {
            window.press("tab", cx);
            for id in ["dial-backspace", "key-1", "key-2", "key-3", "key-4", "key-5", "key-6", "key-7", "key-8", "key-9", "key-star", "key-0", "key-pound", "call", "tab-dial", "tab-calls", "tab-history", "open-settings"] {
                if window.find(id).focused() == Some(true) {
                    order.push(id);
                }
            }
        }
        assert_eq!(
            order,
            vec!["dial-field", "dial-backspace", "key-1", "key-2", "key-3", "key-4", "key-5", "key-6", "key-7", "key-8", "key-9", "key-star", "key-0", "key-pound", "call", "tab-dial", "tab-calls", "tab-history", "open-settings"]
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
    cx.update_window(h.main, |_, window, cx| window.press("secondary-3", cx)).unwrap();
    cx.run_until_parked();
    assert_eq!(tab(&h, cx), AppTab::History, "Mod+3");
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

// ---- History tab ----

const NOW: i64 = 1_600_100_000; // 2020-09-14 16:13:20 UTC

fn hentry(id: i64, uri: &str) -> HistoryEntry {
    HistoryEntry {
        id,
        direction: CallDirection::Outgoing,
        answered: true,
        missed: false,
        srtp: false,
        end_sip_status: 200,
        started_at: Some(Timestamp::from_secs(NOW - 10_000)),
        answered_at: Some(Timestamp::from_secs(NOW - 10_000)),
        ended_at: Some(Timestamp::from_secs(NOW - 9_925)),
        duration_secs: 75.0,
        remote_uri: uri.into(),
        remote_display: String::new(),
        account_uuid: None,
        account_label: "1003@pbx.example".into(),
        end_reason: String::new(),
        codec: String::new(),
    }
}

fn history_rig(rows: Vec<HistoryEntry>) -> Rig {
    let rig = Rig::new();
    rig.clock.set(Timestamp::from_secs(NOW));
    rig.engine.set_history(rows);
    rig
}

fn three_rows() -> Vec<HistoryEntry> {
    let missed = HistoryEntry {
        direction: CallDirection::Incoming,
        answered: false,
        missed: true,
        end_sip_status: 487,
        remote_display: "Al\u{202E}ice\u{7}".into(),
        duration_secs: 0.0,
        ..hentry(3, "sip:200@pbx.example")
    };
    let answered = HistoryEntry { srtp: true, ..hentry(2, "sip:600@pbx.example") };
    let busy = HistoryEntry {
        answered: false,
        end_sip_status: 486,
        end_reason: "Busy Here".into(),
        started_at: Some(Timestamp::from_secs(NOW - 100_000)),
        duration_secs: 0.0,
        ..hentry(1, "sip:601@pbx.example")
    };
    vec![missed, answered, busy]
}

fn press(cx: &mut TestAppContext, w: AnyWindowHandle, key: &'static str) {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.press(key, cx)
    })
    .unwrap();
    cx.run_until_parked();
}

fn focused(cx: &mut TestAppContext, w: AnyWindowHandle, id: &'static str) -> bool {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.try_find(id).and_then(|e| e.focused()).unwrap_or(false)
    })
    .unwrap()
}

fn disabled(cx: &mut TestAppContext, w: AnyWindowHandle, id: &'static str) -> bool {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.find(id).disabled().unwrap_or(false)
    })
    .unwrap()
}

#[gpui_kit::test]
fn history_rows_render_from_entries_sanitised_with_relative_time(cx: &mut TestAppContext) {
    let h = launch_with(cx, history_rig(three_rows()));
    cx.update_window(h.main, |_, window, cx| window.press("secondary-3", cx)).unwrap();
    cx.run_until_parked();
    assert_eq!(tab(&h, cx), AppTab::History, "Mod+3 selects History");
    assert_eq!(label(cx, h.main, "history-row-0"), "Missed, Alice, account 1003@pbx.example, Today at 13:26");
    assert_eq!(label(cx, h.main, "history-row-1"), "Outgoing, 600@pbx.example, account 1003@pbx.example, Today at 13:26, duration 01:15, encrypted");
    assert_eq!(label(cx, h.main, "history-row-2"), "Outgoing, 601@pbx.example, Not connected (486 Busy Here), account 1003@pbx.example, Yesterday at 12:26");
    assert!(!exists(cx, h.main, "history-row-3"));
    assert!(exists(cx, h.main, "history-1-lock") && !exists(cx, h.main, "history-0-lock"), "the lock only for SRTP entries");
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("history-list").role(), Some(Role::List));
        assert_eq!(window.find("history-row-0").role(), Some(Role::ListItem));
        assert_eq!(window.find("tab-history").role(), Some(Role::Tab));
        assert_eq!(window.find("tab-history").selected(), Some(true));
        assert_eq!(window.find("history-0-callback").label(), Some("Call back Alice"));
        assert_eq!(window.find("history-0-copy").label(), Some("Copy number of Alice"));
        assert_eq!(window.find("history-0-delete").label(), Some("Delete call with Alice from history"));
        assert_eq!(window.find("history-clear").label(), Some("Clear call history"));
        let all = window.find_all("history-row-0");
        assert_eq!(all.len(), 1);
    })
    .unwrap();
    assert!(h.rig.engine.db_calls().contains(&"history:0:50".to_string()), "paged through the core's history model");
}

#[gpui_kit::test]
fn history_pages_load_on_scroll_and_when_keyboard_focus_reaches_the_end(cx: &mut TestAppContext) {
    let rows: Vec<HistoryEntry> = (1..=130).rev().map(|i| hentry(i, "sip:600@pbx.example")).collect();
    let h = launch_with(cx, history_rig(rows));
    click(cx, h.main, "tab-history");
    assert!(exists(cx, h.main, "history-row-49") && !exists(cx, h.main, "history-row-50"), "one page of 50");
    assert!(label(cx, h.main, "history-load-more").contains("50 of 130"), "the button is the fallback for paging");
    assert_eq!(h.rig.engine.db_calls().iter().filter(|c| c.starts_with("history:")).count(), 1);
    // Keyboard: End moves the focus to the last loaded row, which loads the next page.
    click(cx, h.main, "history-row-0");
    press(cx, h.main, "end");
    assert!(focused(cx, h.main, "history-row-49"));
    assert!(h.rig.engine.db_calls().contains(&"history:50:50".to_string()), "{:?}", h.rig.engine.db_calls());
    assert!(exists(cx, h.main, "history-row-99") && !exists(cx, h.main, "history-row-100"));
    // Scrolling to the end loads the next page too.
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        window.scroll("history-list", gpui_kit::ScrollDelta::Pixels(gpui_kit::point(gpui_kit::px(0.), gpui_kit::px(-100_000.))), cx);
    })
    .unwrap();
    cx.run_until_parked();
    assert!(h.rig.engine.db_calls().contains(&"history:100:50".to_string()), "{:?}", h.rig.engine.db_calls());
    assert!(exists(cx, h.main, "history-row-129") && !exists(cx, h.main, "history-load-more"), "everything loaded: no more button");
}

#[gpui_kit::test]
fn history_changed_event_reloads_the_list(cx: &mut TestAppContext) {
    let h = launch_with(cx, history_rig(vec![hentry(1, "sip:600@pbx.example")]));
    click(cx, h.main, "tab-history");
    assert!(exists(cx, h.main, "history-row-0") && !exists(cx, h.main, "history-row-1"));
    let before = h.rig.engine.db_calls().len();
    h.rig.engine.set_history(vec![hentry(2, "sip:601@pbx.example"), hentry(1, "sip:600@pbx.example")]);
    send(&h, cx, Event::HistoryChanged);
    assert!(h.rig.engine.db_calls().len() > before, "re-read from the core");
    assert!(label(cx, h.main, "history-row-0").starts_with("Outgoing, 601@pbx.example"));
    assert!(exists(cx, h.main, "history-row-1"));
}

#[gpui_kit::test]
fn call_back_uses_the_entry_account_and_shows_the_inline_error(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    add_account_via_ui(&h, cx, "1004", "pw"); // saved, never registered
    let profiles = h.rig.store.state().profiles.clone();
    let (reg_id, unreg_id) = (profiles[0].id(), profiles[1].id());
    h.rig.clock.set(Timestamp::from_secs(NOW));
    h.rig.engine.set_history(vec![
        HistoryEntry { account_uuid: Some(unreg_id), ..hentry(2, "sip:601@pbx.example") },
        HistoryEntry { account_uuid: Some(reg_id), ..hentry(1, "sip:600@pbx.example") },
    ]);
    send(&h, cx, Event::HistoryChanged);
    click(cx, h.main, "tab-history");
    // The entry's own account is not registered: inline error, nothing dialled, History stays.
    click(cx, h.main, "history-0-callback");
    assert!(label(cx, h.main, "history-error").contains("is not registered"), "{}", label(cx, h.main, "history-error"));
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("makeCall")));
    assert_eq!(tab(&h, cx), AppTab::History);
    click(cx, h.main, "history-error-dismiss");
    assert!(!exists(cx, h.main, "history-error"));
    // Double-click on the row of the registered account: calls back on that account, then the Calls tab shows.
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        window.double_click("history-row-1", cx);
    })
    .unwrap();
    cx.run_until_parked();
    let calls = h.rig.engine.calls();
    assert!(calls.iter().any(|c| c.starts_with("makeCall:1:") && c.contains("600@pbx.example")), "{calls:?}");
    assert_eq!(tab(&h, cx), AppTab::Calls);
}

#[gpui_kit::test]
fn history_keyboard_rows_are_focusable_in_order_and_enter_calls_back(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    h.rig.clock.set(Timestamp::from_secs(NOW));
    h.rig.engine.set_history(three_rows());
    send(&h, cx, Event::HistoryChanged);
    click(cx, h.main, "tab-history");
    click(cx, h.main, "history-row-0");
    assert!(focused(cx, h.main, "history-row-0"), "a click on a row focuses it");
    // Tab order: the row, then its buttons, then the next row.
    for id in ["history-0-callback", "history-0-copy", "history-0-delete", "history-row-1"] {
        press(cx, h.main, "tab");
        assert!(focused(cx, h.main, id), "Tab -> {id}");
    }
    // Arrow keys move between rows (rows built directly; gpui-component's List is not used).
    press(cx, h.main, "down");
    assert!(focused(cx, h.main, "history-row-2"), "Down from a row's button moves to the next row");
    press(cx, h.main, "down");
    assert!(focused(cx, h.main, "history-row-2"), "stays on the last row");
    press(cx, h.main, "up");
    assert!(focused(cx, h.main, "history-row-1"));
    press(cx, h.main, "home");
    assert!(focused(cx, h.main, "history-row-0"));
    press(cx, h.main, "end");
    assert!(focused(cx, h.main, "history-row-2"));
    press(cx, h.main, "home");
    // Enter on the focused row calls back (this entry has no account: the default registered one).
    press(cx, h.main, "enter");
    let calls = h.rig.engine.calls();
    assert!(calls.iter().any(|c| c.starts_with("makeCall:1:") && c.contains("200@pbx.example")), "{calls:?}");
    assert_eq!(tab(&h, cx), AppTab::Calls);
}

#[gpui_kit::test]
fn copy_delete_and_clear_with_confirmation(cx: &mut TestAppContext) {
    let h = launch_with(cx, history_rig(three_rows()));
    click(cx, h.main, "tab-history");
    click(cx, h.main, "history-1-copy");
    assert_eq!(cx.update(|cx| cx.read_from_clipboard().and_then(|i| i.text())).as_deref(), Some("600@pbx.example"));
    assert_eq!(label(cx, h.main, "history-notice"), "Number copied");
    // Delete one row.
    click(cx, h.main, "history-0-delete");
    assert!(h.rig.engine.db_calls().contains(&"deleteHistoryEntry:3".to_string()));
    assert!(label(cx, h.main, "history-row-0").starts_with("Outgoing, 600@pbx.example") && !exists(cx, h.main, "history-row-2"));
    // Clear needs a confirmation; Cancel and Escape do nothing.
    click(cx, h.main, "history-clear");
    assert_eq!(cx.update_window(h.main, |_, w, cx| { w.render_frame(cx); w.find("history-clear-confirmation").role() }).unwrap(), Some(Role::AlertDialog));
    assert!(!h.rig.engine.db_calls().contains(&"clearHistory".to_string()), "not cleared before confirming");
    click(cx, h.main, "history-clear-cancel");
    assert!(!exists(cx, h.main, "history-clear-confirmation"));
    click(cx, h.main, "history-clear");
    press(cx, h.main, "escape");
    assert!(!exists(cx, h.main, "history-clear-confirmation") && !h.rig.engine.db_calls().contains(&"clearHistory".to_string()));
    click(cx, h.main, "history-clear");
    click(cx, h.main, "history-clear-confirm");
    assert!(h.rig.engine.db_calls().contains(&"clearHistory".to_string()));
    assert_eq!(label(cx, h.main, "history-empty"), "No calls yet. Calls you make and receive are listed here.");
    assert!(disabled(cx, h.main, "history-clear"), "nothing to clear");
}

// ---- Languages ----

/// The language of a window is the thread's (here: this test's), element ids never change with it.
#[gpui_kit::test]
fn french_texts_render_and_element_ids_stay_stable(cx: &mut TestAppContext) {
    let french = dringg_app_core::i18n::language_for("fr").expect("French is registered");
    dringg_app_core::i18n::with_language(french, || {
        let h = registered_account(cx);
        send(&h, cx, call_ev(20, CallState::Incoming, CallDirection::Incoming, "\"Bob\" <sip:200@pbx.example>"));
        cx.update_window(h.main, |_, window, cx| {
            window.render_frame(cx);
            let b = window.find("incoming-banner");
            assert_eq!(b.label(), Some("Appel entrant de Bob"));
            assert_eq!(window.find("banner-answer").label(), Some("R\u{e9}pondre \u{e0} l\u{2019}appel de Bob"));
            assert_eq!(window.find("tab-dial").label(), Some("Clavier"));
            assert_eq!(window.find("tab-history").label(), Some("Historique"));
        })
        .unwrap();
        click(cx, h.main, "tab-history");
        assert_eq!(label(cx, h.main, "history-empty"), "Aucun appel pour le moment. Les appels que vous passez et recevez apparaissent ici.");
    });
}

#[gpui_kit::test]
fn history_empty_state(cx: &mut TestAppContext) {
    let h = launch_with(cx, history_rig(vec![]));
    click(cx, h.main, "tab-history");
    assert_eq!(label(cx, h.main, "history-empty"), "No calls yet. Calls you make and receive are listed here.");
}

#[gpui_kit::test]
fn history_says_calls_are_not_recorded_without_a_database(cx: &mut TestAppContext) {
    let rig = Rig::unstarted();
    rig.engine.set_persistence(PersistenceStatus::Disabled);
    rig.store.start();
    let h = launch_with(cx, rig);
    click(cx, h.main, "tab-history");
    assert_eq!(label(cx, h.main, "history-unavailable"), "Calls are not recorded. Call history is not recorded because no database is configured.");
    assert!(!exists(cx, h.main, "history-row-0") && !exists(cx, h.main, "history-empty"));
}

// ---- Blind transfer ----

fn xfer(state: TransferState, sip: i32, reason: &str) -> Event {
    Event::CallTransfer { account: AccountId(1), call: CallId(10), state, sip_status: sip, reason: reason.into() }
}

fn ended(call: i32, uri: &str) -> Event {
    Event::CallState { call: CallId(call), account: AccountId(1), state: CallState::Ended, direction: CallDirection::Outgoing, remote_uri: uri.into(), sip_status: 200, reason: "OK".into() }
}

fn role_of(cx: &mut TestAppContext, w: AnyWindowHandle, id: &'static str) -> Option<Role> {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.find(id).role()
    })
    .unwrap()
}

/// Opens the sheet from the card and types a destination.
fn open_sheet_and_type(h: &H, cx: &mut TestAppContext, dest: &str) {
    click(cx, h.main, "card-transfer");
    assert!(exists(cx, h.main, "transfer-sheet"));
    type_into(cx, h.main, "transfer-destination", dest);
}

#[gpui_kit::test]
fn transfer_is_offered_only_where_the_core_offers_it(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    type_into(cx, h.main, "dial-field", "600");
    click(cx, h.main, "call");
    send(&h, cx, call_ev(10, CallState::Dialing, CallDirection::Outgoing, "sip:600@pbx.example"));
    assert!(!exists(cx, h.main, "card-transfer"), "no Transfer while dialling");
    send(&h, cx, call_ev(10, CallState::Ringing, CallDirection::Outgoing, "sip:600@pbx.example"));
    assert!(!exists(cx, h.main, "card-transfer"), "no Transfer while ringing");
    send(&h, cx, call_ev(10, CallState::Connecting, CallDirection::Outgoing, "sip:600@pbx.example"));
    assert!(!exists(cx, h.main, "card-transfer"), "no Transfer while connecting");
    for e in [media(10, MediaState::Active, true), call_ev(10, CallState::Active, CallDirection::Outgoing, "sip:600@pbx.example")] {
        send(&h, cx, e);
    }
    assert_eq!(label(cx, h.main, "card-transfer"), "Transfer call with 600@pbx.example");
    assert!(!disabled(cx, h.main, "card-transfer"));
    send(&h, cx, ended(10, "sip:600@pbx.example"));
    assert!(!exists(cx, h.main, "card-transfer"), "no Transfer on an ended call");
}

#[gpui_kit::test]
fn transfer_sheet_validation_error_keeps_it_open_then_success_shows_progress_on_the_card(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    connected_call(&h, cx);
    click(cx, h.main, "card-transfer");
    assert_eq!(role_of(cx, h.main, "transfer-sheet"), Some(Role::Dialog));
    assert_eq!(label(cx, h.main, "transfer-sheet"), "Transfer call with 600@pbx.example");
    assert!(focused(cx, h.main, "transfer-destination"), "focus starts in the destination field");
    assert_eq!(label(cx, h.main, "transfer-destination"), "Transfer destination");
    assert!(disabled(cx, h.main, "transfer-confirm"));
    assert_eq!(label(cx, h.main, "transfer-disabled-reason"), "Enter a number or address.");
    // The same input rules as the dial field: pasted separators are removed.
    type_into(cx, h.main, "transfer-destination", "(60) 2");
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("transfer-destination").value(), Some("602"));
    })
    .unwrap();
    assert!(!disabled(cx, h.main, "transfer-confirm"));
    // The core refuses the destination: the error shows inline and the sheet stays open.
    h.rig.engine.fail_op("transfer", Some(EngineError::new(ErrorKind::InvalidArgument, "destination is not a valid SIP address")));
    click(cx, h.main, "transfer-confirm");
    assert!(label(cx, h.main, "transfer-error").contains("destination is not a valid SIP address"));
    assert_eq!(role_of(cx, h.main, "transfer-error"), Some(Role::Alert));
    assert!(exists(cx, h.main, "transfer-sheet"), "the sheet stays open on a validation error");
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("transfer:")));
    // Editing clears the error; the core accepts: the sheet closes and the card shows the progress.
    h.rig.engine.fail_op("transfer", None);
    type_into(cx, h.main, "transfer-destination", "2");
    assert!(!exists(cx, h.main, "transfer-error"));
    press(cx, h.main, "enter");
    assert!(h.rig.engine.calls().contains(&"transfer:10:6022".to_string()), "{:?}", h.rig.engine.calls());
    assert!(!exists(cx, h.main, "transfer-sheet"), "closed once the core accepted the request");
    assert!(exists(cx, h.main, "call-card"));
    send(&h, cx, xfer(TransferState::Requested, 0, ""));
    assert_eq!(label(cx, h.main, "transfer-status"), "Transfer requested\u{2026}");
    assert!(disabled(cx, h.main, "card-transfer"), "a second transfer is disabled while one is in progress");
    send(&h, cx, xfer(TransferState::Accepted, 202, "Accepted"));
    assert_eq!(label(cx, h.main, "transfer-status"), "Transfer accepted\u{2026}");
    send(&h, cx, xfer(TransferState::Progress, 180, "Ringing"));
    assert_eq!(label(cx, h.main, "transfer-status"), "Transferring: ringing\u{2026}");
    assert!(disabled(cx, h.main, "card-transfer"));
    assert!(!exists(cx, h.main, "transfer-dismiss"), "progress is not dismissible");
    send(&h, cx, xfer(TransferState::Succeeded, 200, "OK"));
    assert_eq!(label(cx, h.main, "transfer-status"), "Transferred");
    assert_eq!(role_of(cx, h.main, "transfer-status"), Some(Role::Status));
}

#[gpui_kit::test]
fn transfer_failure_is_dismissible_and_can_be_retried(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    connected_call(&h, cx);
    open_sheet_and_type(&h, cx, "602");
    click(cx, h.main, "transfer-confirm");
    send(&h, cx, xfer(TransferState::Requested, 0, ""));
    send(&h, cx, xfer(TransferState::Failed, 400, "Bad Request"));
    assert_eq!(label(cx, h.main, "transfer-status"), "Transfer failed (400 Bad Request)");
    assert_eq!(role_of(cx, h.main, "transfer-status"), Some(Role::Alert));
    assert_eq!(label(cx, h.main, "card-state"), "Connected", "the call stays active");
    assert!(!disabled(cx, h.main, "card-transfer"), "a failed transfer can be retried");
    click(cx, h.main, "transfer-dismiss");
    assert!(!exists(cx, h.main, "transfer-status"), "dismissed");
    // Retry.
    open_sheet_and_type(&h, cx, "603");
    click(cx, h.main, "transfer-confirm");
    assert_eq!(h.rig.engine.calls().iter().filter(|c| c.starts_with("transfer:")).count(), 2);
}

#[gpui_kit::test]
fn transfer_outcome_unknown_after_the_call_ended_is_never_shown_as_failed(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    connected_call(&h, cx);
    open_sheet_and_type(&h, cx, "602");
    click(cx, h.main, "transfer-confirm");
    send(&h, cx, xfer(TransferState::Requested, 0, ""));
    send(&h, cx, xfer(TransferState::Accepted, 202, "Accepted"));
    send(&h, cx, ended(10, "sip:600@pbx.example"));
    assert_eq!(label(cx, h.main, "transfer-status"), "Transfer outcome unknown");
    assert!(!label(cx, h.main, "transfer-status").to_lowercase().contains("fail"));
    assert!(label(cx, h.main, "transfer-detail").contains("may have completed it"));
    assert_eq!(role_of(cx, h.main, "transfer-status"), Some(Role::Status), "neutral, not an alert");
    // It stays until dismissed (no timer), then the ended card collapses.
    cx.executor().advance_clock(std::time::Duration::from_secs(10));
    cx.run_until_parked();
    assert!(exists(cx, h.main, "transfer-status"));
    click(cx, h.main, "transfer-dismiss");
    assert!(!exists(cx, h.main, "transfer-status"));
    cx.executor().advance_clock(std::time::Duration::from_secs(3));
    cx.run_until_parked();
    assert!(exists(cx, h.main, "calls-empty"));
}

#[gpui_kit::test]
fn transfer_sheet_cancel_escape_and_rows(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    connected_call(&h, cx);
    click(cx, h.main, "card-transfer");
    click(cx, h.main, "transfer-cancel");
    assert!(!exists(cx, h.main, "transfer-sheet"));
    click(cx, h.main, "card-transfer");
    press(cx, h.main, "escape");
    assert!(!exists(cx, h.main, "transfer-sheet"), "Escape closes the sheet");
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("transfer:")), "nothing sent");
    // A second call: the first one becomes a row with its own Transfer….
    click(cx, h.main, "tab-dial");
    type_into(cx, h.main, "dial-field", "601");
    click(cx, h.main, "call");
    for e in [call_ev(11, CallState::Active, CallDirection::Outgoing, "sip:601@pbx.example"), media(11, MediaState::Active, false), media(10, MediaState::LocalHold, true)] {
        send(&h, cx, e);
    }
    assert_eq!(label(cx, h.main, "row-0-transfer"), "Transfer call with 600@pbx.example");
    click(cx, h.main, "row-0-transfer");
    assert_eq!(label(cx, h.main, "transfer-sheet"), "Transfer call with 600@pbx.example");
    type_into(cx, h.main, "transfer-destination", "602");
    click(cx, h.main, "transfer-confirm");
    assert!(h.rig.engine.calls().contains(&"transfer:10:602".to_string()), "the row's call, not the focused one");
    assert!(!exists(cx, h.main, "transfer-sheet"));
    send(&h, cx, xfer(TransferState::Requested, 0, ""));
    assert_eq!(label(cx, h.main, "row-0-transfer-status"), "Transfer requested\u{2026}");
    assert!(disabled(cx, h.main, "row-0-transfer"));
    // The call ended while the sheet was open: Transfer is disabled with the reason.
}

#[gpui_kit::test]
fn transfer_sheet_disables_when_the_call_ends_meanwhile(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    connected_call(&h, cx);
    open_sheet_and_type(&h, cx, "602");
    assert!(!disabled(cx, h.main, "transfer-confirm"));
    send(&h, cx, ended(10, "sip:600@pbx.example"));
    assert!(disabled(cx, h.main, "transfer-confirm"));
    assert_eq!(label(cx, h.main, "transfer-disabled-reason"), "The call is no longer active.");
    click(cx, h.main, "transfer-cancel");
    assert!(!exists(cx, h.main, "transfer-sheet"));
}

// ---- Audio notice ----

#[gpui_kit::test]
fn audio_notice_shows_exactly_while_a_call_is_live(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    send(&h, cx, Event::AudioState { state: AudioState::Opening, reason: String::new() });
    assert!(!exists(cx, h.main, "audio-notice"), "no call: no notice");
    connected_call(&h, cx);
    assert_eq!(label(cx, h.main, "audio-notice"), "Connecting audio\u{2026}");
    assert_eq!(role_of(cx, h.main, "audio-notice"), Some(Role::Status));
    send(&h, cx, Event::AudioState { state: AudioState::WaitingForSession, reason: String::new() });
    assert_eq!(label(cx, h.main, "audio-notice"), "Connecting audio\u{2026}");
    send(&h, cx, Event::AudioState { state: AudioState::Failed, reason: "no input device\u{202E}".into() });
    assert_eq!(label(cx, h.main, "audio-notice"), "Audio could not be started: no input device");
    assert!(label(cx, h.main, "audio-notice-detail").contains("The call continues"));
    // Still shown when the live call is only a row (not the card).
    send(&h, cx, media(10, MediaState::LocalHold, true));
    assert!(exists(cx, h.main, "call-row-0"));
    assert!(exists(cx, h.main, "audio-notice"), "shown on the Calls tab for any live call");
    send(&h, cx, Event::AudioState { state: AudioState::Open, reason: String::new() });
    assert!(!exists(cx, h.main, "audio-notice"));
    send(&h, cx, Event::AudioState { state: AudioState::Failed, reason: "late".into() });
    assert!(exists(cx, h.main, "audio-notice"));
    send(&h, cx, ended(10, "sip:600@pbx.example"));
    assert!(!exists(cx, h.main, "audio-notice"), "the call is over: a stale failure is not shown");
}

// ---- OS integration (GPUI-006d) with fake backends: no tray icon, notification, registry or file of this machine ----

use dringg_app_core::presentation::menu_bar::TrayState;
use dringg_app_platform::autostart::{AutostartState, FakeAutostart};
use dringg_app_platform::notify::NotifierOp;
use dringg_app_platform::tray::{TrayCommand, TrayView};
use dringg_app_platform::url_handler::{FakeRegistrar, HandlerStatus};
use dringg_app_ui::os::{self, NotifierKind, OsBackends, OsEvent, TrayKind};
use std::cell::RefCell;
use std::rc::Rc;
use std::sync::Mutex;

struct FakeOs {
    ops: Arc<Mutex<Vec<NotifierOp>>>,
    tray: Rc<RefCell<Vec<TrayView>>>,
    autostart: Arc<FakeAutostart>,
    handler: Arc<FakeRegistrar>,
}

fn install_fake_os(cx: &mut TestAppContext, with_tray: bool, instance: Option<dringg_app_platform::instance::InstanceServer>) -> FakeOs {
    let f = FakeOs {
        ops: Arc::default(),
        tray: Rc::default(),
        autostart: Arc::new(FakeAutostart::new(AutostartState::Disabled)),
        handler: Arc::new(FakeRegistrar::new(HandlerStatus::NotRegistered)),
    };
    let backends = OsBackends {
        autostart: Some(f.autostart.clone()),
        handler: Some(f.handler.clone()),
        notifier: NotifierKind::Recorder(f.ops.clone()),
        tray: if with_tray { TrayKind::Fake(f.tray.clone()) } else { TrayKind::None },
        instance,
        ..OsBackends::none()
    };
    cx.update(|cx| {
        os::install(backends, cx);
        os::set_foreground(false, cx);
    });
    cx.run_until_parked();
    f
}

/// Waits for work done on real threads (notification worker, instance listener) to reach the UI.
fn settle(cx: &mut TestAppContext, done: impl Fn(&mut TestAppContext) -> bool) {
    for _ in 0..200 {
        cx.run_until_parked();
        if done(cx) {
            return;
        }
        std::thread::sleep(std::time::Duration::from_millis(10));
    }
    panic!("condition not reached");
}

fn dial_value(cx: &mut TestAppContext, w: AnyWindowHandle) -> String {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.find("dial-field").value().map(str::to_owned).unwrap_or_default()
    })
    .unwrap()
}

#[gpui_kit::test]
fn call_link_prefills_the_dial_field_and_never_dials(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    install_fake_os(cx, true, None);
    click(cx, h.main, "tab-history");
    cx.update(|cx| os::open_call_links(&["--trace".into(), "tel:+1 (555) 0100".into()], cx));
    cx.run_until_parked();
    assert_eq!(tab(&h, cx), AppTab::Dial);
    assert_eq!(dial_value(cx, h.main), "+15550100");
    // Hostile links change nothing.
    cx.update(|cx| os::open_call_links(&["sip:alice@example.com\r\nVia: x".into(), "tel:1-800-FLOWERS".into(), "sip:a%0d%0a@b".into()], cx));
    cx.run_until_parked();
    assert_eq!(dial_value(cx, h.main), "+15550100");
    cx.update(|cx| os::open_call_links(&["sip:bob@pbx.example?Subject=x".into()], cx));
    cx.run_until_parked();
    assert_eq!(dial_value(cx, h.main), "sip:bob@pbx.example");
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("makeCall")), "a link never dials");
    click(cx, h.main, "call");
    assert!(h.rig.engine.calls().contains(&"makeCall:1:sip:bob@pbx.example".to_string()), "the user's Call does");
}

#[cfg(unix)]
#[gpui_kit::test]
fn a_forwarded_second_launch_reaches_the_dial_field(cx: &mut TestAppContext) {
    use dringg_app_platform::instance::{acquire, Acquired, Endpoint, Forwarded};
    let dir = std::env::temp_dir().join(format!("dringg-ui-inst-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    let ep = Endpoint { address: dir.join("i.sock"), mutex_name: String::new() };
    let Acquired::Primary(server) = acquire(&ep, &Forwarded::default()) else { panic!("primary") };
    // The listener thread wakes the UI task from outside the test scheduler.
    cx.executor().allow_parking();
    let h = registered_account(cx);
    install_fake_os(cx, true, Some(server));
    assert!(matches!(acquire(&ep, &Forwarded { links: vec!["tel:600".into()] }), Acquired::Forwarded));
    settle(cx, |cx| dial_value(cx, h.main) == "600");
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("makeCall")));
    let _ = std::fs::remove_dir_all(&dir);
}

#[gpui_kit::test]
fn general_pane_rows_have_real_behaviour(cx: &mut TestAppContext) {
    let h = launch(cx);
    let f = install_fake_os(cx, true, None);
    click(cx, h.main, "open-settings");
    let s = settings_window(cx).unwrap();
    click(cx, s, "pane-general");
    for id in ["tray-show", "tray-keep-running", "autostart", "call-links-register", "call-links-status"] {
        assert!(exists(cx, s, id), "{id}");
    }
    assert_eq!(label(cx, s, "call-links-status"), "Dringg Phone does not open call links yet.");
    click(cx, s, "autostart");
    assert_eq!(*f.autostart.writes.lock().unwrap(), [true]);
    click(cx, s, "call-links-register");
    assert_eq!(*f.handler.registrations.lock().unwrap(), 1);
    assert_eq!(label(cx, s, "call-links-status"), "sip:, sips: and tel: links open in Dringg Phone.");
    settle(cx, |cx| exists(cx, s, "notifications-status") || { click(cx, s, "pane-general"); false });
    // Hiding the tray icon: closing then quits, and the keep-running switch is disabled.
    click(cx, s, "tray-show");
    assert!(exists(cx, s, "tray-note"));
    assert!(!cx.update(|cx| os::keeps_running_after_close(cx)));
    assert!(!cx.update(|cx| cx.global::<DringgApp>().prefs.show_tray_item()), "stored");
}

#[gpui_kit::test]
fn without_os_integration_general_shows_no_os_rows(cx: &mut TestAppContext) {
    let h = launch(cx);
    click(cx, h.main, "open-settings");
    let s = settings_window(cx).unwrap();
    click(cx, s, "pane-general");
    for id in ["tray-show", "autostart", "call-links-register", "notifications-status"] {
        assert!(!exists(cx, s, id), "{id}: headless tests have no OsIntegration");
    }
}

#[gpui_kit::test]
fn closing_the_window_keeps_running_in_the_tray_and_the_tray_reopens_it(cx: &mut TestAppContext) {
    let h = launch(cx);
    let f = install_fake_os(cx, true, None);
    assert_eq!(f.tray.borrow().last().map(|v| v.state), Some(TrayState::NoAccounts));
    cx.update_window(h.main, |_, window, _| window.remove_window()).unwrap();
    cx.run_until_parked();
    assert!(!cx.update(|cx| cx.global::<DringgApp>().quitting), "still running");
    assert!(cx.update(|cx| cx.global::<DringgApp>().main_window.is_none()), "closed, not hidden");
    cx.update(|cx| os::handle(OsEvent::Tray(TrayCommand::ShowWindow), cx));
    cx.run_until_parked();
    assert!(cx.update(|cx| cx.global::<DringgApp>().main_window.is_some()), "reopened");
}

#[gpui_kit::test]
fn without_a_tray_closing_the_window_quits(cx: &mut TestAppContext) {
    let h = launch(cx);
    install_fake_os(cx, false, None);
    cx.update_window(h.main, |_, window, _| window.remove_window()).unwrap();
    cx.run_until_parked();
    assert!(cx.update(|cx| cx.global::<DringgApp>().quitting));
}

#[gpui_kit::test]
fn tray_follows_the_state_hangs_up_and_quit_asks_while_a_call_is_live(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    let f = install_fake_os(cx, true, None);
    connected_call(&h, cx);
    let v = f.tray.borrow().last().cloned().unwrap();
    assert_eq!(v.state, TrayState::InCall);
    assert!(v.entries.iter().any(|e| matches!(e, dringg_app_platform::tray::TrayEntry::Item { id: Some(id), .. } if id == "call:10:end")));
    cx.update(|cx| os::handle(OsEvent::Tray(TrayCommand::Quit), cx));
    cx.run_until_parked();
    assert!(exists(cx, h.main, "quit-confirmation"));
    assert_eq!(role_of(cx, h.main, "quit-confirmation"), Some(Role::AlertDialog));
    assert!(label(cx, h.main, "quit-confirmation").contains("1 call will be ended"));
    assert!(!cx.update(|cx| cx.global::<DringgApp>().quitting));
    click(cx, h.main, "quit-cancel");
    assert!(!exists(cx, h.main, "quit-confirmation"));
    cx.update(|cx| os::handle(OsEvent::Tray(TrayCommand::EndCall(CallId(10))), cx));
    cx.run_until_parked();
    assert!(h.rig.engine.calls().contains(&"hangUp:10".to_string()), "{:?}", h.rig.engine.calls());
}

#[gpui_kit::test]
fn incoming_call_notification_is_posted_routed_and_removed(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    let f = install_fake_os(cx, true, None);
    send(&h, cx, call_ev(20, CallState::Incoming, CallDirection::Incoming, "\"B\u{202E}ob\" <sip:200@pbx.example>"));
    let ops = f.ops.clone();
    settle(cx, |_| ops.lock().unwrap().iter().any(|o| matches!(o, NotifierOp::Post(c) if c.identifier == "incoming.20")));
    let posted = f.ops.lock().unwrap().iter().find_map(|o| if let NotifierOp::Post(c) = o { Some(c.clone()) } else { None }).unwrap();
    assert_eq!(posted.title, "Bob", "sanitised by the core");
    // The user presses Answer on the notification.
    cx.update(|cx| os::handle(OsEvent::Notification(dringg_app_core::platform::NotificationAction::Answer(CallId(20))), cx));
    cx.run_until_parked();
    assert!(h.rig.engine.calls().contains(&"answer:20".to_string()));
    send(&h, cx, call_ev(20, CallState::Active, CallDirection::Incoming, "sip:200@pbx.example"));
    let ops = f.ops.clone();
    settle(cx, |_| ops.lock().unwrap().iter().any(|o| *o == NotifierOp::Remove(vec!["incoming.20".into()])));
}

#[gpui_kit::test]
fn incoming_call_is_not_posted_while_the_main_window_is_focused(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    let f = install_fake_os(cx, true, None);
    cx.update(|cx| os::set_foreground(true, cx));
    send(&h, cx, call_ev(21, CallState::Incoming, CallDirection::Incoming, "sip:201@pbx.example"));
    // The worker has handled the change once the missed-call post of a later cancel arrives.
    send(&h, cx, Event::CallState { call: CallId(21), account: AccountId(1), state: CallState::Ended, direction: CallDirection::Incoming, remote_uri: "sip:201@pbx.example".into(), sip_status: 487, reason: String::new() });
    let ops = f.ops.clone();
    settle(cx, |_| ops.lock().unwrap().iter().any(|o| matches!(o, NotifierOp::Post(c) if c.identifier == "missed.21")));
    assert!(!f.ops.lock().unwrap().iter().any(|o| matches!(o, NotifierOp::Post(c) if c.identifier == "incoming.21")), "the banner shows it");
}
