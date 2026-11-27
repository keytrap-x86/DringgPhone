//! The shared desktop worker owns credential proof and HTTPS; IPC receives observations only.
use crate::{services::NativeSecrets, worker::Message};
use dringg_app_core::{intents::Store, platform::SecretStore};
pub use dringg_app_realtime::View;
use std::sync::{mpsc, Arc, Mutex};
use tauri::{AppHandle, Emitter};

pub type Starter = Box<dyn FnOnce(AppHandle, String, Arc<Store>, mpsc::Sender<Message>) + Send>;
#[derive(Clone, Default)]
pub struct Client(Arc<Mutex<Option<dringg_app_realtime::Client>>>);
impl Client {
    pub fn new() -> (Self, Starter) {
        let client = Self::default();
        let starter = client.clone();
        (
            client,
            Box::new(move |app, _, store, tx| {
                let secrets: Arc<dyn SecretStore> = Arc::new(NativeSecrets {
                    service: store.identity().credential_service(),
                });
                let shared = dringg_app_realtime::Client::start(
                    store,
                    secrets,
                    Arc::new(move |routes| {
                        let (reply, rx) = mpsc::sync_channel(1);
                        tx.send(Message::HostedRoutes(routes, reply))
                            .map_err(|_| "Native routing unavailable")?;
                        rx.recv_timeout(std::time::Duration::from_secs(28))
                            .map_err(|_| "Native routing unavailable")?
                    }),
                    Arc::new(move |view| {
                        let _ = app.emit("dringg://hosted", view);
                    }),
                );
                *starter.0.lock().unwrap_or_else(|e| e.into_inner()) = Some(shared);
            }),
        )
    }
    pub fn view(&self) -> View {
        self.0
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .as_ref()
            .map(|c| c.view())
            .unwrap_or_default()
    }
    pub fn stop(&self) {
        let client = self.0.lock().unwrap_or_else(|e| e.into_inner()).clone();
        if let Some(client) = client {
            client.stop_and_withdraw();
        }
    }
    fn refresh(&self) {
        if let Some(client) = self.0.lock().unwrap_or_else(|e| e.into_inner()).as_ref() {
            client.refresh();
        }
    }
    fn select(
        &self,
        local_id: &str,
        mode: dringg_app_realtime::SelectionMode,
    ) -> Result<View, String> {
        let id = dringg_app_core::domain::Uuid::parse(local_id).ok_or("Invalid account ID")?;
        self.0
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .as_ref()
            .ok_or("Real time unavailable")?
            .select(id, mode)
    }
}
#[tauri::command]
pub fn hosted_state(backend: tauri::State<'_, crate::worker::Backend>) -> View {
    backend.hosted.view()
}
#[tauri::command]
pub fn hosted_refresh(backend: tauri::State<'_, crate::worker::Backend>) {
    backend.hosted.refresh();
}
#[tauri::command]
pub fn hosted_select_master(
    backend: tauri::State<'_, crate::worker::Backend>,
    local_id: String,
    mode: dringg_app_realtime::SelectionMode,
) -> Result<View, String> {
    backend.hosted.select(&local_id, mode)
}
