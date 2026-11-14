use std::collections::BTreeSet;
use std::sync::Mutex;

/// Whether the machine has a usable network path, as far as the OS reports it.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum NetworkStatus {
    Online,
    Offline,
}

/// The kind of the preferred interface of a path.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum InterfaceKind {
    Wifi,
    Wired,
    Cellular,
    Loopback,
    Other,
}

/// The parts of a network path the app cares about. Interface NAMES are used only to compare two snapshots and are
/// never logged. No addresses, no SSIDs.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct NetworkPathSnapshot {
    pub satisfied: bool,
    pub primary: Option<InterfaceKind>,
    pub interface_names: BTreeSet<String>,
    pub supports_ipv4: bool,
    pub supports_ipv6: bool,
}

impl NetworkPathSnapshot {
    pub fn new(satisfied: bool) -> Self {
        NetworkPathSnapshot {
            satisfied,
            primary: None,
            interface_names: BTreeSet::new(),
            supports_ipv4: true,
            supports_ipv6: true,
        }
    }
    pub fn status(&self) -> NetworkStatus {
        if self.satisfied {
            NetworkStatus::Online
        } else {
            NetworkStatus::Offline
        }
    }
}

/// OS source of path updates (NetworkManager D-Bus / `INetworkListManager` / ...). Callbacks may arrive on any thread.
pub trait NetworkPathSource: Send + Sync {
    fn start(&self, callback: Box<dyn Fn(NetworkPathSnapshot) + Send + Sync>);
    fn stop(&self);
}

/// OS source of "the machine woke from sleep" notifications.
pub trait WakeSource: Send + Sync {
    fn start(&self, callback: Box<dyn Fn() + Send + Sync>);
    fn stop(&self);
}

type PathCb = Box<dyn Fn(NetworkPathSnapshot) + Send + Sync>;

/// Fake path source: tests call `emit`.
#[derive(Default)]
pub struct FakeNetworkPathSource {
    cb: Mutex<Option<PathCb>>,
}

impl FakeNetworkPathSource {
    pub fn new() -> Self {
        Self::default()
    }
    pub fn emit(&self, s: NetworkPathSnapshot) {
        if let Ok(g) = self.cb.lock() {
            if let Some(cb) = g.as_ref() {
                cb(s);
            }
        }
    }
    pub fn is_started(&self) -> bool {
        self.cb.lock().map(|g| g.is_some()).unwrap_or(false)
    }
}

impl NetworkPathSource for FakeNetworkPathSource {
    fn start(&self, callback: PathCb) {
        if let Ok(mut g) = self.cb.lock() {
            *g = Some(callback);
        }
    }
    fn stop(&self) {
        if let Ok(mut g) = self.cb.lock() {
            *g = None;
        }
    }
}

/// Fake wake source: tests call `fire`.
#[derive(Default)]
pub struct FakeWakeSource {
    cb: Mutex<Option<Box<dyn Fn() + Send + Sync>>>,
}

impl FakeWakeSource {
    pub fn new() -> Self {
        Self::default()
    }
    pub fn fire(&self) {
        if let Ok(g) = self.cb.lock() {
            if let Some(cb) = g.as_ref() {
                cb();
            }
        }
    }
    pub fn is_started(&self) -> bool {
        self.cb.lock().map(|g| g.is_some()).unwrap_or(false)
    }
}

impl WakeSource for FakeWakeSource {
    fn start(&self, callback: Box<dyn Fn() + Send + Sync>) {
        if let Ok(mut g) = self.cb.lock() {
            *g = Some(callback);
        }
    }
    fn stop(&self) {
        if let Ok(mut g) = self.cb.lock() {
            *g = None;
        }
    }
}
