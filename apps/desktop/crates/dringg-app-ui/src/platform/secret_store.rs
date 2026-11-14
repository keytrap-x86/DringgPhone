//! `SecretStore` over GPUI's credential API: `App::write_credentials` / `read_credentials` / `delete_credentials`
//! (macOS Keychain internet password, Windows Credential Manager, Linux Secret Service via oo7).
//!
//! The async bridge: GPUI's API needs `&App` (UI thread only) and returns a `Task` that runs on GPUI's background
//! executor, while the core crate's `SecretStore` trait is synchronous and is called by store intents that already run
//! on the intent worker (never on the UI thread). So a call here sends a request over a channel to a foreground task
//! (UI thread), which starts the GPUI credential task, awaits it without blocking the UI thread, and answers on a std
//! channel the worker waits on (bounded by a timeout). Calling it ON the UI thread would deadlock, so that is refused
//! with an error instead.
//!
//! Items are keyed by a URL derived from the identity's credential service plus the account UUID
//! (`org.dringg.phone.desktop.dev.sip/<uuid>`), so dev and production builds never see each other's passwords, and none
//! of them collide with the macOS Swift app's items.

use dringg_app_core::domain::Uuid;
use dringg_app_core::platform::{AppIdentity, SecretStore, SecretStoreError};
use futures::channel::mpsc::{unbounded, UnboundedReceiver, UnboundedSender};
use futures::StreamExt;
use gpui_kit::App;
use std::sync::mpsc;
use std::thread::ThreadId;
use std::time::Duration;

pub enum CredOp {
    Read,
    Write(String),
    Delete,
}

impl CredOp {
    fn name(&self) -> &'static str {
        match self {
            CredOp::Read => "read",
            CredOp::Write(_) => "write",
            CredOp::Delete => "delete",
        }
    }
}

/// One request to the UI-thread side. `reply` gets the password (read) or `None`.
pub struct CredRequest {
    pub url: String,
    pub username: String,
    pub op: CredOp,
    pub reply: mpsc::Sender<Result<Option<String>, String>>,
}

pub struct CredentialSecretStore {
    service: String,
    tx: UnboundedSender<CredRequest>,
    ui_thread: ThreadId,
    timeout: Duration,
}

impl CredentialSecretStore {
    /// The store plus the receiving end (tests drive it by hand; the app uses [`install`](Self::install)).
    pub fn with_channel(identity: &AppIdentity, ui_thread: ThreadId) -> (Self, UnboundedReceiver<CredRequest>) {
        let (tx, rx) = unbounded();
        (CredentialSecretStore { service: identity.credential_service(), tx, ui_thread, timeout: Duration::from_secs(20) }, rx)
    }

    /// Creates the store and starts its UI-thread request handler. Call on the UI thread.
    pub fn install(identity: &AppIdentity, cx: &mut App) -> Self {
        let (store, mut rx) = Self::with_channel(identity, std::thread::current().id());
        cx.spawn(async move |cx| {
            while let Some(req) = rx.next().await {
                let result: Result<Option<String>, String> = match &req.op {
                    CredOp::Read => {
                        let task = cx.update(|cx| cx.read_credentials(&req.url));
                        match task.await {
                            Ok(Some((_, bytes))) => String::from_utf8(bytes).map(Some).map_err(|_| "the saved password is not valid text".to_string()),
                            Ok(None) => Ok(None),
                            Err(e) => Err(e.to_string()),
                        }
                    }
                    CredOp::Write(password) => {
                        let task = cx.update(|cx| cx.write_credentials(&req.url, &req.username, password.as_bytes()));
                        task.await.map(|_| None).map_err(|e| e.to_string())
                    }
                    CredOp::Delete => {
                        let task = cx.update(|cx| cx.delete_credentials(&req.url));
                        task.await.map(|_| None).map_err(|e| e.to_string())
                    }
                };
                let _ = req.reply.send(result);
            }
        })
        .detach();
        store
    }

    /// The credential URL of an account (the item key).
    pub fn url(&self, account: Uuid) -> String {
        format!("{}/{account}", self.service)
    }

    fn call(&self, account: Uuid, op: CredOp) -> Result<Option<String>, SecretStoreError> {
        let name = op.name();
        let err = |message: String| SecretStoreError { operation: name.to_string(), status: None, message };
        if std::thread::current().id() == self.ui_thread {
            return Err(err("the credential store was called on the UI thread (would block it); this is a bug".into()));
        }
        let (reply, wait) = mpsc::channel();
        self.tx
            .unbounded_send(CredRequest { url: self.url(account), username: account.to_string(), op, reply })
            .map_err(|_| err("the app is shutting down".into()))?;
        match wait.recv_timeout(self.timeout) {
            Ok(r) => r.map_err(err),
            Err(_) => Err(err("the credential store did not answer in time".into())),
        }
    }
}

impl SecretStore for CredentialSecretStore {
    fn password(&self, account: Uuid) -> Result<Option<String>, SecretStoreError> {
        self.call(account, CredOp::Read)
    }
    fn set_password(&self, password: &str, account: Uuid) -> Result<(), SecretStoreError> {
        self.call(account, CredOp::Write(password.to_string())).map(|_| ())
    }
    fn delete_password(&self, account: Uuid) -> Result<(), SecretStoreError> {
        // GPUI's delete of a missing item: macOS ignores errSecItemNotFound; treated as success everywhere here.
        self.call(account, CredOp::Delete).map(|_| ())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::HashMap;

    /// The bridge without GPUI: a thread plays the UI side (answers from a map), the test thread is the worker.
    #[test]
    fn bridge_round_trips_and_keys_by_identity() {
        let id = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
        let (store, mut rx) = CredentialSecretStore::with_channel(&id, std::thread::current().id());
        // The "UI thread" is another thread here; calls from the test thread are worker calls... but the test thread is
        // registered as the UI thread, so first prove the guard:
        assert!(store.password(Uuid(1)).unwrap_err().message.contains("UI thread"));
        let (store, rx2) = CredentialSecretStore::with_channel(&id, std::thread::spawn(|| ()).thread().id());
        drop(std::mem::replace(&mut rx, rx2));
        let ui = std::thread::spawn(move || {
            let mut items: HashMap<String, String> = HashMap::new();
            let mut seen = Vec::new();
            loop {
                let req = match rx.try_recv() {
                    Ok(req) => req,
                    Err(futures::channel::mpsc::TryRecvError::Closed) => break,
                    Err(_) => {
                        std::thread::sleep(Duration::from_millis(1));
                        continue;
                    }
                };
                seen.push(req.url.clone());
                let r = match req.op {
                    CredOp::Read => Ok(items.get(&req.url).cloned()),
                    CredOp::Write(p) => {
                        items.insert(req.url.clone(), p);
                        Ok(None)
                    }
                    CredOp::Delete => {
                        items.remove(&req.url);
                        Ok(None)
                    }
                };
                let _ = req.reply.send(r);
            }
            seen
        });
        let a = Uuid(0xabc);
        assert_eq!(store.password(a), Ok(None));
        store.set_password("s3cret", a).unwrap();
        assert_eq!(store.password(a).unwrap().as_deref(), Some("s3cret"));
        store.delete_password(a).unwrap();
        assert_eq!(store.password(a), Ok(None));
        assert_eq!(store.url(a), "org.dringg.phone.desktop.dev.sip/00000000-0000-0000-0000-000000000abc");
        drop(store);
        let seen = ui.join().unwrap();
        assert!(seen.iter().all(|u| u.starts_with("org.dringg.phone.desktop.dev.sip/")));
        assert!(!AppIdentity::production().credential_service().contains(".dev"));
    }
}
