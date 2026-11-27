//! Headless GPUI tests of the real views (`#[gpui_kit::test]`, GPUI Kit test-support): real layout, hit-tested clicks
//! on the real buttons, typing into the real inputs, key presses, AccessKit role/name/value/focus assertions. The engine
//! is the core crate's `FakeEngine` behind `EngineClient`; secrets and preferences are the in-memory fakes. No window
//! on screen, no network, no core.

use dringg_app_core::design::{color, ColorScheme};
use dringg_app_core::contacts::{Contact, ContactsRepository, MemoryContactsRepository};
use dringg_app_core::domain::*;
use dringg_app_core::intents::testkit::Rig;
use dringg_app_core::platform::{Preferences, SecretStore, SequentialIds};
use dringg_app_core::presentation::settings::{AppTab, SettingsPane};
use dringg_app_ui::app::{self, AppServices, DringgApp};
use dringg_app_ui::main_window::MainWindow;
use dringg_app_ui::widgets::Probes;
use gpui_kit::component::ActiveTheme;
use gpui_kit::test::{TestQueryExt, TestWindowExt};
use gpui_kit::{AnyWindowHandle, AppContext, Entity, Role, TestAppContext};
use std::sync::Arc;

struct H {
    rig: Rig,
    main: AnyWindowHandle,
    view: Entity<MainWindow>,
}

fn launch_with(cx: &mut TestAppContext, rig: Rig) -> H {
    launch_with_contacts(cx, rig, Arc::new(MemoryContactsRepository::default()))
}

fn launch_with_contacts(cx: &mut TestAppContext, rig: Rig, contacts: Arc<dyn ContactsRepository>) -> H {
    let store = rig.store.clone();
    let prefs: Arc<dyn Preferences> = rig.prefs.clone();
    let (main, view) = cx.update(|cx| {
        gpui_kit::init(cx);
        cx.set_global(Probes::default());
        app::init(AppServices { store, raw_prefs: prefs, identity: rig.store.identity().clone(), ids: Arc::new(SequentialIds::default()), contacts }, cx);
        app::open_main_window(cx).expect("main window")
    });
    cx.run_until_parked();
    H { rig, main, view }
}

fn launch(cx: &mut TestAppContext) -> H {
    launch_with(cx, Rig::new())
}

#[gpui_kit::test]
fn audio_dropdowns_wrap_full_names_and_support_keyboard_selection(cx: &mut TestAppContext) {
    let microphone = "Microphone with a complete Windows endpoint name and several long identifying details (USB Conference Audio Device)";
    let speaker = format!("Speaker_{}_End", "x".repeat(140));
    let rig = Rig::new();
    rig.engine.set_devices(vec![
        AudioDevice { id: 0, name: microphone.into(), driver: "WMME".into(), input_channels: 1, output_channels: 0, is_default_input: true, is_default_output: false },
        AudioDevice { id: 1, name: speaker.clone(), driver: "WMME".into(), input_channels: 0, output_channels: 2, is_default_input: false, is_default_output: true },
    ]);
    let h = launch_with(cx, rig);
    click(cx, h.main, "open-settings");
    let settings = settings_window(cx).unwrap();
    cx.simulate_window_resize(settings, gpui_kit::size(gpui_kit::px(380.), gpui_kit::px(700.)));
    click(cx, settings, "pane-audio");
    cx.update_window(settings, |_, window, cx| {
        window.render_frame(cx);
        let input = window.find("microphone");
        assert_eq!(input.role(), Some(Role::ComboBox));
        assert_eq!(input.expanded(), Some(false));
        assert_eq!(input.value(), Some(format!("System default ({microphone})").as_str()));
        assert!(window.find("mic-selected-name").bounds().size.height > gpui_kit::px(30.));
        assert!(window.find("speaker-selected-name").bounds().size.height > gpui_kit::px(30.), "unspaced names must wrap too");
        assert!(window.find("speaker-selected-name").bounds().right() <= gpui_kit::px(380.));
    }).unwrap();
    click(cx, settings, "mic-trigger");
    click(cx, settings, "mic-trigger");
    assert!(!exists(cx, settings, "mic-options"), "clicking the trigger again closes its menu");
    click(cx, settings, "mic-trigger");
    assert_eq!(label(cx, settings, "mic-1"), microphone);
    cx.update_window(settings, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("mic-options").role(), Some(Role::ListBox));
        assert_eq!(window.find("mic-1").role(), Some(Role::ListBoxOption));
        assert!(window.find("mic-1").bounds().size.height > gpui_kit::px(40.));
    }).unwrap();
    click(cx, settings, "mic-1");
    assert!(h.rig.engine.db_calls().contains(&"setAudioDevices:0:default".into()));
    assert_eq!(label(cx, settings, "mic-selected-name"), microphone);
    press(cx, settings, "space");
    assert!(exists(cx, settings, "mic-options"));
    press(cx, settings, "up");
    press(cx, settings, "escape");
    assert_eq!(label(cx, settings, "mic-selected-name"), microphone, "Escape does not commit the highlighted option");
    press(cx, settings, "space");
    press(cx, settings, "up");
    press(cx, settings, "enter");
    assert!(h.rig.engine.db_calls().contains(&"setAudioDevices:default:default".into()));
    assert!(!exists(cx, settings, "mic-options"));
    assert_eq!(label(cx, settings, "mic-selected-name"), format!("System default ({microphone})"));
    click(cx, settings, "speaker-trigger");
    assert_eq!(label(cx, settings, "speaker-1"), speaker);
    cx.update_window(settings, |_, window, cx| {
        window.render_frame(cx);
        let option = window.find("speaker-1").bounds();
        assert!(option.size.height > gpui_kit::px(40.), "unspaced option names must wrap too");
        assert!(option.right() <= gpui_kit::px(380.), "full names stay within the popup width");
    }).unwrap();
    click(cx, settings, "speaker-1");
    assert!(h.rig.engine.db_calls().contains(&"setAudioDevices:default:1".into()));
    assert_eq!(label(cx, settings, "speaker-selected-name"), speaker);
}

#[gpui_kit::test]
fn audio_dropdown_keeps_saved_missing_device_and_refreshes_an_open_menu(cx: &mut TestAppContext) {
    let device = AudioDevice { id: 4, name: "USB microphone with its complete endpoint name".into(), driver: "WMME".into(), input_channels: 1, output_channels: 0, is_default_input: true, is_default_output: false };
    let rig = Rig::new();
    rig.engine.set_devices(vec![device.clone()]);
    let h = launch_with(cx, rig);
    click(cx, h.main, "open-settings");
    let settings = settings_window(cx).unwrap();
    click(cx, settings, "pane-audio");
    click(cx, settings, "mic-trigger");
    click(cx, settings, "mic-1");
    click(cx, settings, "mic-trigger");
    h.rig.engine.set_devices(vec![]);
    send(&h, cx, Event::AudioDevicesChanged);
    assert!(exists(cx, settings, "mic-options"), "refresh keeps the dropdown open");
    let missing = label(cx, settings, "mic-1");
    assert!(missing.contains(&device.name));
    assert!(missing.contains("not connected"));
    assert_eq!(label(cx, settings, "mic-selected-name"), missing);
    press(cx, settings, "escape");
    h.rig.engine.set_devices(vec![AudioDevice { id: 9, ..device.clone() }]);
    send(&h, cx, Event::AudioDevicesChanged);
    assert_eq!(label(cx, settings, "mic-selected-name"), device.name);
    assert!(h.rig.engine.db_calls().contains(&"setAudioDevices:9:default".into()), "saved key resolves after indices change");
    click(cx, settings, "mic-trigger");
    click(cx, settings, "mic-0");
    assert!(h.rig.prefs.get_string(&h.rig.store.identity().pref_key("audioInput")).is_none());
}

fn label(cx: &mut TestAppContext, w: AnyWindowHandle, id: &str) -> String {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.find(gpui_kit::ElementId::Name(id.to_owned().into())).label().map(str::to_owned).unwrap_or_default()
    })
    .unwrap()
}

fn exists(cx: &mut TestAppContext, w: AnyWindowHandle, id: &str) -> bool {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.try_find(gpui_kit::ElementId::Name(id.to_owned().into())).is_some()
    })
    .unwrap()
}

fn click(cx: &mut TestAppContext, w: AnyWindowHandle, id: &str) {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.click(gpui_kit::ElementId::Name(id.to_owned().into()), cx)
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

#[gpui_kit::test]
fn main_master_notice_is_compact_and_hides_stale_actions(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    let id = h.rig.store.state().profiles[0].id();
    let model = cx.update(|cx| cx.global::<DringgApp>().model.clone());
    cx.update(|cx| model.update(cx, |m, cx| {
        m.realtime = dringg_app_realtime::View {
            connected: true, installation_id: Some("here".into()),
            links: vec![dringg_app_realtime::Link { id: "office".into(), client_account_id: id.to_string(), label: "Office".into(), mode: "gateway".into() }],
            observation: Some(dringg_app_realtime::Observation { revision: 1, lease_seconds: 15, devices: vec![], accounts: vec![dringg_app_realtime::Account { account_id: "office".into(), label: "Office".into(), master: Some(dringg_app_realtime::Master { installation_id: "other".into(), name: "Studio computer".into(), kind: "desktop".into() }) }] }),
            ..Default::default()
        };
        cx.notify();
    }));
    cx.run_until_parked();
    assert_eq!(label(cx, h.main, "master-device-status"), "Calls ring on Studio computer");
    assert!(exists(cx, h.main, "receive-calls-here"));
    assert_eq!(label(cx, h.main, "receive-calls-here"), "Receive calls here");
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        assert!(window.find("master-notice").bounds().size.height <= gpui_kit::px(32.));
        assert!(window.find("receive-calls-here").bounds().size.height >= gpui_kit::px(28.));
    }).unwrap();
    click(cx, h.main, "automatic-master");
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        let item = window.find_by_label("Automatic selection");
        assert_eq!(item.role(), Some(Role::MenuItem));
    }).unwrap();
    press(cx, h.main, "escape");
    cx.update(|cx| model.update(cx, |m, cx| { m.realtime.connected = false; m.realtime.observation = None; cx.notify(); }));
    cx.run_until_parked();
    assert_eq!(label(cx, h.main, "master-device-status"), "Real time disconnected · master unknown");
    assert!(!exists(cx, h.main, "receive-calls-here"));
    assert!(!exists(cx, h.main, "automatic-master"));
}

#[gpui_kit::test]
fn compact_master_notice_preserves_long_names_and_automatic_reset_at_narrow_widths(cx: &mut TestAppContext) {
    dringg_app_core::i18n::with_language(dringg_app_core::i18n::language_for("fr").unwrap(), || {
        let h = registered_account(cx);
        let id = h.rig.store.state().profiles[0].id();
        let model = cx.update(|cx| cx.global::<DringgApp>().model.clone());
        let name = format!("Ordinateur du bureau principal — {}", "A".repeat(36));
        cx.update(|cx| model.update(cx, |m, cx| {
            m.realtime = dringg_app_realtime::View {
                connected: true, installation_id: Some("here".into()),
                links: vec![dringg_app_realtime::Link { id: "office".into(), client_account_id: id.to_string(), label: "Office".into(), mode: "gateway".into() }],
                observation: Some(dringg_app_realtime::Observation { revision: 1, lease_seconds: 3, devices: vec![], accounts: vec![dringg_app_realtime::Account { account_id: "office".into(), label: "Office".into(), master: Some(dringg_app_realtime::Master { installation_id: "other".into(), name: name.clone(), kind: "desktop".into() }) }] }),
                ..Default::default()
            };
            cx.notify();
        }));
        for width in [320., 344.] {
            cx.simulate_window_resize(h.main, gpui_kit::size(gpui_kit::px(width), gpui_kit::px(680.)));
            cx.run_until_parked();
            cx.update_window(h.main, |_, window, cx| {
                window.render_frame(cx);
                assert_eq!(window.find("master-device-status").label(), Some(format!("Les appels sonnent sur {name}").as_str()));
                assert_eq!(window.find("receive-calls-here").label(), Some("Recevoir les appels ici"));
                assert_eq!(window.find("automatic-master").label(), Some("Options de réception des appels"));
                assert!(window.find("master-notice").bounds().size.height <= gpui_kit::px(32.));
                for target in ["master-notice", "master-device-status", "receive-calls-here", "automatic-master"] {
                    let bounds = window.find(target).bounds();
                    assert!(bounds.origin.x >= gpui_kit::px(0.) && bounds.right() <= gpui_kit::px(width), "{target} must fit at {width}px");
                }
                assert!(window.find("master-device-status").bounds().size.width > gpui_kit::px(40.));
                assert!(window.find("automatic-master").bounds().size.width >= gpui_kit::px(28.));
            }).unwrap();
        }
        cx.update(|cx| model.update(cx, |m, cx| {
            m.realtime.observation.as_mut().unwrap().accounts[0].master.as_mut().unwrap().installation_id = "here".into(); cx.notify();
        }));
        cx.run_until_parked();
        assert_eq!(label(cx, h.main, "master-device-status"), "Les appels sonnent ici");
        assert!(!exists(cx, h.main, "receive-calls-here"));
        assert!(exists(cx, h.main, "automatic-master"));
        send(&h, cx, reg(1, RegistrationState::Unregistered, 200, "Off"));
        assert!(exists(cx, h.main, "automatic-master"), "automatic reset remains available without local registration");
        cx.update(|cx| model.update(cx, |m, cx| {
            m.realtime.selection = Some(dringg_app_realtime::Selection { local_account_id: id.to_string(), pending: true, error: None, mode: dringg_app_realtime::SelectionMode::Automatic }); cx.notify();
        }));
        cx.run_until_parked();
        assert!(label(cx, h.main, "master-device-status").contains("Changement en cours…"));
        assert!(!exists(cx, h.main, "receive-calls-here"));
        assert!(!exists(cx, h.main, "automatic-master"));
        cx.update(|cx| model.update(cx, |m, cx| {
            m.realtime.selection = None;
            m.realtime.observation.as_mut().unwrap().accounts.clear(); cx.notify();
        }));
        cx.run_until_parked();
        assert_eq!(label(cx, h.main, "master-device-status"), "Temps réel déconnecté · appareil maître inconnu", "an omitted account is unknown, not an observed absent master");
        assert!(!exists(cx, h.main, "automatic-master"));
    });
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
    click(cx, h.main, "tab-calls");
    assert!(!exists(cx, h.main, "call-row-0"), "the banner already contains this incoming call");
    assert!(!exists(cx, h.main, "calls-empty"), "a ringing call is not an empty call list");
    click(cx, h.main, "banner-answer");
    assert!(h.rig.engine.calls().contains(&"answer:20".to_string()));
}

#[gpui_kit::test]
fn incoming_banner_is_the_only_control_for_its_call_and_next_caller_stays_actionable(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    connected_call(&h, cx);
    send(&h, cx, call_ev(20, CallState::Incoming, CallDirection::Incoming, "\"Bob\" <sip:200@pbx.example>"));
    assert_eq!(label(cx, h.main, "incoming-banner"), "Incoming call from Bob");
    assert_eq!(label(cx, h.main, "card-state"), "Connected");
    assert_eq!(label(cx, h.main, "tab-calls"), "Calls (2)");
    assert!(!exists(cx, h.main, "call-row-0") && !exists(cx, h.main, "call-row-1"), "the ringing caller is already in the banner");

    send(&h, cx, call_ev(21, CallState::Incoming, CallDirection::Incoming, "\"Alice\" <sip:201@pbx.example>"));
    assert_eq!(label(cx, h.main, "incoming-banner"), "Incoming call from Bob");
    assert_eq!(label(cx, h.main, "row-1-answer"), "Answer call from Alice");
    assert_eq!(label(cx, h.main, "row-1-decline"), "Decline call from Alice");
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        window.scroll("call-card", gpui_kit::ScrollDelta::Pixels(gpui_kit::point(gpui_kit::px(0.), gpui_kit::px(-600.))), cx);
    }).unwrap();
    cx.run_until_parked();
    click(cx, h.main, "row-1-answer");
    assert!(h.rig.engine.calls().contains(&"answer:21".to_string()));

    send(&h, cx, call_ev(20, CallState::Ended, CallDirection::Incoming, "\"Bob\" <sip:200@pbx.example>"));
    assert_eq!(label(cx, h.main, "incoming-banner"), "Incoming call from Alice");
    assert!(!exists(cx, h.main, "row-1-answer"), "the next ringing caller now lives only in the banner");
    assert!(exists(cx, h.main, "card-mute"), "the connected call remains controllable");
}

#[gpui_kit::test]
fn french_call_waiting_controls_fit_the_minimum_width(cx: &mut TestAppContext) {
    let french = dringg_app_core::i18n::language_for("fr").unwrap();
    dringg_app_core::i18n::with_language(french, || {
        let h = registered_account(cx);
        connected_call(&h, cx);
        send(&h, cx, call_ev(10, CallState::Active, CallDirection::Outgoing, "\"Service commercial et assistance technique\" <sip:2024@centrex.weaccess.pro>"));
        send(&h, cx, call_ev(20, CallState::Incoming, CallDirection::Incoming, "\"Eugène Ball et service comptabilité\" <sip:2024-visionic@217.169.242.153>"));
        cx.simulate_window_resize(h.main, gpui_kit::size(gpui_kit::px(320.), gpui_kit::px(680.)));
        cx.run_until_parked();
        cx.update_window(h.main, |_, window, cx| {
            window.render_frame(cx);
            for id in ["incoming-banner", "banner-answer", "banner-decline", "call-card", "card-mute", "card-hold", "card-transfer", "card-keypad", "hang-up"] {
                let bounds = window.find(id).bounds();
                assert!(bounds.origin.x >= gpui_kit::px(0.), "{id} extends past the left edge");
                assert!(bounds.right() <= gpui_kit::px(320.), "{id} extends past the right edge");
            }
            for id in ["banner-answer", "banner-decline", "card-mute", "card-hold", "card-transfer", "card-keypad", "hang-up"] {
                assert!(window.find(id).bounds().size.height >= gpui_kit::px(36.), "{id} needs a comfortable click target");
            }
            let mute = window.find("card-mute").bounds();
            let hold = window.find("card-hold").bounds();
            let transfer = window.find("card-transfer").bounds();
            let keypad = window.find("card-keypad").bounds();
            let hang_up = window.find("hang-up").bounds();
            assert_eq!(mute.origin.y, hold.origin.y);
            assert!(mute.right() <= hold.origin.x, "the first control pair must not overlap");
            assert_eq!(transfer.origin.y, keypad.origin.y);
            assert!(transfer.right() <= keypad.origin.x, "the second control pair must not overlap");
            assert!(transfer.origin.y >= mute.bottom());
            assert!(hang_up.origin.y >= transfer.bottom(), "hang up has a separate row");
            assert!(hang_up.size.width > mute.size.width, "hang up spans the control area");
            assert!(hang_up.bottom() <= window.find("main-nav").bounds().origin.y, "the primary call action stays visible at the screenshot height");
        }).unwrap();
    });
}

#[gpui_kit::test]
fn dtmf_mode_sends_tones_or_dials(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    connected_call(&h, cx);
    click(cx, h.main, "card-keypad");
    assert_eq!(tab(&h, cx), AppTab::Calls, "the keypad stays in the call surface");
    click(cx, h.main, "call-tone-5");
    assert!(h.rig.engine.calls().contains(&"dtmf:10:5".to_string()));
    click(cx, h.main, "tab-dial");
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
    assert_eq!(h.rig.engine.calls().iter().filter(|c| c.starts_with("dtmf")).count(), 3);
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
            assert_eq!(t.button_success, tok(color::STATE_OK));
            assert_eq!(t.button_secondary, tok(color::SURFACE_SUNKEN));
            assert_eq!(t.button_success_foreground, tok(color::ON_ACCENT));
            assert_eq!(t.button_danger, tok(color::DESTRUCTIVE));
            assert_eq!(t.button_danger_foreground, tok(color::ON_DESTRUCTIVE));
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
        // Tab order: field, backspace, the 12 keys in pad order, Call, Dial, Calls, History, Contacts, Settings. (A disabled Call is
        // skipped, so enter a number first.)
        window.click("dial-field", cx);
        let mut order = vec!["dial-field"];
        for _ in 0..19 {
            window.press("tab", cx);
            for id in ["dial-backspace", "key-1", "key-2", "key-3", "key-4", "key-5", "key-6", "key-7", "key-8", "key-9", "key-star", "key-0", "key-pound", "call", "tab-dial", "tab-calls", "tab-history", "tab-contacts", "open-settings"] {
                if window.find(id).focused() == Some(true) {
                    order.push(id);
                }
            }
        }
        assert_eq!(
            order,
            vec!["dial-field", "dial-backspace", "key-1", "key-2", "key-3", "key-4", "key-5", "key-6", "key-7", "key-8", "key-9", "key-star", "key-0", "key-pound", "call", "tab-dial", "tab-calls", "tab-history", "tab-contacts", "open-settings"]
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
    cx.update_window(h.main, |_, window, cx| window.press("secondary-4", cx)).unwrap();
    cx.run_until_parked();
    assert_eq!(tab(&h, cx), AppTab::Contacts, "Mod+4");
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

fn disabled(cx: &mut TestAppContext, w: AnyWindowHandle, id: &str) -> bool {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.find(gpui_kit::ElementId::Name(id.to_owned().into())).disabled().unwrap_or(false)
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

// ---- Contacts ----

fn contact_rows(h: &H, cx: &mut TestAppContext) -> Vec<Contact> {
    cx.update(|cx| h.view.read(cx).contacts.read(cx).snap.rows.clone())
}

fn add_contact_via_ui(h: &H, cx: &mut TestAppContext, name: &str, address: &str) -> Contact {
    click(cx, h.main, "contacts-add");
    type_into(cx, h.main, "contact-name", name);
    type_into(cx, h.main, "contact-address", address);
    click(cx, h.main, "contact-save");
    assert!(!exists(cx, h.main, "contact-form"), "successful save closes the form");
    contact_rows(h, cx).into_iter().find(|c| c.name == name).expect("saved contact")
}

fn replace_contact_field(cx: &mut TestAppContext, w: AnyWindowHandle, id: &'static str, text: &str) {
    cx.update_window(w, |_, window, cx| {
        window.render_frame(cx);
        window.click(id, cx);
        window.press("secondary-a", cx);
        if text.is_empty() {
            window.press("backspace", cx);
        } else {
            window.input(text, cx);
        }
    }).unwrap();
    cx.run_until_parked();
}

#[gpui_kit::test]
fn contacts_create_edit_search_and_confirm_delete_without_account(cx: &mut TestAppContext) {
    let repo = Arc::new(MemoryContactsRepository::default());
    let h = launch_with_contacts(cx, Rig::new(), repo.clone());
    click(cx, h.main, "tab-contacts");
    assert_eq!(role_of(cx, h.main, "tab-contacts"), Some(Role::Tab));
    assert!(contact_rows(&h, cx).is_empty());

    // Required fields produce a visible error without throwing away the editor.
    click(cx, h.main, "contacts-add");
    click(cx, h.main, "contact-save");
    assert!(exists(cx, h.main, "contact-form"));
    assert!(exists(cx, h.main, "contacts-error"));
    press(cx, h.main, "escape");
    assert!(!exists(cx, h.main, "contact-form"));

    let alice = add_contact_via_ui(&h, cx, "Alice", "600");
    let bob = add_contact_via_ui(&h, cx, "Bob", "sip:bob@pbx.example");
    assert_eq!(repo.load().unwrap().len(), 2, "saved through the repository");
    click(cx, h.main, &format!("contact-edit-{}", alice.id));
    replace_contact_field(cx, h.main, "contact-name", "Alice Cooper");
    type_into(cx, h.main, "contact-email", "alice@example.com");
    type_into(cx, h.main, "contact-notes", "Support team");
    click(cx, h.main, "contact-save");
    let updated = repo.load().unwrap().into_iter().find(|c| c.id == alice.id).unwrap();
    assert_eq!(updated.name, "Alice Cooper");
    assert_eq!(updated.email, "alice@example.com");
    assert_eq!(updated.notes, "Support team");

    type_into(cx, h.main, "contacts-search", "SUPPORT");
    assert_eq!(contact_rows(&h, cx), vec![updated]);
    replace_contact_field(cx, h.main, "contacts-search", "");
    assert_eq!(contact_rows(&h, cx).len(), 2);

    click(cx, h.main, &format!("contact-delete-{}", bob.id));
    assert_eq!(repo.load().unwrap().len(), 2, "opening confirmation must not delete");
    press(cx, h.main, "escape");
    assert!(!exists(cx, h.main, "contact-delete-confirm"));
    assert_eq!(repo.load().unwrap().len(), 2);
    click(cx, h.main, &format!("contact-delete-{}", bob.id));
    click(cx, h.main, "contact-delete-confirm");
    assert_eq!(repo.load().unwrap().len(), 1);
    assert_eq!(contact_rows(&h, cx)[0].id, alice.id);
}

#[gpui_kit::test]
fn contacts_call_immediately_once_and_preserve_the_dial_draft(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    type_into(cx, h.main, "dial-field", "sip:unfinished@pbx.example");
    click(cx, h.main, "tab-contacts");
    let alice = add_contact_via_ui(&h, cx, "Alice", "600");
    click(cx, h.main, &format!("contact-copy-{}", alice.id));
    assert_eq!(cx.update(|cx| cx.read_from_clipboard().and_then(|c| c.text())).as_deref(), Some("600"));
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("makeCall")), "copying never places a call");
    click(cx, h.main, &format!("contact-dial-{}", alice.id));
    assert_eq!(tab(&h, cx), AppTab::Calls);
    let calls = h.rig.engine.calls().into_iter().filter(|c| c.starts_with("makeCall")).collect::<Vec<_>>();
    assert_eq!(calls, ["makeCall:1:600"], "one click immediately calls on the default registered account");
    click(cx, h.main, "tab-dial");
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        assert_eq!(window.find("dial-field").value(), Some("sip:unfinished@pbx.example"), "contact calls preserve the existing dial draft");
    }).unwrap();
}

fn presence_event(id: i32, state: PresenceState) -> Event {
    Event::Presence { subscription: PresenceId(id), account: AccountId(1), state, remote_uri: "sip:600@pbx.example".into(), sip_status: 200, reason: String::new() }
}

#[gpui_kit::test]
fn contact_presence_renders_live_status_and_invalidates_on_disconnect(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    click(cx, h.main, "tab-contacts");
    h.rig.engine.set_events_before_presence_returns(vec![presence_event(1, PresenceState::Available)]);
    let contact = add_contact_via_ui(&h, cx, "Alice", "600");
    let id = format!("contact-status-{}", contact.id);
    assert_eq!(label(cx, h.main, &id), "Available", "early notification must not be lost");
    for (state, expected) in [(PresenceState::Busy, "Busy"), (PresenceState::Away, "Away"), (PresenceState::Offline, "Offline"), (PresenceState::Unknown, "Unknown")] {
        send(&h, cx, presence_event(1, state));
        assert_eq!(label(cx, h.main, &id), expected);
    }
    send(&h, cx, presence_event(1, PresenceState::Available));
    send(&h, cx, reg(1, RegistrationState::Failed, 503, "Unavailable"));
    assert_eq!(label(cx, h.main, &id), "Unknown");
    assert!(h.rig.engine.db_calls().contains(&"unsubscribePresence:1".into()));
    send(&h, cx, presence_event(1, PresenceState::Available));
    assert_eq!(label(cx, h.main, &id), "Unknown", "late events cannot revive a retired subscription");
    send(&h, cx, reg(1, RegistrationState::Registered, 200, "OK"));
    send(&h, cx, presence_event(2, PresenceState::Busy));
    assert_eq!(label(cx, h.main, &id), "Busy");
    click(cx, h.main, "tab-dial");
    assert!(h.rig.engine.db_calls().contains(&"unsubscribePresence:2".into()));
}

#[gpui_kit::test]
fn contact_presence_without_server_information_remains_unknown_and_callable(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    h.rig.engine.fail_op("subscribePresence", Some(EngineError::new(ErrorKind::Sip, "Unsupported event")));
    click(cx, h.main, "tab-contacts");
    let contact = add_contact_via_ui(&h, cx, "Alice", "600");
    assert_eq!(label(cx, h.main, &format!("contact-status-{}", contact.id)), "Unknown");
    click(cx, h.main, &format!("contact-dial-{}", contact.id));
    assert_eq!(tab(&h, cx), AppTab::Calls, "presence is advisory and must not prevent calling");
}

#[gpui_kit::test]
fn contact_presence_invalidates_even_when_connection_updates_are_coalesced(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    click(cx, h.main, "tab-contacts");
    let contact = add_contact_via_ui(&h, cx, "Alice", "600");
    let id = format!("contact-status-{}", contact.id);
    send(&h, cx, presence_event(1, PresenceState::Available));
    assert_eq!(label(cx, h.main, &id), "Available");
    // Both events arrive before the foreground drains its coalescing state channel.
    h.rig.store.apply_event(&reg(1, RegistrationState::Failed, 503, "Unavailable"));
    h.rig.store.apply_event(&reg(1, RegistrationState::Registered, 200, "OK"));
    cx.run_until_parked();
    assert_eq!(label(cx, h.main, &id), "Unknown");
    assert!(h.rig.engine.db_calls().contains(&"unsubscribePresence:1".into()));
    send(&h, cx, presence_event(1, PresenceState::Available));
    assert_eq!(label(cx, h.main, &id), "Unknown");
    send(&h, cx, presence_event(2, PresenceState::Available));
    assert_eq!(label(cx, h.main, &id), "Available");
    h.rig.store.set_network(dringg_app_core::platform::NetworkStatus::Offline);
    h.rig.store.set_network(dringg_app_core::platform::NetworkStatus::Online);
    cx.run_until_parked();
    assert_eq!(label(cx, h.main, &id), "Unknown");
    assert!(h.rig.engine.db_calls().contains(&"unsubscribePresence:2".into()));
}

#[gpui_kit::test]
fn contact_call_uses_selected_account_then_registered_fallback_without_changing_selection(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    add_account_via_ui(&h, cx, "1004", "pw2");
    send(&h, cx, reg(2, RegistrationState::Registered, 200, "OK"));
    click(cx, h.main, "call-from-1");
    type_into(cx, h.main, "dial-field", "draft-number");
    let selected = cx.update(|cx| h.view.read(cx).dial.read(cx).snap.selected_profile);
    assert!(selected.is_some());
    click(cx, h.main, "tab-contacts");
    let alice = add_contact_via_ui(&h, cx, "Alice", "sip:alice@pbx.example");
    click(cx, h.main, &format!("contact-dial-{}", alice.id));
    assert_eq!(tab(&h, cx), AppTab::Calls);
    assert_eq!(h.rig.engine.calls().into_iter().filter(|c| c.starts_with("makeCall")).collect::<Vec<_>>(), ["makeCall:2:sip:alice@pbx.example"]);

    // The normal dial policy falls back when the selected account can no longer place calls.
    click(cx, h.main, "tab-contacts");
    send(&h, cx, reg(2, RegistrationState::Failed, 503, "Unavailable"));
    click(cx, h.main, &format!("contact-dial-{}", alice.id));
    assert_eq!(tab(&h, cx), AppTab::Calls);
    assert_eq!(h.rig.engine.calls().into_iter().filter(|c| c.starts_with("makeCall")).collect::<Vec<_>>(), ["makeCall:2:sip:alice@pbx.example", "makeCall:1:sip:alice@pbx.example"]);
    cx.update(|cx| {
        let dial = h.view.read(cx).dial.read(cx);
        assert_eq!(dial.snap.selected_profile, selected, "contact calls do not rewrite the account choice");
        assert_eq!(dial.snap.text, "draft-number", "contact calls do not replace or clear the dial draft");
    });
}

#[gpui_kit::test]
fn contact_call_without_account_stays_in_contacts_and_explains_failure(cx: &mut TestAppContext) {
    let h = launch(cx);
    click(cx, h.main, "tab-contacts");
    let contact = add_contact_via_ui(&h, cx, "Alice", "600");
    click(cx, h.main, &format!("contact-dial-{}", contact.id));
    assert_eq!(tab(&h, cx), AppTab::Contacts);
    assert!(label(cx, h.main, "contacts-call-error").contains("Add an account"));
    assert_eq!(role_of(cx, h.main, "contacts-call-error"), Some(Role::Alert));
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("makeCall")));
    assert!(!disabled(cx, h.main, &format!("contact-dial-{}", contact.id)), "failure clears the in-flight state");
}

#[gpui_kit::test]
fn contact_call_respects_live_call_limit_without_sending_tones(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    for id in 10..14 {
        send(&h, cx, call_ev(id, CallState::Active, CallDirection::Outgoing, "sip:other@pbx.example"));
    }
    click(cx, h.main, "tab-contacts");
    let contact = add_contact_via_ui(&h, cx, "Alice", "600");
    click(cx, h.main, &format!("contact-dial-{}", contact.id));
    assert_eq!(tab(&h, cx), AppTab::Contacts);
    assert!(label(cx, h.main, "contacts-call-error").contains("Maximum of 4 calls"));
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("makeCall") || c.starts_with("dtmf:")));
}

#[gpui_kit::test]
fn contact_call_engine_rejection_is_inline_and_can_be_retried(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    click(cx, h.main, "tab-contacts");
    let contact = add_contact_via_ui(&h, cx, "Alice", "600");
    h.rig.engine.fail_next("makeCall", EngineError::new(ErrorKind::Sip, "PBX rejected this call"), 1);
    click(cx, h.main, &format!("contact-dial-{}", contact.id));
    assert_eq!(tab(&h, cx), AppTab::Contacts);
    assert!(label(cx, h.main, "contacts-call-error").contains("PBX rejected this call"));
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("makeCall")), "rejected calls are not logged as successfully placed");
    assert!(!disabled(cx, h.main, &format!("contact-dial-{}", contact.id)));
    click(cx, h.main, &format!("contact-dial-{}", contact.id));
    assert_eq!(tab(&h, cx), AppTab::Calls);
    assert_eq!(h.rig.engine.calls().into_iter().filter(|c| c.starts_with("makeCall")).collect::<Vec<_>>(), ["makeCall:1:600"]);
    click(cx, h.main, "tab-contacts");
    assert!(!exists(cx, h.main, "contacts-call-error"), "a successful retry clears the previous error");
}

#[gpui_kit::test]
fn double_clicking_contact_call_submits_only_one_call(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    click(cx, h.main, "tab-contacts");
    let contact = add_contact_via_ui(&h, cx, "Alice", "600");
    cx.update_window(h.main, |_, window, cx| {
        window.render_frame(cx);
        window.double_click(gpui_kit::ElementId::Name(format!("contact-dial-{}", contact.id).into()), cx);
    }).unwrap();
    cx.run_until_parked();
    assert_eq!(tab(&h, cx), AppTab::Calls);
    assert_eq!(h.rig.engine.calls().into_iter().filter(|c| c.starts_with("makeCall")).collect::<Vec<_>>(), ["makeCall:1:600"]);
}

#[gpui_kit::test]
fn contact_typing_during_a_call_never_sends_tones(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    connected_call(&h, cx);
    click(cx, h.main, "tab-contacts");
    click(cx, h.main, "contacts-add");
    type_into(cx, h.main, "contact-name", "Support 123");
    type_into(cx, h.main, "contact-address", "600");
    // Real key events also exercise the main window's global DTMF handler.
    press(cx, h.main, "5");
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("dtmf:")));
    click(cx, h.main, "contact-cancel");
    assert!(contact_rows(&h, cx).is_empty(), "cancel does not create a contact");
    type_into(cx, h.main, "contacts-search", "123");
    press(cx, h.main, "4");
    assert!(!h.rig.engine.calls().iter().any(|c| c.starts_with("dtmf:")));
}

#[gpui_kit::test]
fn contacts_import_export_and_malformed_import_preserve_the_book(cx: &mut TestAppContext) {
    let repo = Arc::new(MemoryContactsRepository::default());
    let h = launch_with_contacts(cx, Rig::new(), repo.clone());
    click(cx, h.main, "tab-contacts");
    let dir = std::env::temp_dir().join(format!("dringg-contacts-ui-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    let input = dir.join("import.csv");
    let output = dir.join("export.csv");
    std::fs::write(&input, include_str!("../../../../../tests/fixtures/contacts/portable.csv")).unwrap();
    let contacts = cx.update(|cx| h.view.read(cx).contacts.clone());
    cx.update(|cx| contacts.update(cx, |v, cx| v.import_path(input.clone(), cx)));
    cx.run_until_parked();
    assert_eq!(contact_rows(&h, cx).len(), 3);
    assert!(label(cx, h.main, "contacts-notice").contains('3'));
    let saved = repo.load().unwrap();
    cx.update(|cx| contacts.update(cx, |v, cx| v.export_path(output.clone(), cx)));
    cx.run_until_parked();
    assert!(std::fs::read_to_string(&output).unwrap().starts_with("name,address,email,notes\r\n"));
    cx.update(|cx| contacts.update(cx, |v, cx| v.import_path(output.clone(), cx)));
    cx.run_until_parked();
    assert_eq!(repo.load().unwrap(), saved);
    std::fs::write(&input, include_str!("../../../../../tests/fixtures/contacts/malformed.csv")).unwrap();
    cx.update(|cx| contacts.update(cx, |v, cx| v.import_path(input.clone(), cx)));
    cx.run_until_parked();
    assert!(exists(cx, h.main, "contacts-error"));
    assert_eq!(repo.load().unwrap(), saved, "malformed import cannot partially persist");
    std::fs::remove_file(input).unwrap();
    std::fs::remove_file(output).unwrap();
    std::fs::remove_dir(dir).unwrap();
}

#[gpui_kit::test]
fn contacts_load_failure_exposes_retry_and_disables_writes(cx: &mut TestAppContext) {
    struct Unreadable;
    impl ContactsRepository for Unreadable {
        fn load(&self) -> Result<Vec<Contact>, dringg_app_core::contacts::ContactsError> {
            Err(dringg_app_core::contacts::ContactsError::Storage("unreadable test file".into()))
        }
        fn save(&self, _: &[Contact]) -> Result<(), dringg_app_core::contacts::ContactsError> {
            panic!("failed load must never lead to save");
        }
    }
    let h = launch_with_contacts(cx, Rig::new(), Arc::new(Unreadable));
    click(cx, h.main, "tab-contacts");
    assert!(exists(cx, h.main, "contacts-error"));
    assert!(exists(cx, h.main, "contacts-retry"));
    for id in ["contacts-add", "contacts-import", "contacts-export"] {
        assert!(disabled(cx, h.main, id), "{id}");
    }
    click(cx, h.main, "contacts-retry");
    assert!(exists(cx, h.main, "contacts-error"));
}

#[gpui_kit::test]
fn contacts_survive_closing_to_tray_and_reopening(cx: &mut TestAppContext) {
    let h = launch(cx);
    install_fake_os(cx, true, None);
    click(cx, h.main, "tab-contacts");
    let saved = add_contact_via_ui(&h, cx, "Alice", "600");
    cx.update_window(h.main, |_, window, _| window.remove_window()).unwrap();
    cx.run_until_parked();
    cx.update(app::show_main_window);
    cx.run_until_parked();
    let (window, view) = cx.update(|cx| cx.global::<DringgApp>().main_window.clone().unwrap());
    click(cx, window, "tab-contacts");
    let rows = cx.update(|cx| view.upgrade().unwrap().read(cx).contacts.read(cx).snap.rows.clone());
    assert_eq!(rows, vec![saved]);
}

#[gpui_kit::test]
fn contacts_navigation_fits_minimum_window_in_both_languages(cx: &mut TestAppContext) {
    let h = launch(cx);
    cx.simulate_window_resize(h.main, gpui_kit::size(gpui_kit::px(320.), gpui_kit::px(480.)));
    cx.run_until_parked();
    for code in ["en", "fr"] {
        let language = dringg_app_core::i18n::language_for(code).unwrap();
        dringg_app_core::i18n::with_language(language, || {
            click(cx, h.main, "tab-contacts");
            assert_eq!(tab(&h, cx), AppTab::Contacts);
            cx.update_window(h.main, |_, window, cx| {
                window.render_frame(cx);
                let mut previous_right = gpui_kit::px(0.);
                for id in ["tab-dial", "tab-calls", "tab-history", "tab-contacts", "open-settings"] {
                    let element = window.find(id);
                    let bounds = element.bounds();
                    assert!(element.visible(), "{code}: {id} must be visible");
                    assert!(bounds.origin.x >= previous_right, "{code}: {id} overlaps its predecessor");
                    assert!(bounds.right() <= gpui_kit::px(320.), "{code}: {id} overflows the minimum window");
                    previous_right = bounds.right();
                }
            }).unwrap();
        });
    }
}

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
    ringtone: Arc<Mutex<Vec<&'static str>>>,
}

struct RecordingRingtone(Arc<Mutex<Vec<&'static str>>>);

impl dringg_app_platform::ringtone::RingtonePlayer for RecordingRingtone {
    fn start(&mut self) -> Result<(), String> {
        self.0.lock().unwrap().push("start");
        Ok(())
    }

    fn stop(&mut self) {
        self.0.lock().unwrap().push("stop");
    }
}

fn install_fake_os(cx: &mut TestAppContext, with_tray: bool, instance: Option<dringg_app_platform::instance::InstanceServer>) -> FakeOs {
    let f = FakeOs {
        ops: Arc::default(),
        tray: Rc::default(),
        autostart: Arc::new(FakeAutostart::new(AutostartState::Disabled)),
        handler: Arc::new(FakeRegistrar::new(HandlerStatus::NotRegistered)),
        ringtone: Arc::default(),
    };
    let backends = OsBackends {
        autostart: Some(f.autostart.clone()),
        handler: Some(f.handler.clone()),
        notifier: NotifierKind::Recorder(f.ops.clone()),
        tray: if with_tray { TrayKind::Fake(f.tray.clone()) } else { TrayKind::None },
        instance,
        ringtone: Some(Box::new(RecordingRingtone(f.ringtone.clone()))),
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

#[gpui_kit::test]
fn ringtone_follows_incoming_calls_independent_of_focus_and_stops_on_quit(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    let f = install_fake_os(cx, true, None);
    send(&h, cx, call_ev(10, CallState::Ringing, CallDirection::Outgoing, "sip:out@example.com"));
    assert!(f.ringtone.lock().unwrap().is_empty());
    cx.update(|cx| os::set_foreground(true, cx));
    send(&h, cx, call_ev(20, CallState::Incoming, CallDirection::Incoming, "sip:first@example.com"));
    send(&h, cx, call_ev(20, CallState::Incoming, CallDirection::Incoming, "sip:first@example.com"));
    send(&h, cx, call_ev(21, CallState::Incoming, CallDirection::Incoming, "sip:second@example.com"));
    assert_eq!(*f.ringtone.lock().unwrap(), ["start"], "one loop regardless of refreshes or call count");
    h.rig.store.answer(CallId(20)).unwrap();
    cx.run_until_parked();
    assert_eq!(*f.ringtone.lock().unwrap(), ["start"], "the second caller still rings");
    h.rig.store.hang_up(CallId(21)).unwrap();
    cx.run_until_parked();
    assert_eq!(*f.ringtone.lock().unwrap(), ["start", "stop"], "user actions stop without waiting for SIP");
    send(&h, cx, call_ev(22, CallState::Incoming, CallDirection::Incoming, "sip:third@example.com"));
    send(&h, cx, call_ev(22, CallState::Ended, CallDirection::Incoming, "sip:third@example.com"));
    assert_eq!(*f.ringtone.lock().unwrap(), ["start", "stop", "start", "stop"], "remote cancel stops playback");
    send(&h, cx, call_ev(23, CallState::Incoming, CallDirection::Incoming, "sip:last@example.com"));
    cx.update(os::shutdown);
    assert_eq!(*f.ringtone.lock().unwrap(), ["start", "stop", "start", "stop", "start", "stop"]);
    send(&h, cx, call_ev(24, CallState::Incoming, CallDirection::Incoming, "sip:late@example.com"));
    assert_eq!(f.ringtone.lock().unwrap().len(), 6, "shutdown cannot restart playback from late events");
}

fn call_window(cx: &mut TestAppContext) -> AnyWindowHandle {
    cx.update(|cx| cx.global::<DringgApp>().call_window.as_ref().expect("dedicated call window").0)
}

#[gpui_kit::test]
fn dedicated_call_window_pops_once_preserves_workspace_and_closes_without_hangup(cx: &mut TestAppContext) {
    let h = registered_account(cx);
    click(cx, h.main, "tab-contacts");
    send(&h, cx, call_ev(42, CallState::Incoming, CallDirection::Incoming, "sip:602@pbx.example"));
    let calls = call_window(cx);
    assert_eq!(tab(&h, cx), AppTab::Contacts);
    assert!(exists(cx, calls, "row-0-answer"));
    send(&h, cx, call_ev(42, CallState::Incoming, CallDirection::Incoming, "sip:602@pbx.example"));
    assert_eq!(call_window(cx), calls);
    cx.update_window(calls, |_, window, _| window.remove_window()).unwrap();
    cx.run_until_parked();
    assert!(!h.rig.engine.calls().iter().any(|call| call.starts_with("hangUp")));
    cx.update(app::show_call_window); cx.run_until_parked();
    let reopened = call_window(cx);
    assert_ne!(reopened, calls);
    click(cx, reopened, "row-0-answer");
    assert!(h.rig.engine.calls().contains(&"answer:42".to_string()));
}

#[gpui_kit::test]
fn dedicated_call_controls_keep_tones_and_audio_in_the_call_window(cx: &mut TestAppContext) {
    let h = registered_account(cx); connected_call(&h, cx);
    let calls = call_window(cx);
    click(cx, calls, "card-keypad");
    for digit in ["1", "*", "#"] { click(cx, calls, &format!("call-tone-{digit}")); }
    press(cx, calls, "9");
    cx.update_window(calls, |_, window, cx| {
        window.dispatch_event(gpui_kit::PlatformInput::KeyDown(gpui_kit::KeyDownEvent {
            keystroke: gpui_kit::Keystroke { modifiers: gpui_kit::Modifiers { shift: true, ..Default::default() }, key: "3".into(), key_char: Some("#".into()) }, is_held: false, prefer_character_input: false,
        }), cx);
    }).unwrap();
    cx.run_until_parked();
    for digit in ["1", "*", "#", "9"] { assert!(h.rig.engine.calls().contains(&format!("dtmf:10:{digit}"))); }
    assert_eq!(h.rig.engine.calls().iter().filter(|call| call.as_str() == "dtmf:10:#").count(), 2);
    click(cx, calls, "card-mute");
    assert!(h.rig.engine.calls().contains(&"mute:10:true".to_string()));
    click(cx, calls, "call-audio-toggle");
    assert!(exists(cx, calls, "microphone")); assert!(exists(cx, calls, "speaker"));
    click(cx, calls, "call-audio-toggle");
    click(cx, calls, "card-hold");
    send(&h, cx, media(10, MediaState::LocalHold, true));
    assert!(!exists(cx, calls, "in-call-keypad"));
    assert!(!exists(cx, calls, "card-mute"));
}

#[gpui_kit::test]
fn dedicated_transfer_accepts_saved_contact_or_typed_destination(cx: &mut TestAppContext) {
    let contacts = Arc::new(MemoryContactsRepository::default());
    contacts.save(&[Contact { id: Uuid(7), name: "Alice".into(), address: "sip:602@pbx.example".into(), email: String::new(), notes: String::new() }]).unwrap();
    let h = launch_with_contacts(cx, Rig::new(), contacts);
    send(&h, cx, call_ev(42, CallState::Active, CallDirection::Outgoing, "sip:600@pbx.example")); send(&h, cx, media(42, MediaState::Active, true));
    let calls = call_window(cx);
    click(cx, calls, "card-transfer");
    assert!(exists(cx, calls, "transfer-contact-0"));
    click(cx, calls, "transfer-contact-0");
    click(cx, calls, "transfer-confirm");
    assert!(h.rig.engine.calls().contains(&"transfer:42:sip:602@pbx.example".to_string()));
    click(cx, calls, "card-transfer");
    type_into(cx, calls, "transfer-destination", "603"); click(cx, calls, "transfer-confirm");
    assert!(h.rig.engine.calls().contains(&"transfer:42:603".to_string()));
    click(cx, calls, "card-transfer"); click(cx, calls, "transfer-supervised");
    click(cx, calls, "transfer-contact-0"); click(cx, calls, "transfer-confirm");
    assert!(h.rig.engine.calls().contains(&"makeCall:1:sip:602@pbx.example".to_string()));
    click(cx, calls, "consultation-return");
}

#[gpui_kit::test]
fn transfer_contact_with_several_numbers_asks_which_one_for_blind_and_supervised(cx: &mut TestAppContext) {
    let contacts = Arc::new(MemoryContactsRepository::default());
    let entry = |id, name: &str, address: &str, notes: &str| Contact { id: Uuid(id), name: name.into(), address: address.into(), email: String::new(), notes: notes.into() };
    contacts.save(&[entry(7, "Alice", "602", "Desk"), entry(8, "alice", "sip:alice@pbx.example", "Mobile"), entry(9, "Bob", "603", "")]).unwrap();
    let h = launch_with_contacts(cx, Rig::new(), contacts);
    send(&h, cx, call_ev(42, CallState::Active, CallDirection::Outgoing, "sip:600@pbx.example")); send(&h, cx, media(42, MediaState::Active, true));
    let calls = call_window(cx);
    click(cx, calls, "card-transfer");
    assert_eq!(label(cx, calls, "transfer-contact-0"), "Alice \u{00B7} 2 numbers");
    assert_eq!(label(cx, calls, "transfer-contact-1"), "Bob \u{00B7} 603");
    assert!(!exists(cx, calls, "transfer-contact-2"), "the two Alice entries are one row");
    assert!(!exists(cx, calls, "transfer-number"), "no number choice before a contact is picked");
    click(cx, calls, "transfer-contact-0");
    assert_eq!(role_of(cx, calls, "transfer-number"), Some(Role::RadioGroup));
    assert_eq!(label(cx, calls, "transfer-number"), "Number");
    assert_eq!(label(cx, calls, "transfer-number-0"), "602 \u{00B7} Desk");
    assert_eq!(label(cx, calls, "transfer-number-1"), "sip:alice@pbx.example \u{00B7} Mobile");
    assert!(disabled(cx, calls, "transfer-confirm"));
    assert_eq!(label(cx, calls, "transfer-disabled-reason"), "Choose which number to use.");
    click(cx, calls, "transfer-number-1");
    assert!(!disabled(cx, calls, "transfer-confirm"));
    assert!(exists(cx, calls, "transfer-number"), "the saved SIP address in the field keeps the contact selected");
    click(cx, calls, "transfer-confirm");
    assert!(h.rig.engine.calls().contains(&"transfer:42:sip:alice@pbx.example".to_string()), "{:?}", h.rig.engine.calls());
    // A single-number contact needs no choice; typing afterwards returns to a typed destination.
    send(&h, cx, Event::CallTransfer { call: CallId(42), account: AccountId(1), state: TransferState::Failed, sip_status: 486, reason: "Busy".into() });
    click(cx, calls, "card-transfer");
    click(cx, calls, "transfer-contact-1");
    assert!(!exists(cx, calls, "transfer-number"));
    assert!(!disabled(cx, calls, "transfer-confirm"));
    // Supervised with the other number of the same person.
    click(cx, calls, "transfer-supervised");
    click(cx, calls, "transfer-contact-0");
    assert!(disabled(cx, calls, "transfer-confirm"));
    click(cx, calls, "transfer-number-0");
    click(cx, calls, "transfer-confirm");
    assert!(h.rig.engine.calls().contains(&"makeCall:1:602".to_string()), "{:?}", h.rig.engine.calls());
    assert_eq!(h.rig.engine.calls().iter().filter(|c| c.starts_with("transfer:")).count(), 1, "supervised never sends a blind transfer");
    assert!(exists(cx, calls, "consultation-return"));
    click(cx, calls, "consultation-return");
}

#[gpui_kit::test]
fn supervised_controls_survive_focus_switch_and_support_return_then_complete(cx: &mut TestAppContext) {
    let h = registered_account(cx); connected_call(&h, cx); let calls = call_window(cx);
    click(cx, calls, "card-transfer"); click(cx, calls, "transfer-supervised");
    type_into(cx, calls, "transfer-destination", "602"); click(cx, calls, "transfer-confirm");
    assert!(exists(cx, calls, "call-consultation"));
    assert!(h.rig.engine.calls().contains(&"hold:10:true".to_string()));
    assert!(h.rig.engine.calls().contains(&"makeCall:1:602".to_string()));
    click(cx, calls, "consultation-return");
    assert!(h.rig.engine.calls().contains(&"hangUp:11".to_string()));
    assert!(h.rig.engine.calls().contains(&"hold:10:false".to_string()));
    click(cx, calls, "card-transfer"); click(cx, calls, "transfer-supervised");
    type_into(cx, calls, "transfer-destination", "603"); click(cx, calls, "transfer-confirm");
    send(&h, cx, call_ev(12, CallState::Active, CallDirection::Outgoing, "sip:603@pbx.example"));
    send(&h, cx, media(12, MediaState::Active, false)); send(&h, cx, media(10, MediaState::LocalHold, true));
    assert!(exists(cx, calls, "consultation-complete"), "controls remain visible when consultation becomes the expanded call");
    cx.update_window(calls, |_, window, cx| {
        window.render_frame(cx); window.click("consultation-complete", cx); window.render_frame(cx);
        assert_eq!(window.find("consultation-complete").disabled(), Some(true));
        assert_eq!(window.find("consultation-return").disabled(), Some(true));
    }).unwrap();
    cx.run_until_parked();
    assert!(h.rig.engine.calls().contains(&"transferAttended:10:12".to_string()));
    send(&h, cx, Event::CallTransfer { call: CallId(10), account: AccountId(1), state: TransferState::Succeeded, sip_status: 200, reason: String::new() });
    assert!(h.rig.engine.calls().contains(&"hangUp:12".to_string()));
    assert!(!exists(cx, calls, "call-consultation"));
}

#[gpui_kit::test]
fn supervised_begin_survives_closing_its_originating_window_before_completion(cx: &mut TestAppContext) {
    let h = launch(cx);
    send(&h, cx, call_ev(42, CallState::Active, CallDirection::Outgoing, "sip:600@pbx.example"));
    send(&h, cx, media(42, MediaState::Active, true));
    let calls = call_window(cx);
    click(cx, calls, "card-transfer"); click(cx, calls, "transfer-supervised");
    type_into(cx, calls, "transfer-destination", "602");
    cx.update_window(calls, |_, window, cx| {
        window.render_frame(cx);
        window.click("transfer-confirm", cx);
        window.remove_window();
    }).unwrap();
    cx.run_until_parked();
    assert!(cx.update(|cx| cx.global::<DringgApp>().model.read(cx).consultation.is_some()), "long-lived app model publishes even when the originating window closes");
    cx.update(app::show_call_window); cx.run_until_parked();
    let reopened = call_window(cx);
    assert!(exists(cx, reopened, "consultation-return"));
    click(cx, reopened, "consultation-return");
    assert!(h.rig.engine.calls().contains(&"hangUp:10".to_string()));
    assert!(h.rig.engine.calls().contains(&"hold:42:false".to_string()));
}

#[gpui_kit::test]
fn supervised_begin_cleans_consultation_when_original_ends_during_make_call(cx: &mut TestAppContext) {
    let h = launch(cx);
    send(&h, cx, call_ev(42, CallState::Active, CallDirection::Outgoing, "sip:600@pbx.example"));
    send(&h, cx, media(42, MediaState::Active, true));
    let calls = call_window(cx);
    click(cx, calls, "card-transfer"); click(cx, calls, "transfer-supervised");
    type_into(cx, calls, "transfer-destination", "602");
    h.rig.engine.set_events_before_make_call_returns(vec![call_ev(42, CallState::Ended, CallDirection::Outgoing, "sip:600@pbx.example")]);
    click(cx, calls, "transfer-confirm");
    assert!(h.rig.engine.calls().contains(&"hangUp:10".to_string()));
    assert!(!exists(cx, calls, "call-consultation"));
    assert!(cx.update(|cx| cx.global::<DringgApp>().model.read(cx).consultation.is_none()));
}
