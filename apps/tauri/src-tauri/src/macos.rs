//! macOS framework bridge. The Swift side owns OS objects; callbacks hold registry IDs,
//! never pointers into Rust allocations. Removing an ID makes every late callback inert.
use crate::{dto, worker::Backend};
use dringg_app_core::{
    i18n::{t, Msg},
    platform::*,
    presentation::notifications::{decide_presentation, PresentationDecision},
};
use serde::Deserialize;
use std::{
    collections::{BTreeSet, HashMap},
    ffi::{c_char, c_void, CStr, CString},
    sync::{
        atomic::{AtomicU64, AtomicUsize, Ordering},
        mpsc, Arc, Mutex, OnceLock,
    },
    time::Duration,
};
use tauri::{AppHandle, Manager};

type PathCallback = Box<dyn Fn(NetworkPathSnapshot) + Send + Sync>;
type WakeCallback = Box<dyn Fn() + Send + Sync>;
struct SourceCallbacks {
    path: PathCallback,
    wake: WakeCallback,
}
struct NotificationCallbacks {
    app: AppHandle,
    prefs: Arc<Mutex<dto::Preferences>>,
}
enum Callback {
    Sources(Arc<SourceCallbacks>),
    Audio(Arc<WakeCallback>),
    Notifications(Arc<NotificationCallbacks>),
    Authorization(mpsc::SyncSender<NotificationAuthorization>),
}
static NEXT_TOKEN: AtomicU64 = AtomicU64::new(1);
static CALLBACKS: OnceLock<Mutex<HashMap<u64, Callback>>> = OnceLock::new();
fn callbacks() -> std::sync::MutexGuard<'static, HashMap<u64, Callback>> {
    CALLBACKS
        .get_or_init(Mutex::default)
        .lock()
        .unwrap_or_else(|e| e.into_inner())
}
fn register(callback: Callback) -> u64 {
    let token = NEXT_TOKEN.fetch_add(1, Ordering::Relaxed);
    callbacks().insert(token, callback);
    token
}

extern "C" {
    fn dringg_macos_sources_start(
        token: u64,
        callback: extern "C" fn(u64, i32, *const c_char),
    ) -> *mut c_void;
    fn dringg_macos_sources_stop(handle: *mut c_void);
    fn dringg_macos_notifications_start(
        token: u64,
        action: extern "C" fn(u64, i32, i32),
        policy: extern "C" fn(u64, i32, bool, bool) -> i32,
        answer: *const c_char,
        decline: *const c_char,
    ) -> *mut c_void;
    fn dringg_macos_notifications_post(handle: *mut c_void, json: *const c_char);
    fn dringg_macos_notifications_remove(handle: *mut c_void, json: *const c_char);
    fn dringg_macos_notifications_authorization(
        handle: *mut c_void,
        request: bool,
        query: u64,
        callback: extern "C" fn(u64, i32),
    );
    fn dringg_macos_notifications_stop(
        handle: *mut c_void,
        query: u64,
        callback: extern "C" fn(u64, i32),
    );
}

#[derive(Deserialize)]
struct PathSnapshot {
    satisfied: bool,
    primary: Option<String>,
    names: Vec<String>,
    ipv4: bool,
    ipv6: bool,
}
impl From<PathSnapshot> for NetworkPathSnapshot {
    fn from(path: PathSnapshot) -> Self {
        Self {
            satisfied: path.satisfied,
            primary: path.primary.map(|kind| match kind.as_str() {
                "wifi" => InterfaceKind::Wifi,
                "wired" => InterfaceKind::Wired,
                "cellular" => InterfaceKind::Cellular,
                "loopback" => InterfaceKind::Loopback,
                _ => InterfaceKind::Other,
            }),
            interface_names: path.names.into_iter().collect::<BTreeSet<_>>(),
            supports_ipv4: path.ipv4,
            supports_ipv6: path.ipv6,
        }
    }
}
extern "C" fn source_event(token: u64, event: i32, json: *const c_char) {
    let callback = match callbacks().get(&token) {
        Some(Callback::Sources(callback)) => callback.clone(),
        _ => return,
    };
    if event == 1 {
        (callback.wake)();
    } else if event == 0 && !json.is_null() {
        // SAFETY: Swift borrows a valid NUL-terminated UTF-8 buffer for this synchronous callback.
        let json = unsafe { CStr::from_ptr(json) };
        if let Ok(path) = serde_json::from_slice::<PathSnapshot>(json.to_bytes()) {
            (callback.path)(path.into());
        }
    }
}

pub struct MacSources {
    handle: AtomicUsize,
    token: u64,
}
pub fn start_sources(path: PathCallback, wake: WakeCallback) -> MacSources {
    let token = register(Callback::Sources(Arc::new(SourceCallbacks { path, wake })));
    // SAFETY: The bridge retains its source object; stop consumes that ownership exactly once.
    let handle = unsafe { dringg_macos_sources_start(token, source_event) } as usize;
    MacSources {
        handle: AtomicUsize::new(handle),
        token,
    }
}
impl MacSources {
    pub fn stop(&self) {
        // Deregister first: queued callbacks cannot access retired Rust handlers.
        callbacks().remove(&self.token);
        let handle = self.handle.swap(0, Ordering::AcqRel);
        if handle != 0 {
            // SAFETY: swap gives this caller the unique retained Swift handle, and stop drains main-queue work.
            unsafe { dringg_macos_sources_stop(handle as *mut c_void) };
        }
    }
}
impl Drop for MacSources {
    fn drop(&mut self) {
        self.stop();
    }
}

extern "C" {
    fn dringg_macos_audio_start(token: u64, callback: extern "C" fn(u64)) -> *mut c_void;
    fn dringg_macos_audio_stop(handle: *mut c_void) -> i32;
    fn dringg_macos_set_dock_badge(count: u64);
}

pub struct MacAudioSource {
    handle: AtomicUsize,
    token: u64,
}
pub fn start_audio(callback: WakeCallback) -> MacAudioSource {
    let token = register(Callback::Audio(Arc::new(callback)));
    // SAFETY: The bridge retains the listener owner and returns null after rolling back
    // any partial failure. Only this RAII owner may consume the returned handle.
    let handle = unsafe { dringg_macos_audio_start(token, audio_changed) } as usize;
    if handle == 0 {
        callbacks().remove(&token);
    }
    MacAudioSource {
        handle: AtomicUsize::new(handle),
        token,
    }
}
impl MacAudioSource {
    pub fn is_available(&self) -> bool {
        self.handle.load(Ordering::Acquire) != 0
    }
    pub fn stop(&self) {
        callbacks().remove(&self.token);
        let handle = self.handle.swap(0, Ordering::AcqRel);
        if handle != 0 {
            // SAFETY: Atomic swap grants unique ownership; stop unregisters all CoreAudio
            // listeners on their serial queue and cancels/drains pending debounce work.
            let _ = unsafe { dringg_macos_audio_stop(handle as *mut c_void) };
        }
    }
}
impl Drop for MacAudioSource {
    fn drop(&mut self) {
        self.stop();
    }
}
extern "C" fn audio_changed(token: u64) {
    let callback = match callbacks().get(&token) {
        Some(Callback::Audio(callback)) => callback.clone(),
        _ => return,
    };
    callback();
}

/// Call only when the missed-call count changes. AppKit updates are scheduled on its main actor.
pub fn set_dock_badge(count: usize) {
    // SAFETY: This bridge receives a plain count and never borrows Rust memory.
    unsafe { dringg_macos_set_dock_badge(count.min(99) as u64) };
}

pub struct NativeNotifications {
    handle: Mutex<usize>,
    token: u64,
    state: Arc<NotificationCallbacks>,
}
impl NativeNotifications {
    pub fn new(app: AppHandle, prefs: Arc<Mutex<dto::Preferences>>) -> Self {
        let state = Arc::new(NotificationCallbacks { app, prefs });
        let token = register(Callback::Notifications(state.clone()));
        let answer = CString::new(t(Msg::Answer)).expect("localized action has no NUL");
        let decline = CString::new(t(Msg::Decline)).expect("localized action has no NUL");
        // SAFETY: Swift copies both borrowed strings and retains the returned object. It can only
        // call static callback functions with an opaque integer token, which is checked on every call.
        let handle = unsafe {
            dringg_macos_notifications_start(
                token,
                notification_action,
                notification_policy,
                answer.as_ptr(),
                decline.as_ptr(),
            )
        } as usize;
        Self {
            handle: Mutex::new(handle),
            token,
            state,
        }
    }
    /// Closes native delivery before exiting even when the notification worker is awaiting
    /// a permission prompt. Each FFI use holds this mutex only until Swift has copied its
    /// input; authorization waits hold no handle lock. Late jobs see zero and do nothing.
    pub fn shutdown(&self) -> bool {
        let mut guard = self.handle.lock().unwrap_or_else(|e| e.into_inner());
        let handle = std::mem::take(&mut *guard);
        if handle == 0 {
            callbacks().remove(&self.token);
            return true;
        }
        let (tx, rx) = mpsc::sync_channel(1);
        let query = register(Callback::Authorization(tx));
        // SAFETY: The mutex grants unique ownership of the retained Swift object. Stop
        // closes its delegate and retracts notifications; the acknowledgement follows any
        // already-in-flight add completion and its final retraction.
        unsafe {
            dringg_macos_notifications_stop(handle as *mut c_void, query, authorization_reply)
        };
        drop(guard);
        let complete = rx.recv_timeout(Duration::from_secs(2)).is_ok();
        callbacks().remove(&query);
        callbacks().remove(&self.token);
        complete
    }
    fn authorization_status(&self, request: bool) -> NotificationAuthorization {
        let handle = self.handle.lock().unwrap_or_else(|e| e.into_inner());
        if *handle == 0 {
            return NotificationAuthorization::Unavailable;
        }
        let (tx, rx) = mpsc::sync_channel(1);
        let query = register(Callback::Authorization(tx));
        // SAFETY: self retains a live native handle. The query registry independently owns the
        // reply channel and is removed on completion or timeout, so late replies are harmless.
        unsafe {
            dringg_macos_notifications_authorization(
                *handle as *mut c_void,
                request,
                query,
                authorization_reply,
            )
        };
        drop(handle);
        // These methods are called by the notification worker, never the webview/event thread.
        let status = rx
            .recv_timeout(if request {
                Duration::from_secs(30)
            } else {
                Duration::from_secs(2)
            })
            .unwrap_or(NotificationAuthorization::NotDetermined);
        callbacks().remove(&query);
        status
    }
}
impl Notifier for NativeNotifications {
    fn authorization(&self) -> NotificationAuthorization {
        self.authorization_status(false)
    }
    fn request_authorization(&self) -> NotificationAuthorization {
        self.authorization_status(true)
    }
    fn post(&self, content: &NotificationContent) {
        let handle = self.handle.lock().unwrap_or_else(|e| e.into_inner());
        if *handle == 0 {
            return;
        }
        let prefs = self.state.prefs.lock().unwrap_or_else(|e| e.into_inner());
        if (content.kind == NotificationKind::IncomingCall && !prefs.incoming_notifications)
            || (content.kind == NotificationKind::MissedCall && !prefs.missed_notifications)
        {
            return;
        }
        drop(prefs);
        let json = serde_json::json!({ "identifier": content.identifier, "title": content.title,
            "body": content.body, "category": content.category(), "call": content.call.0,
            "passive": content.level == NotificationLevel::Passive });
        if let Ok(json) = CString::new(json.to_string()) {
            // SAFETY: Swift copies the JSON synchronously; self owns the native handle.
            unsafe { dringg_macos_notifications_post(*handle as *mut c_void, json.as_ptr()) };
        }
    }
    fn remove(&self, identifiers: &[String]) {
        let handle = self.handle.lock().unwrap_or_else(|e| e.into_inner());
        if *handle == 0 {
            return;
        }
        if let Ok(json) = CString::new(serde_json::json!(identifiers).to_string()) {
            // SAFETY: Swift copies the JSON synchronously; self owns the native handle.
            unsafe { dringg_macos_notifications_remove(*handle as *mut c_void, json.as_ptr()) };
        }
    }
}
impl Drop for NativeNotifications {
    fn drop(&mut self) {
        self.shutdown();
    }
}

fn notification_state(token: u64) -> Option<Arc<NotificationCallbacks>> {
    match callbacks().get(&token) {
        Some(Callback::Notifications(state)) => Some(state.clone()),
        _ => None,
    }
}
extern "C" fn notification_action(token: u64, action: i32, call_id: i32) {
    let Some(state) = notification_state(token) else {
        return;
    };
    let Some(backend) = state.app.try_state::<Backend>() else {
        return;
    };
    match action {
        0 => backend.send(dto::Action::Answer { call_id }),
        1 => backend.send(dto::Action::Hangup { call_id }),
        2 => {
            backend.send(dto::Action::ClearMissed);
            crate::show(&state.app, "calls");
        }
        _ => {}
    }
}
extern "C" fn notification_policy(token: u64, kind: i32, active: bool, key: bool) -> i32 {
    let Some(state) = notification_state(token) else {
        return 0;
    };
    let kind = if kind == 0 {
        NotificationKind::IncomingCall
    } else {
        NotificationKind::MissedCall
    };
    let prefs = state.prefs.lock().unwrap_or_else(|e| e.into_inner());
    if (kind == NotificationKind::IncomingCall && !prefs.incoming_notifications)
        || (kind == NotificationKind::MissedCall && !prefs.missed_notifications)
    {
        return 0;
    }
    match decide_presentation(kind, active, key) {
        PresentationDecision::Suppress => 0,
        PresentationDecision::ShowBannerAndSound | PresentationDecision::ShowQuietly => 1,
    }
}
extern "C" fn authorization_reply(query: u64, status: i32) {
    if let Some(Callback::Authorization(tx)) = callbacks().remove(&query) {
        let status = match status {
            1 => NotificationAuthorization::Authorized,
            2 => NotificationAuthorization::Denied,
            _ => NotificationAuthorization::NotDetermined,
        };
        let _ = tx.send(status);
    }
}

/// Reads only the fixed production-native preference allowlist. The bridge never opens
/// Keychain entries or modifies the original application's data.
pub fn migration_preferences() -> Result<Option<String>, String> {
    extern "C" {
        fn dringg_macos_migration_preferences() -> *mut c_char;
        fn dringg_macos_free_string(value: *mut c_char);
    }
    // SAFETY: The bridge returns either null or an owned strdup() buffer. We copy the
    // NUL-terminated UTF-8 JSON, then release it with the matching native allocator.
    let pointer = unsafe { dringg_macos_migration_preferences() };
    if pointer.is_null() {
        return Err("Native preferences could not be read within the size limit".into());
    }
    let value = unsafe { CStr::from_ptr(pointer) }
        .to_str()
        .map(str::to_owned)
        .map_err(|_| "Native preferences are not valid UTF-8".to_string());
    unsafe { dringg_macos_free_string(pointer) };
    value.map(Some)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn framework_snapshot_preserves_native_path_fields() {
        let input = r#"{"satisfied":true,"primary":"wired","names":["en1","en0","en1"],"ipv4":false,"ipv6":true}"#;
        let path: NetworkPathSnapshot = serde_json::from_str::<PathSnapshot>(input).unwrap().into();
        assert!(path.satisfied);
        assert_eq!(path.primary, Some(InterfaceKind::Wired));
        assert_eq!(
            path.interface_names,
            BTreeSet::from(["en0".into(), "en1".into()])
        );
        assert!(!path.supports_ipv4);
        assert!(path.supports_ipv6);
    }
    #[test]
    fn callbacks_after_source_retirement_are_inert() {
        use std::sync::atomic::AtomicBool;
        let called = Arc::new(AtomicBool::new(false));
        let capture = called.clone();
        let token = register(Callback::Sources(Arc::new(SourceCallbacks {
            path: Box::new(|_| panic!("retired path callback")),
            wake: Box::new(move || {
                capture.store(true, Ordering::Relaxed);
            }),
        })));
        source_event(token, 1, std::ptr::null());
        assert!(called.swap(false, Ordering::Relaxed));
        callbacks().remove(&token);
        source_event(token, 1, std::ptr::null());
        source_event(token, 0, std::ptr::null());
        assert!(!called.load(Ordering::Relaxed));
    }
    #[test]
    fn callbacks_after_audio_retirement_are_inert() {
        use std::sync::atomic::AtomicBool;
        let called = Arc::new(AtomicBool::new(false));
        let capture = called.clone();
        let token = register(Callback::Audio(Arc::new(Box::new(move || {
            capture.store(true, Ordering::Relaxed);
        }))));
        audio_changed(token);
        assert!(called.swap(false, Ordering::Relaxed));
        callbacks().remove(&token);
        audio_changed(token);
        assert!(!called.load(Ordering::Relaxed));
    }
    #[test]
    fn authorization_completion_is_one_shot_and_late_reply_is_safe() {
        let (tx, rx) = mpsc::sync_channel(1);
        let query = register(Callback::Authorization(tx));
        authorization_reply(query, 1);
        authorization_reply(query, 2);
        assert_eq!(rx.recv().unwrap(), NotificationAuthorization::Authorized);
        let (tx, rx) = mpsc::sync_channel(1);
        let query = register(Callback::Authorization(tx));
        callbacks().remove(&query);
        authorization_reply(query, 1);
        assert!(rx.recv().is_err());
    }
}
