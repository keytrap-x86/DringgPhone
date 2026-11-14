//! Safe Rust binding for the DringgPhone core (C ABI v1, `core/include/dringg/dringg.h`).
//!
//! Spike quality (SPIKE-001): engine lifetime, accounts and calls. Saved accounts,
//! history and audio devices are not wrapped yet.
//!
//! # Lifetime model
//! * All state the C callbacks touch lives in a heap `Callbacks` box whose raw
//!   pointer is the `user_data` of both callbacks. It is freed exactly once, AFTER
//!   `dg_engine_destroy` has returned (no callback can fire afterwards), or right
//!   away when `dg_engine_create` fails.
//! * [`Engine::shutdown`] is the supported way to stop. It is idempotent. It first
//!   takes the handle out under the write lock (waiting for in-flight calls), so
//!   no new `dg_*` call can start, then calls `dg_engine_destroy` WITHOUT holding
//!   the lock: an event handler that calls the engine while shutdown waits for
//!   the event thread gets `ErrorCode::InvalidState` instead of a deadlock.
//! * `shutdown` from inside the event or log handler (the core's own threads)
//!   returns `ErrorCode::InvalidState` and does nothing: destroy joins those
//!   threads. Dropping the last `Engine` handle inside a handler defers the destroy
//!   to a fresh thread; dropping it anywhere else destroys synchronously, so a new
//!   engine can be created right after `drop`.
//!
//! # Threads (Send/Sync reasoning)
//! * The header declares every `dg_*` function thread-safe and callable from any
//!   thread (except destroy, handled above). The only mutable Rust-side state is
//!   the handle slot, guarded by an `RwLock`. Hence `Engine: Send + Sync`.
//! * The event handler is `FnMut(Event) + Send`: it is moved to the core's event
//!   thread and called there serially (a `Mutex` makes that a type-level fact).
//!   The log handler is `Fn(LogLevel, &str) + Send + Sync`: the core calls it from
//!   arbitrary threads, concurrently.
//! * Every string of an event is copied into an owned `String` inside the C
//!   callback; no pointer outlives it. Every field read checks the event's own
//!   `struct_size` first (an older core passes a smaller struct).
//! * The log handler never reaches the engine (it only gets `level, &str`), so it
//!   cannot call a `dg_*` function, which the header forbids.
//! * A panic inside a handler is caught at the FFI boundary and the event dropped;
//!   it never unwinds into C++.

use std::{
    cell::Cell,
    ffi::{c_char, c_void, CStr, CString},
    fmt,
    mem::{offset_of, size_of},
    panic::{catch_unwind, AssertUnwindSafe},
    path::PathBuf,
    ptr,
    sync::{mpsc, Arc, Mutex, RwLock},
};

pub use dringg_sys as sys;
use sys::*;

// ---------------------------------------------------------------------------
// Errors

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ErrorCode {
    InvalidArgument,
    InvalidState,
    NotFound,
    AlreadyExists,
    AbiMismatch,
    Sip,
    Media,
    Storage,
    Limit,
    Internal,
    /// A status this binding does not know (newer core).
    Unknown,
}

impl ErrorCode {
    fn from_raw(s: dg_status) -> Self {
        match s {
            DG_ERR_INVALID_ARG => Self::InvalidArgument,
            DG_ERR_INVALID_STATE => Self::InvalidState,
            DG_ERR_NOT_FOUND => Self::NotFound,
            DG_ERR_ALREADY_EXISTS => Self::AlreadyExists,
            DG_ERR_ABI_MISMATCH => Self::AbiMismatch,
            DG_ERR_SIP => Self::Sip,
            DG_ERR_MEDIA => Self::Media,
            DG_ERR_STORAGE => Self::Storage,
            DG_ERR_LIMIT => Self::Limit,
            DG_ERR_INTERNAL => Self::Internal,
            _ => Self::Unknown,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Error {
    pub code: ErrorCode,
    pub raw_status: i32,
    /// `dg_last_error_message()` of the failing call, or the binding's own text.
    pub message: String,
}

impl Error {
    fn binding(code: ErrorCode, raw_status: i32, message: &str) -> Self {
        Self { code, raw_status, message: message.to_owned() }
    }
    fn shut_down() -> Self {
        Self::binding(ErrorCode::InvalidState, DG_ERR_INVALID_STATE, "engine has been shut down")
    }
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{:?} ({}): {}", self.code, self.raw_status, self.message)
    }
}
impl std::error::Error for Error {}

pub type Result<T> = std::result::Result<T, Error>;

/// Converts a status, reading the thread-local detail message right away.
fn check(status: dg_status) -> Result<()> {
    if status == DG_OK {
        return Ok(());
    }
    let message = unsafe { owned(dg_last_error_message()) };
    Err(Error { code: ErrorCode::from_raw(status), raw_status: status, message })
}

unsafe fn owned(p: *const c_char) -> String {
    if p.is_null() {
        String::new()
    } else {
        CStr::from_ptr(p).to_string_lossy().into_owned()
    }
}

fn cstring(s: &str, what: &str) -> Result<CString> {
    CString::new(s).map_err(|_| {
        Error::binding(ErrorCode::InvalidArgument, DG_ERR_INVALID_ARG, &format!("{what} contains a NUL byte"))
    })
}

fn opt_cstring(s: Option<&str>, what: &str) -> Result<Option<CString>> {
    s.map(|s| cstring(s, what)).transpose()
}

fn ptr_of(s: &Option<CString>) -> *const c_char {
    s.as_ref().map_or(ptr::null(), |c| c.as_ptr())
}

/// A copy of a secret that is zeroed when dropped (best effort; no extra crate).
struct SecretCString(Option<CString>);
impl Drop for SecretCString {
    fn drop(&mut self) {
        if let Some(c) = self.0.take() {
            let mut bytes = c.into_bytes_with_nul();
            for b in bytes.iter_mut() {
                // SAFETY: plain byte writes; volatile so the zeroing is not elided.
                unsafe { ptr::write_volatile(b, 0) };
            }
        }
    }
}

// ---------------------------------------------------------------------------
// Library info

/// `dg_version_string()`.
pub fn version() -> String {
    unsafe { owned(dg_version_string()) }
}

/// `dg_abi_version()` of the linked core.
pub fn abi_version() -> u32 {
    unsafe { dg_abi_version() }
}

// ---------------------------------------------------------------------------
// Value types

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct AccountId(pub i32);
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct CallId(pub i32);

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum LogLevel {
    Error,
    Warn,
    Info,
    Debug,
    Trace,
    Unknown(i32),
}
impl LogLevel {
    fn from_raw(v: i32) -> Self {
        match v {
            DG_LOG_ERROR => Self::Error,
            DG_LOG_WARN => Self::Warn,
            DG_LOG_INFO => Self::Info,
            DG_LOG_DEBUG => Self::Debug,
            DG_LOG_TRACE => Self::Trace,
            v => Self::Unknown(v),
        }
    }
    fn raw(self) -> i32 {
        match self {
            Self::Error => DG_LOG_ERROR,
            Self::Warn => DG_LOG_WARN,
            Self::Info => DG_LOG_INFO,
            Self::Debug => DG_LOG_DEBUG,
            Self::Trace => DG_LOG_TRACE,
            Self::Unknown(v) => v,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Transport {
    Udp,
    Tcp,
    Tls,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RegistrationState {
    None,
    InProgress,
    Registered,
    Failed,
    Unknown(i32),
}
impl RegistrationState {
    fn from_raw(v: i32) -> Self {
        match v {
            DG_REG_NONE => Self::None,
            DG_REG_IN_PROGRESS => Self::InProgress,
            DG_REG_REGISTERED => Self::Registered,
            DG_REG_FAILED => Self::Failed,
            v => Self::Unknown(v),
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CallState {
    Idle,
    Dialing,
    Incoming,
    Ringing,
    Connecting,
    Active,
    Ended,
    Unknown(i32),
}
impl CallState {
    fn from_raw(v: i32) -> Self {
        match v {
            DG_CALL_IDLE => Self::Idle,
            DG_CALL_DIALING => Self::Dialing,
            DG_CALL_INCOMING => Self::Incoming,
            DG_CALL_RINGING => Self::Ringing,
            DG_CALL_CONNECTING => Self::Connecting,
            DG_CALL_ACTIVE => Self::Active,
            DG_CALL_ENDED => Self::Ended,
            v => Self::Unknown(v),
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CallDirection {
    Outgoing,
    Incoming,
    Unknown(i32),
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum MediaState {
    None,
    Active,
    LocalHold,
    RemoteHold,
    Error,
    Unknown(i32),
}
impl MediaState {
    fn from_raw(v: i32) -> Self {
        match v {
            DG_MEDIA_NONE => Self::None,
            DG_MEDIA_ACTIVE => Self::Active,
            DG_MEDIA_LOCAL_HOLD => Self::LocalHold,
            DG_MEDIA_REMOTE_HOLD => Self::RemoteHold,
            DG_MEDIA_ERROR => Self::Error,
            v => Self::Unknown(v),
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TransferState {
    None,
    Requested,
    Accepted,
    Progress,
    Succeeded,
    Failed,
    Unknown(i32),
}
impl TransferState {
    fn from_raw(v: i32) -> Self {
        match v {
            DG_TRANSFER_NONE => Self::None,
            DG_TRANSFER_REQUESTED => Self::Requested,
            DG_TRANSFER_ACCEPTED => Self::Accepted,
            DG_TRANSFER_PROGRESS => Self::Progress,
            DG_TRANSFER_SUCCEEDED => Self::Succeeded,
            DG_TRANSFER_FAILED => Self::Failed,
            v => Self::Unknown(v),
        }
    }
}

/// A core event, fully owned (copied inside the C callback).
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Event {
    Registration { account: AccountId, state: RegistrationState, sip_status: i32, reason: String },
    CallState {
        account: AccountId,
        call: CallId,
        state: CallState,
        direction: CallDirection,
        remote_uri: String,
        sip_status: i32,
        reason: String,
    },
    CallMedia { call: CallId, state: MediaState, srtp_active: bool, codec: String },
    Dtmf { call: CallId, digit: char },
    AudioDevicesChanged,
    CallTransfer { account: AccountId, call: CallId, state: TransferState, sip_status: i32, reason: String },
    HistoryChanged,
    /// An event type this binding does not know (newer core).
    Unknown { event_type: i32 },
}

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct CallStats {
    pub duration_ms: u32,
    pub rx_packets: u64,
    pub tx_packets: u64,
    pub rx_lost: u64,
    pub rx_jitter_usec: u32,
    pub rtt_usec: u32,
}

#[derive(Debug, Clone)]
pub struct EngineConfig {
    pub user_agent: Option<String>,
    pub log_level: LogLevel,
    pub udp_port: u16,
    pub tcp_port: u16,
    /// 1 => no sound device: never opens the microphone (tests, headless, this spike).
    pub null_audio: bool,
    /// Empty => the core reads the system resolvers where it can (see the header).
    pub dns_servers: Vec<String>,
    pub stun_server: Option<String>,
    /// SQLite path for saved accounts / history; `None` disables persistence.
    pub db_path: Option<PathBuf>,
}

impl Default for EngineConfig {
    fn default() -> Self {
        Self {
            user_agent: None,
            log_level: LogLevel::Info,
            udp_port: 0,
            tcp_port: 0,
            null_audio: false,
            dns_servers: Vec::new(),
            stun_server: None,
            db_path: None,
        }
    }
}

#[derive(Clone)]
pub struct AccountConfig {
    pub display_name: Option<String>,
    pub username: String,
    pub domain: String,
    pub auth_username: Option<String>,
    /// Held only for the duration of `add_account` (copied, then zeroed); the core
    /// keeps its own copy in memory.
    pub password: Option<String>,
    pub outbound_proxy: Option<String>,
    pub transport: Transport,
    pub registration_expiry_sec: u32,
    pub register_on_add: bool,
}

impl fmt::Debug for AccountConfig {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("AccountConfig")
            .field("username", &self.username)
            .field("domain", &self.domain)
            .field("password", &self.password.as_ref().map(|_| "<redacted>"))
            .field("transport", &self.transport)
            .finish_non_exhaustive()
    }
}

impl AccountConfig {
    pub fn new(username: impl Into<String>, domain: impl Into<String>) -> Self {
        Self {
            display_name: None,
            username: username.into(),
            domain: domain.into(),
            auth_username: None,
            password: None,
            outbound_proxy: None,
            transport: Transport::Udp,
            registration_expiry_sec: 0,
            register_on_add: true,
        }
    }
}

// ---------------------------------------------------------------------------
// Event decoding (struct_size-checked)

/// Reads the field at `offset` only if the event's own `struct_size` covers it.
/// Never copies the struct as a whole.
///
/// # Safety
/// `p` points to a `dg_event` whose first `struct_size` bytes are readable.
unsafe fn field<T: Copy>(p: *const dg_event, offset: usize, fallback: T) -> T {
    let raw = p as *const u8;
    let size = ptr::read_unaligned(raw.add(offset_of!(dg_event, struct_size)) as *const u32) as usize;
    if size < offset + size_of::<T>() {
        return fallback;
    }
    ptr::read_unaligned(raw.add(offset) as *const T)
}

macro_rules! f {
    ($p:expr, $name:ident, $fallback:expr) => {
        field($p, offset_of!(dg_event, $name), $fallback)
    };
}

/// Decodes a raw core event into an owned [`Event`].
///
/// # Safety
/// `p` points to a `dg_event` valid for `struct_size` bytes whose string
/// pointers (when covered) are NULL or valid NUL-terminated strings.
pub unsafe fn decode_event(p: *const dg_event) -> Event {
    let ty: i32 = f!(p, type_, 0);
    let account = AccountId(f!(p, account_id, 0));
    let call = CallId(f!(p, call_id, 0));
    let sip_status: i32 = f!(p, sip_status, 0);
    let reason = owned(f!(p, reason, ptr::null()));
    match ty {
        DG_EVENT_REG_STATE => Event::Registration {
            account,
            state: RegistrationState::from_raw(f!(p, reg_state, 0)),
            sip_status,
            reason,
        },
        DG_EVENT_CALL_STATE => Event::CallState {
            account,
            call,
            state: CallState::from_raw(f!(p, call_state, 0)),
            direction: match f!(p, direction, 0) {
                DG_DIR_OUTGOING => CallDirection::Outgoing,
                DG_DIR_INCOMING => CallDirection::Incoming,
                v => CallDirection::Unknown(v),
            },
            remote_uri: owned(f!(p, remote_uri, ptr::null())),
            sip_status,
            reason,
        },
        DG_EVENT_CALL_MEDIA => Event::CallMedia {
            call,
            state: MediaState::from_raw(f!(p, media_state, 0)),
            srtp_active: f!(p, srtp_active, 0i32) != 0,
            codec: owned(f!(p, codec, ptr::null())),
        },
        DG_EVENT_DTMF => Event::Dtmf { call, digit: (f!(p, dtmf_digit, 0 as c_char) as u8) as char },
        DG_EVENT_AUDIO_DEVICES_CHANGED => Event::AudioDevicesChanged,
        DG_EVENT_CALL_TRANSFER => Event::CallTransfer {
            account,
            call,
            // Appended field: absent (-> None) when an older core passes a smaller struct.
            state: TransferState::from_raw(f!(p, transfer_state, 0)),
            sip_status,
            reason,
        },
        DG_EVENT_HISTORY_CHANGED => Event::HistoryChanged,
        other => Event::Unknown { event_type: other },
    }
}

// ---------------------------------------------------------------------------
// Callbacks

type EventHandler = Box<dyn FnMut(Event) + Send>;
type LogHandler = Box<dyn Fn(LogLevel, &str) + Send + Sync>;

struct Callbacks {
    on_event: Mutex<EventHandler>,
    on_log: Option<LogHandler>,
}

thread_local! {
    /// True while this thread runs one of our C callbacks (core event/log thread).
    static IN_CORE_CALLBACK: Cell<bool> = const { Cell::new(false) };
}

struct CallbackScope;
impl CallbackScope {
    fn enter() -> Self {
        IN_CORE_CALLBACK.with(|c| c.set(true));
        CallbackScope
    }
}
impl Drop for CallbackScope {
    fn drop(&mut self) {
        IN_CORE_CALLBACK.with(|c| c.set(false));
    }
}

fn in_core_callback() -> bool {
    IN_CORE_CALLBACK.with(|c| c.get())
}

unsafe extern "C" fn event_trampoline(event: *const dg_event, user_data: *mut c_void) {
    if event.is_null() || user_data.is_null() {
        return;
    }
    let _scope = CallbackScope::enter();
    let cbs = &*(user_data as *const Callbacks);
    // Copy everything before the pointer goes away, then hand off.
    let decoded = decode_event(event);
    let _ = catch_unwind(AssertUnwindSafe(|| {
        if let Ok(mut h) = cbs.on_event.lock() {
            h(decoded)
        }
    }));
}

unsafe extern "C" fn log_trampoline(level: dg_log_level, message: *const c_char, user_data: *mut c_void) {
    // Must not call any dg_* function from here: nothing reachable from here can.
    if message.is_null() || user_data.is_null() {
        return;
    }
    let _scope = CallbackScope::enter();
    let cbs = &*(user_data as *const Callbacks);
    if let Some(h) = &cbs.on_log {
        let text = CStr::from_ptr(message).to_string_lossy();
        let _ = catch_unwind(AssertUnwindSafe(|| h(LogLevel::from_raw(level), &text)));
    }
}

// ---------------------------------------------------------------------------
// Engine

struct Handle(*mut dg_engine);
// SAFETY: the core declares every dg_* function callable from any thread; the
// pointer itself is only an opaque token here.
unsafe impl Send for Handle {}
unsafe impl Sync for Handle {}

struct CallbacksPtr(*mut Callbacks);
// SAFETY: Callbacks is Send + Sync (Mutex<FnMut + Send>, Fn + Send + Sync); the
// pointer is only dereferenced by the core's threads and freed once after destroy.
unsafe impl Send for CallbacksPtr {}
unsafe impl Sync for CallbacksPtr {}

struct Inner {
    /// `Some` while the engine is alive. Read lock around every dg_* call.
    slot: RwLock<Option<(Handle, CallbacksPtr)>>,
}

impl Inner {
    fn with<R>(&self, f: impl FnOnce(*mut dg_engine) -> Result<R>) -> Result<R> {
        let guard = self.slot.read().unwrap_or_else(|e| e.into_inner());
        match guard.as_ref() {
            Some((h, _)) => f(h.0),
            None => Err(Error::shut_down()),
        }
    }

    /// Idempotent. Must not run on a core callback thread (checked by callers).
    fn shutdown(&self) {
        let taken = {
            let mut guard = self.slot.write().unwrap_or_else(|e| e.into_inner());
            guard.take()
        };
        // Lock released: a handler calling the engine now gets InvalidState, not a deadlock.
        if let Some((h, cbs)) = taken {
            unsafe {
                let _ = dg_engine_destroy(h.0);
                // No callback fires after destroy returned: free user_data now.
                drop(Box::from_raw(cbs.0));
            }
        }
    }
}

/// The DringgPhone engine. Cheap to clone (`Arc`); the engine is destroyed by
/// [`Engine::shutdown`] or when the last clone is dropped.
#[derive(Clone)]
pub struct Engine {
    inner: Arc<Inner>,
    _owner: Arc<Owner>,
}

/// Destroys the engine when the last `Engine` clone goes.
struct Owner(Arc<Inner>);
impl Drop for Owner {
    fn drop(&mut self) {
        let inner = Arc::clone(&self.0);
        if in_core_callback() {
            // Never destroy on the core's event/log thread (destroy joins it).
            std::thread::spawn(move || inner.shutdown());
        } else {
            inner.shutdown();
        }
    }
}

impl Engine {
    /// Creates the engine. `on_event` runs on the core's event thread, serially, in
    /// order; keep it short (e.g. forward to a channel). `on_log` may run on any core
    /// thread concurrently. At most one engine per process (`AlreadyExists`).
    pub fn new(
        config: &EngineConfig,
        on_event: impl FnMut(Event) + Send + 'static,
        on_log: Option<Box<dyn Fn(LogLevel, &str) + Send + Sync>>,
    ) -> Result<Engine> {
        let ua = opt_cstring(config.user_agent.as_deref(), "user_agent")?;
        let stun = opt_cstring(config.stun_server.as_deref(), "stun_server")?;
        let dns = if config.dns_servers.is_empty() {
            None
        } else {
            Some(cstring(&config.dns_servers.join(","), "dns_servers")?)
        };
        let db = match &config.db_path {
            Some(p) => Some(cstring(
                p.to_str().ok_or_else(|| {
                    Error::binding(ErrorCode::InvalidArgument, DG_ERR_INVALID_ARG, "db_path is not UTF-8")
                })?,
                "db_path",
            )?),
            None => None,
        };

        let has_log = on_log.is_some();
        let cbs = Box::into_raw(Box::new(Callbacks { on_event: Mutex::new(Box::new(on_event)), on_log }));
        let c = dg_engine_config {
            struct_size: size_of::<dg_engine_config>() as u32,
            abi_version: DG_ABI_VERSION,
            user_agent: ptr_of(&ua),
            on_event: Some(event_trampoline),
            event_user_data: cbs as *mut c_void,
            on_log: if has_log { Some(log_trampoline) } else { None },
            log_user_data: cbs as *mut c_void,
            log_level: config.log_level.raw(),
            udp_port: config.udp_port,
            tcp_port: config.tcp_port,
            tls_port: 0,
            enable_tls: 0,
            tls_ca_file: ptr::null(),
            stun_server: ptr_of(&stun),
            null_audio: config.null_audio as i32,
            tls_insecure_skip_verify: 0,
            tls_trust_mode: DG_TLS_TRUST_SYSTEM,
            dns_servers: ptr_of(&dns),
            db_path: ptr_of(&db),
        };
        let mut out: *mut dg_engine = ptr::null_mut();
        let st = unsafe { dg_engine_create(&c, &mut out) };
        if let Err(e) = check(st) {
            // No engine => no callback can ever fire with this user_data.
            unsafe { drop(Box::from_raw(cbs)) };
            return Err(e);
        }
        if out.is_null() {
            unsafe { drop(Box::from_raw(cbs)) };
            return Err(Error::binding(ErrorCode::Internal, DG_ERR_INTERNAL, "dg_engine_create returned no engine"));
        }
        let inner = Arc::new(Inner { slot: RwLock::new(Some((Handle(out), CallbacksPtr(cbs)))) });
        Ok(Engine { _owner: Arc::new(Owner(Arc::clone(&inner))), inner })
    }

    /// Convenience: events into a std channel (single consumer, unbounded).
    pub fn with_channel(config: &EngineConfig) -> Result<(Engine, mpsc::Receiver<Event>)> {
        let (tx, rx) = mpsc::channel();
        let engine = Engine::new(config, move |e| {
            let _ = tx.send(e);
        }, None)?;
        Ok((engine, rx))
    }

    /// Destroys the engine (hangs up, unregisters with a bounded wait, joins core
    /// threads). Idempotent. Returns `InvalidState` without doing anything when
    /// called from the event or log handler.
    pub fn shutdown(&self) -> Result<()> {
        if in_core_callback() {
            return Err(Error::binding(
                ErrorCode::InvalidState,
                DG_ERR_INVALID_STATE,
                "shutdown must not be called from a core callback",
            ));
        }
        self.inner.shutdown();
        Ok(())
    }

    pub fn is_alive(&self) -> bool {
        self.inner.slot.read().map(|g| g.is_some()).unwrap_or(false)
    }

    pub fn handle_network_change(&self) -> Result<()> {
        self.inner.with(|h| check(unsafe { dg_engine_handle_network_change(h) }))
    }

    pub fn add_account(&self, a: &AccountConfig) -> Result<AccountId> {
        let display = opt_cstring(a.display_name.as_deref(), "display_name")?;
        let user = cstring(&a.username, "username")?;
        let domain = cstring(&a.domain, "domain")?;
        let auth = opt_cstring(a.auth_username.as_deref(), "auth_username")?;
        let proxy = opt_cstring(a.outbound_proxy.as_deref(), "outbound_proxy")?;
        let password = SecretCString(opt_cstring(a.password.as_deref(), "password")?);
        let c = dg_account_config {
            struct_size: size_of::<dg_account_config>() as u32,
            display_name: ptr_of(&display),
            username: user.as_ptr(),
            domain: domain.as_ptr(),
            auth_username: ptr_of(&auth),
            password: ptr_of(&password.0),
            outbound_proxy: ptr_of(&proxy),
            transport: match a.transport {
                Transport::Udp => DG_TRANSPORT_UDP,
                Transport::Tcp => DG_TRANSPORT_TCP,
                Transport::Tls => DG_TRANSPORT_TLS,
            },
            srtp: DG_SRTP_DISABLED,
            reg_expiry_sec: a.registration_expiry_sec,
            register_on_add: a.register_on_add as i32,
            srtp_allow_insecure_signaling: 0,
            uuid: ptr::null(),
        };
        let mut id: dg_account_id = 0;
        self.inner.with(|h| check(unsafe { dg_account_add(h, &c, &mut id) }))?;
        Ok(AccountId(id))
    }

    pub fn remove_account(&self, id: AccountId) -> Result<()> {
        self.inner.with(|h| check(unsafe { dg_account_remove(h, id.0) }))
    }

    pub fn set_registered(&self, id: AccountId, registered: bool) -> Result<()> {
        self.inner.with(|h| check(unsafe { dg_account_set_registered(h, id.0, registered as i32) }))
    }

    /// `destination`: a SIP URI or a bare number/user completed with the account's
    /// domain. Events for the new id may arrive before this returns.
    pub fn make_call(&self, account: AccountId, destination: &str) -> Result<CallId> {
        let d = cstring(destination, "destination")?;
        let mut id: dg_call_id = 0;
        self.inner.with(|h| check(unsafe { dg_call_make(h, account.0, d.as_ptr(), &mut id) }))?;
        Ok(CallId(id))
    }

    pub fn answer(&self, call: CallId) -> Result<()> {
        self.inner.with(|h| check(unsafe { dg_call_answer(h, call.0) }))
    }

    /// `sip_status` 0 selects the core's default.
    pub fn hang_up(&self, call: CallId, sip_status: i32) -> Result<()> {
        self.inner.with(|h| check(unsafe { dg_call_hangup(h, call.0, sip_status) }))
    }

    pub fn set_hold(&self, call: CallId, hold: bool) -> Result<()> {
        self.inner.with(|h| check(unsafe { dg_call_set_hold(h, call.0, hold as i32) }))
    }

    pub fn set_mute(&self, call: CallId, mute: bool) -> Result<()> {
        self.inner.with(|h| check(unsafe { dg_call_set_mute(h, call.0, mute as i32) }))
    }

    pub fn send_dtmf(&self, call: CallId, digits: &str) -> Result<()> {
        let d = cstring(digits, "digits")?;
        self.inner.with(|h| check(unsafe { dg_call_send_dtmf(h, call.0, d.as_ptr()) }))
    }

    pub fn transfer(&self, call: CallId, destination: &str) -> Result<()> {
        let d = cstring(destination, "destination")?;
        self.inner.with(|h| check(unsafe { dg_call_transfer(h, call.0, d.as_ptr()) }))
    }

    pub fn call_stats(&self, call: CallId) -> Result<CallStats> {
        let mut s = dg_call_stats { struct_size: size_of::<dg_call_stats>() as u32, ..Default::default() };
        self.inner.with(|h| check(unsafe { dg_call_get_stats(h, call.0, &mut s) }))?;
        Ok(CallStats {
            duration_ms: s.duration_ms,
            rx_packets: s.rx_packets,
            tx_packets: s.tx_packets,
            rx_lost: s.rx_lost,
            rx_jitter_usec: s.rx_jitter_usec,
            rtt_usec: s.rtt_usec,
        })
    }
}

/// Compile-time proof of the Send/Sync claims above.
#[allow(dead_code)]
fn _assert_send_sync() {
    fn is<T: Send + Sync>() {}
    is::<Engine>();
    is::<Event>();
}

#[cfg(test)]
mod tests {
    use super::*;

    fn raw(ty: i32) -> dg_event {
        dg_event {
            struct_size: size_of::<dg_event>() as u32,
            type_: ty,
            account_id: 7,
            call_id: 9,
            reg_state: 0,
            call_state: 0,
            direction: 0,
            media_state: 0,
            sip_status: 202,
            srtp_active: 0,
            dtmf_digit: 0,
            remote_uri: ptr::null(),
            reason: ptr::null(),
            codec: ptr::null(),
            transfer_state: DG_TRANSFER_SUCCEEDED,
        }
    }

    #[test]
    fn decodes_strings_by_copy() {
        let uri = CString::new("sip:600@127.0.0.1").unwrap();
        let mut e = raw(DG_EVENT_CALL_STATE);
        e.call_state = DG_CALL_ACTIVE;
        e.remote_uri = uri.as_ptr();
        let d = unsafe { decode_event(&e) };
        drop(uri); // the decoded event owns its copy
        match d {
            Event::CallState { state: CallState::Active, remote_uri, call: CallId(9), .. } => {
                assert_eq!(remote_uri, "sip:600@127.0.0.1")
            }
            other => panic!("{other:?}"),
        }
    }

    #[test]
    fn appended_field_absent_in_older_smaller_struct() {
        let mut e = raw(DG_EVENT_CALL_TRANSFER);
        e.struct_size = offset_of!(dg_event, transfer_state) as u32; // an older core's struct
        assert!(matches!(
            unsafe { decode_event(&e) },
            Event::CallTransfer { state: TransferState::None, sip_status: 202, .. }
        ));
        e.struct_size = size_of::<dg_event>() as u32;
        assert!(matches!(unsafe { decode_event(&e) }, Event::CallTransfer { state: TransferState::Succeeded, .. }));
    }

    #[test]
    fn truncated_struct_never_reads_past_struct_size() {
        // Only struct_size + type are "valid": everything else must fall back.
        let mut e = raw(DG_EVENT_REG_STATE);
        e.struct_size = 8;
        e.reason = 0x1 as *const c_char; // would crash if it were read
        assert_eq!(
            unsafe { decode_event(&e) },
            Event::Registration {
                account: AccountId(0),
                state: RegistrationState::None,
                sip_status: 0,
                reason: String::new()
            }
        );
    }

    #[test]
    fn unknown_values_are_tolerated() {
        let e = raw(99);
        assert_eq!(unsafe { decode_event(&e) }, Event::Unknown { event_type: 99 });
        let mut e = raw(DG_EVENT_REG_STATE);
        e.reg_state = 42;
        assert!(matches!(
            unsafe { decode_event(&e) },
            Event::Registration { state: RegistrationState::Unknown(42), .. }
        ));
    }

    #[test]
    fn password_is_redacted_in_debug() {
        let mut a = AccountConfig::new("1002", "127.0.0.1");
        a.password = Some("hunter2".into());
        assert!(!format!("{a:?}").contains("hunter2"));
    }
}
