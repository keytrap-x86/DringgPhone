//! The engine handle: creation, shutdown, event delivery, accounts, calls.
//! Audio devices live in `audio.rs`, saved accounts and history in `storage.rs`.

use std::{
    cell::Cell,
    ffi::{c_char, c_void, CStr, CString},
    mem::size_of,
    panic::{catch_unwind, AssertUnwindSafe},
    path::Path,
    ptr,
    sync::{mpsc, Arc, Mutex, MutexGuard, RwLock, Weak},
};

use dringg_sys::*;

use crate::{
    error::{check, Error, ErrorCode, Result},
    event::{decode_event, Event},
    fixed::cstring,
    types::*,
};

/// Log sink: `(level, message)`. Called from arbitrary core threads, possibly
/// concurrently. It cannot reach the engine (the header forbids `dg_*` calls from the log
/// callback: they return `InvalidState`); messages never contain passwords.
pub type LogHandler = Box<dyn Fn(LogLevel, &str) + Send + Sync>;
type EventHandler = Box<dyn FnMut(Event) + Send>;

// ---------------------------------------------------------------------------
// State the C callbacks touch

/// Everything the C callbacks reach. Shared (`Arc`): the C side owns one strong count, whose
/// raw pointer is the `user_data` of both callbacks and is released exactly once, AFTER
/// `dg_engine_destroy` returned (no callback can fire afterwards), or right away when
/// `dg_engine_create` failed; `Inner` owns another, so `subscribe`/`set_event_handler` can
/// use the callbacks WITHOUT holding the slot lock (see `Inner::callbacks`).
struct Callbacks {
    /// The installed handler. Locked for the duration of each call, so the handler is
    /// invoked serially even though a `Mutex` is not strictly needed (the core calls from
    /// one thread): it makes `FnMut + Send` sufficient as a type-level fact.
    handler: Mutex<Option<EventHandler>>,
    /// Channel subscribers; a dropped receiver is removed on the next event.
    subscribers: Mutex<Vec<mpsc::Sender<Event>>>,
    on_log: Option<LogHandler>,
}

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    // A handler panic is caught inside the critical section, so poisoning cannot normally
    // happen; if it ever does, keep delivering rather than going silent.
    m.lock().unwrap_or_else(|e| e.into_inner())
}

impl Callbacks {
    /// Runs on the core's event thread. Order: channel subscribers first (in subscription
    /// order), then the handler; the next event is not delivered before this returns.
    fn deliver(&self, event: Event) {
        {
            let mut subs = lock(&self.subscribers);
            if !subs.is_empty() {
                subs.retain(|tx| tx.send(event.clone()).is_ok());
            }
        }
        if let Some(h) = lock(&self.handler).as_mut() {
            // A panic must never unwind into C++. The event is lost, later ones still arrive.
            let _ = catch_unwind(AssertUnwindSafe(|| h(event)));
        }
    }
}

thread_local! {
    /// True while this thread runs one of our C callbacks (a core event/log thread).
    static IN_CORE_CALLBACK: Cell<bool> = const { Cell::new(false) };
}

/// Marks the thread as "inside a core callback"; restores the previous value on drop (a log
/// callback can run nested inside an event callback on the same thread).
struct CallbackScope(bool);
impl CallbackScope {
    fn enter() -> Self {
        CallbackScope(IN_CORE_CALLBACK.with(|c| c.replace(true)))
    }
}
impl Drop for CallbackScope {
    fn drop(&mut self) {
        IN_CORE_CALLBACK.with(|c| c.set(self.0));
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
    // SAFETY: user_data is the Callbacks box, alive until after dg_engine_destroy returned.
    let cbs = &*(user_data as *const Callbacks);
    // Copy everything out of the event before it goes away; then hand off.
    let _ = catch_unwind(AssertUnwindSafe(|| cbs.deliver(decode_event(event))));
}

unsafe extern "C" fn log_trampoline(level: dg_log_level, message: *const c_char, user_data: *mut c_void) {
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
// Handle slot

struct Handle(*mut dg_engine);
// SAFETY: the core declares every dg_* function callable from any thread; the pointer is
// only an opaque token here. See the module comment of lib.rs.
unsafe impl Send for Handle {}
unsafe impl Sync for Handle {}

/// The strong count the C side owns (`Arc::into_raw`), released after destroy.
struct CRef(*const Callbacks);
// SAFETY: Callbacks is Send + Sync (Mutex<..Send>, Fn + Send + Sync); the pointer is only
// dereferenced by the core's threads (as `user_data`) and released once, after destroy.
unsafe impl Send for CRef {}
unsafe impl Sync for CRef {}

struct Live {
    handle: Handle,
    cbs: Arc<Callbacks>,
    c_ref: CRef,
}

struct Inner {
    /// `Some` while the engine is alive. Read lock around every `dg_*` call.
    slot: RwLock<Option<Live>>,
    /// Held for the whole of a shutdown, so a concurrent second `shutdown()` returns only
    /// after the engine is really gone.
    gate: Mutex<()>,
}

impl Inner {
    /// Runs `f` with the live handle under the read lock (shutdown cannot destroy it
    /// meanwhile). `f` must do exactly one `dg_*` call and `check` it before returning.
    pub(crate) fn with<R>(&self, f: impl FnOnce(*mut dg_engine) -> Result<R>) -> Result<R> {
        let guard = self.slot.read().unwrap_or_else(|e| e.into_inner());
        match guard.as_ref() {
            Some(live) => f(live.handle.0),
            None => Err(Error::shut_down()),
        }
    }

    /// The callbacks, taken under the read lock and used AFTER releasing it: operations that
    /// may wait for the running event handler must not hold the slot lock, or a handler that
    /// calls the engine (read lock) while `shutdown` waits for the write lock would deadlock
    /// against them.
    fn callbacks(&self) -> Result<Arc<Callbacks>> {
        let guard = self.slot.read().unwrap_or_else(|e| e.into_inner());
        guard.as_ref().map(|l| Arc::clone(&l.cbs)).ok_or_else(Error::shut_down)
    }

    /// Idempotent. Never call on a core callback thread (callers check).
    fn shutdown(&self) {
        let _gate = self.gate.lock().unwrap_or_else(|e| e.into_inner());
        let taken = self.slot.write().unwrap_or_else(|e| e.into_inner()).take();
        // The slot lock is released here: a handler calling the engine now gets
        // InvalidState instead of deadlocking against the destroy that joins its thread.
        if let Some(live) = taken {
            // SAFETY: the handle was live and nobody else holds it any more.
            let _ = unsafe { dg_engine_destroy(live.handle.0) };
            // No callback fires after destroy returned: release the C side's count, drop the
            // handler and close every subscriber channel (also when another thread still holds
            // a clone of the Arc).
            drop(unsafe { Arc::from_raw(live.c_ref.0) });
            let old = lock(&live.cbs.handler).take();
            lock(&live.cbs.subscribers).clear();
            drop(old); // outside the locks: its destructor may run arbitrary code
        }
    }
}

/// Destroys the engine when the last `Engine` clone goes.
struct Owner(Arc<Inner>);
impl Drop for Owner {
    fn drop(&mut self) {
        let inner = Arc::clone(&self.0);
        if in_core_callback() {
            // Never destroy on the core's event/log thread (destroy joins it): hand off.
            std::thread::spawn(move || inner.shutdown());
        } else {
            inner.shutdown();
        }
    }
}

// ---------------------------------------------------------------------------
// Engine

/// The DringgPhone engine: a cheap-to-clone (`Arc`), `Send + Sync` handle usable from any
/// thread. The engine is destroyed by [`Engine::shutdown`] or when the last clone is
/// dropped. See the crate docs for the lifetime and threading rules.
///
/// Every method that talks to the core **returns when the core's engine thread has
/// processed the request** (the header: functions block until the engine thread executed
/// the request, but never on network round-trips or on opening the sound device; those
/// outcomes arrive later as events). After `shutdown` every call fails with
/// `InvalidState`.
#[derive(Clone)]
pub struct Engine {
    inner: Arc<Inner>,
    owner: Arc<Owner>,
}

impl std::fmt::Debug for Engine {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("Engine").field("alive", &self.is_alive()).finish()
    }
}

/// A non-owning reference to an [`Engine`]. An event handler that needs the engine (to
/// answer a call, say) should capture one of these, not an `Engine` clone: the handler is
/// owned by the engine, so a clone inside it would keep the engine alive forever (until an
/// explicit `shutdown`).
#[derive(Clone)]
pub struct WeakEngine {
    inner: Weak<Inner>,
    owner: Weak<Owner>,
}

impl WeakEngine {
    /// `None` once the last `Engine` handle is gone.
    pub fn upgrade(&self) -> Option<Engine> {
        Some(Engine { inner: self.inner.upgrade()?, owner: self.owner.upgrade()? })
    }
}

fn path_str<'a>(p: &'a Path, what: &str) -> Result<&'a str> {
    p.to_str().ok_or_else(|| Error::invalid_argument(format!("{what} is not valid UTF-8")))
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
                // SAFETY: plain byte write; volatile so the zeroing is not elided.
                unsafe { ptr::write_volatile(b, 0) };
            }
        }
    }
}

impl Engine {
    /// Creates the engine and installs `on_event` as the event handler.
    ///
    /// `on_event` runs on the core's dedicated event thread, one event at a time, in the
    /// order events occurred (never on a SIP/audio thread, never on your UI thread: marshal
    /// there; keep it short, e.g. forward to a channel). It may call any `Engine` method
    /// except `shutdown`/`set_event_handler` (those return `InvalidState` there). A panic in
    /// it is caught; that event is lost. `on_log` may run on any core thread concurrently.
    ///
    /// At most one engine per process: a second one while another is alive (or still being
    /// destroyed by a deferred drop) fails with `AlreadyExists`.
    ///
    /// Returns when the core's engine thread has created the engine (opening the database
    /// included; no network, no sound device).
    pub fn new(
        config: &EngineConfig,
        on_event: impl FnMut(Event) + Send + 'static,
        on_log: Option<LogHandler>,
    ) -> Result<Engine> {
        Self::create(config, Some(Box::new(on_event)), None, on_log)
    }

    /// Creates the engine with events delivered into a std channel (unbounded, ordered).
    /// The receiver supports `recv`, `try_recv` and `recv_timeout`, and reports
    /// `Disconnected` after `shutdown`. More receivers: [`Engine::subscribe`]; a callback
    /// additionally: [`Engine::set_event_handler`]; all on this same engine.
    pub fn with_channel(config: &EngineConfig) -> Result<(Engine, mpsc::Receiver<Event>)> {
        Self::with_channel_and_log(config, None)
    }

    /// [`Engine::with_channel`] plus a log sink.
    pub fn with_channel_and_log(
        config: &EngineConfig,
        on_log: Option<LogHandler>,
    ) -> Result<(Engine, mpsc::Receiver<Event>)> {
        let (tx, rx) = mpsc::channel();
        let engine = Self::create(config, None, Some(tx), on_log)?;
        Ok((engine, rx))
    }

    fn create(
        config: &EngineConfig,
        handler: Option<EventHandler>,
        subscriber: Option<mpsc::Sender<Event>>,
        on_log: Option<LogHandler>,
    ) -> Result<Engine> {
        let ua = opt_cstring(config.user_agent.as_deref(), "user_agent")?;
        let stun = opt_cstring(config.stun_server.as_deref(), "stun_server")?;
        let ca = match &config.tls_ca_file {
            Some(p) => Some(cstring(path_str(p, "tls_ca_file")?, "tls_ca_file")?),
            None => None,
        };
        let dns = if config.dns_servers.is_empty() {
            None
        } else {
            Some(cstring(&config.dns_servers.join(","), "dns_servers")?)
        };
        let db = match &config.db_path {
            Some(p) => Some(cstring(path_str(p, "db_path")?, "db_path")?),
            None => None,
        };

        let has_log = on_log.is_some();
        let cbs = Arc::new(Callbacks {
            handler: Mutex::new(handler),
            subscribers: Mutex::new(subscriber.into_iter().collect()),
            on_log,
        });
        let c_ref = Arc::into_raw(Arc::clone(&cbs));
        let mut c = dg_engine_config::default(); // struct_size = size_of::<dg_engine_config>()
        c.abi_version = DG_ABI_VERSION;
        c.user_agent = ptr_of(&ua);
        c.on_event = Some(event_trampoline);
        c.event_user_data = c_ref as *mut c_void;
        c.on_log = if has_log { Some(log_trampoline) } else { None };
        c.log_user_data = c_ref as *mut c_void;
        c.log_level = config.log_level.raw();
        c.udp_port = config.udp_port;
        c.tcp_port = config.tcp_port;
        c.tls_port = config.tls_port;
        c.enable_tls = config.enable_tls as i32;
        c.tls_ca_file = ptr_of(&ca);
        c.stun_server = ptr_of(&stun);
        c.null_audio = config.null_audio as i32;
        c.tls_insecure_skip_verify = config.tls_insecure_skip_verify as i32;
        c.tls_trust_mode = config.tls_trust_mode.raw();
        c.dns_servers = ptr_of(&dns);
        c.db_path = ptr_of(&db);
        c.audio_session_mode = config.audio_session_mode.raw();

        let mut out: *mut dg_engine = ptr::null_mut();
        // SAFETY: `c` and the C strings it points to outlive the call; `cbs` outlives the engine.
        let st = unsafe { dg_engine_create(&c, &mut out) };
        if let Err(e) = check(st) {
            // No engine => no callback can ever fire with this user_data again.
            drop(unsafe { Arc::from_raw(c_ref) });
            return Err(e);
        }
        if out.is_null() {
            drop(unsafe { Arc::from_raw(c_ref) });
            return Err(Error::binding(ErrorCode::Internal, "dg_engine_create returned no engine"));
        }
        let inner = Arc::new(Inner {
            slot: RwLock::new(Some(Live { handle: Handle(out), cbs, c_ref: CRef(c_ref) })),
            gate: Mutex::new(()),
        });
        Ok(Engine { owner: Arc::new(Owner(Arc::clone(&inner))), inner })
    }

    /// One `dg_*` call under the read lock (see `Inner::with`).
    pub(crate) fn with<R>(&self, f: impl FnOnce(*mut dg_engine) -> Result<R>) -> Result<R> {
        self.inner.with(f)
    }

    /// A non-owning reference, for capturing in event handlers.
    pub fn downgrade(&self) -> WeakEngine {
        WeakEngine { inner: Arc::downgrade(&self.inner), owner: Arc::downgrade(&self.owner) }
    }

    /// Hangs up all calls, unregisters all accounts (bounded wait), stops all core threads
    /// and destroys the engine. Blocks until that is done. Idempotent and safe from any
    /// thread: a concurrent second call waits for the first. After it returns no callback
    /// fires, every subscriber channel is closed and every further call fails with
    /// `InvalidState`.
    ///
    /// **Never from the event or log handler** (destroy joins those threads): there it does
    /// nothing and returns `InvalidState`.
    pub fn shutdown(&self) -> Result<()> {
        if in_core_callback() {
            return Err(Error::binding(ErrorCode::InvalidState, "shutdown must not be called from a core callback"));
        }
        self.inner.shutdown();
        Ok(())
    }

    /// `false` after `shutdown`.
    pub fn is_alive(&self) -> bool {
        self.inner.slot.read().map(|g| g.is_some()).unwrap_or(false)
    }

    /// Adds a channel subscriber: a new receiver of all events from now on (events already
    /// delivered are not replayed). Any number of receivers may exist next to the handler.
    /// Fails with `InvalidState` after `shutdown`.
    pub fn subscribe(&self) -> Result<mpsc::Receiver<Event>> {
        let (tx, rx) = mpsc::channel();
        let cbs = self.inner.callbacks()?;
        lock(&cbs.subscribers).push(tx);
        Ok(rx)
    }

    /// Installs (replaces) the event callback; see [`Engine::new`] for where and how it
    /// runs. Replacing is atomic between two events. Blocks while the old handler is
    /// running. Returns `InvalidState` when called from the event/log handler itself.
    pub fn set_event_handler(&self, handler: impl FnMut(Event) + Send + 'static) -> Result<()> {
        self.swap_handler(Some(Box::new(handler)))
    }

    /// Removes the event callback (channel subscribers are unaffected).
    pub fn clear_event_handler(&self) -> Result<()> {
        self.swap_handler(None)
    }

    fn swap_handler(&self, h: Option<EventHandler>) -> Result<()> {
        if in_core_callback() {
            return Err(Error::binding(
                ErrorCode::InvalidState,
                "the event handler cannot be replaced from inside a core callback",
            ));
        }
        let cbs = self.inner.callbacks()?;
        let old = std::mem::replace(&mut *lock(&cbs.handler), h);
        drop(old); // outside every lock: its destructor may run arbitrary code
        Ok(())
    }

    /// Opts into global SIP own presence and local DND. Call before adding accounts when
    /// restoring a saved policy. Acceptance is local; server PUBLISH support is asynchronous.
    pub fn set_availability(&self, availability: Availability) -> Result<()> {
        // SAFETY: the handle is live under with(); C validates the raw enum.
        self.with(|h| check(unsafe { dg_engine_set_availability(h, availability.raw()) }))
    }

    /// Tells the core the host's IP connectivity changed (interface up/down, Wi-Fi <->
    /// cellular, new address or default route, wake from sleep). Returns at once; the
    /// recovery runs on the engine thread 500 ms later and bursts are merged: system DNS
    /// re-read (when no `dns_servers` were given), registration retries reset, sockets
    /// re-created, accounts re-register (`InProgress`, then `Registered`/`Failed`), then
    /// each active call gets a re-INVITE; a call without media 15 s after that ends with
    /// 408 "no media after network change".
    pub fn handle_network_change(&self) -> Result<()> {
        self.with(|h| check(unsafe { dg_engine_handle_network_change(h) }))
    }

    // ---- accounts --------------------------------------------------------------------

    /// Adds a live account. Returns when the engine thread created it (a registration, if
    /// requested, proceeds asynchronously: `Event::Registration`). Events for the new id
    /// may be delivered BEFORE this returns. Validation errors (`InvalidArgument`) carry the
    /// core's message. Saved accounts never create live accounts: the app adds the live
    /// account itself, with the password from the OS secret store.
    pub fn add_account(&self, a: &AccountConfig) -> Result<AccountId> {
        let display = opt_cstring(a.display_name.as_deref(), "display_name")?;
        let user = cstring(&a.username, "username")?;
        let domain = cstring(&a.domain, "domain")?;
        let auth = opt_cstring(a.auth_username.as_deref(), "auth_username")?;
        let proxy = opt_cstring(a.outbound_proxy.as_deref(), "outbound_proxy")?;
        let password = SecretCString(opt_cstring(a.password.as_deref(), "password")?);
        let uuid = opt_cstring(a.uuid.as_deref(), "uuid")?;
        let pn_provider = opt_cstring(a.push.as_ref().map(|p| p.provider.as_str()), "push.provider")?;
        let pn_param = opt_cstring(a.push.as_ref().and_then(|p| p.param.as_deref()), "push.param")?;
        let pn_prid = opt_cstring(a.push.as_ref().map(|p| p.prid.as_str()), "push.prid")?;
        let mut c = dg_account_config::default();
        c.display_name = ptr_of(&display);
        c.username = user.as_ptr();
        c.domain = domain.as_ptr();
        c.auth_username = ptr_of(&auth);
        c.password = ptr_of(&password.0);
        c.outbound_proxy = ptr_of(&proxy);
        c.transport = a.transport.raw();
        c.srtp = a.srtp.raw();
        c.reg_expiry_sec = a.registration_expiry_sec;
        c.register_on_add = a.register_on_add as i32;
        c.srtp_allow_insecure_signaling = a.srtp_allow_insecure_signaling as i32;
        c.uuid = ptr_of(&uuid);
        c.push_provider = ptr_of(&pn_provider);
        c.push_param = ptr_of(&pn_param);
        c.push_prid = ptr_of(&pn_prid);
        let mut id: dg_account_id = 0;
        self.with(|h| check(unsafe { dg_account_add(h, &c, &mut id) }))?;
        Ok(AccountId(id))
    }

    /// Unregisters (best effort) and removes the account; its calls are ended.
    pub fn remove_account(&self, id: AccountId) -> Result<()> {
        self.with(|h| check(unsafe { dg_account_remove(h, id.0) }))
    }
    pub fn remove_account_if_idle(&self, id: AccountId) -> Result<()> {
        self.with(|h| check(unsafe { dg_account_remove_if_idle(h, id.0) }))
    }

    /// Observes SIP presence through the configured account (bounded by MAX_PRESENCE_SUBSCRIPTIONS).
    /// Status arrives as Event::Presence; an initial Unknown event may arrive before this returns.
    pub fn subscribe_presence(&self, account: AccountId, destination: &str) -> Result<PresenceId> {
        let destination = cstring(destination, "destination")?;
        let mut id: dg_presence_id = 0;
        self.with(|h| check(unsafe { dg_presence_subscribe(h, account.0, destination.as_ptr(), &mut id) }))?;
        Ok(PresenceId(id))
    }

    /// Stops monitoring. Ignore queued events for subscriptions your application has released.
    /// Local retirement is immediate; the core retries failed native cleanup privately. Account removal also stops monitoring.
    pub fn unsubscribe_presence(&self, subscription: PresenceId) -> Result<()> {
        self.with(|h| check(unsafe { dg_presence_unsubscribe(h, subscription.0) }))
    }

    /// Starts (`true`) or stops (`false`) registration. A new attempt also clears a
    /// 401/403/407 failure, which the core does not retry by itself.
    pub fn set_registered(&self, id: AccountId, registered: bool) -> Result<()> {
        self.with(|h| check(unsafe { dg_account_set_registered(h, id.0, registered as i32) }))
    }

    // ---- calls -------------------------------------------------------------------------

    /// Places a call. `destination` is a SIP URI (`"sip:bob@example.com"`) or a bare
    /// number/user completed with the account's domain; calls on a TCP/TLS account always
    /// use that transport. At most [`MAX_CALLS`] live calls (`Limit`). Events for the new id
    /// may be delivered before this returns. Returns once the INVITE is queued; the outcome
    /// arrives as events.
    ///
    /// **Audio focus** (identical on every platform): at most one call, the focused one, is
    /// connected to the sound device. A call placed with `make_call` takes the focus when its
    /// media starts (early media included) or it is answered, not while merely dialling; the
    /// other ACTIVE calls are then put on local hold automatically (`Event::CallMedia`
    /// `LocalHold`). Ending the focused call resumes nothing: the user picks the next call.
    pub fn make_call(&self, account: AccountId, destination: &str) -> Result<CallId> {
        let d = cstring(destination, "destination")?;
        let mut id: dg_call_id = 0;
        self.with(|h| check(unsafe { dg_call_make(h, account.0, d.as_ptr(), &mut id) }))?;
        Ok(CallId(id))
    }

    /// Answers an unanswered incoming call (`InvalidState` otherwise). The call takes the
    /// audio focus: other ACTIVE calls are put on hold. A merely ringing incoming call (call
    /// waiting) never takes the focus.
    pub fn answer(&self, call: CallId) -> Result<()> {
        self.with(|h| check(unsafe { dg_call_answer(h, call.0) }))
    }

    /// Ends or rejects a call. `sip_status` 0 selects the core's default (486/603 for an
    /// unanswered incoming call, normal clearing otherwise). Does not resume any held call.
    pub fn hang_up(&self, call: CallId, sip_status: i32) -> Result<()> {
        self.with(|h| check(unsafe { dg_call_hangup(h, call.0, sip_status) }))
    }

    /// ACTIVE calls only (`InvalidState` otherwise). `true`: local hold (re-INVITE
    /// sendonly; a no-op if already held). `false`: resume AND take the audio focus, which
    /// puts the other ACTIVE calls on hold. The outcome is reported by `Event::CallMedia`; a
    /// rejected request leaves the media as it was.
    pub fn set_hold(&self, call: CallId, hold: bool) -> Result<()> {
        self.with(|h| check(unsafe { dg_call_set_hold(h, call.0, hold as i32) }))
    }

    /// Per call: stops sending the microphone to this call only. Survives focus changes.
    pub fn set_mute(&self, call: CallId, mute: bool) -> Result<()> {
        self.with(|h| check(unsafe { dg_call_set_mute(h, call.0, mute as i32) }))
    }

    /// `digits`: `[0-9*#A-D]+`, sent as RFC 4733 telephone-events to the call given by id,
    /// focused or not (`InvalidState` unless its media is ACTIVE).
    pub fn send_dtmf(&self, call: CallId, digits: &str) -> Result<()> {
        let d = cstring(digits, "digits")?;
        self.with(|h| check(unsafe { dg_call_send_dtmf(h, call.0, d.as_ptr()) }))
    }

    /// RTP statistics of a call.
    pub fn statistics(&self, call: CallId) -> Result<CallStats> {
        let mut s = dg_call_stats::default();
        self.with(|h| check(unsafe { dg_call_get_stats(h, call.0, &mut s) }))?;
        Ok(CallStats {
            duration_ms: s.duration_ms,
            rx_packets: s.rx_packets,
            tx_packets: s.tx_packets,
            rx_lost: s.rx_lost,
            rx_jitter_usec: s.rx_jitter_usec,
            rtt_usec: s.rtt_usec,
        })
    }

    /// Alias of [`Engine::statistics`].
    pub fn call_stats(&self, call: CallId) -> Result<CallStats> {
        self.statistics(call)
    }

    /// Blind (unattended) transfer: asks the peer of `call` to call `destination` (RFC 3515
    /// REFER). Same destination rules as `make_call` (`InvalidArgument` otherwise, nothing
    /// is sent). The call must be ACTIVE, focused or held, with no transfer of it in
    /// progress (`InvalidState`). The core does not hold the call first: call
    /// `set_hold(call, true)` beforehand if the peer should not hear the hand-over.
    ///
    /// `Ok` means the REFER was sent and `Event::CallTransfer { Requested }` is queued (it
    /// may be delivered before this returns). Then, as events:
    /// * `Accepted`, `Progress` (may repeat when the status changes, at most 8 times);
    /// * `Succeeded`: our leg ends, `CallState { Ended }` follows exactly once (the core
    ///   hangs up itself if the peer does not send BYE within about 2 s);
    /// * `Failed`: `sip_status` is the REFER's final status (>= 300), the NOTIFY's sipfrag
    ///   status, or 0 (no final status in time, 90 s, or our call ended first; `reason`
    ///   says which). The call stays as it was and may be resumed or transferred again;
    /// * **outcome unknown**: if our call ends after the transfer was accepted
    ///   (`Accepted`/`Progress` seen), no further transfer event is reported, the call simply
    ///   ends; the transferee proceeds on its own and a peer that hangs up right after
    ///   accepting is usually completing the transfer. Nothing about the transfer follows
    ///   `Ended`.
    ///
    /// Only the transferor role exists: incoming REFER / INVITE with Replaces are declined.
    pub fn transfer(&self, call: CallId, destination: &str) -> Result<()> {
        let d = cstring(destination, "destination")?;
        self.with(|h| check(unsafe { dg_call_transfer(h, call.0, d.as_ptr()) }))
    }

    pub fn transfer_attended(&self, call: CallId, consultation: CallId) -> Result<()> {
        self.with(|h| check(unsafe { dg_call_transfer_attended(h, call.0, consultation.0) }))
    }
}

/// Compile-time proof of the Send/Sync claims of the module comment.
#[allow(dead_code)]
fn _assert_send_sync() {
    fn is<T: Send + Sync>() {}
    is::<Engine>();
    is::<WeakEngine>();
    is::<Event>();
    is::<Callbacks>();
    let _ = size_of::<Engine>();
}
