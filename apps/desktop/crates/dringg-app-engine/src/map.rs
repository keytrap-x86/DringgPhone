//! Pure conversions between the `dringg` binding's types and the core crate's domain types. No engine needed: unit
//! tested in this file.

use dringg_app_core::domain as d;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

/// Binding error -> `EngineError { kind, status, message }`. The status number is the core's `dg_status`.
pub fn error(e: &dringg::Error) -> d::EngineError {
    d::EngineError::from_status(e.raw_status, e.message.clone())
}

pub fn result<T>(r: dringg::Result<T>) -> d::EngineResult<T> {
    r.map_err(|e| error(&e))
}

fn timestamp(t: Option<SystemTime>) -> Option<d::Timestamp> {
    t.and_then(|t| t.duration_since(UNIX_EPOCH).ok()).map(|dur| d::Timestamp(dur.as_millis() as i64))
}

fn system_time(t: Option<d::Timestamp>) -> Option<SystemTime> {
    t.filter(|t| t.0 > 0).map(|t| UNIX_EPOCH + Duration::from_millis(t.0 as u64))
}

pub fn account_id(id: dringg::AccountId) -> d::AccountId {
    d::AccountId(id.0)
}
pub fn call_id(id: dringg::CallId) -> d::CallId {
    d::CallId(id.0)
}

pub fn transport_to_binding(t: d::Transport) -> dringg::Transport {
    dringg::Transport::from_raw(t.raw())
}
pub fn srtp_to_binding(s: d::SrtpMode) -> dringg::SrtpMode {
    dringg::SrtpMode::from_raw(s.raw())
}

/// Every binding event, decoded by raw value so a newer core keeps its `Unknown(i32)` values. `RegistrationState::None`
/// of the binding is `Unregistered` here (same raw value 0).
pub fn event(e: &dringg::Event) -> d::Event {
    use dringg::Event as B;
    match e {
        B::Presence { subscription, account, state, remote_uri, sip_status, reason } => d::Event::Presence {
            subscription: d::PresenceId(subscription.0), account: account_id(*account), state: d::PresenceState::from_raw(state.raw()),
            remote_uri: remote_uri.clone(), sip_status: *sip_status, reason: reason.clone(),
        },
        B::Registration { account, state, sip_status, reason } => d::Event::Registration {
            account: account_id(*account),
            state: d::RegistrationState::from_raw(state.raw()),
            sip_status: *sip_status,
            reason: reason.clone(),
        },
        B::CallState { account, call, state, direction, remote_uri, sip_status, reason, .. } => d::Event::CallState {
            call: call_id(*call),
            account: account_id(*account),
            state: d::CallState::from_raw(state.raw()),
            direction: d::CallDirection::from_raw(direction.raw()),
            remote_uri: remote_uri.clone(),
            sip_status: *sip_status,
            reason: reason.clone(),
        },
        B::CallMedia { call, state, srtp_active, codec } => d::Event::CallMedia {
            call: call_id(*call),
            state: d::MediaState::from_raw(state.raw()),
            srtp_active: *srtp_active,
            codec: codec.clone(),
        },
        B::Dtmf { call, digit } => d::Event::Dtmf { call: call_id(*call), digit: *digit },
        B::AudioDevicesChanged => d::Event::AudioDevicesChanged,
        B::CallTransfer { account, call, state, sip_status, reason } => d::Event::CallTransfer {
            account: account_id(*account),
            call: call_id(*call),
            state: d::TransferState::from_raw(state.raw()),
            sip_status: *sip_status,
            reason: reason.clone(),
        },
        B::HistoryChanged => d::Event::HistoryChanged,
        B::AudioState { state, reason } => d::Event::AudioState { state: d::AudioState::from_raw(state.raw()), reason: reason.clone() },
        B::Unknown { type_code } => d::Event::Unknown { type_id: *type_code },
        // `dringg::Event` is #[non_exhaustive]: a variant added by a newer binding reaches the app as unknown.
        _ => d::Event::Unknown { type_id: -1 },
    }
}

/// The engine account configuration. The password is copied into the binding's struct only for the duration of
/// `add_account` (the binding zeroes it afterwards).
pub fn account_config(c: &d::AccountConfiguration, password: Option<&str>) -> dringg::AccountConfig {
    let mut a = dringg::AccountConfig::new(c.username.clone(), c.domain.clone());
    a.display_name = c.display_name.clone();
    a.auth_username = c.auth_username.clone();
    a.password = password.map(str::to_string);
    a.outbound_proxy = c.outbound_proxy.clone();
    a.transport = transport_to_binding(c.transport);
    a.srtp = srtp_to_binding(c.srtp);
    a.srtp_allow_insecure_signaling = c.srtp_allow_insecure_signaling;
    a.registration_expiry_sec = c.registration_expiry_seconds;
    a.register_on_add = c.register_on_add;
    a.uuid = c.uuid.map(|u| u.to_string());
    a
}

pub fn saved_to_binding(s: &d::SavedAccount) -> dringg::SavedAccount {
    let mut b = dringg::SavedAccount::new(s.username.clone(), s.domain.clone());
    b.uuid = s.uuid.map(|u| u.to_string());
    b.display_name = s.display_name.clone();
    b.auth_username = s.auth_username.clone();
    b.outbound_proxy = s.outbound_proxy.clone();
    b.transport = transport_to_binding(s.transport);
    b.srtp = srtp_to_binding(s.srtp);
    b.srtp_allow_insecure_signaling = s.srtp_allow_insecure_signaling;
    b.registration_expiry_sec = s.registration_expiry;
    b.enabled = s.enabled;
    b.sort_order = s.sort_order;
    b.created_at = system_time(s.created_at);
    b.updated_at = system_time(s.updated_at);
    b
}

/// A row whose uuid does not parse keeps `uuid: None` (the storage layer then skips it as unusable).
pub fn saved_from_binding(b: &dringg::SavedAccount) -> d::SavedAccount {
    d::SavedAccount {
        uuid: b.uuid.as_deref().and_then(d::Uuid::parse),
        display_name: b.display_name.clone(),
        username: b.username.clone(),
        domain: b.domain.clone(),
        auth_username: b.auth_username.clone(),
        outbound_proxy: b.outbound_proxy.clone(),
        transport: d::Transport::from_raw(b.transport.raw()),
        srtp: d::SrtpMode::from_raw(b.srtp.raw()),
        srtp_allow_insecure_signaling: b.srtp_allow_insecure_signaling,
        registration_expiry: b.registration_expiry_sec,
        enabled: b.enabled,
        sort_order: b.sort_order,
        created_at: timestamp(b.created_at),
        updated_at: timestamp(b.updated_at),
    }
}

pub fn history(h: &dringg::HistoryEntry) -> d::HistoryEntry {
    d::HistoryEntry {
        id: h.id,
        direction: d::CallDirection::from_raw(h.direction.raw()),
        answered: h.answered,
        missed: h.missed,
        srtp: h.srtp,
        end_sip_status: h.end_sip_status,
        started_at: timestamp(h.started_at),
        answered_at: timestamp(h.answered_at),
        ended_at: timestamp(h.ended_at),
        duration_secs: h.duration.as_secs_f64(),
        remote_uri: h.remote_uri.clone(),
        remote_display: h.remote_display.clone(),
        account_uuid: h.account_uuid.as_deref().and_then(d::Uuid::parse),
        account_label: h.account_label.clone(),
        end_reason: h.end_reason.clone(),
        codec: h.codec.clone(),
    }
}

pub fn device(a: &dringg::AudioDevice) -> d::AudioDevice {
    d::AudioDevice {
        id: a.id,
        name: a.name.clone(),
        driver: a.driver.clone(),
        input_channels: a.input_channels,
        output_channels: a.output_channels,
        is_default_input: a.is_default_input,
        is_default_output: a.is_default_output,
    }
}

pub fn selection_from_binding(s: dringg::DeviceSelection) -> d::AudioDeviceSelection {
    match s {
        dringg::DeviceSelection::SystemDefault => d::AudioDeviceSelection::SystemDefault,
        dringg::DeviceSelection::Device(i) => d::AudioDeviceSelection::Device(i),
    }
}
pub fn selection_to_binding(s: d::AudioDeviceSelection) -> dringg::DeviceSelection {
    match s {
        d::AudioDeviceSelection::SystemDefault => dringg::DeviceSelection::SystemDefault,
        d::AudioDeviceSelection::Device(i) => dringg::DeviceSelection::Device(i),
    }
}

pub fn statistics(s: &dringg::CallStats) -> d::CallStatistics {
    d::CallStatistics {
        duration_ms: s.duration_ms,
        rx_packets: s.rx_packets,
        tx_packets: s.tx_packets,
        rx_lost: s.rx_lost,
        rx_jitter_microseconds: s.rx_jitter_usec,
        rtt_microseconds: s.rtt_usec,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_event_maps_with_raw_values_kept() {
        let reg = event(&dringg::Event::Registration {
            account: dringg::AccountId(3),
            state: dringg::RegistrationState::Failed,
            sip_status: 403,
            reason: "Forbidden".into(),
        });
        assert_eq!(reg, d::Event::Registration { account: d::AccountId(3), state: d::RegistrationState::Failed, sip_status: 403, reason: "Forbidden".into() });
        assert_eq!(
            event(&dringg::Event::Registration { account: dringg::AccountId(1), state: dringg::RegistrationState::None, sip_status: 0, reason: String::new() }),
            d::Event::Registration { account: d::AccountId(1), state: d::RegistrationState::Unregistered, sip_status: 0, reason: String::new() }
        );
        let cs = event(&dringg::Event::CallState {
            account: dringg::AccountId(1),
            call: dringg::CallId(7),
            state: dringg::CallState::Unknown(42),
            direction: dringg::CallDirection::Incoming,
            remote_uri: "sip:600@h".into(),
            sip_status: 180,
            reason: "Ringing".into(),
            push_token: None,
        });
        assert_eq!(
            cs,
            d::Event::CallState {
                call: d::CallId(7),
                account: d::AccountId(1),
                state: d::CallState::Unknown(42),
                direction: d::CallDirection::Incoming,
                remote_uri: "sip:600@h".into(),
                sip_status: 180,
                reason: "Ringing".into()
            }
        );
        assert_eq!(
            event(&dringg::Event::CallMedia { call: dringg::CallId(7), state: dringg::MediaState::LocalHold, srtp_active: true, codec: "opus/48000".into() }),
            d::Event::CallMedia { call: d::CallId(7), state: d::MediaState::LocalHold, srtp_active: true, codec: "opus/48000".into() }
        );
        assert_eq!(event(&dringg::Event::Dtmf { call: dringg::CallId(2), digit: '#' }), d::Event::Dtmf { call: d::CallId(2), digit: '#' });
        assert_eq!(event(&dringg::Event::AudioDevicesChanged), d::Event::AudioDevicesChanged);
        assert_eq!(event(&dringg::Event::HistoryChanged), d::Event::HistoryChanged);
        assert_eq!(
            event(&dringg::Event::CallTransfer { account: dringg::AccountId(1), call: dringg::CallId(2), state: dringg::TransferState::Accepted, sip_status: 202, reason: "Accepted".into() }),
            d::Event::CallTransfer { account: d::AccountId(1), call: d::CallId(2), state: d::TransferState::Accepted, sip_status: 202, reason: "Accepted".into() }
        );
        assert_eq!(
            event(&dringg::Event::AudioState { state: dringg::AudioState::Failed, reason: "no device".into() }),
            d::Event::AudioState { state: d::AudioState::Failed, reason: "no device".into() }
        );
        assert_eq!(
            event(&dringg::Event::AudioState { state: dringg::AudioState::WaitingForSession, reason: String::new() }),
            d::Event::AudioState { state: d::AudioState::WaitingForSession, reason: String::new() }
        );
        assert_eq!(event(&dringg::Event::AudioState { state: dringg::AudioState::None, reason: String::new() }), d::Event::AudioState { state: d::AudioState::NotAnAudioState, reason: String::new() });
        assert_eq!(event(&dringg::Event::Unknown { type_code: 99 }), d::Event::Unknown { type_id: 99 });
    }

    #[test]
    fn errors_keep_status_and_message() {
        let e = dringg::Error { code: dringg::ErrorCode::Storage, raw_status: dringg::ErrorCode::Storage.raw(), message: "disk".into() };
        let m = error(&e);
        assert_eq!((m.kind, m.message.as_str()), (d::ErrorKind::Storage, "disk"));
        let e = dringg::Error { code: dringg::ErrorCode::Unknown(77), raw_status: 77, message: String::new() };
        assert_eq!(error(&e).kind, d::ErrorKind::Unknown(77));
        assert_eq!(error(&dringg::Error { code: dringg::ErrorCode::AlreadyExists, raw_status: dringg::ErrorCode::AlreadyExists.raw(), message: String::new() }).kind, d::ErrorKind::AlreadyExists);
    }

    #[test]
    fn account_config_carries_everything_and_password_only_when_given() {
        let mut c = d::AccountConfiguration::new("1003", "127.0.0.1:5060");
        c.display_name = Some("Desk".into());
        c.auth_username = Some("auth".into());
        c.outbound_proxy = Some("sip:proxy".into());
        c.transport = d::Transport::Tcp;
        c.srtp = d::SrtpMode::Mandatory;
        c.srtp_allow_insecure_signaling = true;
        c.registration_expiry_seconds = 300;
        c.register_on_add = false;
        c.uuid = Some(d::Uuid(0xABCD));
        let a = account_config(&c, Some("pw"));
        assert_eq!((a.username.as_str(), a.domain.as_str()), ("1003", "127.0.0.1:5060"));
        assert_eq!((a.transport, a.srtp), (dringg::Transport::Tcp, dringg::SrtpMode::Mandatory));
        assert!(a.srtp_allow_insecure_signaling && !a.register_on_add);
        assert_eq!(a.registration_expiry_sec, 300);
        assert_eq!(a.uuid.as_deref(), Some("00000000-0000-0000-0000-00000000abcd"));
        assert_eq!(a.password.as_deref(), Some("pw"));
        assert!(!format!("{a:?}").contains("pw\""), "binding redacts the password in Debug");
        assert_eq!(account_config(&c, None).password, None);
    }

    #[test]
    fn saved_accounts_round_trip() {
        let mut s = d::SavedAccount::new("1003", "pbx:5061");
        s.uuid = Some(d::Uuid(0x1234_5678_9abc_4def_8123_4567_89ab_cdef));
        s.display_name = Some("Office".into());
        s.transport = d::Transport::Tls;
        s.srtp = d::SrtpMode::Optional;
        s.registration_expiry = 600;
        s.enabled = false;
        s.sort_order = 3;
        s.created_at = Some(d::Timestamp(1_700_000_000_123));
        let back = saved_from_binding(&saved_to_binding(&s));
        assert_eq!(back, s);
        let mut bad = saved_to_binding(&s);
        bad.uuid = Some("not-a-uuid".into());
        assert_eq!(saved_from_binding(&bad).uuid, None);
    }

    #[test]
    fn history_devices_selection_and_stats() {
        let h = dringg::HistoryEntry {
            id: 9,
            direction: dringg::CallDirection::Outgoing,
            answered: true,
            missed: false,
            srtp: true,
            end_sip_status: 200,
            started_at: Some(UNIX_EPOCH + Duration::from_millis(1_000)),
            answered_at: Some(UNIX_EPOCH + Duration::from_millis(2_000)),
            ended_at: Some(UNIX_EPOCH + Duration::from_millis(5_500)),
            duration: Duration::from_millis(3_500),
            remote_uri: "sip:600@h".into(),
            remote_display: "Echo".into(),
            account_uuid: Some("00000000-0000-0000-0000-00000000abcd".into()),
            account_label: "1003@h".into(),
            end_reason: "Normal".into(),
            codec: "opus/48000".into(),
        };
        let m = history(&h);
        assert_eq!((m.id, m.answered, m.srtp, m.end_sip_status), (9, true, true, 200));
        assert_eq!((m.started_at, m.ended_at), (Some(d::Timestamp(1_000)), Some(d::Timestamp(5_500))));
        assert_eq!(m.duration_secs, 3.5);
        assert_eq!(m.account_uuid, Some(d::Uuid(0xabcd)));
        let dev = device(&dringg::AudioDevice {
            id: 2,
            name: "Mic".into(),
            driver: "CoreAudio".into(),
            input_channels: 1,
            output_channels: 0,
            is_default_input: true,
            is_default_output: false,
        });
        assert_eq!((dev.id, dev.name.as_str(), dev.input_channels, dev.is_default_input), (2, "Mic", 1, true));
        for s in [d::AudioDeviceSelection::SystemDefault, d::AudioDeviceSelection::Device(4)] {
            assert_eq!(selection_from_binding(selection_to_binding(s)), s);
        }
        let st = statistics(&dringg::CallStats { duration_ms: 1, rx_packets: 2, tx_packets: 3, rx_lost: 4, rx_jitter_usec: 5, rtt_usec: 6 });
        assert_eq!((st.rx_packets, st.tx_packets, st.rx_jitter_microseconds, st.rtt_microseconds), (2, 3, 5, 6));
    }
}
