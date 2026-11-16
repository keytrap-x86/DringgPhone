//! Events: the owned `Event` enum and the struct-size-safe decoder of `dg_event`.

use std::{
    ffi::c_char,
    mem::{offset_of, size_of},
    ptr,
};

use dringg_sys::*;

use crate::{error::owned, types::*};

/// A core event, fully owned (every string is copied inside the C callback).
///
/// Delivery: serially, in the order the events occurred, on the core's event thread (see
/// the crate docs). Events for a new account or call id may be delivered before the call
/// that created it returns, i.e. before the caller has seen the id; events are only ever
/// emitted for ids that were returned.
///
/// The enum is `#[non_exhaustive]`: new event types of a future core arrive as
/// `Unknown { type_code }` today and as new variants in a later version of this crate.
#[derive(Debug, Clone, PartialEq, Eq)]
#[non_exhaustive]
pub enum Event {
    /// Registration progress of an account. After `Failed`, 401/403/407 are not retried
    /// automatically (use `set_registered(true)` or `handle_network_change`); every other
    /// failure is retried by the core with back-off, each retry starting with `InProgress`.
    Registration { account: AccountId, state: RegistrationState, sip_status: i32, reason: String },
    /// A call changed state. `Ended` is terminal: the id is dead afterwards.
    CallState {
        account: AccountId,
        call: CallId,
        state: CallState,
        direction: CallDirection,
        remote_uri: String,
        sip_status: i32,
        reason: String,
        /// PUSH-002: the push gateway's call token of an incoming call (the INVITE's
        /// `X-Dringg-Call-Token`, ADR 0014) as a lower-case 8-4-4-4-12 UUID; `None` when the
        /// INVITE had none, or from an older core whose `struct_size` does not cover the field.
        push_token: Option<String>,
    },
    /// Media state of a call. May arrive before `CallState { Active }` (early media).
    CallMedia { call: CallId, state: MediaState, srtp_active: bool, codec: String },
    /// A DTMF digit received from the remote party.
    Dtmf { call: CallId, digit: char },
    /// The audio device list or the effective devices changed: re-read
    /// [`Engine::audio_devices`](crate::Engine::audio_devices); device ids from before this
    /// event must not be reused.
    AudioDevicesChanged,
    /// Progress of a transfer we started with [`Engine::transfer`](crate::Engine::transfer).
    CallTransfer { account: AccountId, call: CallId, state: TransferState, sip_status: i32, reason: String },
    /// Call history rows were added or deleted (a call ended, delete/clear, retention
    /// pruning): re-read the pages you display.
    HistoryChanged,
    /// The sound device opens/closes/fails (never with `null_audio`). `reason` says why
    /// when `state` is `Failed`.
    AudioState { state: AudioState, reason: String },
    /// Remote PIDF/RPID presence from this account's configured server. Failure is Unknown, never Offline.
    Presence { subscription: PresenceId, account: AccountId, state: PresenceState, remote_uri: String, sip_status: i32, reason: String },
    /// An event type this binding does not know (newer core).
    Unknown { type_code: i32 },
}

/// Reads the field at `offset` of a `dg_event` only if the event's own `struct_size`
/// covers the whole field, else returns `fallback`. Never reads beyond `struct_size` and
/// never copies the struct as a whole: an older core passes a smaller struct than the one
/// this crate was built against, a newer core a larger one.
///
/// EVERY field read of an event goes through here (through [`f!`]), so a field appended
/// to `dg_event` later is safe as long as it is read the same way.
///
/// # Safety
/// `p` points to a `dg_event` whose first `struct_size` bytes are readable (the first four
/// are always read).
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
/// Used by the C trampoline; public (hidden) so tests can feed hand-built structs of any
/// size.
///
/// # Safety
/// `p` points to a `dg_event` valid for its own `struct_size` bytes, whose string pointers
/// (when covered by `struct_size`) are NULL or valid NUL-terminated strings.
#[doc(hidden)]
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
            direction: CallDirection::from_raw(f!(p, direction, 0)),
            remote_uri: owned(f!(p, remote_uri, ptr::null())),
            sip_status,
            reason,
            push_token: push_token(f!(p, push_token, ptr::null())),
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
            // Appended field: `None` when the core's struct does not cover it.
            state: TransferState::from_raw(f!(p, transfer_state, 0)),
            sip_status,
            reason,
        },
        DG_EVENT_HISTORY_CHANGED => Event::HistoryChanged,
        DG_EVENT_PRESENCE => Event::Presence {
            subscription: PresenceId(f!(p, presence_id, 0)), account,
            state: PresenceState::from_raw(f!(p, presence_state, 0)),
            remote_uri: owned(f!(p, remote_uri, ptr::null())), sip_status, reason,
        },
        DG_EVENT_AUDIO_STATE => Event::AudioState {
            // Appended field: `None` when the core's struct does not cover it.
            state: AudioState::from_raw(f!(p, audio_state, 0)),
            reason,
        },
        other => Event::Unknown { type_code: other },
    }
}

/// The core only ever delivers a canonical lower-case UUID; anything else (a foreign or
/// broken producer) is dropped rather than passed on as a CallKit/Telecom identifier.
unsafe fn push_token(p: *const c_char) -> Option<String> {
    if p.is_null() {
        return None;
    }
    let s = owned(p);
    let ok = s.len() == 36
        && s.bytes().enumerate().all(|(i, b)| match i {
            8 | 13 | 18 | 23 => b == b'-',
            _ => b.is_ascii_digit() || (b'a'..=b'f').contains(&b),
        });
    ok.then_some(s)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::ffi::CString;

    /// A `dg_event` filled with recognisable values, `transfer_state` and `audio_state`
    /// holding values that must NOT be read by an older-sized event.
    fn full(ty: i32) -> dg_event {
        dg_event {
            type_: ty,
            account_id: 7,
            call_id: 9,
            sip_status: 202,
            transfer_state: DG_TRANSFER_SUCCEEDED,
            audio_state: DG_AUDIO_STATE_FAILED,
            ..dg_event::default()
        }
    }

    /// Copies the first `size` bytes of `e` into a buffer of EXACTLY that length (so a read
    /// past the end is a heap over-read, caught by sanitizers/Miri) with `struct_size = size`.
    fn truncated(e: &dg_event, size: usize) -> Vec<u8> {
        let mut buf = vec![0u8; size];
        // SAFETY: size <= size_of::<dg_event>(); plain byte copy.
        unsafe { ptr::copy_nonoverlapping(e as *const dg_event as *const u8, buf.as_mut_ptr(), size) };
        buf[..4].copy_from_slice(&(size as u32).to_ne_bytes());
        buf
    }

    fn decode_buf(buf: &[u8]) -> Event {
        // SAFETY: the buffer is a valid event of its own struct_size; strings are NULL.
        unsafe { decode_event(buf.as_ptr() as *const dg_event) }
    }

    const BEFORE_TRANSFER: usize = offset_of!(dg_event, transfer_state);
    const BEFORE_AUDIO: usize = offset_of!(dg_event, audio_state);
    const CURRENT: usize = size_of::<dg_event>();

    #[test]
    fn decodes_strings_by_copy() {
        let uri = CString::new("sip:600@127.0.0.1").unwrap();
        let reason = CString::new("OK").unwrap();
        let mut e = full(DG_EVENT_CALL_STATE);
        e.call_state = DG_CALL_ACTIVE;
        e.direction = DG_DIR_INCOMING;
        e.remote_uri = uri.as_ptr();
        e.reason = reason.as_ptr();
        let d = unsafe { decode_event(&e) };
        drop(uri); // the decoded event owns its copy
        drop(reason);
        assert_eq!(
            d,
            Event::CallState {
                account: AccountId(7),
                call: CallId(9),
                state: CallState::Active,
                direction: CallDirection::Incoming,
                remote_uri: "sip:600@127.0.0.1".into(),
                sip_status: 202,
                reason: "OK".into(),
                push_token: None,
            }
        );
    }

    #[test]
    fn push_token_is_read_only_when_covered_and_only_as_a_uuid() {
        let tok = CString::new("7c9e6679-7425-40de-944b-e07fc1f90ae7").unwrap();
        let mut e = full(DG_EVENT_CALL_STATE);
        e.call_state = DG_CALL_INCOMING;
        e.push_token = tok.as_ptr();
        let cur = truncated(&e, CURRENT);
        assert!(matches!(decode_buf(&cur), Event::CallState { push_token: Some(ref t), .. } if t == "7c9e6679-7425-40de-944b-e07fc1f90ae7"));
        // The previous layout (sizeof 80, ends after audio_state) never reads the pointer.
        let old = truncated(&e, offset_of!(dg_event, push_token));
        assert!(matches!(decode_buf(&old), Event::CallState { push_token: None, .. }));
        for bad in ["not-a-uuid", "7C9E6679-7425-40DE-944B-E07FC1F90AE7", "7c9e6679742540de944be07fc1f90ae7"] {
            let b = CString::new(bad).unwrap();
            e.push_token = b.as_ptr();
            assert!(matches!(unsafe { decode_event(&e) }, Event::CallState { push_token: None, .. }), "{bad}");
        }
        e.push_token = ptr::null();
        assert!(matches!(unsafe { decode_event(&e) }, Event::CallState { push_token: None, .. }));
    }

    #[test]
    fn transfer_state_is_read_only_when_covered() {
        let e = full(DG_EVENT_CALL_TRANSFER);
        // Oldest layout (before transfer_state existed): the field is absent.
        let old = truncated(&e, BEFORE_TRANSFER);
        assert!(matches!(
            decode_buf(&old),
            Event::CallTransfer { state: TransferState::None, sip_status: 202, .. }
        ));
        // Layout before audio_state: transfer_state is present.
        let mid = truncated(&e, BEFORE_AUDIO);
        assert!(matches!(decode_buf(&mid), Event::CallTransfer { state: TransferState::Succeeded, .. }));
        // A struct that ends in the middle of the field does not cover it either.
        let half = truncated(&e, BEFORE_TRANSFER + 2);
        assert!(matches!(decode_buf(&half), Event::CallTransfer { state: TransferState::None, .. }));
        // Current layout.
        let cur = truncated(&e, CURRENT);
        assert!(matches!(decode_buf(&cur), Event::CallTransfer { state: TransferState::Succeeded, .. }));
    }

    #[test]
    fn audio_state_waiting_for_session_decodes() {
        let mut e = full(DG_EVENT_AUDIO_STATE);
        e.audio_state = DG_AUDIO_STATE_WAITING_FOR_SESSION;
        assert!(matches!(
            unsafe { decode_event(&e) },
            Event::AudioState { state: AudioState::WaitingForSession, .. }
        ));
    }

    #[test]
    fn audio_state_is_read_only_when_covered() {
        let e = full(DG_EVENT_AUDIO_STATE);
        for size in [BEFORE_TRANSFER, BEFORE_AUDIO] {
            let old = truncated(&e, size);
            assert!(
                matches!(decode_buf(&old), Event::AudioState { state: AudioState::None, .. }),
                "size {size} must not read audio_state"
            );
        }
        let cur = truncated(&e, CURRENT);
        assert!(matches!(decode_buf(&cur), Event::AudioState { state: AudioState::Failed, .. }));
        // A newer core's larger struct: only the known prefix is read.
        let mut big = vec![0u8; CURRENT + 64];
        big[..CURRENT].copy_from_slice(&truncated(&e, CURRENT));
        big[..4].copy_from_slice(&((CURRENT + 64) as u32).to_ne_bytes());
        big[CURRENT..].fill(0xAB);
        assert!(matches!(decode_buf(&big), Event::AudioState { state: AudioState::Failed, .. }));
    }

    #[test]
    fn old_sized_events_never_read_string_pointers_beyond_struct_size() {
        // Only struct_size + type are covered: every other field must fall back, so the
        // bogus pointers (a read would crash) are never dereferenced.
        let mut e = full(DG_EVENT_REG_STATE);
        e.reason = 0x1 as *const c_char;
        e.remote_uri = 0x1 as *const c_char;
        e.codec = 0x1 as *const c_char;
        let buf = truncated(&e, 8);
        assert_eq!(
            decode_buf(&buf),
            Event::Registration {
                account: AccountId(0),
                state: RegistrationState::None,
                sip_status: 0,
                reason: String::new()
            }
        );
        // And a struct that ends right before `reason` leaves it empty although the rest decodes.
        let buf = truncated(&e, offset_of!(dg_event, reason));
        assert!(matches!(decode_buf(&buf), Event::Registration { account: AccountId(7), sip_status: 202, .. }));
    }

    #[test]
    fn every_event_type_decodes() {
        let codec = CString::new("opus/48000").unwrap();
        let mut e = full(DG_EVENT_CALL_MEDIA);
        e.media_state = DG_MEDIA_LOCAL_HOLD;
        e.srtp_active = 1;
        e.codec = codec.as_ptr();
        assert_eq!(
            unsafe { decode_event(&e) },
            Event::CallMedia {
                call: CallId(9),
                state: MediaState::LocalHold,
                srtp_active: true,
                codec: "opus/48000".into()
            }
        );
        let mut e = full(DG_EVENT_DTMF);
        e.dtmf_digit = b'#' as c_char;
        assert_eq!(unsafe { decode_event(&e) }, Event::Dtmf { call: CallId(9), digit: '#' });
        assert_eq!(unsafe { decode_event(&full(DG_EVENT_AUDIO_DEVICES_CHANGED)) }, Event::AudioDevicesChanged);
        assert_eq!(unsafe { decode_event(&full(DG_EVENT_HISTORY_CHANGED)) }, Event::HistoryChanged);
        let mut e = full(DG_EVENT_REG_STATE);
        e.reg_state = DG_REG_FAILED;
        assert!(matches!(
            unsafe { decode_event(&e) },
            Event::Registration { state: RegistrationState::Failed, sip_status: 202, .. }
        ));
    }

    #[test]
    fn unknown_values_are_tolerated() {
        assert_eq!(unsafe { decode_event(&full(99)) }, Event::Unknown { type_code: 99 });
        let mut e = full(DG_EVENT_REG_STATE);
        e.reg_state = 42;
        assert!(matches!(
            unsafe { decode_event(&e) },
            Event::Registration { state: RegistrationState::Unknown(42), .. }
        ));
        let mut e = full(DG_EVENT_CALL_STATE);
        e.call_state = 1000;
        e.direction = -5;
        assert!(matches!(
            unsafe { decode_event(&e) },
            Event::CallState { state: CallState::Unknown(1000), direction: CallDirection::Unknown(-5), .. }
        ));
        let mut e = full(DG_EVENT_CALL_TRANSFER);
        e.transfer_state = 77;
        assert!(matches!(
            unsafe { decode_event(&e) },
            Event::CallTransfer { state: TransferState::Unknown(77), .. }
        ));
        let mut e = full(DG_EVENT_AUDIO_STATE);
        e.audio_state = 99;
        assert!(matches!(unsafe { decode_event(&e) }, Event::AudioState { state: AudioState::Unknown(99), .. }));
    }

    #[test]
    fn presence_payload_is_owned_size_checked_and_tolerates_future_states() {
        let uri = CString::new("sip:alice@example.org").unwrap();
        let reason = CString::new("Meeting").unwrap();
        let mut event = full(DG_EVENT_PRESENCE);
        event.presence_id = 17;
        event.presence_state = DG_PRESENCE_BUSY;
        event.remote_uri = uri.as_ptr(); event.reason = reason.as_ptr();
        let decoded = unsafe { decode_event(&event) };
        assert_eq!(decoded, Event::Presence {
            subscription: PresenceId(17), account: AccountId(7), state: PresenceState::Busy,
            remote_uri: "sip:alice@example.org".into(), sip_status: 202, reason: "Meeting".into(),
        });
        for size in [offset_of!(dg_event, presence_id), offset_of!(dg_event, presence_state)] {
            let bytes = truncated(&event, size);
            assert!(matches!(unsafe { decode_event(bytes.as_ptr().cast()) }, Event::Presence { state: PresenceState::Unknown, .. }));
        }
        event.presence_state = 99;
        assert!(matches!(unsafe { decode_event(&event) }, Event::Presence { state: PresenceState::Other(99), .. }));
        for raw in [0, 1, 2, 3, 4, 99, -1] { assert_eq!(PresenceState::from_raw(raw).raw(), raw); }
        drop(uri); drop(reason);
        assert!(matches!(decoded, Event::Presence { reason, .. } if reason == "Meeting"));
    }
}
