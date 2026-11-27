#[allow(dead_code)]
mod clock;
#[allow(dead_code)]
mod contacts_file;
mod dto;
mod hosted;
#[allow(dead_code)]
mod ids;
#[cfg(target_os = "macos")]
mod macos;
#[cfg(target_os = "macos")]
mod migration;
#[cfg(not(target_os = "macos"))]
mod notifications;
#[allow(dead_code)]
mod prefs_file;
mod services;
mod worker;

use std::sync::{
    atomic::{AtomicBool, Ordering},
    mpsc,
};
use std::time::Duration;
use tauri::{Emitter, Manager};
use tauri_plugin_dialog::{DialogExt, MessageDialogButtons};
use worker::{Backend, Message};

static QUITTING: AtomicBool = AtomicBool::new(false);
static EXIT_READY: AtomicBool = AtomicBool::new(false);
pub(crate) fn finish_quit(app: &tauri::AppHandle) {
    EXIT_READY.store(true, Ordering::SeqCst);
    app.exit(0);
}

fn validate_copy_address(text: &str) -> Result<(), String> {
    if text.len() > 4096 {
        return Err("Address exceeds the 4096-byte clipboard limit".into());
    }
    if text.contains('\0') {
        return Err("Address contains a NUL character".into());
    }
    Ok(())
}
#[tauri::command]
fn copy_address(app: tauri::AppHandle, text: String) -> Result<(), String> {
    use tauri_plugin_clipboard_manager::ClipboardExt;
    validate_copy_address(&text)?;
    app.clipboard().write_text(text).map_err(|e| e.to_string())
}
#[tauri::command]
async fn snapshot(backend: tauri::State<'_, Backend>) -> Result<dto::Snapshot, String> {
    let tx = backend.tx.clone();
    tauri::async_runtime::spawn_blocking(move || {
        let (reply, rx) = mpsc::sync_channel(1);
        tx.send(Message::Snapshot(reply))
            .map_err(|_| "Phone worker stopped".to_string())?;
        rx.recv_timeout(Duration::from_secs(30))
            .map_err(|_| "Phone worker timed out".to_string())?
    })
    .await
    .map_err(|e| e.to_string())?
}
#[tauri::command]
async fn dispatch(
    action: dto::Action,
    backend: tauri::State<'_, Backend>,
) -> Result<dto::Snapshot, String> {
    let tx = backend.tx.clone();
    tauri::async_runtime::spawn_blocking(move || {
        let (reply, rx) = mpsc::sync_channel(1);
        tx.send(Message::Action(action, reply))
            .map_err(|_| "Phone worker stopped".to_string())?;
        rx.recv_timeout(Duration::from_secs(30))
            .map_err(|_| "Phone worker timed out".to_string())?
    })
    .await
    .map_err(|e| e.to_string())?
}
#[cfg(target_os = "macos")]
#[tauri::command]
async fn import_macos(backend: tauri::State<'_, Backend>) -> Result<serde_json::Value, String> {
    let tx = backend.tx.clone();
    tauri::async_runtime::spawn_blocking(move || {
        let (reply, rx) = mpsc::sync_channel(1);
        tx.send(Message::ImportMacos(reply))
            .map_err(|_| "Phone worker stopped".to_string())?;
        // Native credential prompts can wait for the user. Do not report a timeout while
        // the explicitly requested import is still able to commit afterward.
        rx.recv().map_err(|_| "Import worker stopped".to_string())?
    })
    .await
    .map_err(|e| e.to_string())?
}
#[cfg(not(target_os = "macos"))]
#[tauri::command]
async fn import_macos() -> Result<serde_json::Value, String> {
    Err("Importing the native macOS app is available only on macOS".into())
}
#[cfg(target_os = "macos")]
pub(crate) fn restart_after_import(app: &tauri::AppHandle) {
    EXIT_READY.store(true, Ordering::SeqCst);
    app.restart();
}
#[tauri::command]
async fn contacts_export(backend: tauri::State<'_, Backend>) -> Result<String, String> {
    let tx = backend.tx.clone();
    tauri::async_runtime::spawn_blocking(move || {
        let (reply, rx) = mpsc::sync_channel(1);
        tx.send(Message::Export(reply))
            .map_err(|_| "Phone worker stopped".to_string())?;
        rx.recv_timeout(Duration::from_secs(30))
            .map_err(|_| "Phone worker timed out".to_string())?
    })
    .await
    .map_err(|e| e.to_string())?
}
#[tauri::command]
async fn contacts_export_file(
    app: tauri::AppHandle,
    backend: tauri::State<'_, Backend>,
) -> Result<(), String> {
    let csv = contacts_export(backend).await?;
    tauri::async_runtime::spawn_blocking(move || {
        let Some(file) = app
            .dialog()
            .file()
            .add_filter("CSV", &["csv"])
            .set_file_name("dringg-contacts.csv")
            .blocking_save_file()
        else {
            return Ok(());
        };
        let path = file.into_path().map_err(|e| e.to_string())?;
        let protected = app
            .path()
            .app_data_dir()
            .map_err(|e| e.to_string())?
            .join("contacts.csv");
        contacts_file::write_csv(&path, &csv, Some(&protected)).map_err(|e| e.to_string())
    })
    .await
    .map_err(|e| e.to_string())?
}
#[tauri::command]
async fn reveal_database(app: tauri::AppHandle) -> Result<(), String> {
    use tauri_plugin_opener::OpenerExt;
    let identity = dringg_app_core::platform::AppIdentity::new(Some(&app.config().identifier));
    let path = identity.database_path(&app.path().app_data_dir().map_err(|e| e.to_string())?);
    app.opener()
        .reveal_item_in_dir(path)
        .map_err(|e| e.to_string())
}
#[tauri::command]
async fn open_system_settings(
    app: tauri::AppHandle,
    section: Option<String>,
) -> Result<(), String> {
    #[cfg(any(target_os = "macos", windows))]
    use tauri_plugin_opener::OpenerExt;
    let section = section.as_deref().unwrap_or("microphone");
    if !["microphone", "notifications"].contains(&section) {
        return Err("Unknown system settings section".into());
    }
    #[cfg(target_os = "macos")]
    let url = if section == "notifications" {
        "x-apple.systempreferences:com.apple.Notifications-Settings.extension"
    } else {
        "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone"
    };
    #[cfg(windows)]
    let url = if section == "notifications" {
        "ms-settings:notifications"
    } else {
        "ms-settings:privacy-microphone"
    };
    #[cfg(not(any(target_os = "macos", windows)))]
    {
        let _ = app;
        Err("Permissions are managed by your desktop system settings".into())
    }
    #[cfg(any(target_os = "macos", windows))]
    app.opener()
        .open_url(url, None::<&str>)
        .map_err(|e| e.to_string())
}
fn show_window(app: &tauri::AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.show();
        let _ = w.unminimize();
        let _ = w.set_focus();
    }
}
#[tauri::command]
fn show_main_window(app: tauri::AppHandle, route: String) -> Result<(), String> {
    if !["dial", "calls", "history", "contacts", "settings"].contains(&route.as_str()) {
        return Err("Unknown phone view".into());
    }
    show_window(&app);
    app.emit_to("main", "dringg://navigate", route)
        .map_err(|e| e.to_string())
}
#[tauri::command]
fn show_call_window(app: tauri::AppHandle) -> Result<(), String> {
    let window = app
        .get_webview_window("call")
        .ok_or("Call window unavailable")?;
    window.show().map_err(|e| e.to_string())?;
    window.unminimize().map_err(|e| e.to_string())?;
    window.set_focus().map_err(|e| e.to_string())
}
pub(crate) fn show(app: &tauri::AppHandle, route: &str) {
    if route == "calls" {
        let _ = show_call_window(app.clone());
    } else {
        let _ = show_main_window(app.clone(), route.into());
    }
}
pub(crate) fn request_quit(app: &tauri::AppHandle) {
    if QUITTING.swap(true, Ordering::SeqCst) {
        return;
    }
    let app = app.clone();
    tauri::async_runtime::spawn(async move {
        let backend = app.state::<Backend>();
        let tx = backend.tx.clone();
        let result = tauri::async_runtime::spawn_blocking(move || {
            let (reply, rx) = mpsc::sync_channel(1);
            tx.send(Message::Snapshot(reply)).ok()?;
            rx.recv_timeout(Duration::from_secs(10)).ok()?.ok()
        })
        .await;
        let has_calls = match result {
            Ok(Some(s)) => s.calls.iter().any(|c| !c.ended),
            _ => true,
        };
        if has_calls {
            let dialog_app = app.clone();
            let confirmed = tauri::async_runtime::spawn_blocking(move || {
                dialog_app
                    .dialog()
                    .message("Calls are in progress. Quitting will end them.")
                    .title("Quit Dringg Phone?")
                    .buttons(MessageDialogButtons::OkCancelCustom(
                        "Quit and End Calls".into(),
                        "Cancel".into(),
                    ))
                    .blocking_show()
            })
            .await
            .unwrap_or(false);
            if !confirmed {
                QUITTING.store(false, Ordering::SeqCst);
                return;
            }
        }
        let _ = backend.tx.send(Message::Shutdown);
    });
}
fn build_tray(app: &tauri::AppHandle) -> tauri::Result<()> {
    use tauri::{
        menu::{Menu, MenuItem},
        tray::TrayIconBuilder,
    };
    let open = MenuItem::with_id(app, "open", "Show Dringg Phone", true, None::<&str>)?;
    let settings = MenuItem::with_id(app, "settings", "Settings…", true, None::<&str>)?;
    let quit = MenuItem::with_id(app, "quit", "Quit Dringg Phone", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&open, &settings, &quit])?;
    let mut rgba = vec![0u8; 22 * 22 * 4];
    for y in 3..19 {
        for x in 6..16 {
            if x < 9 || !(6..=15).contains(&y) {
                let i = (y * 22 + x) * 4;
                rgba[i..i + 4].copy_from_slice(&[255, 255, 255, 255]);
            }
        }
    }
    TrayIconBuilder::with_id("phone")
        .icon(tauri::image::Image::new_owned(rgba, 22, 22))
        .icon_as_template(true)
        .tooltip("Dringg Phone")
        .menu(&menu)
        .on_menu_event(|app, e| match e.id.as_ref() {
            "open" => show(app, "calls"),
            "settings" => show(app, "settings"),
            "quit" => request_quit(app),
            id => {
                if let Some((verb, number)) = id.split_once(':') {
                    if let Ok(call_id) = number.parse() {
                        let backend = app.state::<Backend>();
                        match verb {
                            "answer" => backend.send(dto::Action::Answer { call_id }),
                            "hangup" => backend.send(dto::Action::Hangup { call_id }),
                            _ => {}
                        }
                    }
                }
            }
        })
        .build(app)?;
    Ok(())
}
pub(crate) fn update_tray(app: &tauri::AppHandle, state: &dto::Snapshot) {
    use std::sync::{Mutex, OnceLock};
    use tauri::menu::{Menu, MenuItem, PredefinedMenuItem};
    static LAST_MENU: OnceLock<Mutex<String>> = OnceLock::new();
    let Some(tray) = app.tray_by_id("phone") else {
        return;
    };
    let n = state.calls.iter().filter(|c| !c.ended).count();
    let text = if n > 0 {
        format!("Dringg Phone · {n} calls")
    } else {
        format!("Dringg Phone · {} · {} missed", state.network, state.missed)
    };
    let _ = tray.set_tooltip(Some(text));
    let signature = format!(
        "{}:{}:{}:{}",
        state.network,
        state.missed,
        state
            .accounts
            .iter()
            .map(|a| format!("{}:{}", a.title, a.registration))
            .collect::<Vec<_>>()
            .join("|"),
        state
            .calls
            .iter()
            .filter(|c| !c.ended)
            .map(|c| format!("{}:{}:{}", c.id, c.remote, c.state))
            .collect::<Vec<_>>()
            .join("|")
    );
    let mut last = LAST_MENU
        .get_or_init(|| Mutex::new(String::new()))
        .lock()
        .unwrap_or_else(|e| e.into_inner());
    if *last == signature {
        return;
    }
    *last = signature;
    use dringg_app_core::presentation::menu_bar::{AccountHealth, TrayState};
    let accounts: Vec<_> = state
        .accounts
        .iter()
        .filter(|a| a.enabled)
        .map(|a| match a.registration.as_str() {
            "Registered" => AccountHealth::Registered,
            "Failed" => AccountHealth::Failed,
            _ => AccountHealth::Pending,
        })
        .collect();
    let status = TrayState::compute_from(
        &accounts,
        state.calls.iter().any(|c| c.state == "incoming"),
        n > 0,
    );
    let _ = tray.set_icon_with_as_template(
        Some(tauri::image::Image::new_owned(
            dringg_app_platform::tray::icons::rgba(status, 22),
            22,
            22,
        )),
        false,
    );
    let _ = (|| -> tauri::Result<()> {
        let menu = Menu::new(app)?;
        menu.append(&MenuItem::new(
            app,
            format!("Network: {} · {} missed", state.network, state.missed),
            false,
            None::<&str>,
        )?)?;
        for account in &state.accounts {
            menu.append(&MenuItem::new(
                app,
                format!("{} — {}", account.title, account.registration),
                false,
                None::<&str>,
            )?)?;
        }
        for call in state.calls.iter().filter(|c| !c.ended) {
            menu.append(&PredefinedMenuItem::separator(app)?)?;
            menu.append(&MenuItem::new(
                app,
                format!("{} — {}", call.remote, call.state),
                false,
                None::<&str>,
            )?)?;
            if call.state == "incoming" {
                menu.append(&MenuItem::with_id(
                    app,
                    format!("answer:{}", call.id),
                    "Answer",
                    true,
                    None::<&str>,
                )?)?;
            }
            menu.append(&MenuItem::with_id(
                app,
                format!("hangup:{}", call.id),
                if call.state == "incoming" {
                    "Decline"
                } else {
                    "Hang Up"
                },
                true,
                None::<&str>,
            )?)?;
        }
        menu.append(&PredefinedMenuItem::separator(app)?)?;
        for (id, title) in [
            ("open", "Show Dringg Phone"),
            ("settings", "Settings…"),
            ("quit", "Quit Dringg Phone"),
        ] {
            menu.append(&MenuItem::with_id(app, id, title, true, None::<&str>)?)?;
        }
        tray.set_menu(Some(menu))?;
        Ok(())
    })();
}
pub fn run() {
    #[cfg(not(target_os = "macos"))]
    use tauri_plugin_notification::{Action, ActionType, NotificationExt};
    let autostart = tauri_plugin_autostart::Builder::new();
    #[cfg(target_os = "macos")]
    let autostart = autostart.macos_launcher(tauri_plugin_autostart::MacosLauncher::LaunchAgent);
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, _, _| {
            show(app, "calls")
        }))
        .plugin(tauri_plugin_notification::init())
        .plugin(autostart.build())
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_opener::init())
        .plugin(tauri_plugin_clipboard_manager::init())
        .setup(|app| {
            build_tray(app.handle())?;
            let backend = Backend::start(app.handle().clone());
            app.manage(backend.clone());
            #[cfg(not(target_os = "macos"))]
            {
                app.notification()
                    .register_action_types(vec![ActionType::builder("incoming-call")
                        .actions(vec![
                            Action::builder("answer", "Answer").build(),
                            Action::builder("decline", "Decline").build(),
                        ])
                        .build()])?;
                let handle = app.handle().clone();
                app.notification().on_action(move |event| {
                    let call = serde_json::to_value(event).ok().and_then(|v| {
                        v.pointer("/notification/extra/callID")
                            .and_then(|v| v.as_i64())
                            .and_then(|v| i32::try_from(v).ok())
                    });
                    match (event.action_id(), call) {
                        ("answer", Some(call_id)) => backend.send(dto::Action::Answer { call_id }),
                        ("decline", Some(call_id)) => backend.send(dto::Action::Hangup { call_id }),
                        ("tap", _) => {
                            backend.send(dto::Action::ClearMissed);
                            show(&handle, "calls");
                        }
                        _ => {}
                    }
                })?;
            }
            Ok(())
        })
        .on_window_event(|window, event| {
            if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                if window.label() == "call" {
                    let _ = window.hide();
                    return;
                }
                let app = window.app_handle();
                let backend = app.state::<Backend>();
                if backend
                    .preferences
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .keep_running_in_tray
                {
                    let _ = window.hide();
                } else {
                    request_quit(app);
                }
            }
        })
        .invoke_handler(tauri::generate_handler![
            snapshot,
            dispatch,
            contacts_export,
            contacts_export_file,
            import_macos,
            reveal_database,
            open_system_settings,
            copy_address,
            show_call_window,
            show_main_window,
            hosted::hosted_state,
            hosted::hosted_refresh,
            hosted::hosted_select_master
        ])
        .build(tauri::generate_context!())
        .expect("build Dringg Phone")
        .run(|app, event| {
            #[cfg(target_os = "macos")]
            if let tauri::RunEvent::Reopen { .. } = &event {
                show_window(app);
            }
            if let tauri::RunEvent::ExitRequested { api, .. } = event {
                if !EXIT_READY.load(Ordering::SeqCst) {
                    api.prevent_exit();
                    request_quit(app);
                }
            }
        });
}

#[cfg(test)]
mod clipboard_tests {
    use super::validate_copy_address;
    #[test]
    fn rejects_nul_and_bounds_utf8_bytes_before_native_write() {
        assert!(validate_copy_address(&"a".repeat(4096)).is_ok());
        assert!(validate_copy_address(&"a".repeat(4097)).is_err());
        assert!(validate_copy_address(&"€".repeat(1365)).is_ok());
        assert!(validate_copy_address(&"€".repeat(1366)).is_err());
        assert!(validate_copy_address("sip:alice\0@pbx.example").is_err());
    }
}
