//! Real-window visual QA with in-memory services and fake calls; no network, microphone, files or OS integrations.
//! From apps/desktop: cargo run --offline -p dringg-app-ui --example call_preview -- --width 380 --height 680
//! Options: --dark, --width <px>, --height <px>, --exit-after <seconds> (default 60).

use dringg_app_core::contacts::MemoryContactsRepository;
use dringg_app_core::domain::*;
use dringg_app_core::i18n::{language_for, set_language};
use dringg_app_core::intents::testkit::Rig;
use dringg_app_core::platform::SequentialIds;
use dringg_app_core::presentation::settings::{AppPreferences, AppTab, AppearanceMode};
use dringg_app_ui::app::{self, AppServices};
use dringg_app_ui::os::OsIntegrationDisabled;
use dringg_app_ui::widgets::{AppAssets, Probes};
use gpui_kit::*;
use std::sync::Arc;
use std::time::Duration;

fn main() {
    let mut width = 380.;
    let mut height = 680.;
    let mut seconds = 60;
    let mut appearance = AppearanceMode::Light;
    let mut args = std::env::args().skip(1);
    while let Some(arg) = args.next() {
        match arg.as_str() {
            "--dark" => appearance = AppearanceMode::Dark,
            "--width" => width = args.next().expect("width").parse::<f32>().expect("numeric width").max(320.),
            "--height" => height = args.next().expect("height").parse::<f32>().expect("numeric height").max(480.),
            "--exit-after" => seconds = args.next().expect("seconds").parse::<u64>().expect("numeric seconds").max(1),
            _ => panic!("unknown option {arg}"),
        }
    }
    set_language(language_for("fr").unwrap());
    let rig = Rig::new();
    let account = StoredAccount::new(Uuid(1), "2024-accueil", "example.test");
    assert!(rig.store.save_account(&account, Some("demo-only")).is_none());
    rig.send(Event::Registration { account: AccountId(1), state: RegistrationState::Registered, sip_status: 200, reason: "OK".into() });
    for (id, state, direction, remote_uri) in [
        (10, CallState::Active, CallDirection::Outgoing, "\"Service commercial et assistance\" <sip:2024@example.test>"),
        (20, CallState::Incoming, CallDirection::Incoming, "\"Eugène Ball\" <sip:2024-accueil@example.test>"),
    ] {
        rig.send(Event::CallState { call: CallId(id), account: AccountId(1), state, direction, remote_uri: remote_uri.into(), sip_status: 0, reason: String::new() });
    }
    rig.send(Event::CallMedia { call: CallId(10), state: MediaState::Active, srtp_active: false, codec: "PCMA/8000".into() });
    rig.clock.advance_secs(3);
    AppPreferences::new(rig.prefs.clone(), rig.store.identity().clone()).set_appearance(appearance);

    gpui_kit::application().with_assets(AppAssets).run(move |cx| {
        gpui_kit::init(cx);
        cx.set_global(Probes::default());
        cx.set_global(OsIntegrationDisabled);
        app::init(AppServices {
            store: rig.store.clone(),
            contacts: Arc::new(MemoryContactsRepository::default()),
            raw_prefs: rig.prefs.clone(),
            identity: rig.store.identity().clone(),
            ids: Arc::new(SequentialIds::default()),
        }, cx);
        let (handle, view) = app::open_main_window(cx).expect("preview window");
        handle.update(cx, |_, window, cx| {
            window.set_window_title("Dringg Phone - Call preview");
            window.resize(size(px(width), px(height)));
            view.update(cx, |view, cx| view.show_tab(AppTab::Calls, window, cx));
        }).expect("configure preview");
        cx.activate(true);
        cx.spawn(async move |cx| {
            cx.background_executor().timer(Duration::from_secs(seconds)).await;
            cx.update(app::request_quit);
        }).detach();
    });
}
