//! LIVE tests against the shared Asterisk test server. They run only when
//! `DRINGG_IT_SERVER` is set (e.g. `127.0.0.1:5060`) and read the password of account 1002
//! from `EXT1002_PASSWORD`; otherwise every test prints "skipped" and returns (a skip, not a
//! pass: cargo reports `ok`). The server is shared, so wrap the run in the shared lock:
//! `lockf <lockfile> cargo test --offline -p dringg --test live -- --nocapture`.
//!
//! Extensions: 600 echo, 602 hangs up after ~1 s, 604 busy (486), 606 sends DTMF 1234# then
//! echoes. Every engine uses null audio.
mod common;

use std::{
    sync::{mpsc, MutexGuard},
    time::{Duration, Instant},
};

use common::*;
use dringg::*;

const WAIT: Duration = Duration::from_secs(12);

struct Live {
    _guard: MutexGuard<'static, ()>,
    engine: Engine,
    rx: mpsc::Receiver<Event>,
    account: AccountId,
    // Kept so the database outlives the engine.
    _db: Option<TempDb>,
}

/// `None` => skipped. Registers 1002 and waits for `Registered`.
fn live(with_db: bool) -> Option<Live> {
    let Ok(server) = std::env::var("DRINGG_IT_SERVER") else {
        eprintln!("skipped: DRINGG_IT_SERVER not set");
        return None;
    };
    let password = std::env::var("EXT1002_PASSWORD").expect("EXT1002_PASSWORD (source test-accounts.env)");
    let guard = serial();
    let db = with_db.then(|| TempDb::new("live"));
    let cfg = db.as_ref().map(TempDb::config).unwrap_or_else(config);
    let (engine, rx) = Engine::with_channel(&cfg).unwrap();
    let mut a = AccountConfig::new("1002", server);
    a.password = Some(password);
    let account = engine.add_account(&a).unwrap();
    let t0 = Instant::now();
    let (ok, seen) = wait_for(&rx, WAIT, |e| {
        matches!(e, Event::Registration { account: acc, state: RegistrationState::Registered, .. } if *acc == account)
    });
    assert!(ok, "not registered: {seen:?}");
    eprintln!("registered in {:?}", t0.elapsed());
    Some(Live { _guard: guard, engine, rx, account, _db: db })
}

fn is_ended(e: &Event, call: CallId) -> bool {
    matches!(e, Event::CallState { call: c, state: CallState::Ended, .. } if *c == call)
}

impl Live {
    /// Waits until `call` is ACTIVE and its media is ACTIVE (either may come first: early
    /// media can precede ACTIVE). Returns the events seen.
    fn wait_active(&self, call: CallId) -> Vec<Event> {
        let (mut active, mut media) = (false, false);
        let (ok, seen) = wait_for(&self.rx, WAIT, |e| {
            match e {
                Event::CallState { call: c, state: CallState::Active, .. } if *c == call => active = true,
                Event::CallMedia { call: c, state: MediaState::Active, .. } if *c == call => media = true,
                _ => {}
            }
            active && media
        });
        assert!(ok, "{call:?} not active with media: {seen:?}");
        seen
    }

    fn wait_ended(&self, call: CallId) -> (Option<i32>, Vec<Event>) {
        let (ok, seen) = wait_for(&self.rx, WAIT, |e| is_ended(e, call));
        assert!(ok, "no ENDED for {call:?}: {seen:?}");
        let status = seen.iter().rev().find_map(|e| match e {
            Event::CallState { call: c, state: CallState::Ended, sip_status, .. } if *c == call => Some(*sip_status),
            _ => None,
        });
        (status, seen)
    }

    fn wait_media(&self, call: CallId, state: MediaState) -> Vec<Event> {
        let (ok, seen) = wait_for(&self.rx, WAIT, |e| {
            matches!(e, Event::CallMedia { call: c, state: s, .. } if *c == call && *s == state)
        });
        assert!(ok, "{call:?} never reached media {state:?}: {seen:?}");
        seen
    }

    fn hang_up_and_wait(&self, call: CallId) {
        self.engine.hang_up(call, 0).unwrap();
        self.wait_ended(call);
    }
}

#[test]
fn live_register_and_echo_call_with_hold_dtmf_and_stats() {
    let Some(l) = live(false) else { return };
    let call = l.engine.make_call(l.account, "600").unwrap();
    let seen = l.wait_active(call);
    let codec = seen.iter().find_map(|e| match e {
        Event::CallMedia { codec, .. } if !codec.is_empty() => Some(codec.clone()),
        _ => None,
    });
    eprintln!("codec {codec:?}");
    assert!(codec.is_some(), "a codec is reported with the media event: {seen:?}");

    std::thread::sleep(Duration::from_millis(1500));
    let stats = l.engine.statistics(call).unwrap();
    eprintln!("stats {stats:?}");
    assert!(stats.rx_packets > 0 && stats.tx_packets > 0, "{stats:?}");
    assert!(stats.duration_ms > 0);

    // Hold -> LocalHold, resume -> Active again.
    l.engine.set_hold(call, true).unwrap();
    l.wait_media(call, MediaState::LocalHold);
    l.engine.set_hold(call, false).unwrap();
    l.wait_media(call, MediaState::Active);

    // Mute / unmute and DTMF are accepted on an active call.
    l.engine.set_mute(call, true).unwrap();
    l.engine.set_mute(call, false).unwrap();
    l.engine.send_dtmf(call, "5*#A").unwrap();
    assert_eq!(l.engine.send_dtmf(call, "xyz").unwrap_err().code, ErrorCode::InvalidArgument);
    assert_eq!(l.engine.send_dtmf(call, "").unwrap_err().code, ErrorCode::InvalidArgument);

    l.hang_up_and_wait(call);
    // The id is dead after ENDED.
    assert_eq!(l.engine.hang_up(call, 0).unwrap_err().code, ErrorCode::NotFound);
    l.engine.shutdown().unwrap();
}

#[test]
fn live_second_call_takes_the_audio_focus_and_holds_the_first() {
    let Some(l) = live(false) else { return };
    let first = l.engine.make_call(l.account, "600").unwrap();
    l.wait_active(first);

    let second = l.engine.make_call(l.account, "600").unwrap();
    // The second call takes the focus when its media starts; the first goes on local hold
    // (possibly reported before the second is ACTIVE).
    let mut events = Vec::new();
    let (mut active2, mut media2, mut held1) = (false, false, false);
    let (ok, seen) = wait_for(&l.rx, WAIT, |e| {
        match e {
            Event::CallState { call, state: CallState::Active, .. } if *call == second => active2 = true,
            Event::CallMedia { call, state: MediaState::Active, .. } if *call == second => media2 = true,
            Event::CallMedia { call, state: MediaState::LocalHold, .. } if *call == first => held1 = true,
            _ => {}
        }
        active2 && media2 && held1
    });
    events.extend(seen);
    assert!(ok, "second active={active2} media={media2}, first held={held1}: {events:?}");
    eprintln!("audio focus events: {events:?}");

    // The first call is still a live, ACTIVE call (held), not ended.
    assert!(l.engine.statistics(first).is_ok());

    // Resuming the first takes the focus back and holds the second.
    l.engine.set_hold(first, false).unwrap();
    let (ok, seen) = wait_for(&l.rx, WAIT, |e| matches!(e, Event::CallMedia { call, state: MediaState::LocalHold, .. } if *call == second));
    assert!(ok, "second call was not held after resuming the first: {seen:?}");

    // MAX_CALLS is enforced: fill up to the limit, then one more fails with Limit.
    let mut calls = vec![first, second];
    while calls.len() < MAX_CALLS {
        calls.push(l.engine.make_call(l.account, "600").unwrap());
    }
    let e = l.engine.make_call(l.account, "600").unwrap_err();
    assert_eq!(e.code, ErrorCode::Limit, "{e}");

    for c in calls {
        l.engine.hang_up(c, 0).unwrap();
    }
    // Wait until every call has ended.
    let mut ended = 0;
    let (ok, seen) = wait_for(&l.rx, WAIT, |e| {
        if matches!(e, Event::CallState { state: CallState::Ended, .. }) {
            ended += 1;
        }
        ended >= MAX_CALLS
    });
    assert!(ok, "{ended} of {MAX_CALLS} calls ended: {seen:?}");
    l.engine.shutdown().unwrap();
}

#[test]
fn live_busy_extension_ends_with_486() {
    let Some(l) = live(false) else { return };
    let call = l.engine.make_call(l.account, "604").unwrap();
    let (status, seen) = l.wait_ended(call);
    assert_eq!(status, Some(486), "{seen:?}");
    assert!(
        !seen.iter().any(|e| matches!(e, Event::CallState { call: c, state: CallState::Active, .. } if *c == call)),
        "a busy call never becomes active: {seen:?}"
    );
    l.engine.shutdown().unwrap();
}

#[test]
fn live_dtmf_from_the_server_arrives_in_order() {
    let Some(l) = live(false) else { return };
    let call = l.engine.make_call(l.account, "606").unwrap();
    let mut digits = String::new();
    let (ok, seen) = wait_for(&l.rx, Duration::from_secs(20), |e| {
        if let Event::Dtmf { call: c, digit } = e {
            if *c == call {
                digits.push(*digit);
            }
        }
        digits.len() >= 5
    });
    assert!(ok, "digits so far {digits:?}: {seen:?}");
    assert_eq!(digits, "1234#");
    l.hang_up_and_wait(call);
    l.engine.shutdown().unwrap();
}

#[test]
fn live_remote_hangup_ends_the_call() {
    let Some(l) = live(false) else { return };
    // 602 hangs up after about one second.
    let call = l.engine.make_call(l.account, "602").unwrap();
    l.wait_active(call);
    let t0 = Instant::now();
    let (_, seen) = l.wait_ended(call);
    eprintln!("602 ended {:?} after active: {seen:?}", t0.elapsed());
    l.engine.shutdown().unwrap();
}

#[test]
fn live_blind_transfer_of_an_echo_call_to_602() {
    let Some(l) = live(false) else { return };
    let call = l.engine.make_call(l.account, "600").unwrap();
    l.wait_active(call);

    // Destination rules: hostile destinations are refused and nothing is sent.
    for bad in ["sip:bob@example.com?Replaces=abc", "bob smith", "", "sip:"] {
        let e = l.engine.transfer(call, bad).unwrap_err();
        assert_eq!(e.code, ErrorCode::InvalidArgument, "{bad:?}: {e}");
    }

    l.engine.transfer(call, "602").unwrap();
    // A second transfer while one is in progress is refused.
    let again = l.engine.transfer(call, "602");
    if let Err(e) = &again {
        assert_eq!(e.code, ErrorCode::InvalidState, "{e}");
    }

    let mut states: Vec<(TransferState, i32, String)> = Vec::new();
    let (ok, seen) = wait_for(&l.rx, Duration::from_secs(100), |e| {
        if let Event::CallTransfer { call: c, state, sip_status, reason, .. } = e {
            if *c == call {
                states.push((*state, *sip_status, reason.clone()));
                return matches!(state, TransferState::Failed | TransferState::Succeeded);
            }
        }
        false
    });
    eprintln!("transfer events: {states:?}\nall events: {seen:?}");
    assert!(ok, "no final transfer state: {seen:?}");
    // Asterisk's echo application has no second party: REFER is accepted (202) and then fails.
    let kinds: Vec<TransferState> = states.iter().map(|s| s.0).collect();
    assert_eq!(kinds.first(), Some(&TransferState::Requested), "{states:?}");
    assert_eq!(states[0].1, 0, "REQUESTED carries sip_status 0");
    assert!(kinds.contains(&TransferState::Accepted), "{states:?}");
    let last = states.last().unwrap();
    assert_eq!(last.0, TransferState::Failed, "{states:?}");
    assert_eq!(last.1, 400, "{states:?}");

    // FAILED leaves the call as it was: still active, still usable, a new transfer is allowed.
    assert!(
        !seen.iter().any(|e| is_ended(e, call)),
        "the call must stay up after a failed transfer: {seen:?}"
    );
    assert!(l.engine.statistics(call).is_ok());
    l.engine.set_hold(call, true).unwrap();
    l.wait_media(call, MediaState::LocalHold);
    l.hang_up_and_wait(call);
    l.engine.shutdown().unwrap();
}

#[test]
fn live_calls_appear_in_the_history() {
    let Some(l) = live(true) else { return };
    let before = l.engine.history_count().unwrap();
    assert_eq!(before, 0);

    let echo = l.engine.make_call(l.account, "600").unwrap();
    l.wait_active(echo);
    std::thread::sleep(Duration::from_millis(1200));
    l.hang_up_and_wait(echo);
    let busy = l.engine.make_call(l.account, "604").unwrap();
    l.wait_ended(busy);
    // HistoryChanged follows each ended call.
    let (ok, _) = wait_for(&l.rx, WAIT, |e| matches!(e, Event::HistoryChanged));
    assert!(ok);
    let mut rows = l.engine.history(0, 10).unwrap();
    for _ in 0..20 {
        if rows.len() >= 2 {
            break;
        }
        std::thread::sleep(Duration::from_millis(100));
        rows = l.engine.history(0, 10).unwrap();
    }
    assert_eq!(rows.len(), 2, "{rows:?}");
    // Newest first: the busy call, then the echo call.
    let (b, e) = (&rows[0], &rows[1]);
    assert!(b.remote_uri.contains("604") && e.remote_uri.contains("600"), "{rows:?}");
    assert!(!b.answered && b.end_sip_status == 486, "{b:?}");
    assert!(e.answered && e.duration >= Duration::from_millis(500) && e.answered_at.is_some(), "{e:?}");
    assert_eq!(e.direction, CallDirection::Outgoing);
    assert!(e.account_label.starts_with("1002@"), "{e:?}");
    assert!(!e.codec.is_empty(), "{e:?}");
    l.engine.shutdown().unwrap();
}
