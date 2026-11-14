//! Raw FFI for the DringgPhone core C ABI, version 1 (`core/include/dringg/dringg.h`).
//!
//! Hand-written for the subset the Rust binding uses: library info, engine
//! create/destroy/network change, accounts, calls (make/answer/hangup/hold/mute/
//! DTMF/stats/transfer). Saved accounts, history and audio devices are not
//! mirrored yet. The header is authoritative; `tests::layout_matches_c` compares
//! every mirrored struct with the C compiler's sizeof/offsetof (see build.rs).
//!
//! C enums are passed as `i32` (`c_int`) aliases: values from a newer core that
//! this crate does not name are therefore representable, never UB.
#![allow(non_camel_case_types)]
#![cfg_attr(not(test), no_std)]

use core::ffi::{c_char, c_void};

pub const DG_ABI_VERSION: u32 = 1;
pub const DG_MAX_CALLS: i32 = 4;
pub const DG_INVALID_ID: i32 = 0;

pub type dg_account_id = i32;
pub type dg_call_id = i32;

/// Opaque engine.
#[repr(C)]
pub struct dg_engine {
    _private: [u8; 0],
    _not_send_sync: core::marker::PhantomData<(*mut u8, core::marker::PhantomPinned)>,
}

pub type dg_status = i32;
pub const DG_OK: dg_status = 0;
pub const DG_ERR_INVALID_ARG: dg_status = 1;
pub const DG_ERR_INVALID_STATE: dg_status = 2;
pub const DG_ERR_NOT_FOUND: dg_status = 3;
pub const DG_ERR_ALREADY_EXISTS: dg_status = 4;
pub const DG_ERR_ABI_MISMATCH: dg_status = 5;
pub const DG_ERR_SIP: dg_status = 6;
pub const DG_ERR_MEDIA: dg_status = 7;
pub const DG_ERR_STORAGE: dg_status = 8;
pub const DG_ERR_LIMIT: dg_status = 9;
pub const DG_ERR_INTERNAL: dg_status = 100;

pub type dg_log_level = i32;
pub const DG_LOG_ERROR: dg_log_level = 1;
pub const DG_LOG_WARN: dg_log_level = 2;
pub const DG_LOG_INFO: dg_log_level = 3;
pub const DG_LOG_DEBUG: dg_log_level = 4;
pub const DG_LOG_TRACE: dg_log_level = 5;

pub type dg_transport = i32;
pub const DG_TRANSPORT_UDP: dg_transport = 0;
pub const DG_TRANSPORT_TCP: dg_transport = 1;
pub const DG_TRANSPORT_TLS: dg_transport = 2;

pub type dg_srtp_mode = i32;
pub const DG_SRTP_DISABLED: dg_srtp_mode = 0;
pub const DG_SRTP_OPTIONAL: dg_srtp_mode = 1;
pub const DG_SRTP_MANDATORY: dg_srtp_mode = 2;

pub type dg_reg_state = i32;
pub const DG_REG_NONE: dg_reg_state = 0;
pub const DG_REG_IN_PROGRESS: dg_reg_state = 1;
pub const DG_REG_REGISTERED: dg_reg_state = 2;
pub const DG_REG_FAILED: dg_reg_state = 3;

pub type dg_call_state = i32;
pub const DG_CALL_IDLE: dg_call_state = 0;
pub const DG_CALL_DIALING: dg_call_state = 1;
pub const DG_CALL_INCOMING: dg_call_state = 2;
pub const DG_CALL_RINGING: dg_call_state = 3;
pub const DG_CALL_CONNECTING: dg_call_state = 4;
pub const DG_CALL_ACTIVE: dg_call_state = 5;
pub const DG_CALL_ENDED: dg_call_state = 6;

pub type dg_call_direction = i32;
pub const DG_DIR_OUTGOING: dg_call_direction = 0;
pub const DG_DIR_INCOMING: dg_call_direction = 1;

pub type dg_media_state = i32;
pub const DG_MEDIA_NONE: dg_media_state = 0;
pub const DG_MEDIA_ACTIVE: dg_media_state = 1;
pub const DG_MEDIA_LOCAL_HOLD: dg_media_state = 2;
pub const DG_MEDIA_REMOTE_HOLD: dg_media_state = 3;
pub const DG_MEDIA_ERROR: dg_media_state = 4;

pub type dg_event_type = i32;
pub const DG_EVENT_REG_STATE: dg_event_type = 1;
pub const DG_EVENT_CALL_STATE: dg_event_type = 2;
pub const DG_EVENT_CALL_MEDIA: dg_event_type = 3;
pub const DG_EVENT_DTMF: dg_event_type = 4;
pub const DG_EVENT_AUDIO_DEVICES_CHANGED: dg_event_type = 5;
pub const DG_EVENT_CALL_TRANSFER: dg_event_type = 6;
pub const DG_EVENT_HISTORY_CHANGED: dg_event_type = 7;

pub type dg_transfer_state = i32;
pub const DG_TRANSFER_NONE: dg_transfer_state = 0;
pub const DG_TRANSFER_REQUESTED: dg_transfer_state = 1;
pub const DG_TRANSFER_ACCEPTED: dg_transfer_state = 2;
pub const DG_TRANSFER_PROGRESS: dg_transfer_state = 3;
pub const DG_TRANSFER_SUCCEEDED: dg_transfer_state = 4;
pub const DG_TRANSFER_FAILED: dg_transfer_state = 5;

pub type dg_tls_trust = i32;
pub const DG_TLS_TRUST_SYSTEM: dg_tls_trust = 0;
pub const DG_TLS_TRUST_FILE_ONLY: dg_tls_trust = 1;

/// Event payload. Pointers are valid only during the callback. The core may
/// pass a struct that is SMALLER or LARGER than this one: read a field only
/// when `struct_size` covers it (the `dringg` crate does this for every field).
#[repr(C)]
#[derive(Debug, Clone, Copy)]
pub struct dg_event {
    pub struct_size: u32,
    pub type_: dg_event_type,
    pub account_id: dg_account_id,
    pub call_id: dg_call_id,
    pub reg_state: dg_reg_state,
    pub call_state: dg_call_state,
    pub direction: dg_call_direction,
    pub media_state: dg_media_state,
    pub sip_status: i32,
    pub srtp_active: i32,
    pub dtmf_digit: c_char,
    pub remote_uri: *const c_char,
    pub reason: *const c_char,
    pub codec: *const c_char,
    /// Appended field (see the header): only valid when `struct_size` covers it.
    pub transfer_state: i32,
}

pub type dg_event_cb = Option<unsafe extern "C" fn(event: *const dg_event, user_data: *mut c_void)>;
pub type dg_log_cb =
    Option<unsafe extern "C" fn(level: dg_log_level, message: *const c_char, user_data: *mut c_void)>;

#[repr(C)]
#[derive(Debug, Clone, Copy)]
pub struct dg_engine_config {
    pub struct_size: u32,
    pub abi_version: u32,
    pub user_agent: *const c_char,
    pub on_event: dg_event_cb,
    pub event_user_data: *mut c_void,
    pub on_log: dg_log_cb,
    pub log_user_data: *mut c_void,
    pub log_level: dg_log_level,
    pub udp_port: u16,
    pub tcp_port: u16,
    pub tls_port: u16,
    pub enable_tls: i32,
    pub tls_ca_file: *const c_char,
    pub stun_server: *const c_char,
    pub null_audio: i32,
    pub tls_insecure_skip_verify: i32,
    pub tls_trust_mode: i32,
    pub dns_servers: *const c_char,
    pub db_path: *const c_char,
}

#[repr(C)]
#[derive(Debug, Clone, Copy)]
pub struct dg_account_config {
    pub struct_size: u32,
    pub display_name: *const c_char,
    pub username: *const c_char,
    pub domain: *const c_char,
    pub auth_username: *const c_char,
    pub password: *const c_char,
    pub outbound_proxy: *const c_char,
    pub transport: dg_transport,
    pub srtp: dg_srtp_mode,
    pub reg_expiry_sec: u32,
    pub register_on_add: i32,
    pub srtp_allow_insecure_signaling: i32,
    pub uuid: *const c_char,
}

#[repr(C)]
#[derive(Debug, Clone, Copy, Default)]
pub struct dg_call_stats {
    pub struct_size: u32,
    pub duration_ms: u32,
    pub rx_packets: u64,
    pub tx_packets: u64,
    pub rx_lost: u64,
    pub rx_jitter_usec: u32,
    pub rtt_usec: u32,
}

extern "C" {
    pub fn dg_abi_version() -> u32;
    pub fn dg_version_string() -> *const c_char;
    pub fn dg_status_string(s: dg_status) -> *const c_char;
    pub fn dg_last_error_message() -> *const c_char;

    pub fn dg_engine_create(config: *const dg_engine_config, out_engine: *mut *mut dg_engine) -> dg_status;
    pub fn dg_engine_destroy(engine: *mut dg_engine) -> dg_status;
    pub fn dg_engine_handle_network_change(engine: *mut dg_engine) -> dg_status;

    pub fn dg_account_add(
        engine: *mut dg_engine,
        config: *const dg_account_config,
        out_id: *mut dg_account_id,
    ) -> dg_status;
    pub fn dg_account_remove(engine: *mut dg_engine, id: dg_account_id) -> dg_status;
    pub fn dg_account_set_registered(engine: *mut dg_engine, id: dg_account_id, registered: i32) -> dg_status;

    pub fn dg_call_make(
        engine: *mut dg_engine,
        account: dg_account_id,
        destination: *const c_char,
        out_id: *mut dg_call_id,
    ) -> dg_status;
    pub fn dg_call_answer(engine: *mut dg_engine, call: dg_call_id) -> dg_status;
    pub fn dg_call_hangup(engine: *mut dg_engine, call: dg_call_id, sip_status: i32) -> dg_status;
    pub fn dg_call_set_hold(engine: *mut dg_engine, call: dg_call_id, hold: i32) -> dg_status;
    pub fn dg_call_set_mute(engine: *mut dg_engine, call: dg_call_id, mute: i32) -> dg_status;
    pub fn dg_call_send_dtmf(engine: *mut dg_engine, call: dg_call_id, digits: *const c_char) -> dg_status;
    pub fn dg_call_get_stats(engine: *mut dg_engine, call: dg_call_id, out_stats: *mut dg_call_stats) -> dg_status;
    pub fn dg_call_transfer(engine: *mut dg_engine, call: dg_call_id, destination: *const c_char) -> dg_status;
}

/// sizeof/offsetof as the C compiler computed them from the real header
/// (`None` when cross-compiling or without a C compiler).
pub mod c_layout {
    include!(concat!(env!("OUT_DIR"), "/c_layout.rs"));
}

#[cfg(test)]
mod tests {
    use super::*;
    use core::mem::{offset_of, size_of};

    #[test]
    fn layout_matches_c() {
        let Some(c) = c_layout::C_LAYOUT else {
            // Reported, not silently passed: build.rs printed a warning.
            return;
        };
        let get = |k: &str| c.iter().find(|(n, _)| *n == k).map(|(_, v)| *v).unwrap_or(usize::MAX);
        macro_rules! check {
            ($t:ident { $($f:ident => $cf:literal),* $(,)? }) => {
                assert_eq!(size_of::<$t>(), get(stringify!($t)), "sizeof {}", stringify!($t));
                $( assert_eq!(offset_of!($t, $f), get(concat!(stringify!($t), ".", $cf)),
                   "offsetof {}.{}", stringify!($t), $cf); )*
            };
        }
        assert_eq!(size_of::<i32>(), get("enum"), "C enums are int-sized");
        check!(dg_event {
            struct_size => "struct_size", type_ => "type", account_id => "account_id", call_id => "call_id",
            reg_state => "reg_state", call_state => "call_state", direction => "direction",
            media_state => "media_state", sip_status => "sip_status", srtp_active => "srtp_active",
            dtmf_digit => "dtmf_digit", remote_uri => "remote_uri", reason => "reason", codec => "codec",
            transfer_state => "transfer_state",
        });
        check!(dg_engine_config {
            struct_size => "struct_size", abi_version => "abi_version", user_agent => "user_agent",
            on_event => "on_event", event_user_data => "event_user_data", on_log => "on_log",
            log_user_data => "log_user_data", log_level => "log_level", udp_port => "udp_port",
            tcp_port => "tcp_port", tls_port => "tls_port", enable_tls => "enable_tls",
            tls_ca_file => "tls_ca_file", stun_server => "stun_server", null_audio => "null_audio",
            tls_insecure_skip_verify => "tls_insecure_skip_verify", tls_trust_mode => "tls_trust_mode",
            dns_servers => "dns_servers", db_path => "db_path",
        });
        check!(dg_account_config {
            struct_size => "struct_size", display_name => "display_name", username => "username",
            domain => "domain", auth_username => "auth_username", password => "password",
            outbound_proxy => "outbound_proxy", transport => "transport", srtp => "srtp",
            reg_expiry_sec => "reg_expiry_sec", register_on_add => "register_on_add",
            srtp_allow_insecure_signaling => "srtp_allow_insecure_signaling", uuid => "uuid",
        });
        check!(dg_call_stats {
            struct_size => "struct_size", duration_ms => "duration_ms", rx_packets => "rx_packets",
            tx_packets => "tx_packets", rx_lost => "rx_lost", rx_jitter_usec => "rx_jitter_usec",
            rtt_usec => "rtt_usec",
        });
    }

    #[test]
    fn abi_version_matches_header() {
        assert_eq!(unsafe { dg_abi_version() }, DG_ABI_VERSION);
    }
}
