//! Windows network facts and change notifications.
//!
//! OS APIs (windows-sys, iphlpapi): `GetAdaptersAddresses(AF_UNSPEC, GAA_FLAG_INCLUDE_GATEWAYS | SKIP_ANYCAST |
//! SKIP_MULTICAST)` for interface type, oper status, default gateways, metrics and DNS servers;
//! `NotifyIpInterfaceChange` + `NotifyUnicastIpAddressChange` (callbacks on a system thread; they only wake our worker
//! thread, which waits 500 ms for the burst to settle, re-reads the adapters and reports a changed snapshot);
//! `CancelMibChangeNotify2` on stop (it waits for running callbacks).
//! Verification: TYPE-CHECKED for x86_64-pc-windows-msvc only. UNVERIFIED AT RUNTIME.

use super::{snapshot_from, InterfaceFacts};
use dringg_app_core::platform::{InterfaceKind, NetworkPathSnapshot, NetworkPathSource};
use std::net::{IpAddr, Ipv4Addr, Ipv6Addr};
use std::sync::mpsc;
use std::sync::{Arc, Mutex};
use std::time::Duration;
use windows_sys::Win32::Foundation::{ERROR_BUFFER_OVERFLOW, ERROR_SUCCESS, HANDLE};
use windows_sys::Win32::NetworkManagement::IpHelper::{
    CancelMibChangeNotify2, GetAdaptersAddresses, NotifyIpInterfaceChange, NotifyUnicastIpAddressChange, GAA_FLAG_INCLUDE_GATEWAYS,
    GAA_FLAG_SKIP_ANYCAST, GAA_FLAG_SKIP_MULTICAST, IF_TYPE_ETHERNET_CSMACD, IF_TYPE_IEEE80211, IF_TYPE_SOFTWARE_LOOPBACK,
    IP_ADAPTER_ADDRESSES_LH, MIB_IPINTERFACE_ROW, MIB_NOTIFICATION_TYPE, MIB_UNICASTIPADDRESS_ROW,
};
use windows_sys::Win32::NetworkManagement::Ndis::IfOperStatusUp;
use windows_sys::Win32::Networking::WinSock::{AF_INET, AF_INET6, AF_UNSPEC, SOCKADDR_IN, SOCKADDR_IN6, SOCKET_ADDRESS};

/// IF_TYPE_WWANPP / IF_TYPE_WWANPP2 (mobile broadband).
const IF_TYPE_WWANPP: u32 = 243;
const IF_TYPE_WWANPP2: u32 = 244;

/// One adapter as far as the app cares.
#[derive(Clone, Debug)]
pub struct Adapter {
    pub facts: InterfaceFacts,
    pub dns: Vec<IpAddr>,
}

fn sockaddr_ip(a: &SOCKET_ADDRESS) -> Option<IpAddr> {
    if a.lpSockaddr.is_null() {
        return None;
    }
    // SAFETY: `lpSockaddr` points into the adapter buffer, valid while it lives; the family tells the real type and
    // the length is checked before the cast.
    unsafe {
        match (*a.lpSockaddr).sa_family {
            AF_INET if a.iSockaddrLength as usize >= std::mem::size_of::<SOCKADDR_IN>() => {
                let sin = &*(a.lpSockaddr as *const SOCKADDR_IN);
                Some(IpAddr::V4(Ipv4Addr::from(sin.sin_addr.S_un.S_addr.to_ne_bytes())))
            }
            AF_INET6 if a.iSockaddrLength as usize >= std::mem::size_of::<SOCKADDR_IN6>() => {
                let sin6 = &*(a.lpSockaddr as *const SOCKADDR_IN6);
                Some(IpAddr::V6(Ipv6Addr::from(sin6.sin6_addr.u.Byte)))
            }
            _ => None,
        }
    }
}

/// Reads all adapters (empty on failure).
pub fn adapters() -> Vec<Adapter> {
    let flags = GAA_FLAG_INCLUDE_GATEWAYS | GAA_FLAG_SKIP_ANYCAST | GAA_FLAG_SKIP_MULTICAST;
    let mut size: u32 = 16 * 1024;
    let mut buf: Vec<u64> = Vec::new(); // u64: the structures need 8-byte alignment
    for _ in 0..4 {
        buf = vec![0u64; (size as usize).div_ceil(8)];
        // SAFETY: `buf` provides `size` writable, 8-byte aligned bytes; `size` is updated on overflow.
        let r = unsafe { GetAdaptersAddresses(AF_UNSPEC as u32, flags, std::ptr::null(), buf.as_mut_ptr().cast(), &mut size) };
        if r == ERROR_SUCCESS {
            break;
        }
        if r != ERROR_BUFFER_OVERFLOW {
            return Vec::new();
        }
        buf.clear();
    }
    if buf.is_empty() {
        return Vec::new();
    }
    let mut out = Vec::new();
    let mut p = buf.as_ptr() as *const IP_ADAPTER_ADDRESSES_LH;
    while !p.is_null() {
        // SAFETY: `p` walks the linked list GetAdaptersAddresses wrote into `buf`, which outlives this loop.
        let a = unsafe { &*p };
        let name = if a.AdapterName.is_null() {
            String::new()
        } else {
            // SAFETY: AdapterName is a NUL-terminated ANSI string inside `buf`.
            unsafe { std::ffi::CStr::from_ptr(a.AdapterName as *const std::ffi::c_char) }.to_string_lossy().into_owned()
        };
        let kind = match a.IfType {
            IF_TYPE_IEEE80211 => InterfaceKind::Wifi,
            IF_TYPE_ETHERNET_CSMACD => InterfaceKind::Wired,
            IF_TYPE_SOFTWARE_LOOPBACK => InterfaceKind::Loopback,
            IF_TYPE_WWANPP | IF_TYPE_WWANPP2 => InterfaceKind::Cellular,
            _ => InterfaceKind::Other,
        };
        let (mut gw4, mut gw6) = (false, false);
        let mut g = a.FirstGatewayAddress;
        while !g.is_null() {
            // SAFETY: list node inside `buf`.
            let ga = unsafe { &*g };
            match sockaddr_ip(&ga.Address) {
                Some(IpAddr::V4(ip)) if !ip.is_unspecified() => gw4 = true,
                Some(IpAddr::V6(ip)) if !ip.is_unspecified() => gw6 = true,
                _ => {}
            }
            g = ga.Next;
        }
        let mut dns = Vec::new();
        let mut d = a.FirstDnsServerAddress;
        while !d.is_null() {
            // SAFETY: list node inside `buf`.
            let da = unsafe { &*d };
            if let Some(ip) = sockaddr_ip(&da.Address) {
                dns.push(ip);
            }
            d = da.Next;
        }
        let metric = if gw4 { a.Ipv4Metric } else { a.Ipv6Metric };
        out.push(Adapter { facts: InterfaceFacts { name, kind, up: a.OperStatus == IfOperStatusUp, default_v4: gw4, default_v6: gw6, metric }, dns });
        p = a.Next;
    }
    out
}

pub fn probe() -> NetworkPathSnapshot {
    let facts: Vec<InterfaceFacts> = adapters().into_iter().map(|a| a.facts).collect();
    snapshot_from(&facts)
}

/// DNS servers of the up adapters, those with a default gateway first (by metric).
pub fn dns_candidates() -> Vec<IpAddr> {
    let mut a: Vec<Adapter> = adapters().into_iter().filter(|a| a.facts.up && a.facts.kind != InterfaceKind::Loopback).collect();
    a.sort_by_key(|a| (!(a.facts.default_v4 || a.facts.default_v6), a.facts.metric));
    a.into_iter().flat_map(|a| a.dns).collect()
}

struct Shared {
    wake: Mutex<mpsc::Sender<()>>,
}

unsafe extern "system" fn on_interface(ctx: *const core::ffi::c_void, _row: *const MIB_IPINTERFACE_ROW, _t: MIB_NOTIFICATION_TYPE) {
    // SAFETY: `ctx` is the `Shared` registered in `start`, kept alive until `CancelMibChangeNotify2` returned.
    let s = unsafe { &*(ctx as *const Shared) };
    if let Ok(tx) = s.wake.lock() {
        let _ = tx.send(());
    }
}

unsafe extern "system" fn on_address(ctx: *const core::ffi::c_void, _row: *const MIB_UNICASTIPADDRESS_ROW, _t: MIB_NOTIFICATION_TYPE) {
    // SAFETY: as `on_interface`.
    let s = unsafe { &*(ctx as *const Shared) };
    if let Ok(tx) = s.wake.lock() {
        let _ = tx.send(());
    }
}

struct Registration {
    handles: [HANDLE; 2],
    shared: *mut Shared,
}

// SAFETY: the handles are kernel notification handles usable from any thread; `shared` is only freed in `stop`.
unsafe impl Send for Registration {}

pub struct WindowsPathSource {
    reg: Mutex<Option<Registration>>,
}

impl WindowsPathSource {
    pub fn new() -> Self {
        WindowsPathSource { reg: Mutex::new(None) }
    }
}

impl Default for WindowsPathSource {
    fn default() -> Self {
        Self::new()
    }
}

impl NetworkPathSource for WindowsPathSource {
    fn start(&self, callback: Box<dyn Fn(NetworkPathSnapshot) + Send + Sync>) {
        self.stop();
        let (tx, rx) = mpsc::channel::<()>();
        let shared = Box::into_raw(Box::new(Shared { wake: Mutex::new(tx) }));
        let mut handles: [HANDLE; 2] = [std::ptr::null_mut(); 2];
        // SAFETY: valid callback functions and context pointer (freed only after cancelling); out handles are valid.
        unsafe {
            NotifyIpInterfaceChange(AF_UNSPEC, Some(on_interface), shared as *const _, false, &mut handles[0]);
            NotifyUnicastIpAddressChange(AF_UNSPEC, Some(on_address), shared as *const _, false, &mut handles[1]);
        }
        let cb = Arc::new(callback);
        let _ = std::thread::Builder::new().name("dringg-netwatch".into()).spawn(move || {
            let mut last = probe();
            cb(last.clone());
            while rx.recv().is_ok() {
                // Settle: a change arrives as a burst of interface + address notifications.
                std::thread::sleep(Duration::from_millis(500));
                while rx.try_recv().is_ok() {}
                let s = probe();
                if s != last {
                    cb(s.clone());
                    last = s;
                }
            }
        });
        if let Ok(mut g) = self.reg.lock() {
            *g = Some(Registration { handles, shared });
        }
    }

    fn stop(&self) {
        let Some(reg) = self.reg.lock().ok().and_then(|mut g| g.take()) else { return };
        for h in reg.handles {
            if !h.is_null() {
                // SAFETY: a handle returned by Notify*Change; cancelling waits for callbacks in progress.
                unsafe { CancelMibChangeNotify2(h) };
            }
        }
        // SAFETY: no callback can run any more; reclaiming the box drops the sender, which ends the worker thread.
        drop(unsafe { Box::from_raw(reg.shared) });
    }
}
