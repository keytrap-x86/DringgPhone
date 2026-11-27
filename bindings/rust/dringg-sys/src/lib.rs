//! Raw FFI for the DringgPhone core C ABI, version 1 (`core/include/dringg/dringg.h`).
//!
//! Hand-written, complete: every struct, constant and function of the header. The header
//! is authoritative. `build.rs` scans it and (on host builds) compiles a C probe against it;
//! this crate's tests then compare, for EVERY struct and member, the Rust layout with the C
//! compiler's `sizeof`/`offsetof`, the member lists with the header text, every constant
//! with its C value, and every function name with the header. A header change that this
//! file does not mirror makes `cargo test` fail (see bindings/rust/README.md, "When
//! dringg.h changes").
//!
//! C enums are `i32` aliases plus constants, never Rust `enum`s: a value from a newer core
//! that this crate does not name is representable, never UB.
//!
//! Safety conventions for callers (the `dringg` crate follows them): set `struct_size` to
//! `size_of::<T>()` for every struct you pass in (the `Default` impls do), never read a
//! field of a core-provided struct beyond its own `struct_size`, and read the header's
//! threading rules before calling anything.
#![allow(non_camel_case_types)]
#![cfg_attr(not(test), no_std)]

use core::ffi::{c_char, c_void};

// ---- constants ---------------------------------------------------------------

pub const DG_ABI_VERSION: u32 = 1;
/// At most this many simultaneous calls per engine.
pub const DG_MAX_CALLS: i32 = 4;
pub const DG_MAX_PRESENCE_SUBSCRIPTIONS: i32 = 64;
pub const DG_INVALID_ID: i32 = 0;
/// "follow the system default" in `dg_audio_set_devices` / `dg_audio_get_devices`.
pub const DG_AUDIO_DEVICE_DEFAULT: i32 = -1;
/// uuid buffers: 36 characters + NUL, rounded up.
pub const DG_UUID_SIZE: usize = 40;
pub const DG_MAX_SAVED_ACCOUNTS: i32 = 64;
pub const DG_HISTORY_MAX_ROWS: i32 = 5000;

pub type dg_account_id = i32;
pub type dg_presence_id = i32;
pub type dg_call_id = i32;

/// Opaque engine.
#[repr(C)]
pub struct dg_engine {
    _private: [u8; 0],
    _not_send_sync: core::marker::PhantomData<(*mut u8, core::marker::PhantomPinned)>,
}

pub type dg_availability = i32;
pub const DG_AVAILABILITY_AVAILABLE: dg_availability = 0;
pub const DG_AVAILABILITY_BUSY: dg_availability = 1;
pub const DG_AVAILABILITY_AWAY: dg_availability = 2;
pub const DG_AVAILABILITY_DO_NOT_DISTURB: dg_availability = 3;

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
pub const DG_EVENT_AUDIO_STATE: dg_event_type = 8;
pub const DG_EVENT_PRESENCE: dg_event_type = 9;
pub type dg_presence_state = i32;
pub const DG_PRESENCE_UNKNOWN: dg_presence_state = 0;
pub const DG_PRESENCE_AVAILABLE: dg_presence_state = 1;
pub const DG_PRESENCE_BUSY: dg_presence_state = 2;
pub const DG_PRESENCE_AWAY: dg_presence_state = 3;
pub const DG_PRESENCE_OFFLINE: dg_presence_state = 4;

pub type dg_transfer_state = i32;
pub const DG_TRANSFER_NONE: dg_transfer_state = 0;
pub const DG_TRANSFER_REQUESTED: dg_transfer_state = 1;
pub const DG_TRANSFER_ACCEPTED: dg_transfer_state = 2;
pub const DG_TRANSFER_PROGRESS: dg_transfer_state = 3;
pub const DG_TRANSFER_SUCCEEDED: dg_transfer_state = 4;
pub const DG_TRANSFER_FAILED: dg_transfer_state = 5;

pub type dg_audio_state = i32;
pub const DG_AUDIO_STATE_NONE: dg_audio_state = 0;
pub const DG_AUDIO_STATE_OPENING: dg_audio_state = 1;
pub const DG_AUDIO_STATE_OPEN: dg_audio_state = 2;
pub const DG_AUDIO_STATE_FAILED: dg_audio_state = 3;
pub const DG_AUDIO_STATE_CLOSED: dg_audio_state = 4;
/// `DG_AUDIO_SESSION_APP_CONTROLLED` only: a call needs the device but the app's audio session
/// is not active. Not a failure.
pub const DG_AUDIO_STATE_WAITING_FOR_SESSION: dg_audio_state = 5;

pub type dg_audio_session_mode = i32;
pub const DG_AUDIO_SESSION_AUTOMATIC: dg_audio_session_mode = 0;
pub const DG_AUDIO_SESSION_APP_CONTROLLED: dg_audio_session_mode = 1;

pub type dg_tls_trust = i32;
pub const DG_TLS_TRUST_SYSTEM: dg_tls_trust = 0;
pub const DG_TLS_TRUST_FILE_ONLY: dg_tls_trust = 1;

// ---- structs -------------------------------------------------------------------

/// `Default` for a plain-old-data C struct: all bytes zero (null pointers, `None`
/// callbacks, empty strings) with `struct_size` set to the Rust struct's size.
macro_rules! pod_default {
    ($($t:ident),* $(,)?) => {$(
        impl Default for $t {
            fn default() -> Self {
                // SAFETY: every field is an integer, a raw pointer, an `Option` of a function
                // pointer or an array of integers; all-zero is a valid value of each.
                let mut s: Self = unsafe { core::mem::zeroed() };
                s.struct_size = core::mem::size_of::<Self>() as u32;
                s
            }
        }
    )*};
}

/// Event payload. Pointers are valid only during the callback. The core may pass a struct
/// that is SMALLER (older core) or LARGER (newer core) than this one: read a field only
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
    /// Appended field (`dg_transfer_state`): only valid when `struct_size` covers it.
    pub transfer_state: i32,
    /// Appended field (`dg_audio_state`): only valid when `struct_size` covers it.
    pub audio_state: i32,
    /// Appended field (PUSH-002): the push gateway's call token of an incoming call (lower-case UUID)
    /// or NULL; only valid when `struct_size` covers it.
    pub push_token: *const c_char,
    pub presence_id: dg_presence_id,
    pub presence_state: i32,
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
    /// `dg_audio_session_mode` (appended; an older, smaller struct means AUTOMATIC).
    pub audio_session_mode: i32,
    /// Always 0; keeps the struct free of tail padding.
    pub reserved0: i32,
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
    /// RFC 8599 push parameters (PUSH-002, appended); all NULL = none.
    pub push_provider: *const c_char,
    pub push_param: *const c_char,
    pub push_prid: *const c_char,
}

#[repr(C)]
#[derive(Debug, Clone, Copy)]
pub struct dg_call_stats {
    pub struct_size: u32,
    pub duration_ms: u32,
    pub rx_packets: u64,
    pub tx_packets: u64,
    pub rx_lost: u64,
    pub rx_jitter_usec: u32,
    pub rtt_usec: u32,
}

#[repr(C)]
#[derive(Debug, Clone, Copy)]
pub struct dg_audio_device {
    pub struct_size: u32,
    pub id: i32,
    pub input_channels: i32,
    pub output_channels: i32,
    pub is_default_input: i32,
    pub is_default_output: i32,
    pub name: [c_char; 128],
    pub driver: [c_char; 32],
}

#[repr(C)]
#[derive(Debug, Clone, Copy)]
pub struct dg_saved_account {
    pub struct_size: u32,
    pub transport: i32,
    pub srtp: i32,
    pub srtp_allow_insecure_signaling: i32,
    pub reg_expiry_sec: u32,
    pub enabled: i32,
    pub sort_order: i32,
    pub reserved0: i32,
    pub created_at: i64,
    pub updated_at: i64,
    pub uuid: [c_char; DG_UUID_SIZE],
    pub display_name: [c_char; 128],
    pub username: [c_char; 128],
    pub domain: [c_char; 256],
    pub auth_username: [c_char; 128],
    pub outbound_proxy: [c_char; 256],
}

#[repr(C)]
#[derive(Debug, Clone, Copy)]
pub struct dg_history_entry {
    pub struct_size: u32,
    pub direction: i32,
    pub answered: i32,
    pub missed: i32,
    pub srtp: i32,
    pub end_sip_status: i32,
    pub id: i64,
    pub started_at: i64,
    pub answered_at: i64,
    pub ended_at: i64,
    pub duration_ms: i64,
    pub remote_uri: [c_char; 256],
    pub remote_display: [c_char; 128],
    pub account_uuid: [c_char; DG_UUID_SIZE],
    pub account_label: [c_char; 256],
    pub end_reason: [c_char; 128],
    pub codec: [c_char; 32],
}

pod_default!(
    dg_event,
    dg_engine_config,
    dg_account_config,
    dg_call_stats,
    dg_audio_device,
    dg_saved_account,
    dg_history_entry
);

// ---- functions -------------------------------------------------------------------

// `extern "C"` is `__cdecl` on 32-bit Windows, as DG_CALL is.
extern "C" {
    // library
    pub fn dg_abi_version() -> u32;
    pub fn dg_version_string() -> *const c_char;
    pub fn dg_status_string(s: dg_status) -> *const c_char;
    pub fn dg_last_error_message() -> *const c_char;

    // engine
    pub fn dg_engine_create(config: *const dg_engine_config, out_engine: *mut *mut dg_engine) -> dg_status;
    pub fn dg_engine_destroy(engine: *mut dg_engine) -> dg_status;
    pub fn dg_engine_handle_network_change(engine: *mut dg_engine) -> dg_status;
    pub fn dg_engine_set_availability(engine: *mut dg_engine, availability: dg_availability) -> dg_status;

    // accounts
    pub fn dg_account_add(
        engine: *mut dg_engine,
        config: *const dg_account_config,
        out_id: *mut dg_account_id,
    ) -> dg_status;
    pub fn dg_account_remove(engine: *mut dg_engine, id: dg_account_id) -> dg_status;
    pub fn dg_account_remove_if_idle(engine: *mut dg_engine, id: dg_account_id) -> dg_status;
    pub fn dg_presence_subscribe(engine: *mut dg_engine, account: dg_account_id, destination: *const c_char, out_id: *mut dg_presence_id) -> dg_status;
    pub fn dg_presence_unsubscribe(engine: *mut dg_engine, subscription: dg_presence_id) -> dg_status;
    pub fn dg_account_set_registered(engine: *mut dg_engine, id: dg_account_id, registered: i32) -> dg_status;

    // calls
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
    pub fn dg_call_transfer_attended(engine: *mut dg_engine, call: dg_call_id, consultation: dg_call_id) -> dg_status;

    // audio devices
    pub fn dg_audio_device_count(engine: *mut dg_engine, out_count: *mut u32) -> dg_status;
    pub fn dg_audio_device_get(engine: *mut dg_engine, index: u32, out_device: *mut dg_audio_device) -> dg_status;
    pub fn dg_audio_device_get_full(
        engine: *mut dg_engine, index: u32, out_device: *mut dg_audio_device,
        out_name: *mut c_char, capacity: u32, out_name_size: *mut u32,
    ) -> dg_status;
    pub fn dg_audio_set_devices(engine: *mut dg_engine, capture_id: i32, playback_id: i32) -> dg_status;
    pub fn dg_audio_get_devices(engine: *mut dg_engine, out_capture_id: *mut i32, out_playback_id: *mut i32)
        -> dg_status;
    pub fn dg_audio_refresh_devices(engine: *mut dg_engine) -> dg_status;
    pub fn dg_audio_session_set_active(engine: *mut dg_engine, active: i32) -> dg_status;

    // saved accounts
    pub fn dg_saved_account_put(
        engine: *mut dg_engine,
        account: *const dg_saved_account,
        out_uuid: *mut c_char,
    ) -> dg_status;
    pub fn dg_saved_account_count(engine: *mut dg_engine, out_count: *mut u32) -> dg_status;
    pub fn dg_saved_account_get(engine: *mut dg_engine, index: u32, out_account: *mut dg_saved_account) -> dg_status;
    pub fn dg_saved_account_delete(engine: *mut dg_engine, uuid: *const c_char) -> dg_status;

    // call history
    pub fn dg_history_count(engine: *mut dg_engine, out_count: *mut u32) -> dg_status;
    pub fn dg_history_get(engine: *mut dg_engine, offset: u32, out_entry: *mut dg_history_entry) -> dg_status;
    pub fn dg_history_delete(engine: *mut dg_engine, id: i64) -> dg_status;
    pub fn dg_history_clear(engine: *mut dg_engine) -> dg_status;
}

/// Facts about the header as `build.rs` found them (scan results and, on host builds,
/// the C compiler's `sizeof`/`offsetof`/constant values). Used by this crate's tests;
/// public so that downstream crates can assert them too.
pub mod c_layout {
    include!(concat!(env!("OUT_DIR"), "/c_layout.rs"));
}

#[cfg(test)]
mod tests {
    use super::*;
    use core::mem::{offset_of, size_of};

    /// Every struct of the header, with the members this crate declares, in header order.
    /// `check!` additionally compares the member list with the header text and
    /// sizeof/offsetof with the C compiler.
    macro_rules! layout_table {
        ($($t:ident { $($f:ident => $cf:literal),* $(,)? })*) => {
            fn rust_structs() -> Vec<(&'static str, usize, Vec<(&'static str, usize)>)> {
                vec![$((stringify!($t), size_of::<$t>(), vec![$(($cf, offset_of!($t, $f))),*])),*]
            }
        };
    }

    layout_table! {
        dg_event {
            struct_size => "struct_size", type_ => "type", account_id => "account_id", call_id => "call_id",
            reg_state => "reg_state", call_state => "call_state", direction => "direction",
            media_state => "media_state", sip_status => "sip_status", srtp_active => "srtp_active",
            dtmf_digit => "dtmf_digit", remote_uri => "remote_uri", reason => "reason", codec => "codec",
            transfer_state => "transfer_state", audio_state => "audio_state", push_token => "push_token",
            presence_id => "presence_id", presence_state => "presence_state",
        }
        dg_engine_config {
            struct_size => "struct_size", abi_version => "abi_version", user_agent => "user_agent",
            on_event => "on_event", event_user_data => "event_user_data", on_log => "on_log",
            log_user_data => "log_user_data", log_level => "log_level", udp_port => "udp_port",
            tcp_port => "tcp_port", tls_port => "tls_port", enable_tls => "enable_tls",
            tls_ca_file => "tls_ca_file", stun_server => "stun_server", null_audio => "null_audio",
            tls_insecure_skip_verify => "tls_insecure_skip_verify", tls_trust_mode => "tls_trust_mode",
            dns_servers => "dns_servers", db_path => "db_path",
            audio_session_mode => "audio_session_mode", reserved0 => "reserved0",
        }
        dg_account_config {
            struct_size => "struct_size", display_name => "display_name", username => "username",
            domain => "domain", auth_username => "auth_username", password => "password",
            outbound_proxy => "outbound_proxy", transport => "transport", srtp => "srtp",
            reg_expiry_sec => "reg_expiry_sec", register_on_add => "register_on_add",
            srtp_allow_insecure_signaling => "srtp_allow_insecure_signaling", uuid => "uuid",
            push_provider => "push_provider", push_param => "push_param", push_prid => "push_prid",
        }
        dg_call_stats {
            struct_size => "struct_size", duration_ms => "duration_ms", rx_packets => "rx_packets",
            tx_packets => "tx_packets", rx_lost => "rx_lost", rx_jitter_usec => "rx_jitter_usec",
            rtt_usec => "rtt_usec",
        }
        dg_audio_device {
            struct_size => "struct_size", id => "id", input_channels => "input_channels",
            output_channels => "output_channels", is_default_input => "is_default_input",
            is_default_output => "is_default_output", name => "name", driver => "driver",
        }
        dg_saved_account {
            struct_size => "struct_size", transport => "transport", srtp => "srtp",
            srtp_allow_insecure_signaling => "srtp_allow_insecure_signaling",
            reg_expiry_sec => "reg_expiry_sec", enabled => "enabled", sort_order => "sort_order",
            reserved0 => "reserved0", created_at => "created_at", updated_at => "updated_at",
            uuid => "uuid", display_name => "display_name", username => "username", domain => "domain",
            auth_username => "auth_username", outbound_proxy => "outbound_proxy",
        }
        dg_history_entry {
            struct_size => "struct_size", direction => "direction", answered => "answered",
            missed => "missed", srtp => "srtp", end_sip_status => "end_sip_status", id => "id",
            started_at => "started_at", answered_at => "answered_at", ended_at => "ended_at",
            duration_ms => "duration_ms", remote_uri => "remote_uri", remote_display => "remote_display",
            account_uuid => "account_uuid", account_label => "account_label", end_reason => "end_reason",
            codec => "codec",
        }
    }

    const UPDATE_HINT: &str = "the header changed: update dringg-sys/src/lib.rs (struct, `layout_table!`) \
                               and dringg/src (see bindings/rust/README.md, \"When dringg.h changes\")";

    /// The member lists in the header text equal the Rust ones: catches a member that
    /// hides in tail padding (sizeof unchanged) or a rename/reorder. Needs no compiler.
    #[test]
    fn header_members_match_rust() {
        let rust = rust_structs();
        for (name, _, members) in &rust {
            let c = c_layout::C_FIELDS
                .iter()
                .find(|(n, _)| n == name)
                .unwrap_or_else(|| panic!("struct {name} no longer in the header; {UPDATE_HINT}"));
            let rust_names: Vec<&str> = members.iter().map(|(n, _)| *n).collect();
            assert_eq!(rust_names, c.1, "members of {name}: {UPDATE_HINT}");
        }
        for (name, _) in c_layout::C_FIELDS {
            assert!(rust.iter().any(|(n, _, _)| n == name), "header struct {name} is not mirrored; {UPDATE_HINT}");
        }
    }

    #[test]
    fn layout_matches_c() {
        let Some(c) = c_layout::C_LAYOUT else {
            #[allow(clippy::assertions_on_constants)]
            {
                assert!(
                c_layout::NO_COMPILER_ALLOWED,
                "no C compiler at build time: the sizeof/offsetof check did not run. Install one, or \
                 build with DRINGG_SYS_ALLOW_NO_LAYOUT=1 to accept that explicitly"
                );
            }
            return;
        };
        let get = |k: &str| c.iter().find(|(n, _)| *n == k).map(|(_, v)| *v as usize);
        for (name, size, members) in rust_structs() {
            assert_eq!(Some(size), get(name), "sizeof({name}): {UPDATE_HINT}");
            for (m, off) in members {
                assert_eq!(Some(off), get(&format!("{name}.{m}")), "offsetof({name}, {m}): {UPDATE_HINT}");
            }
        }
        for e in c_layout::C_ENUM_TYPES {
            assert_eq!(get(&format!("enum {e}")), Some(4), "enum {e} must be int-sized (i32 aliases assume it)");
        }
        assert!(!c_layout::C_ENUM_TYPES.is_empty());
    }

    macro_rules! consts {
        ($($c:ident),* $(,)?) => { vec![$((stringify!($c), $c as i64)),*] };
    }

    fn rust_consts() -> Vec<(&'static str, i64)> {
        consts![
            DG_ABI_VERSION, DG_MAX_CALLS, DG_INVALID_ID, DG_AUDIO_DEVICE_DEFAULT, DG_UUID_SIZE,
            DG_MAX_SAVED_ACCOUNTS, DG_HISTORY_MAX_ROWS, DG_MAX_PRESENCE_SUBSCRIPTIONS,
            DG_OK, DG_ERR_INVALID_ARG, DG_ERR_INVALID_STATE, DG_ERR_NOT_FOUND, DG_ERR_ALREADY_EXISTS,
            DG_ERR_ABI_MISMATCH, DG_ERR_SIP, DG_ERR_MEDIA, DG_ERR_STORAGE, DG_ERR_LIMIT, DG_ERR_INTERNAL,
            DG_LOG_ERROR, DG_LOG_WARN, DG_LOG_INFO, DG_LOG_DEBUG, DG_LOG_TRACE,
            DG_TRANSPORT_UDP, DG_TRANSPORT_TCP, DG_TRANSPORT_TLS,
            DG_SRTP_DISABLED, DG_SRTP_OPTIONAL, DG_SRTP_MANDATORY,
            DG_REG_NONE, DG_REG_IN_PROGRESS, DG_REG_REGISTERED, DG_REG_FAILED,
            DG_CALL_IDLE, DG_CALL_DIALING, DG_CALL_INCOMING, DG_CALL_RINGING, DG_CALL_CONNECTING,
            DG_CALL_ACTIVE, DG_CALL_ENDED,
            DG_DIR_OUTGOING, DG_DIR_INCOMING,
            DG_MEDIA_NONE, DG_MEDIA_ACTIVE, DG_MEDIA_LOCAL_HOLD, DG_MEDIA_REMOTE_HOLD, DG_MEDIA_ERROR,
            DG_EVENT_REG_STATE, DG_EVENT_CALL_STATE, DG_EVENT_CALL_MEDIA, DG_EVENT_DTMF,
            DG_EVENT_AUDIO_DEVICES_CHANGED, DG_EVENT_CALL_TRANSFER, DG_EVENT_HISTORY_CHANGED,
            DG_EVENT_AUDIO_STATE, DG_EVENT_PRESENCE,
            DG_PRESENCE_UNKNOWN, DG_PRESENCE_AVAILABLE, DG_PRESENCE_BUSY, DG_PRESENCE_AWAY, DG_PRESENCE_OFFLINE,
            DG_AVAILABILITY_AVAILABLE, DG_AVAILABILITY_BUSY, DG_AVAILABILITY_AWAY, DG_AVAILABILITY_DO_NOT_DISTURB,
            DG_TRANSFER_NONE, DG_TRANSFER_REQUESTED, DG_TRANSFER_ACCEPTED, DG_TRANSFER_PROGRESS,
            DG_TRANSFER_SUCCEEDED, DG_TRANSFER_FAILED,
            DG_AUDIO_STATE_NONE, DG_AUDIO_STATE_OPENING, DG_AUDIO_STATE_OPEN, DG_AUDIO_STATE_FAILED,
            DG_AUDIO_STATE_CLOSED, DG_AUDIO_STATE_WAITING_FOR_SESSION,
            DG_AUDIO_SESSION_AUTOMATIC, DG_AUDIO_SESSION_APP_CONTROLLED,
            DG_TLS_TRUST_SYSTEM, DG_TLS_TRUST_FILE_ONLY,
        ]
    }

    /// Every enumerator and numeric `#define` of the header exists here (by name, so a new
    /// one is noticed even without a C compiler) and, with a compiler, has the same value.
    #[test]
    fn constants_match_header() {
        let rust = rust_consts();
        for name in c_layout::C_CONST_NAMES {
            assert!(rust.iter().any(|(n, _)| n == name), "header constant {name} is not mirrored; {UPDATE_HINT}");
        }
        for (name, _) in &rust {
            assert!(c_layout::C_CONST_NAMES.contains(name), "{name} is not (or no longer) in the header");
        }
        if let Some(values) = c_layout::C_VALUES {
            for (name, v) in &rust {
                let c = values.iter().find(|(n, _)| n == name).map(|(_, v)| *v);
                assert_eq!(c, Some(*v), "value of {name}: {UPDATE_HINT}");
            }
        }
    }

    /// Every function of the header is declared (by name). Parameter types are not
    /// machine-checked: review signatures by eye when the header changes.
    #[test]
    fn functions_match_header() {
        let src = include_str!("lib.rs");
        assert!(c_layout::C_FUNCTIONS.len() >= 30);
        for f in c_layout::C_FUNCTIONS {
            assert!(src.contains(&format!("pub fn {f}(")), "function {f} is not declared; {UPDATE_HINT}");
        }
    }

    #[test]
    fn default_sets_struct_size_and_zeroes() {
        let e = dg_event::default();
        assert_eq!(e.struct_size as usize, size_of::<dg_event>());
        assert!(e.reason.is_null() && e.audio_state == 0 && e.push_token.is_null());
        let a = dg_account_config::default();
        assert!(a.push_provider.is_null() && a.push_param.is_null() && a.push_prid.is_null());
        let a = dg_saved_account::default();
        assert_eq!(a.struct_size as usize, size_of::<dg_saved_account>());
        assert!(a.domain.iter().all(|c| *c == 0));
        let c = dg_engine_config::default();
        assert!(c.on_event.is_none() && c.on_log.is_none());
    }

    #[test]
    fn abi_version_matches_header() {
        assert_eq!(unsafe { dg_abi_version() }, DG_ABI_VERSION);
    }
}
