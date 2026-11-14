//! Tray icon through `tray-icon` 0.26 (Windows: `Shell_NotifyIconW` + a hidden message-only window on the creating
//! thread; macOS: `NSStatusItem`). Menu = `muda` items with our ids; left click = show the window, right click = menu.
//! The global `TrayIconEvent`/`MenuEvent` handlers run on the main thread (inside the OS message dispatch that GPUI's
//! loop drives) and only call the sink.
//! Verification: TYPE-CHECKED for x86_64-pc-windows-msvc and the macOS host. NEVER RUN: not on Windows (no machine)
//! and deliberately not on macOS (it would add an item to the owner's menu bar).

use super::{command_for, icons, CommandSink, TrayBackend, TrayCommand, TrayEntry, TrayError, TrayView};
use tray_icon::menu::{Menu, MenuEvent, MenuItem, PredefinedMenuItem};
use tray_icon::{Icon, MouseButton, MouseButtonState, TrayIcon, TrayIconBuilder, TrayIconEvent};

const ICON_SIZE: u32 = 32;

struct Backend {
    icon: TrayIcon,
    last: TrayView,
}

fn icon(view: &TrayView) -> Result<Icon, TrayError> {
    Icon::from_rgba(icons::rgba(view.state, ICON_SIZE), ICON_SIZE, ICON_SIZE).map_err(|e| TrayError::Failed(e.to_string()))
}

fn menu(view: &TrayView) -> Menu {
    let m = Menu::new();
    for e in &view.entries {
        let _ = match e {
            TrayEntry::Separator => m.append(&PredefinedMenuItem::separator()),
            TrayEntry::Item { id: Some(id), label } => m.append(&MenuItem::with_id(id.as_str(), label, true, None)),
            TrayEntry::Item { id: None, label } => m.append(&MenuItem::new(label, false, None)),
        };
    }
    m
}

pub(super) fn create(view: &TrayView, sink: CommandSink) -> Result<Box<dyn TrayBackend>, TrayError> {
    let s1 = sink.clone();
    TrayIconEvent::set_event_handler(Some(move |e: TrayIconEvent| {
        if let TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. } = e {
            s1(TrayCommand::ShowWindow);
        }
    }));
    MenuEvent::set_event_handler(Some(move |e: MenuEvent| {
        if let Some(c) = command_for(e.id().as_ref()) {
            sink(c);
        }
    }));
    let icon = TrayIconBuilder::new()
        .with_id("dringg")
        .with_menu(Box::new(menu(view)))
        .with_menu_on_left_click(false)
        .with_tooltip(&view.tooltip)
        .with_icon(icon(view)?)
        .build()
        .map_err(|e| TrayError::Failed(e.to_string()))?;
    Ok(Box::new(Backend { icon, last: view.clone() }))
}

impl TrayBackend for Backend {
    fn update(&mut self, view: &TrayView) {
        if *view == self.last {
            return;
        }
        if view.state != self.last.state {
            if let Ok(i) = icon(view) {
                let _ = self.icon.set_icon(Some(i));
            }
            let _ = self.icon.set_tooltip(Some(&view.tooltip));
        }
        if view.entries != self.last.entries {
            self.icon.set_menu(Some(Box::new(menu(view))));
        }
        self.last = view.clone();
    }
}

impl Drop for Backend {
    fn drop(&mut self) {
        TrayIconEvent::set_event_handler(None::<fn(TrayIconEvent)>);
        MenuEvent::set_event_handler(None::<fn(MenuEvent)>);
    }
}
