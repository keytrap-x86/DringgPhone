//! App bootstrap and the app-wide pieces every window uses: the `DringgApp` global (store, preferences, windows),
//! actions + key bindings, opening the main and settings windows, quitting.
//!
//! Order (see `main.rs`): identity -> preferences -> store over a `DeferredEngine` -> `init` (theme applied, actions
//! bound) -> main window -> core engine created on the intent queue -> `Store::start`.

pub mod identity;
pub mod startup;
pub mod intents;
pub mod model;

use crate::main_window::MainWindow;
use crate::call_window::CallWindow;
use crate::settings::SettingsWindow;
use dringg_app_core::contacts::{ContactsModel, ContactsRepository};
use dringg_app_core::design::size;
use dringg_app_core::domain::Uuid;
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::intents::Store;
use dringg_app_core::platform::{AppIdentity, IdGenerator, Preferences};
use dringg_app_core::presentation::settings::{AppPreferences, AppTab, SettingsModel, SettingsPane};
use gpui_kit::*;
pub use intents::{IntentContext, IntentQueue};
pub use model::AppModel;
use std::cell::RefCell;
use std::rc::Rc;
use std::sync::{Arc, Mutex};

gpui_kit::actions!(
    dringg,
    [
        /// Mod+1
        ShowDial,
        /// Mod+2
        ShowCalls,
        /// Mod+3
        ShowHistory,
        /// Mod+4
        ShowContacts,
        /// Mod+,
        OpenSettings,
        /// Mod+L
        FocusDialField,
        /// Escape: closes the account form / delete confirmation (settings window), the transfer sheet and the
        /// clear-history confirmation (main window).
        CloseSheet,
        /// Mod+Q: shuts the engine down off the UI thread, then quits.
        Quit
    ]
);

/// What the app is built from (production: file preferences + OS credential store; tests: fakes).
pub struct AppServices {
    pub store: Arc<Store>,
    pub contacts: Arc<dyn ContactsRepository>,
    pub raw_prefs: Arc<dyn Preferences>,
    pub identity: AppIdentity,
    pub ids: Arc<dyn IdGenerator>,
}

/// App-wide state on the UI thread.
pub struct DringgApp {
    pub store: Arc<Store>,
    /// Shared across main-window reopen; accessed only by serial intent jobs.
    pub contacts: Arc<Mutex<ContactsModel>>,
    pub prefs: Arc<AppPreferences>,
    pub ids: Arc<dyn IdGenerator>,
    pub identity: AppIdentity,
    pub model: Entity<AppModel>,
    pub settings: Rc<RefCell<SettingsModel>>,
    pub main_window: Option<(AnyWindowHandle, WeakEntity<MainWindow>)>,
    pub settings_window: Option<(AnyWindowHandle, Entity<SettingsWindow>)>,
    pub call_window: Option<(AnyWindowHandle, WeakEntity<CallWindow>)>,
    pub main_active: bool,
    pub call_active: bool,
    pub quitting: bool,
}

impl Global for DringgApp {}

/// `Mod+<key>`: Cmd on macOS, Ctrl on Windows/Linux (`KeyBinding::new` does not accept GPUI's `secondary-`).
macro_rules! mod_key {
    ($k:literal) => {
        if cfg!(target_os = "macos") {
            concat!("cmd-", $k)
        } else {
            concat!("ctrl-", $k)
        }
    };
}

/// The key bindings (spec amendment: Mod+1 Dial, Mod+2 Calls, Mod+, Settings; spec 11: Mod+L dial field).
pub fn key_bindings() -> Vec<KeyBinding> {
    vec![
        KeyBinding::new(mod_key!("1"), ShowDial, None),
        KeyBinding::new(mod_key!("2"), ShowCalls, None),
        KeyBinding::new(mod_key!("3"), ShowHistory, None),
        KeyBinding::new(mod_key!("4"), ShowContacts, None),
        KeyBinding::new(mod_key!(","), OpenSettings, None),
        KeyBinding::new(mod_key!("l"), FocusDialField, None),
        KeyBinding::new(mod_key!("q"), Quit, None),
        KeyBinding::new("escape", CloseSheet, Some(crate::settings::KEY_CONTEXT)),
        KeyBinding::new("escape", CloseSheet, Some(crate::main_window::KEY_CONTEXT)),
        KeyBinding::new("escape", CloseSheet, Some(crate::call_window::KEY_CONTEXT)),
    ]
}

/// Installs globals, theme (before any window) and actions. Returns the model entity.
pub fn init(services: AppServices, cx: &mut App) -> Entity<AppModel> {
    let prefs = Arc::new(AppPreferences::new(services.raw_prefs.clone(), services.identity.clone()));
    crate::theme::install(prefs.appearance(), cx);
    let queue = IntentQueue::start(cx);
    cx.set_global(IntentContext { store: services.store.clone(), queue });
    let model = model::new_model(services.store.clone(), cx);
    let settings = Rc::new(RefCell::new(SettingsModel::new(prefs.clone())));
    cx.set_global(DringgApp {
        store: services.store,
        contacts: Arc::new(Mutex::new(ContactsModel::new(services.contacts, services.ids.clone()))),
        prefs,
        ids: services.ids,
        identity: services.identity,
        model: model.clone(),
        settings,
        main_window: None,
        settings_window: None,
        call_window: None,
        main_active: false,
        call_active: false,
        quitting: false,
    });
    cx.bind_keys(key_bindings());
    cx.on_action(|_: &OpenSettings, cx| open_settings(None, cx));
    // Mod+1 / Mod+2 / Mod+L are handled by the main window's root (they act on that window); from the settings
    // window they bring the main window forward with the tab selected.
    cx.on_action(|_: &ShowDial, cx| with_main(cx, |m, window, cx| m.show_tab(AppTab::Dial, window, cx)));
    cx.on_action(|_: &ShowCalls, cx| show_call_window(cx));
    cx.on_action(|_: &ShowHistory, cx| with_main(cx, |m, window, cx| m.show_tab(AppTab::History, window, cx)));
    cx.on_action(|_: &ShowContacts, cx| with_main(cx, |m, window, cx| m.show_tab(AppTab::Contacts, window, cx)));
    cx.on_action(|_: &FocusDialField, cx| with_main(cx, |m, window, cx| m.focus_dial_field(window, cx)));
    cx.on_action(|_: &Quit, cx| request_quit(cx));
    cx.on_window_closed(|cx, id| {
        let (main_closed, settings_closed, call_closed) = {
            let app = cx.global::<DringgApp>();
            (
                app.main_window.as_ref().map(|(h, _)| h.window_id() == id).unwrap_or(false),
                app.settings_window.as_ref().map(|(h, _)| h.window_id() == id).unwrap_or(false),
                app.call_window.as_ref().map(|(h, _)| h.window_id() == id).unwrap_or(false),
            )
        };
        if call_closed {
            cx.global_mut::<DringgApp>().call_window = None;
            set_call_foreground(false, cx);
        }
        if settings_closed {
            cx.global_mut::<DringgApp>().settings_window = None;
            crate::os::settings_pane_shown(None, cx);
        }
        if main_closed {
            cx.global_mut::<DringgApp>().main_window = None;
            set_main_foreground(false, cx);
            // Close-to-tray: the window is CLOSED (not hidden: GPUI's Windows vsync thread runs while any window exists,
            // ADR 0011 addendum) and reopened from the tray; the engine, registrations and calls keep running.
            if !crate::os::keeps_running_after_close(cx) {
                request_quit(cx);
            }
        }
    })
    .detach();
    model
}

/// Runs `f` on the main window's view inside its window.
pub fn with_main(cx: &mut App, f: impl FnOnce(&mut MainWindow, &mut Window, &mut Context<MainWindow>)) {
    let Some((handle, view)) = cx.global::<DringgApp>().main_window.clone() else { return };
    let _ = handle.update(cx, |_, window, cx| {
        if let Some(v) = view.upgrade() {
            v.update(cx, |m, cx| f(m, window, cx));
        }
        window.activate_window();
    });
}

/// Opens the main window (360x600, min 320x480, "Dringg Phone").
pub fn open_main_window(cx: &mut App) -> Result<(AnyWindowHandle, Entity<MainWindow>)> {
    let (w, h) = size::DEFAULT_WINDOW;
    let (mw, mh) = size::MIN_WINDOW;
    let options = WindowOptions {
        app_id: Some(cx.global::<DringgApp>().identity.app_id().to_string()),
        window_bounds: Some(WindowBounds::centered(gpui_kit::size(px(w), px(h)), cx)),
        window_min_size: Some(gpui_kit::size(px(mw), px(mh))),
        titlebar: Some(TitlebarOptions { title: Some(MAIN_WINDOW_TITLE.into()), ..Default::default() }),
        ..Default::default()
    };
    let (handle, view) = gpui_kit::open_window(options, cx, |window, cx| cx.new(|cx| MainWindow::new(window, cx)))?;
    cx.global_mut::<DringgApp>().main_window = Some((handle, view.downgrade()));
    Ok((handle, view))
}

/// Title of the main window; the Windows foreground helper finds the window by it.
pub const MAIN_WINDOW_TITLE: &str = "Dringg Phone";

/// Brings the main window to the front, or opens it again (after close-to-tray or a start in the tray).
pub fn show_main_window(cx: &mut App) {
    if let Some((handle, _)) = cx.global::<DringgApp>().main_window.clone() {
        if cx.windows().iter().any(|w| w.window_id() == handle.window_id()) && handle.update(cx, |_, window, _| window.activate_window()).is_ok() {
            cx.activate(true);
            return;
        }
    }
    match open_main_window(cx) {
        Ok(_) => cx.activate(true),
        Err(e) => eprintln!("[dringg] the main window could not be opened: {e}"),
    }
}

pub fn set_main_foreground(active: bool, cx: &mut App) {
    cx.global_mut::<DringgApp>().main_active = active;
    let app = cx.global::<DringgApp>();
    crate::os::set_foreground(app.main_active || app.call_active, cx);
}

pub fn set_call_foreground(active: bool, cx: &mut App) {
    cx.global_mut::<DringgApp>().call_active = active;
    let app = cx.global::<DringgApp>();
    crate::os::set_foreground(app.main_active || app.call_active, cx);
}

pub fn show_call_window(cx: &mut App) {
    if let Some((handle, _)) = cx.global::<DringgApp>().call_window.clone() {
        if handle.update(cx, |_, window, _| window.activate_window()).is_ok() {
            cx.activate(true);
            return;
        }
    }
    let options = WindowOptions {
        app_id: Some(cx.global::<DringgApp>().identity.app_id().to_string()),
        window_bounds: Some(WindowBounds::centered(gpui_kit::size(px(380.), px(660.)), cx)),
        window_min_size: Some(gpui_kit::size(px(320.), px(480.))),
        titlebar: Some(TitlebarOptions { title: Some(crate::call_window::CALL_WINDOW_TITLE.into()), ..Default::default() }),
        ..Default::default()
    };
    match gpui_kit::open_window(options, cx, |window, cx| cx.new(|cx| CallWindow::new(window, cx))) {
        Ok((handle, view)) => {
            cx.global_mut::<DringgApp>().call_window = Some((handle, view.downgrade()));
            cx.activate(true);
        }
        Err(error) => eprintln!("[dringg] call window could not be opened: {error}"),
    }
}

pub fn close_call_window(cx: &mut App) {
    if let Some((handle, _)) = cx.global::<DringgApp>().call_window.clone() {
        let _ = handle.update(cx, |_, window, _| window.remove_window());
    }
}

/// Quit from the tray: with live calls the main window asks first (`QuitPolicy`), otherwise quits.
pub fn quit_confirming_calls(cx: &mut App) {
    let live = dringg_app_core::presentation::menu_bar::QuitPolicy::live_call_count(&cx.global::<DringgApp>().store.state());
    if live == 0 {
        return request_quit(cx);
    }
    show_main_window(cx);
    with_main(cx, move |m, window, cx| m.confirm_quit(live, window, cx));
}

/// Opens the settings window on `pane` (or the last selected one), or focuses the open one: one instance only.
pub fn open_settings(pane: Option<SettingsPane>, cx: &mut App) {
    let selected = cx.global::<DringgApp>().settings.borrow_mut().show(pane);
    show_settings_window(selected, None, cx);
}

/// Settings ▸ Accounts with an empty "Add account" form open (the Dial empty state's "Add account…").
pub fn add_account(cx: &mut App) {
    let selected = cx.global::<DringgApp>().settings.borrow_mut().show_adding();
    show_settings_window(selected, None, cx);
}

/// Settings ▸ Accounts with the editor of `profile` open (registration notice "Edit…").
pub fn edit_account(profile: Uuid, cx: &mut App) {
    let selected = cx.global::<DringgApp>().settings.borrow_mut().show_editing(profile);
    show_settings_window(selected, Some(profile), cx);
}

fn show_settings_window(pane: SettingsPane, edit: Option<Uuid>, cx: &mut App) {
    if let Some((handle, view)) = cx.global::<DringgApp>().settings_window.clone() {
        if cx.windows().iter().any(|w| w.window_id() == handle.window_id()) {
            // Fails only while that window is being updated itself (Mod+, inside it): it is in front already.
            let _ = handle.update(cx, |_, window, cx| {
                view.update(cx, |s, cx| s.show(pane, edit, window, cx));
                window.activate_window();
            });
            return;
        }
    }
    let options = WindowOptions {
        app_id: Some(cx.global::<DringgApp>().identity.app_id().to_string()),
        window_bounds: Some(WindowBounds::centered(gpui_kit::size(px(460.), px(600.)), cx)),
        window_min_size: Some(gpui_kit::size(px(380.), px(420.))),
        titlebar: Some(TitlebarOptions { title: Some(t(Msg::SettingsWindowTitle).into()), ..Default::default() }),
        ..Default::default()
    };
    match gpui_kit::open_window(options, cx, |window, cx| cx.new(|cx| SettingsWindow::new(pane, edit, window, cx))) {
        Ok((handle, view)) => cx.global_mut::<DringgApp>().settings_window = Some((handle, view)),
        Err(e) => eprintln!("[dringg] settings window could not be opened: {e}"),
    }
}

/// Shuts the engine down on the intent queue (it blocks about a second), then quits. Idempotent.
pub fn request_quit(cx: &mut App) {
    if cx.global::<DringgApp>().quitting {
        return;
    }
    cx.global_mut::<DringgApp>().quitting = true;
    crate::os::shutdown(cx);
    let store = cx.global::<DringgApp>().store.clone();
    let queue = cx.global::<IntentContext>().queue.clone();
    let realtime = cx.global::<DringgApp>().model.read(cx).realtime_client.clone();
    if let Some(client) = &realtime { client.stop(); }
    let (tx, rx) = futures::channel::oneshot::channel::<()>();
    queue.submit(move || {
        if let Some(client) = realtime { client.stop_and_withdraw(); }
        store.shutdown();
        let _ = tx.send(());
    });
    cx.spawn(async move |cx| {
        let _ = rx.await;
        cx.update(|cx| cx.quit());
    })
    .detach();
}
