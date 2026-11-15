//! Linux tray through `ksni` 0.3 (StatusNotifierItem + com.canonical.dbusmenu on the session bus; zbus with async-io;
//! no GTK). `spawn` registers with `org.kde.StatusNotifierWatcher`; when no watcher/host exists it fails and we report
//! [`TrayError::NoHost`]. ksni runs its own service thread; menu activations run there and only call the sink;
//! `update` (from the UI thread) blocks briefly on ksni's handle.
//! Verification: TYPE-CHECKED for x86_64/aarch64-unknown-linux-gnu; RUN in the Linux container against a minimal
//! StatusNotifierWatcher on a private session bus (see README for exactly what ran).

use super::{command_for, icons, CommandSink, TrayBackend, TrayCommand, TrayEntry, TrayError, TrayView};
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::platform::AppIdentity;
use dringg_app_core::tr;
use dringg_app_core::presentation::menu_bar::TrayState;
use ksni::blocking::TrayMethods;
use ksni::menu::StandardItem;

struct DringgTray {
    id: String,
    view: TrayView,
    sink: CommandSink,
}

/// ksni labels treat `_` as an access-key marker: shown literally when doubled.
fn label(s: &str) -> String {
    s.replace('_', "__")
}

impl ksni::Tray for DringgTray {
    fn id(&self) -> String {
        self.id.clone()
    }
    fn title(&self) -> String {
        "Dringg Phone".into()
    }
    fn category(&self) -> ksni::Category {
        ksni::Category::Communications
    }
    fn status(&self) -> ksni::Status {
        if self.view.state == TrayState::Incoming {
            ksni::Status::NeedsAttention
        } else {
            ksni::Status::Active
        }
    }
    fn icon_pixmap(&self) -> Vec<ksni::Icon> {
        [22u32, 32, 48].iter().map(|&s| ksni::Icon { width: s as i32, height: s as i32, data: icons::argb_be(self.view.state, s) }).collect()
    }
    fn attention_icon_pixmap(&self) -> Vec<ksni::Icon> {
        self.icon_pixmap()
    }
    fn tool_tip(&self) -> ksni::ToolTip {
        ksni::ToolTip { title: self.view.tooltip.clone(), ..Default::default() }
    }
    fn activate(&mut self, _x: i32, _y: i32) {
        (self.sink)(TrayCommand::ShowWindow);
    }
    fn menu(&self) -> Vec<ksni::MenuItem<Self>> {
        self.view
            .entries
            .iter()
            .map(|e| match e {
                TrayEntry::Separator => ksni::MenuItem::Separator,
                TrayEntry::Item { id, label: text } => {
                    let cmd = id.as_deref().and_then(command_for);
                    StandardItem {
                        label: label(text),
                        enabled: cmd.is_some(),
                        activate: Box::new(move |t: &mut DringgTray| {
                            if let Some(c) = cmd {
                                (t.sink)(c);
                            }
                        }),
                        ..Default::default()
                    }
                    .into()
                }
            })
            .collect()
    }
    fn watcher_offline(&self, _reason: ksni::OfflineReason) -> bool {
        true // keep the service: a host may come back (e.g. the panel restarts)
    }
}

struct Backend {
    handle: ksni::blocking::Handle<DringgTray>,
    last: TrayView,
}

pub(super) fn create(identity: &AppIdentity, view: &TrayView, sink: CommandSink) -> Result<Box<dyn TrayBackend>, TrayError> {
    let tray = DringgTray { id: identity.app_id().to_string(), view: view.clone(), sink };
    match tray.spawn() {
        Ok(handle) => Ok(Box::new(Backend { handle, last: view.clone() })),
        Err(ksni::Error::Dbus(e)) => Err(TrayError::NoHost(tr!(Msg::TrayNoDbus, detail = e))),
        Err(ksni::Error::Watcher(e)) => Err(TrayError::NoHost(tr!(Msg::TrayNoHostDetail, detail = e))),
        Err(ksni::Error::WontShow) => Err(TrayError::NoHost(t(Msg::TrayNoHost))),
        Err(e) => Err(TrayError::Failed(e.to_string())),
    }
}

impl TrayBackend for Backend {
    fn update(&mut self, view: &TrayView) {
        if *view == self.last {
            return;
        }
        let v = view.clone();
        self.handle.update(move |t| t.view = v);
        self.last = view.clone();
    }
}

impl Drop for Backend {
    fn drop(&mut self) {
        let _ = self.handle.shutdown();
    }
}

#[cfg(test)]
mod tests {
    #[test]
    fn underscores_are_shown_literally() {
        assert_eq!(super::label("a_b"), "a__b");
    }
}
