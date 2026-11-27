//! Tests of the store and the intent models against the fake engine. Each group names the Swift test it was ported from.

use super::testkit::Rig;
use super::*;
use crate::domain::*;
use crate::engine::EngineClient;
use crate::i18n::Msg;
use crate::platform::*;
use crate::presentation::audio::{AudioDeviceKey, AudioPreference};
use crate::presentation::history_row::tests::entry;
use crate::state::*;
use crate::storage::AccountStorageMode;
use std::sync::{Arc, Mutex};

const ACC: AccountId = AccountId(1);

fn call_ev(id: i32, st: CallState, dir: CallDirection, uri: &str, status: i32) -> Event {
    Event::CallState { call: CallId(id), account: ACC, state: st, direction: dir, remote_uri: uri.into(), sip_status: status, reason: String::new() }
}
fn active(r: &Rig, id: i32) {
    r.send(call_ev(id, CallState::Active, CallDirection::Outgoing, "sip:600@x", 200));
    r.send(Event::CallMedia { call: CallId(id), state: MediaState::Active, srtp_active: true, codec: "opus".into() });
}
fn registered(r: &Rig, acc: i32) {
    r.send(Event::Registration { account: AccountId(acc), state: RegistrationState::Registered, sip_status: 200, reason: "OK".into() });
}
fn stored(n: u128, user: &str) -> StoredAccount {
    StoredAccount::new(Uuid(n), user, "pbx")
}

// ---- From StoreTests ----

#[test]
fn authoritative_master_suppresses_new_incoming_forks_without_preempting_existing_calls() {
    use std::sync::atomic::{AtomicBool, Ordering};
    let r = Rig::new();
    assert!(r.store.save_account(&stored(1, "alice"), Some("secret")).is_none());
    let allowed = Arc::new(AtomicBool::new(true));
    let policy = allowed.clone();
    r.store.set_incoming_admission(Arc::new(move |_| policy.load(Ordering::SeqCst)));
    r.send(call_ev(10, CallState::Incoming, CallDirection::Incoming, "sip:first@x", 0));
    allowed.store(false, Ordering::SeqCst);
    r.send(call_ev(10, CallState::Active, CallDirection::Incoming, "sip:first@x", 200));
    assert_eq!(r.store.state().calls[&CallId(10)].state, CallState::Active);
    r.send(call_ev(11, CallState::Incoming, CallDirection::Incoming, "sip:second@x", 0));
    r.send(Event::CallMedia { call: CallId(11), state: MediaState::Active, srtp_active: false, codec: "PCMU".into() });
    r.send(call_ev(11, CallState::Ended, CallDirection::Incoming, "sip:second@x", 486));
    assert!(!r.store.state().calls.contains_key(&CallId(11)));
    allowed.store(true, Ordering::SeqCst);
    r.send(call_ev(12, CallState::Incoming, CallDirection::Incoming, "sip:third@x", 0));
    assert!(r.store.state().calls.contains_key(&CallId(12)));
}

#[test]
fn engine_creation_failure_is_visible_state_and_intents_degrade() {
    let r = Rig::unstarted();
    assert_eq!(r.store.state().engine, EngineStatus::Starting);
    let e = PresentableError::from_engine(&EngineError::from_status(4, "engine already exists"), Msg::ActionStartEngine);
    r.store.fail_start(e);
    let EngineStatus::Failed(e) = r.store.state().engine else { panic!("expected failed") };
    assert_eq!(e.code, Some(ErrorKind::AlreadyExists));
    assert!(e.detail.contains("engine already exists"));
    assert!(r.store.place_call_on(ACC, "600").is_err());
    assert!(r.engine.calls().is_empty(), "the engine is not touched");
    assert!(r.store.answer(CallId(1)).is_err());
    assert!(r.store.state().last_error.is_some());
}

#[test]
fn intents_map_to_engine_calls() {
    let r = Rig::new();
    assert_eq!(r.store.state().engine, EngineStatus::Running);
    let mut cfg = AccountConfiguration::new("1003", "127.0.0.1");
    cfg.srtp = SrtpMode::Mandatory;
    let acc = r.store.add_account(&cfg, Some("pw")).unwrap();
    assert_eq!(acc, AccountId(1));
    assert_eq!(r.engine.passwords(), [Some("pw".to_string())], "the password reaches the engine");
    assert_eq!(r.store.state().accounts[&acc].config.as_ref().unwrap().srtp, SrtpMode::Mandatory);
    r.store.set_registered(false, acc).unwrap();
    let call = r.store.place_call_on(acc, "600").unwrap();
    assert_eq!(call, CallId(10));
    r.send(call_ev(10, CallState::Incoming, CallDirection::Incoming, "sip:x@y", 0));
    r.store.answer(call).unwrap();
    active(&r, 10);
    r.store.send_dtmf("12#").unwrap();
    r.store.hang_up(call).unwrap();
    r.store.remove_account(acc).unwrap();
    assert_eq!(
        r.engine.calls(),
        ["addAccount:1003@127.0.0.1", "setRegistered:1:false", "makeCall:1:600", "answer:10", "dtmf:10:12#", "hangUp:10", "removeAccount:1"]
    );
    assert!(!r.store.state().accounts.contains_key(&acc));
    assert_eq!(r.store.state().last_error, None);
}

#[test]
fn password_not_retained_in_state() {
    let r = Rig::new();
    r.store.add_account(&AccountConfiguration::new("u", "d"), Some("hunter2-secret")).unwrap();
    assert!(!format!("{:?}", r.store.state()).contains("hunter2-secret"));
    assert!(!format!("{:?}", r.store.meta()).contains("hunter2-secret"));
}

#[test]
fn hold_and_mute_toggle_track_requested_flags() {
    let r = Rig::new();
    let call = CallId(10);
    r.send(call_ev(10, CallState::Active, CallDirection::Outgoing, "sip:600@x", 200));
    r.store.toggle_hold(call).unwrap();
    r.store.toggle_mute(call).unwrap();
    let c = r.store.state().calls[&call].clone();
    assert!(c.hold_requested && c.mute_requested);
    r.store.toggle_hold(call).unwrap();
    r.store.toggle_mute(call).unwrap();
    let c = r.store.state().calls[&call].clone();
    assert!(!c.hold_requested && !c.mute_requested);
    assert_eq!(r.engine.calls(), ["hold:10:true", "mute:10:true", "hold:10:false", "mute:10:false"]);
    r.store.toggle_hold(CallId(999)).unwrap(); // unknown call: no engine call
    assert_eq!(r.engine.calls().len(), 4);
}

#[test]
fn engine_errors_surface_and_flags_stay_unchanged() {
    let r = Rig::new();
    let call = CallId(10);
    r.send(call_ev(10, CallState::Active, CallDirection::Outgoing, "sip:x", 0));
    r.engine.fail_with(Some(EngineError::from_status(3, "no such call")));
    assert!(r.store.toggle_mute(call).is_err());
    assert!(!r.store.state().calls[&call].mute_requested);
    let e = r.store.state().last_error.unwrap();
    assert_eq!((e.title.as_str(), e.code), ("Mute failed", Some(ErrorKind::NotFound)));
    assert!(e.detail.contains("no such call"));
    r.store.dismiss_error();
    assert_eq!(r.store.state().last_error, None);
    assert!(r.store.add_account(&AccountConfiguration::new("", ""), None).is_err());
    assert!(r.store.state().accounts.is_empty());
    r.engine.fail_with(None);
}

#[test]
fn events_before_call_returns_create_entry_once() {
    let r = Rig::new();
    r.engine.set_events_before_make_call_returns(vec![call_ev(10, CallState::Dialing, CallDirection::Outgoing, "sip:600@x", 0)]);
    let id = r.store.place_call_on(ACC, "600").unwrap();
    let s = r.store.state();
    assert_eq!(s.calls[&id].state, CallState::Dialing);
    assert_eq!(s.calls.len(), 1);
    assert_eq!(s.focused_call().map(|c| c.id), Some(id));
}

#[test]
fn shutdown_stops_engine_once_and_start_does_not_restart() {
    let r = Rig::new();
    r.store.shutdown();
    assert_eq!(r.store.state().engine, EngineStatus::Stopped);
    assert_eq!(r.engine.shutdown_count(), 1);
    r.store.shutdown();
    assert_eq!(r.engine.shutdown_count(), 1, "idempotent");
    r.store.start();
    assert_eq!(r.store.state().engine, EngineStatus::Stopped, "no restart after shutdown");
}

#[test]
fn successful_retry_after_creation_failure_restores_accounts_once() {
    let r = Rig::unstarted();
    let account = stored(1, "1001");
    r.engine.seed_saved(vec![account.saved()]);
    r.store.fail_start(PresentableError::new("Availability failed", "Try again"));
    assert!(r.engine.calls().is_empty());
    r.store.start();
    assert_eq!(r.store.state().engine, EngineStatus::Running);
    assert_eq!(r.store.state().profiles.len(), 1);
    assert_eq!(r.engine.calls(), ["addAccount:1001@pbx"]);
    r.store.start();
    assert_eq!(r.engine.calls(), ["addAccount:1001@pbx"]);
}

#[test]
fn dismiss_ended_call() {
    let r = Rig::new();
    r.send(call_ev(10, CallState::Active, CallDirection::Outgoing, "sip:x", 0));
    r.store.dismiss_call(CallId(10));
    assert_eq!(r.store.state().calls.len(), 1, "a live call is never dismissed");
    r.send(call_ev(10, CallState::Ended, CallDirection::Outgoing, "sip:x", 200));
    r.store.dismiss_call(CallId(10));
    assert!(r.store.state().calls.is_empty());
}

#[test]
fn tls_status_comes_from_the_engine_and_the_form_follows() {
    let r = Rig::unstarted();
    r.engine.set_tls(TlsStatus::Unavailable { reason: "no system anchors could be loaded".into() });
    r.store.start();
    let m = r.store.meta();
    assert_eq!(m.tls_unavailable_reason().as_deref(), Some("no system anchors could be loaded"));
    let form = crate::presentation::account_form::AccountForm::new(m.tls.is_available(), m.tls_unavailable_reason());
    assert!(!form.is_transport_selectable(StoredTransport::Tls));
    assert_eq!(Rig::new().store.meta().tls_unavailable_reason(), None);
}

// ---- store plumbing ----

#[test]
fn subscribers_see_ordered_changes_and_not_no_ops() {
    let r = Rig::new();
    let seen: Arc<Mutex<Vec<(u64, u64)>>> = Arc::new(Mutex::new(vec![]));
    let s2 = seen.clone();
    r.store.subscribe(Arc::new(move |old, new| s2.lock().unwrap().push((old.history_revision, new.history_revision))));
    r.send(Event::HistoryChanged);
    r.send(Event::Unknown { type_id: 1 }); // changes nothing
    r.send(Event::HistoryChanged);
    r.store.set_network(NetworkStatus::Online); // already online
    assert_eq!(*seen.lock().unwrap(), [(0, 1), (1, 2)]);
    r.store.set_network(NetworkStatus::Offline);
    assert_eq!(seen.lock().unwrap().len(), 3);
}

#[test]
fn missed_calls_are_cleared_once_with_one_notification() {
    let r = Rig::new();
    let n = Arc::new(Mutex::new(0));
    let n2 = n.clone();
    r.send(call_ev(1, CallState::Incoming, CallDirection::Incoming, "sip:a@b", 0));
    r.send(call_ev(2, CallState::Incoming, CallDirection::Incoming, "sip:c@d", 0));
    r.store.hang_up(CallId(1)).unwrap();
    r.send(call_ev(1, CallState::Ended, CallDirection::Incoming, "sip:a@b", 0));
    r.send(call_ev(2, CallState::Ended, CallDirection::Incoming, "sip:c@d", 0));
    let ids: Vec<_> = r.store.state().missed_calls.iter().map(|m| m.id).collect();
    assert_eq!(ids, [CallId(2)], "declining is not missed");
    r.store.subscribe(Arc::new(move |_, _| *n2.lock().unwrap() += 1));
    r.store.clear_missed_calls();
    assert!(r.store.state().missed_calls.is_empty());
    r.store.clear_missed_calls();
    assert_eq!(*n.lock().unwrap(), 1, "no change, no callback");
}

#[test]
fn answer_marks_handled_skips_calls_that_stopped_ringing_and_is_not_reentrant() {
    let r = Rig::new();
    r.send(call_ev(1, CallState::Incoming, CallDirection::Incoming, "sip:a@b", 0));
    r.store.answer(CallId(1)).unwrap();
    assert_eq!(r.engine.calls(), ["answer:1"]);
    assert!(r.store.state().calls[&CallId(1)].user_handled);
    // The caller hung up meanwhile: no answer is sent.
    r.send(call_ev(2, CallState::Incoming, CallDirection::Incoming, "sip:a@b", 0));
    r.send(call_ev(2, CallState::Connecting, CallDirection::Incoming, "sip:a@b", 0));
    r.store.answer(CallId(2)).unwrap();
    assert_eq!(r.engine.calls(), ["answer:1"]);
    // A second concurrent answer for the same call is ignored.
    r.store.answering.lock().unwrap().insert(CallId(1));
    r.store.answer(CallId(1)).unwrap();
    assert_eq!(r.engine.calls(), ["answer:1"]);
}

#[test]
fn notification_actions_are_routed() {
    let r = Rig::new();
    r.send(call_ev(1, CallState::Incoming, CallDirection::Incoming, "sip:a@b", 0));
    r.send(call_ev(2, CallState::Incoming, CallDirection::Incoming, "sip:a@b", 0));
    assert_eq!(r.store.handle_notification_action(NotificationAction::Answer(CallId(1))), NotificationRoute::Done);
    assert_eq!(r.store.handle_notification_action(NotificationAction::Decline(CallId(2))), NotificationRoute::Done);
    assert_eq!(r.store.handle_notification_action(NotificationAction::Open), NotificationRoute::ShowCalls);
    assert_eq!(r.engine.calls(), ["answer:1", "hangUp:2"]);
}

// ---- From MultiCallTests.MultiCallStoreTests ----

#[test]
fn switch_sends_resume_and_moves_focus_answer_does_not_hold_first() {
    let r = Rig::new();
    let (a, b) = (CallId(1), CallId(2));
    r.send(call_ev(1, CallState::Active, CallDirection::Outgoing, "sip:x", 0));
    r.send(call_ev(2, CallState::Incoming, CallDirection::Incoming, "sip:x", 0));
    r.send(Event::CallMedia { call: a, state: MediaState::Active, srtp_active: true, codec: "opus".into() });
    assert_eq!(r.store.state().audio_focus, Some(a));
    r.store.answer(b).unwrap();
    assert_eq!(r.engine.calls(), ["answer:2"], "no app-side hold before answering: the core holds the other call");
    r.send(call_ev(2, CallState::Active, CallDirection::Incoming, "sip:x", 200));
    r.send(Event::CallMedia { call: b, state: MediaState::Active, srtp_active: true, codec: "opus".into() });
    r.send(Event::CallMedia { call: a, state: MediaState::LocalHold, srtp_active: true, codec: "opus".into() });
    assert_eq!(r.store.state().audio_focus, Some(b));
    r.store.switch_to(a).unwrap();
    assert_eq!(r.engine.calls().last().unwrap(), "hold:1:false", "Switch = set_hold(false)");
    assert_eq!(r.store.state().audio_focus, Some(a));
    r.store.hold(a).unwrap();
    assert_eq!(r.engine.calls().last().unwrap(), "hold:1:true");
    assert!(r.store.state().calls[&a].hold_requested);
}

#[test]
fn switch_on_unfocused_active_call_moves_focus_without_event() {
    let r = Rig::new();
    active(&r, 1);
    active(&r, 2);
    assert_eq!(r.store.state().audio_focus, Some(CallId(2)));
    r.store.switch_to(CallId(1)).unwrap();
    assert_eq!(r.store.state().audio_focus, Some(CallId(1)));
}

#[test]
fn failed_switch_changes_nothing() {
    let r = Rig::new();
    active(&r, 1);
    active(&r, 2);
    r.engine.fail_op("setHold", Some(EngineError::from_status(2, "invalid state")));
    assert!(r.store.switch_to(CallId(1)).is_err());
    assert_eq!(r.store.state().audio_focus, Some(CallId(2)));
}

// ---- DTMF routing and place_call rules ----

#[test]
fn dtmf_goes_to_the_focused_connected_call_only() {
    let r = Rig::new();
    active(&r, 1);
    active(&r, 2); // 2 takes the focus; 1 stays ACTIVE (automatic hold refused)
    r.store.send_dtmf("7").unwrap();
    assert_eq!(r.engine.calls(), ["dtmf:2:7"]);
    r.send(Event::CallMedia { call: CallId(2), state: MediaState::LocalHold, srtp_active: true, codec: String::new() });
    assert!(r.store.send_dtmf("8").is_err(), "focused but held: no tones, and never to another call");
    assert_eq!(r.engine.calls().len(), 1);
    assert_eq!(r.store.dtmf_target(), None);
    assert!(r.store.send_dtmf("").is_err());
    assert!(r.store.send_dtmf("+").is_err(), "'+' is not a DTMF character");
    assert!(r.store.send_dtmf("1a").is_err());
}

#[test]
fn place_call_applies_the_dial_rules() {
    let r = Rig::new();
    assert_eq!(r.store.place_call("600", None).unwrap_err().detail, "Add an account first.");
    r.store.save_account(&stored(1, "1003"), None);
    assert_eq!(r.store.place_call("600", None).unwrap_err().detail, "No account is registered.");
    registered(&r, 1);
    assert_eq!(r.store.place_call("  ", None).unwrap_err().detail, "Enter a number or address.");
    assert!(r.engine.calls().iter().all(|c| !c.starts_with("makeCall")));
    assert_eq!(r.store.place_call("  600 ", None).unwrap(), CallId(10));
    assert_eq!(r.engine.calls().last().unwrap(), "makeCall:1:600", "trimmed, nothing else changed");
    for i in 0..3 {
        r.send(call_ev(20 + i, CallState::Ringing, CallDirection::Outgoing, "sip:x", 0));
    }
    r.send(call_ev(10, CallState::Ringing, CallDirection::Outgoing, "sip:x", 0));
    let e = r.store.place_call("600", None).unwrap_err();
    assert_eq!(e.detail, "Maximum of 4 calls reached. End a call first.");
    assert_eq!(r.store.state().last_error, None, "inline, not the global banner");
}

#[test]
fn place_call_uses_the_selected_account_when_dialable_else_the_first_registered() {
    let r = Rig::new();
    r.store.save_account(&stored(1, "1003"), None);
    r.store.save_account(&stored(2, "1004"), None);
    registered(&r, 1);
    registered(&r, 2);
    r.store.place_call("600", Some(Uuid(2))).unwrap();
    assert_eq!(r.engine.calls().last().unwrap(), "makeCall:2:600");
    r.store.place_call("600", Some(Uuid(99))).unwrap();
    assert_eq!(r.engine.calls().last().unwrap(), "makeCall:1:600");
    r.send(Event::Registration { account: AccountId(2), state: RegistrationState::Failed, sip_status: 403, reason: String::new() });
    r.store.place_call("600", Some(Uuid(2))).unwrap();
    assert_eq!(r.engine.calls().last().unwrap(), "makeCall:1:600", "an unregistered selection is not used silently... the first registered is");
}

// ---- From AccountTests (store level) ----

#[test]
fn restore_on_launch_reads_core_hands_password_to_engine_and_uses_secret_store_as_truth() {
    let r = Rig::unstarted();
    let mut ok = stored(1, "1001");
    ok.domain = "d1".into();
    let mut open = stored(2, "1003");
    open.domain = "d3".into();
    open.enabled = false;
    r.engine.seed_saved(vec![ok.saved(), open.saved()]);
    r.secrets.set_password("pw-ok", ok.id).unwrap();
    r.store.start();
    assert_eq!(r.store.meta().account_storage_mode, AccountStorageMode::Core);
    assert_eq!(r.engine.calls(), ["addAccount:1001@d1", "addAccount:1003@d3"]);
    let cfgs = r.engine.added_configs();
    assert_eq!(r.engine.passwords(), [Some("pw-ok".to_string()), None]);
    assert_eq!(cfgs[0].uuid, Some(ok.id), "history rows link to the saved account");
    assert!(!cfgs[1].register_on_add, "disabled account is added unregistered");
    let s = r.store.state();
    let names: Vec<_> = s.profiles.iter().map(|p| p.settings.username.clone()).collect();
    assert_eq!(names, ["1001", "1003"]);
    assert!(s.profiles[0].settings.has_password, "derived from the secret store");
    assert!(!s.profiles[1].settings.has_password);
    assert_eq!(s.last_error, None);
    assert!(!format!("{s:?}").contains("pw-ok"));
}

#[test]
fn restore_password_required_when_hint_says_so_and_unreadable_store_surfaces_error() {
    let r = Rig::unstarted();
    r.engine.seed_saved(vec![stored(1, "a").saved()]);
    r.prefs.set_bool(&r.store.identity().pref_key(&format!("hasPassword.{}", Uuid(1))), true);
    r.store.start();
    assert!(r.store.state().profiles[0].password_required);
    assert!(r.engine.calls().is_empty(), "not handed to the engine without its password");
    let r2 = Rig::unstarted();
    r2.engine.seed_saved(vec![stored(1, "a").saved()]);
    r2.secrets.set_failing_op("read", "authorization failed");
    r2.store.start();
    assert!(r2.store.state().profiles[0].password_required);
    assert!(r2.store.state().last_error.unwrap().detail.contains("authorization failed"));
}

#[test]
fn restore_engine_rejection_keeps_account_visible_with_reason() {
    let r = Rig::unstarted();
    r.engine.seed_saved(vec![stored(1, "1001").saved()]);
    r.engine.fail_op("addAccount", Some(EngineError::from_status(1, "bad domain")));
    r.store.start();
    let p = r.store.state().profiles[0].clone();
    assert!(p.engine_id.is_none());
    assert!(p.engine_error.unwrap().contains("bad domain"));
}

#[test]
fn unreadable_database_list_is_reported_not_silent_store() {
    let r = Rig::unstarted();
    r.engine.fail_op("savedAccounts", Some(EngineError::from_status(8, "disk I/O error")));
    r.store.start();
    assert!(r.store.state().profiles.is_empty());
    let issues = r.store.meta().storage_issues;
    assert!(issues[0].detail.contains("disk I/O error"));
}

#[test]
fn save_new_account_stores_password_in_secret_store_only_and_settings_in_core() {
    let r = Rig::new();
    let mut s = stored(1, "1003");
    s.has_password = true;
    assert_eq!(r.store.save_account(&s, Some("hunter2")), None);
    assert_eq!(r.secrets.password(s.id).unwrap().as_deref(), Some("hunter2"));
    assert_eq!(r.engine.passwords().last().unwrap().as_deref(), Some("hunter2"));
    assert_eq!(r.engine.added_configs().last().unwrap().uuid, Some(s.id));
    assert!(r.store.state().profiles[0].settings.has_password);
    assert!(!format!("{:?}", r.store.state()).contains("hunter2"));
    let rows = r.engine.saved();
    assert_eq!(rows.iter().map(|x| x.uuid).collect::<Vec<_>>(), [Some(s.id)], "settings are in the core database with the same uuid");
    assert!(!format!("{rows:?}").contains("hunter2"), "no password anywhere in what the database holds");
    // The has-password hint is remembered (the core has no such field).
    assert_eq!(r.prefs.get_bool(&r.store.identity().pref_key(&format!("hasPassword.{}", s.id))), Some(true));
}

#[test]
fn core_validation_error_is_returned_inline_and_nothing_persisted() {
    let r = Rig::new();
    r.engine.fail_op("addAccount", Some(EngineError::from_status(1, "SDES keys over non-TLS signalling refused")));
    let mut s = stored(1, "u");
    s.srtp = StoredSrtp::Mandatory;
    let e = r.store.save_account(&s, Some("pw")).unwrap();
    assert!(e.detail.contains("SDES keys"));
    assert_eq!(r.store.state().last_error, None, "inline, not the global banner");
    assert!(r.store.state().profiles.is_empty());
    assert_eq!(r.secrets.count(), 0, "no password stored for a rejected account");
    assert!(r.engine.saved().is_empty());
}

#[test]
fn database_write_failure_is_reported() {
    let r = Rig::new();
    r.engine.fail_op("saveAccount", Some(EngineError::from_status(8, "disk I/O error")));
    let e = r.store.save_account(&stored(1, "u"), None).unwrap();
    assert_eq!(e.title, "Save account failed");
    assert!(e.detail.contains("disk I/O error"));
}

#[test]
fn secret_store_write_failure_rolls_back_engine_account() {
    let r = Rig::new();
    r.secrets.set_failing_op("write", "interaction not allowed");
    let e = r.store.save_account(&stored(1, "u"), Some("pw")).unwrap();
    assert!(e.detail.contains("interaction not allowed"));
    assert!(r.store.state().profiles.is_empty());
    assert!(r.engine.calls().contains(&"removeAccount:1".to_string()));
    assert!(r.engine.saved().is_empty());
}

#[test]
fn edit_keeps_saved_password_when_blank_replaces_engine_account_and_keeps_order() {
    let r = Rig::new();
    let first = stored(1, "first");
    let s = stored(2, "u");
    assert_eq!(r.store.save_account(&first, None), None);
    assert_eq!(r.store.save_account(&s, Some("pw1")), None);
    let orders: Vec<_> = r.store.state().profiles.iter().map(|p| p.settings.sort_order).collect();
    assert_eq!(orders, [0, 1]);
    let mut edited = r.store.state().profiles[1].settings.clone();
    edited.display_name = Some("Work".into());
    edited.sort_order = 0;
    assert_eq!(r.store.save_account(&edited, Some("")), None);
    assert_eq!(r.engine.passwords().last().unwrap().as_deref(), Some("pw1"), "saved password re-read from the secret store");
    assert_eq!(r.engine.added_configs().last().unwrap().display_name.as_deref(), Some("Work"));
    assert_eq!(r.store.state().profiles.len(), 2);
    assert_eq!(r.store.state().profiles[1].settings.sort_order, 1, "the account keeps its position");
    assert_eq!(r.engine.saved().len(), 2, "same uuid is updated, not duplicated");
    assert_eq!(r.engine.saved().iter().find(|x| x.uuid == Some(s.id)).unwrap().display_name.as_deref(), Some("Work"));
    assert_eq!(r.store.save_account(&edited, Some("pw2")), None);
    assert_eq!(r.secrets.password(s.id).unwrap().as_deref(), Some("pw2"));
}

#[test]
fn failed_edit_restores_previous_engine_account() {
    let r = Rig::new();
    let mut s = stored(1, "u");
    s.has_password = true;
    assert_eq!(r.store.save_account(&s, Some("pw1")), None);
    let mut edited = r.store.state().profiles[0].settings.clone();
    edited.display_name = Some("Broken".into());
    r.engine.fail_next("addAccount", EngineError::from_status(1, "rejected"), 1); // the edit's add fails, the rollback add succeeds
    let e = r.store.save_account(&edited, None).unwrap();
    assert!(e.detail.contains("rejected"));
    let st = r.store.state();
    assert_eq!(st.profiles.len(), 1);
    assert!(st.profiles[0].engine_id.is_some(), "previous account is back in the engine");
    assert_eq!(st.profiles[0].settings.display_name, None, "old settings kept");
    assert_eq!(r.engine.passwords().last().unwrap().as_deref(), Some("pw1"), "rollback re-supplies the old password");
    assert_eq!(r.engine.saved()[0].display_name, None, "the database still has the old settings");
}

#[test]
fn edit_with_missing_saved_password_asks_again() {
    let r = Rig::unstarted();
    let mut s = stored(1, "u");
    s.has_password = true;
    r.engine.seed_saved(vec![s.saved()]);
    r.prefs.set_bool(&r.store.identity().pref_key(&format!("hasPassword.{}", s.id)), true);
    r.store.start();
    assert!(r.store.state().profiles[0].password_required);
    let e = r.store.save_account(&s, None).unwrap();
    assert!(e.detail.contains("password is missing"));
    assert_eq!(r.store.save_account(&s, Some("new")), None);
    let p = r.store.state().profiles[0].clone();
    assert!(!p.password_required && p.engine_id.is_some());
}

#[test]
fn enable_disable_registers_and_persists() {
    let r = Rig::new();
    let s = stored(1, "u");
    r.store.save_account(&s, None);
    assert_eq!(r.store.set_account_enabled(false, s.id), None);
    assert!(r.engine.calls().contains(&"setRegistered:1:false".to_string()));
    assert!(!r.engine.saved()[0].enabled);
    r.store.set_account_enabled(true, s.id);
    assert!(r.engine.calls().contains(&"setRegistered:1:true".to_string()));
    assert!(r.engine.saved()[0].enabled);
    assert!(r.store.set_account_enabled(true, Uuid(99)).is_some(), "unknown account");
}

#[test]
fn delete_removes_engine_account_secret_and_settings() {
    let r = Rig::new();
    let s = stored(1, "u");
    r.store.save_account(&s, Some("pw"));
    assert_eq!(r.secrets.count(), 1);
    assert_eq!(r.store.delete_account(s.id), None);
    assert_eq!(r.secrets.count(), 0);
    assert!(r.engine.calls().contains(&"removeAccount:1".to_string()));
    assert!(r.store.state().profiles.is_empty());
    assert!(r.engine.saved().is_empty());
    assert_eq!(r.store.delete_account(s.id), None, "deleting an unknown account is a no-op");
}

#[test]
fn delete_aborts_when_secret_delete_fails() {
    let r = Rig::new();
    let s = stored(1, "u");
    r.store.save_account(&s, Some("pw"));
    r.secrets.set_failing_op("delete", "denied");
    assert!(r.store.delete_account(s.id).is_some());
    assert_eq!(r.store.state().profiles.len(), 1, "nothing removed when the secret cannot be deleted");
    assert!(!r.engine.calls().contains(&"removeAccount:1".to_string()));
    assert_eq!(r.engine.saved().len(), 1);
}

#[test]
fn dialable_profiles_need_registration() {
    let r = Rig::new();
    let s = stored(1, "u");
    r.store.save_account(&s, None);
    assert!(r.store.state().dialable_profiles().is_empty());
    registered(&r, 1);
    let st = r.store.state();
    assert_eq!(st.dialable_profiles().iter().map(|p| p.id()).collect::<Vec<_>>(), [s.id]);
}

#[test]
fn without_database_the_list_is_session_only() {
    let r = Rig::unstarted();
    r.engine.set_persistence(PersistenceStatus::Disabled);
    r.store.start();
    assert_eq!(r.store.save_account(&stored(1, "u"), None), None);
    assert_eq!(r.store.meta().account_storage_mode, AccountStorageMode::SessionOnly);
    assert_eq!(r.store.state().profiles.len(), 1);
    assert!(r.engine.db_calls().is_empty(), "nothing is written anywhere");
}

// ---- From DialAndCallCardTests.DialPadModelTests ----

fn dial_rig() -> (Rig, DialPadModel) {
    let r = Rig::new();
    r.store.save_account(&stored(1, "1003"), None);
    registered(&r, 1);
    (r, DialPadModel::new())
}

#[test]
fn digits_are_appended_and_call_passes_trimmed_destination() {
    let (r, mut m) = dial_rig();
    for k in " 600".chars() {
        m.press(&r.store, k);
    }
    assert_eq!(m.text, " 600");
    assert_eq!(m.disabled_reason(&r.store.state()), None);
    assert!(m.call(&r.store).is_some());
    assert!(r.engine.calls().contains(&"makeCall:1:600".to_string()));
    assert_eq!(m.text, "", "cleared after the call was placed");
    assert!(m.error().is_none());
}

#[test]
fn core_error_shown_inline_and_input_kept() {
    let (r, mut m) = dial_rig();
    m.text = "bad dest".into();
    r.engine.fail_with(Some(EngineError::from_status(1, "invalid destination")));
    assert!(m.call(&r.store).is_none());
    assert!(m.error().unwrap().detail.contains("invalid destination"));
    assert_eq!(m.text, "bad dest", "input kept so the user can fix it");
    assert_eq!(r.store.state().last_error, None, "inline, not the global banner");
    m.text_changed("bad dest", "bad destx");
    assert!(m.error().is_none());
}

#[test]
fn pad_sends_dtmf_during_active_call_instead_of_editing_field() {
    let (r, mut m) = dial_rig();
    active(&r, 10);
    m.press(&r.store, '5');
    m.press(&r.store, '#');
    let dtmf: Vec<_> = r.engine.calls().into_iter().filter(|c| c.starts_with("dtmf")).collect();
    assert_eq!(dtmf, ["dtmf:10:5", "dtmf:10:#"]);
    assert_eq!((m.text.as_str(), m.sent_tones()), ("", "5#"));
    m.long_press_zero(&r.store);
    assert_eq!(m.text, "", "+ is not a DTMF character and is not typed during a call");
}

#[test]
fn pad_can_dial_second_call_when_mode_is_dial_and_tones_go_to_focused_call_only() {
    let (r, mut m) = dial_rig();
    active(&r, 10);
    active(&r, 11); // 11 takes the focus
    r.send(Event::CallMedia { call: CallId(10), state: MediaState::LocalHold, srtp_active: false, codec: String::new() });
    assert_eq!(r.store.dtmf_target(), Some(CallId(11)));
    m.press(&r.store, '7');
    let dtmf: Vec<_> = r.engine.calls().into_iter().filter(|c| c.starts_with("dtmf")).collect();
    assert_eq!(dtmf, ["dtmf:11:7"], "tones go to the focused call only");
    m.pad_mode = PadMode::Dial;
    assert!(!m.pad_sends_tones(&r.store.state()));
    for k in "600".chars() {
        m.press(&r.store, k);
    }
    assert_eq!(m.text, "600");
    assert_eq!(m.disabled_reason(&r.store.state()), None, "dial pad stays usable during a call");
}

#[test]
fn call_disabled_at_four_calls_with_reason() {
    let (r, mut m) = dial_rig();
    for i in 0..4 {
        r.send(call_ev(20 + i, CallState::Ringing, CallDirection::Outgoing, "sip:600@pbx", 0));
    }
    m.text = "600".into();
    assert_eq!(m.disabled_reason(&r.store.state()).as_deref(), Some("Maximum of 4 calls reached. End a call first."));
    r.send(call_ev(20, CallState::Ended, CallDirection::Outgoing, "sip:600@pbx", 487));
    assert_eq!(m.disabled_reason(&r.store.state()), None);
}

#[test]
fn pad_edits_field_when_no_call_and_backspace() {
    let (r, mut m) = dial_rig();
    m.press(&r.store, '1');
    m.press(&r.store, '*');
    assert_eq!(m.text, "1*");
    assert!(r.engine.calls().iter().all(|c| !c.starts_with("dtmf")));
    m.backspace();
    assert_eq!(m.text, "1");
    m.backspace();
    m.backspace();
    assert_eq!(m.text, "");
}

#[test]
fn long_press_zero_yields_plus_and_suppresses_digit() {
    let (r, mut m) = dial_rig();
    m.long_press_zero(&r.store);
    m.press(&r.store, '0');
    assert_eq!(m.text, "+");
    m.press(&r.store, '0');
    assert_eq!(m.text, "+0");
    m.long_press_zero(&r.store);
    m.clear_zero_suppression(); // the release never arrived
    m.press(&r.store, '0');
    assert_eq!(m.text, "+0+0");
}

#[test]
fn account_selector_only_with_several_registered_accounts() {
    let (r, mut m) = dial_rig();
    assert!(!m.shows_account_selector(&r.store.state()));
    let second = stored(2, "1004");
    r.store.save_account(&second, None);
    assert!(!m.shows_account_selector(&r.store.state()), "second is not registered yet");
    registered(&r, 2);
    let s = r.store.state();
    assert!(m.shows_account_selector(&s));
    assert_eq!(m.effective_profile(&s).map(|p| p.id()), Some(Uuid(1)));
    m.selected_profile = Some(second.id);
    assert_eq!(m.effective_profile(&s).map(|p| p.id()), Some(second.id));
    m.text = "600".into();
    m.call(&r.store);
    assert!(r.engine.calls().contains(&"makeCall:2:600".to_string()));
}

#[test]
fn call_disabled_without_registered_account_and_call_is_a_no_op() {
    let r = Rig::new();
    let mut m = DialPadModel::new();
    m.text = "600".into();
    assert_eq!(m.disabled_reason(&r.store.state()).as_deref(), Some("Add an account first."));
    assert!(m.call(&r.store).is_none());
    assert!(m.error().is_none());
    // Paste is sanitised, typing is not.
    m.text_changed("", "(555) 123-4567\n");
    assert_eq!(m.text, "5551234567");
}

// ---- From TransferTests.TransferSheetModel / TransferStoreTests ----

fn transfer_rig() -> Rig {
    let r = Rig::new();
    r.send(call_ev(10, CallState::Active, CallDirection::Outgoing, "sip:600@x", 200));
    r
}
fn tr_ev(state: TransferState, status: i32, reason: &str) -> Event {
    Event::CallTransfer { account: ACC, call: CallId(10), state, sip_status: status, reason: reason.into() }
}

#[test]
fn sheet_validation_and_submit_maps_to_engine_call() {
    let r = transfer_rig();
    let mut m = TransferSheetModel::new(CallId(10), "600");
    assert_eq!(m.disabled_reason(&r.store.state()).as_deref(), Some("Enter a number or address."));
    m.destination = "  602 ".into();
    assert_eq!(m.disabled_reason(&r.store.state()), None);
    assert!(m.submit(&r.store));
    assert_eq!(r.engine.calls().last().unwrap(), "transfer:10:602", "trimmed, nothing else changed: the core validates");
    assert!(m.error().is_none());
}

#[test]
fn transfer_core_error_is_shown_inline_and_sheet_stays_open() {
    let r = transfer_rig();
    let mut m = TransferSheetModel::new(CallId(10), "600");
    m.destination = "bad dest".into();
    r.engine.fail_with(Some(EngineError::from_status(1, "invalid transfer destination")));
    assert!(!m.submit(&r.store));
    assert!(m.error().unwrap().detail.contains("invalid transfer destination"));
    assert_eq!(r.store.state().last_error, None, "inline, not the global banner");
    assert_eq!(m.destination, "bad dest", "input kept so the user can fix it");
    m.destination_changed("bad dest", "bad destx");
    assert!(m.error().is_none(), "editing clears the error");
}

#[test]
fn transfer_paste_is_sanitised_like_the_dial_field() {
    let mut m = TransferSheetModel::new(CallId(10), "6\u{202E}00");
    m.destination_changed("", "(555) 123-4567\n");
    assert_eq!(m.destination, "5551234567");
    assert_eq!(m.remote_name, "600", "the name shown is sanitised");
}

#[test]
fn transfer_disabled_while_one_runs_or_call_ended_and_retry_after_failure() {
    let r = transfer_rig();
    let mut m = TransferSheetModel::new(CallId(10), "600");
    m.destination = "602".into();
    r.send(tr_ev(TransferState::Requested, 0, ""));
    assert_eq!(m.disabled_reason(&r.store.state()).as_deref(), Some("A transfer of this call is already in progress."));
    assert!(!m.submit(&r.store));
    assert!(r.engine.calls().iter().all(|c| !c.starts_with("transfer:")), "no second transfer reaches the core");
    assert!(r.store.transfer(CallId(10), "602").is_err(), "the store refuses it too");
    r.send(tr_ev(TransferState::Failed, 400, "Bad Request"));
    assert_eq!(m.disabled_reason(&r.store.state()), None, "retry is possible after a failure");
    r.send(call_ev(10, CallState::Ended, CallDirection::Outgoing, "sip:600@x", 200));
    assert_eq!(m.disabled_reason(&r.store.state()).as_deref(), Some("The call is no longer active."));
}

#[test]
fn transfer_failure_message_can_be_dismissed_and_call_stays_active() {
    use crate::presentation::call_card::CallCardPresentation;
    let r = transfer_rig();
    r.send(tr_ev(TransferState::Failed, 400, "Bad Request"));
    let c = r.store.state().calls[&CallId(10)].clone();
    assert_eq!(CallCardPresentation::make(&c, None).transfer.unwrap().text, "Transfer failed (400 Bad Request)");
    assert_eq!(c.state, CallState::Active);
    r.store.dismiss_transfer_message(CallId(10));
    let c = r.store.state().calls[&CallId(10)].clone();
    assert!(CallCardPresentation::make(&c, None).transfer.is_none());
    assert_eq!(c.state, CallState::Active);
}

#[test]
fn attended_transfer_requires_distinct_active_same_account_calls_and_no_pending_transfer() {
    let r = transfer_rig();
    assert!(r.store.transfer_attended(CallId(10), CallId(10)).is_err());
    assert!(r.store.transfer_attended(CallId(10), CallId(11)).is_err());
    r.send(call_ev(11, CallState::Ringing, CallDirection::Outgoing, "sip:602@x", 180));
    assert!(r.store.transfer_attended(CallId(10), CallId(11)).is_err());
    r.send(call_ev(11, CallState::Active, CallDirection::Outgoing, "sip:602@x", 200));
    assert!(r.store.transfer_attended(CallId(10), CallId(11)).is_ok());
    assert_eq!(r.engine.calls().last().unwrap(), "transferAttended:10:11");
    assert_eq!(r.store.state().calls[&CallId(10)].transfer.as_ref().unwrap().phase, TransferPhase::Requested);
    r.send(tr_ev(TransferState::Requested, 0, ""));
    assert!(r.store.transfer_attended(CallId(10), CallId(11)).is_err());
    r.send(tr_ev(TransferState::Failed, 486, "Busy"));
    let previous = r.store.state().calls[&CallId(10)].transfer.clone();
    r.engine.fail_with(Some(EngineError::from_status(1, "cannot send REFER")));
    assert!(r.store.transfer_attended(CallId(10), CallId(11)).is_err());
    assert_eq!(r.store.state().calls[&CallId(10)].transfer, previous);
    r.engine.fail_with(None);
    assert!(r.store.transfer_attended(CallId(10), CallId(11)).is_ok());
    r.send(Event::CallState { call: CallId(12), account: AccountId(2), state: CallState::Active,
        direction: CallDirection::Outgoing, remote_uri: "sip:603@x".into(), sip_status: 200, reason: String::new() });
    assert!(r.store.transfer_attended(CallId(10), CallId(12)).is_err());
}

#[test]
fn explicit_dtmf_target_cannot_send_to_another_or_held_call() {
    let r = transfer_rig();
    active(&r, 10);
    r.store.switch_to(CallId(10)).unwrap();
    let before = r.engine.calls();
    assert!(r.store.send_dtmf_to(CallId(11), "1").is_err());
    assert!(r.store.send_dtmf_to(CallId(10), &"1".repeat(33)).is_err());
    assert!(r.store.send_dtmf_to(CallId(10), "1\r\n").is_err());
    assert_eq!(r.engine.calls(), before);
    assert!(r.store.send_dtmf_to(CallId(10), "12*#").is_ok());
    assert_eq!(r.engine.calls().last().unwrap(), "dtmf:10:12*#");
    r.send(Event::CallMedia { call: CallId(10), state: MediaState::LocalHold, srtp_active: true, codec: "opus".into() });
    assert!(r.store.send_dtmf_to(CallId(10), "1").is_err());
}

// ---- From HistoryTests.HistoryModelTests ----

fn history_rig(n: usize) -> (Rig, HistoryModel) {
    let r = Rig::new();
    r.engine.set_history((0..n).map(|i| entry((n - i) as i64)).collect()); // ids n...1 newest first
    (r, HistoryModel::new())
}
fn history_reads(r: &Rig) -> Vec<String> {
    r.engine.db_calls().into_iter().filter(|c| c.starts_with("history:")).collect()
}

#[test]
fn history_first_page_then_paging_on_scroll() {
    let (r, mut m) = history_rig(120);
    m.reload(&r.store);
    assert_eq!(m.entries().len(), 50, "page size 50");
    assert_eq!((m.total(), m.can_load_more()), (120, true));
    assert_eq!(m.entries()[0].id, 120, "newest first");
    let mid = m.entries()[10].id;
    m.load_more_if_needed(&r.store, mid);
    assert_eq!(m.entries().len(), 50, "a row in the middle does not load more");
    let last = m.entries().last().unwrap().id;
    m.load_more_if_needed(&r.store, last);
    assert_eq!(m.entries().len(), 100);
    let last = m.entries().last().unwrap().id;
    m.load_more_if_needed(&r.store, last);
    assert_eq!((m.entries().len(), m.can_load_more()), (120, false));
    let ids: std::collections::HashSet<_> = m.entries().iter().map(|e| e.id).collect();
    assert_eq!(ids.len(), 120, "no duplicates");
    assert_eq!(history_reads(&r), ["history:0:50", "history:50:50", "history:100:50"]);
    m.load_more(&r.store);
    assert_eq!(history_reads(&r).len(), 3, "nothing to load: no extra read");
}

#[test]
fn history_empty_and_reload_follows_revision() {
    let (r, mut m) = history_rig(0);
    m.reload(&r.store);
    assert!(m.loaded() && m.entries().is_empty() && m.total() == 0);
    assert_eq!(HistoryModel::unavailable_reason(&r.store), None);
    let (r, mut m) = history_rig(120);
    m.reload(&r.store);
    m.load_more(&r.store);
    assert_eq!(m.entries().len(), 100);
    let before = r.store.state();
    let mut rows: Vec<_> = vec![entry(121)];
    rows.extend((0..120).map(|i| entry(120 - i)));
    r.engine.set_history(rows);
    r.send(Event::HistoryChanged);
    assert!(HistoryModel::needs_reload(&before, &r.store.state()));
    m.reload(&r.store);
    assert_eq!((m.total(), m.entries()[0].id), (121, 121));
    assert_eq!(m.entries().len(), 100, "the pages already shown are re-read, not reset to one page");
    // From testNoReadIsMadeWithoutAChangeEvent.
    let s = r.store.state();
    r.send(call_ev(1, CallState::Active, CallDirection::Outgoing, "sip:x", 0));
    assert!(!HistoryModel::needs_reload(&s, &r.store.state()));
}

#[test]
fn history_read_error_is_surfaced() {
    let (r, mut m) = history_rig(0);
    r.engine.fail_op("history", Some(EngineError::from_status(8, "disk I/O error")));
    m.reload(&r.store);
    assert!(m.error().unwrap().detail.contains("disk I/O error"));
    assert!(m.loaded());
    m.dismiss_error();
    assert!(m.error().is_none());
}

#[test]
fn no_persistence_means_an_explanation_not_an_error() {
    let r = Rig::unstarted();
    r.engine.set_persistence(PersistenceStatus::Unavailable { path: "/x/dringg.sqlite".into(), reason: "file is not a database".into() });
    r.store.start();
    let mut m = HistoryModel::new();
    m.reload(&r.store);
    assert!(HistoryModel::unavailable_reason(&r.store).unwrap().contains("/x/dringg.sqlite"));
    assert!(m.error().is_none() && m.entries().is_empty());
    assert!(r.engine.db_calls().iter().all(|c| !c.starts_with("history")), "the engine is not asked");
    let r2 = Rig::unstarted();
    r2.engine.set_persistence(PersistenceStatus::Disabled);
    r2.store.start();
    assert!(HistoryModel::unavailable_reason(&r2.store).unwrap().contains("not recorded"));
}

#[test]
fn history_delete_and_clear_map_to_engine_calls_and_reload() {
    let (r, mut m) = history_rig(3);
    m.reload(&r.store);
    m.delete(&r.store, 2);
    let dels: Vec<_> = r.engine.db_calls().into_iter().filter(|c| c.starts_with("deleteHistoryEntry")).collect();
    assert_eq!(dels, ["deleteHistoryEntry:2"]);
    assert_eq!(m.entries().iter().map(|e| e.id).collect::<Vec<_>>(), [3, 1]);
    m.delete(&r.store, 2); // already gone: not an error
    assert!(m.error().is_none());
    m.clear(&r.store);
    assert!(r.engine.db_calls().contains(&"clearHistory".to_string()));
    assert!(m.entries().is_empty() && m.total() == 0);
}

#[test]
fn call_back_account_resolution_table() {
    let w = AccountProfile::with_engine(stored(1, "w"), AccountId(1));
    let mut home = stored(2, "h");
    home.display_name = Some("Home".into());
    let h = AccountProfile::with_engine(home, AccountId(2));
    let resolve = |uuid: Option<Uuid>, profiles: &[AccountProfile], dialable: &[&AccountProfile]| account_for_call_back(uuid, profiles, dialable).ok().map(|p| p.id());
    let both = [w.clone(), h.clone()];
    assert_eq!(resolve(Some(Uuid(2)), &both, &[&w, &h]), Some(Uuid(2)), "the entry's own account");
    assert_eq!(resolve(None, &both, &[&w, &h]), Some(Uuid(1)), "no account on the entry: default");
    assert_eq!(resolve(Some(Uuid(99)), &both, &[&w, &h]), Some(Uuid(1)), "deleted account: default");
    assert_eq!(resolve(Some(Uuid(99)), &both, &[&h]), Some(Uuid(2)), "default = first registered");
    assert_eq!(resolve(Some(Uuid(2)), &both, &[&w]), None, "the entry's account exists but is not registered: no silent switch");
    let e = account_for_call_back(Some(Uuid(2)), &both, &[&w]).unwrap_err();
    assert!(e.detail.contains("not registered") && e.detail.contains("Home"));
    assert_eq!(resolve(None, std::slice::from_ref(&w), &[]), None);
}

#[test]
fn call_back_uses_the_entrys_account_or_the_default() {
    let (r, mut m) = history_rig(0);
    r.store.save_account(&stored(1, "work"), None);
    r.store.save_account(&stored(2, "home"), None);
    registered(&r, 1);
    registered(&r, 2);
    let e = |uri: &str, acc: Option<Uuid>| HistoryEntry { remote_uri: uri.into(), account_uuid: acc, ..entry(1) };
    assert!(m.call_back(&r.store, &e("sip:alice@pbx.example", Some(Uuid(2)))).is_some());
    assert_eq!(r.engine.calls().last().unwrap(), "makeCall:2:sip:alice@pbx.example", "the entry's account (engine id 2), full URI");
    m.call_back(&r.store, &e("sip:alice@pbx.example", Some(Uuid(77))));
    assert_eq!(r.engine.calls().last().unwrap(), "makeCall:1:sip:alice@pbx.example");
    m.call_back(&r.store, &e("sip:bob@pbx.example", None));
    assert_eq!(r.engine.calls().last().unwrap(), "makeCall:1:sip:bob@pbx.example");
    assert!(m.error().is_none());
}

#[test]
fn call_back_errors_are_shown_not_thrown() {
    let (r, mut m) = history_rig(0);
    r.store.save_account(&stored(1, "work"), None);
    r.store.save_account(&stored(2, "home"), None);
    registered(&r, 1);
    let e = |uri: &str, acc: Option<Uuid>| HistoryEntry { remote_uri: uri.into(), account_uuid: acc, ..entry(1) };
    assert!(m.call_back(&r.store, &e("sip:alice@pbx.example", Some(Uuid(2)))).is_none());
    assert!(m.error().unwrap().detail.contains("not registered"));
    assert!(r.engine.calls().iter().all(|c| !c.starts_with("makeCall")));
    m.dismiss_error();
    r.engine.fail_with(Some(EngineError::from_status(1, "invalid destination")));
    m.call_back(&r.store, &e("sip:???", Some(Uuid(1))));
    assert!(m.error().unwrap().detail.contains("invalid destination"));
    r.engine.fail_with(None);
    m.call_back(&r.store, &e("", None));
    assert_eq!(m.error().unwrap().detail, "Enter a number or address.");
}

#[test]
fn call_back_disabled_at_the_call_limit_like_the_dial_view() {
    let (r, m) = history_rig(0);
    r.store.save_account(&stored(1, "work"), None);
    registered(&r, 1);
    for i in 1..=4 {
        r.send(call_ev(i, CallState::Active, CallDirection::Outgoing, "sip:x", 0));
    }
    assert_eq!(m.call_back_disabled_reason(&r.store, &entry(1)).as_deref(), Some("Maximum of 4 calls reached. End a call first."));
}

#[test]
fn history_is_a_read_through_not_mirrored_into_app_state() {
    let (r, mut m) = history_rig(5);
    m.reload(&r.store);
    assert_eq!(m.entries().len(), 5);
    assert_eq!(r.store.state().history_revision, 0);
    assert!(!format!("{:?}", r.store.state()).contains("HistoryEntry"));
}

// ---- From AudioTests.AudioDeviceModelTests ----

use crate::presentation::audio::tests::{dev, devices};

fn audio_rig(devs: Vec<AudioDevice>, pref: AudioPreference) -> (Rig, AudioDeviceModel) {
    let r = Rig::unstarted();
    r.engine.set_devices(devs);
    pref.save(r.prefs.as_ref(), r.store.identity());
    r.store.start();
    let mut m = AudioDeviceModel::new(&r.store);
    m.engine_started(&r.store);
    (r, m)
}
fn headset_key() -> AudioDeviceKey {
    AudioDeviceKey::new("USB Headset", "WASAPI")
}

#[test]
fn launch_applies_saved_preference() {
    let (r, m) = audio_rig(devices(), AudioPreference { input: Some(headset_key()), output: Some(headset_key()) });
    assert_eq!((m.capture(), m.playback()), (AudioDeviceSelection::Device(2), AudioDeviceSelection::Device(2)));
    assert!(r.engine.db_calls().contains(&"setAudioDevices:2:2".to_string()));
    assert_eq!(m.devices().len(), 3);
    assert!(m.notices().is_empty());
}

#[test]
fn saved_device_absent_uses_default_keeps_preference_and_comes_back() {
    let two = devices()[..2].to_vec();
    let (r, mut m) = audio_rig(two, AudioPreference { input: Some(headset_key()), output: None });
    assert!(!m.notices().is_empty());
    assert_eq!(m.capture(), AudioDeviceSelection::SystemDefault);
    assert_eq!(m.preference().input, Some(headset_key()));
    assert_eq!(m.input_choices().last().unwrap().title, "USB Headset (not connected)");
    // re-plugged (hardware change -> refresh)
    r.engine.set_devices_after_refresh(devices());
    m.hardware_changed(&r.store);
    assert_eq!(m.capture(), AudioDeviceSelection::Device(2));
    assert!(m.notices().is_empty());
    assert!(r.engine.db_calls().contains(&"refreshAudioDevices".to_string()));
}

#[test]
fn unplug_selected_device_falls_back_and_preference_is_reapplied_after_refresh() {
    let (r, mut m) = audio_rig(devices(), AudioPreference { input: Some(headset_key()), output: None });
    assert_eq!(m.capture(), AudioDeviceSelection::Device(2));
    r.engine.set_devices_after_refresh(devices()[..2].to_vec()); // the core also clears the vanished selection itself
    m.hardware_changed(&r.store);
    assert_eq!((m.devices().len(), m.capture()), (2, AudioDeviceSelection::SystemDefault));
    assert_eq!(m.notices().len(), 1);
    assert_eq!(m.preference().input, Some(headset_key()), "kept for the next plug-in");
    // plugged in again; ids shifted
    let shifted = vec![dev(0, "Built-in Mic", "WASAPI", 2, 0, true, false), dev(1, "USB Headset", "WASAPI", 1, 2, false, false), dev(2, "Built-in Speakers", "WASAPI", 0, 2, false, true)];
    r.engine.set_devices_after_refresh(shifted);
    m.hardware_changed(&r.store);
    assert_eq!(m.capture(), AudioDeviceSelection::Device(1));
}

#[test]
fn core_event_reloads_list_and_shutdown_stops_following() {
    let (r, mut m) = audio_rig(devices()[..2].to_vec(), AudioPreference::default());
    assert_eq!(m.devices().len(), 2);
    let before = r.store.state();
    r.engine.set_devices(devices());
    r.send(Event::AudioDevicesChanged);
    assert!(m.needs_reload(&before, &r.store.state()));
    m.reload(&r.store, false);
    assert_eq!(m.devices().len(), 3);
    assert_eq!(r.store.state().audio_devices_revision, 1);
    m.will_shutdown();
    let b = r.store.state();
    r.send(Event::AudioDevicesChanged);
    assert!(!m.needs_reload(&b, &r.store.state()));
    m.hardware_changed(&r.store);
    assert_eq!(m.devices().len(), 3, "no work after shutdown");
}

#[test]
fn user_selection_applies_persists_and_reflects_core_selection() {
    let (r, mut m) = audio_rig(devices(), AudioPreference::default());
    m.select_output(&r.store, Some(headset_key()));
    assert_eq!(m.playback(), AudioDeviceSelection::Device(2));
    assert_eq!(r.engine.selected_audio_devices().unwrap().1, AudioDeviceSelection::Device(2));
    assert_eq!(AudioPreference::load(r.prefs.as_ref(), r.store.identity()).output, Some(headset_key()));
    m.select_output(&r.store, None);
    assert_eq!(m.playback(), AudioDeviceSelection::SystemDefault);
    assert_eq!(AudioPreference::load(r.prefs.as_ref(), r.store.identity()).output, None);
}

#[test]
fn failed_selection_is_not_persisted_and_shows_error() {
    let (r, mut m) = audio_rig(devices(), AudioPreference::default());
    r.engine.fail_op("setAudioDevices", Some(EngineError::from_status(3, "no such device")));
    m.select_input(&r.store, Some(headset_key()));
    r.engine.fail_op("setAudioDevices", None);
    assert!(m.error().is_some());
    assert_eq!(m.preference().input, None);
    assert_eq!(AudioPreference::load(r.prefs.as_ref(), r.store.identity()).input, None);
    m.dismiss_error();
    assert!(m.error().is_none());
}

#[test]
fn unreadable_device_list_leaves_the_model_unchanged() {
    let (r, mut m) = audio_rig(devices(), AudioPreference::default());
    r.engine.fail_op("audioDevices", Some(EngineError::from_status(2, "x")));
    m.reload(&r.store, true);
    assert_eq!(m.devices().len(), 3);
}

// ---- Transfer sheet: contact picker (same rules as TransferContactTests.swift) ----

fn book_entry(id: u128, name: &str, address: &str, notes: &str) -> crate::contacts::Contact {
    crate::contacts::Contact { id: Uuid(id), name: name.into(), address: address.into(), email: String::new(), notes: notes.into() }
}
fn transfer_book() -> Vec<crate::contacts::Contact> {
    vec![
        book_entry(1, "Alice Martin", "602", "Desk\nsecond line"),
        book_entry(2, "alice martin", "sip:alice@example.invalid", "Mobile"),
        book_entry(3, "Bob", "sip:Bob@example.invalid", ""),
        book_entry(4, "Carol", "+33123456789", ""),
    ]
}

#[test]
fn transfer_contacts_sharing_a_name_are_one_person_with_several_numbers() {
    let book = transfer_book();
    let people = TransferContact::group(&book, &book, usize::MAX);
    assert_eq!(people.iter().map(|p| p.name.as_str()).collect::<Vec<_>>(), ["Alice Martin", "Bob", "Carol"]);
    assert!(people[0].needs_number_choice());
    assert_eq!(people[0].id, Uuid(1));
    assert_eq!(people[0].numbers.iter().map(TransferContact::number_label).collect::<Vec<_>>(), ["602 \u{00B7} Desk", "sip:alice@example.invalid \u{00B7} Mobile"]);
    assert_eq!(people[0].label(), "Alice Martin \u{00B7} 2 numbers");
    assert!(!people[1].needs_number_choice());
    assert_eq!(people[1].label(), "Bob \u{00B7} sip:Bob@example.invalid");
    // One matching entry lists the person with all their numbers; no match lists nobody.
    let only_mobile = TransferContact::group(&book[1..2], &book, usize::MAX);
    assert_eq!(only_mobile.len(), 1);
    assert_eq!(only_mobile[0].numbers.len(), 2);
    assert!(TransferContact::group(&[], &book, usize::MAX).is_empty());
    let capped = TransferContact::group(&book, &book, 2);
    assert_eq!(capped.iter().map(|p| p.name.as_str()).collect::<Vec<_>>(), ["Alice Martin", "Bob"], "the limit counts people, not entries");
    assert_eq!(capped[0].numbers.len(), 2);
}

#[test]
fn transfer_single_number_contact_fills_destination_and_is_sent_unchanged() {
    let r = transfer_rig();
    let book = transfer_book();
    let bob = TransferContact::group(&book[2..3], &book, usize::MAX).remove(0);
    let mut m = TransferSheetModel::new(CallId(10), "600");
    m.select_contact(bob.clone());
    // The field reports the programmatic change: a saved address is not a paste to sanitise.
    m.destination_changed("", "sip:Bob@example.invalid");
    assert_eq!(m.selected_contact.as_ref(), Some(&bob));
    assert_eq!(m.selected_number, Some(Uuid(3)));
    assert_eq!(m.destination, "sip:Bob@example.invalid");
    assert_eq!(m.disabled_reason(&r.store.state()), None);
    assert!(m.submit(&r.store));
    assert_eq!(r.engine.calls().last().unwrap(), "transfer:10:sip:Bob@example.invalid");
}

#[test]
fn transfer_several_numbers_require_a_choice_for_blind_and_supervised() {
    let book = transfer_book();
    let alice = TransferContact::group(&book[..1], &book, usize::MAX).remove(0);
    // Blind.
    let r = transfer_rig();
    let mut m = TransferSheetModel::new(CallId(10), "600");
    m.select_contact(alice.clone());
    assert_eq!(m.destination, "");
    assert_eq!(m.selected_number, None);
    assert_eq!(m.disabled_reason(&r.store.state()).as_deref(), Some("Choose which number to use."));
    assert!(!m.submit(&r.store));
    assert!(r.engine.calls().is_empty(), "nothing reaches the core without a chosen number");
    m.select_number(Uuid(3));
    assert_eq!(m.selected_number, None, "an entry of another person is ignored");
    m.select_number(Uuid(2));
    m.destination_changed("", "sip:alice@example.invalid");
    assert_eq!(m.destination, "sip:alice@example.invalid");
    assert!(m.selected_contact.is_some());
    m.select_number(Uuid(1));
    assert_eq!(m.destination, "602", "the choice can be changed");
    assert_eq!(m.disabled_reason(&r.store.state()), None);
    assert!(m.submit(&r.store));
    assert_eq!(r.engine.calls(), ["transfer:10:602"]);

    // Supervised: the same chosen number is called for the consultation, then completed or cancelled.
    let r = transfer_rig();
    let mut m = TransferSheetModel::new(CallId(10), "600");
    m.select_contact(alice);
    let mut supervisor = SupervisedTransferModel::default();
    assert!(supervisor.begin(&r.store, m.call, &m.destination).is_err(), "no number chosen: no consultation");
    assert!(r.engine.calls().is_empty());
    m.select_number(Uuid(2));
    supervisor.begin(&r.store, m.call, &m.destination).unwrap();
    let calls = r.engine.calls();
    assert_eq!(calls[0], "hold:10:true");
    assert!(calls[1].starts_with("makeCall:") && calls[1].ends_with(":sip:alice@example.invalid"), "{calls:?}");
    assert!(calls.iter().all(|c| !c.starts_with("transfer:")), "supervised never falls back to blind");
    assert!(supervisor.complete(&r.store, m.call).is_err(), "not answered yet");
    supervisor.cancel(&r.store, m.call).unwrap();
    assert!(supervisor.snapshot(&r.store.state()).is_none());
    assert_eq!(r.engine.calls().last().unwrap(), "hold:10:false");
}

#[test]
fn transfer_typing_after_a_pick_ends_the_selection_and_clear_returns_to_typing() {
    let r = transfer_rig();
    let book = transfer_book();
    let mut people = TransferContact::group(&book, &book, usize::MAX);
    let bob = people.remove(1);
    let alice = people.remove(0);
    let mut m = TransferSheetModel::new(CallId(10), "600");
    m.select_contact(bob);
    m.destination_changed("sip:Bob@example.invalid", "sip:Bob@example.invalidx");
    assert_eq!(m.selected_contact, None);
    assert_eq!(m.selected_number, None);
    assert_eq!(m.destination, "sip:Bob@example.invalidx", "the edited text is kept");
    m.select_contact(alice);
    assert_eq!(m.destination, "", "switching to a person with several numbers clears the old number");
    m.clear_contact();
    assert_eq!(m.selected_contact, None);
    assert_eq!(m.disabled_reason(&r.store.state()).as_deref(), Some("Enter a number or address."));
    m.destination_changed("", "(555) 123-4567");
    assert_eq!(m.destination, "5551234567", "a typed or pasted number keeps the dial field's rules");
    assert!(m.submit(&r.store));
    assert_eq!(r.engine.calls(), ["transfer:10:5551234567"]);
}
