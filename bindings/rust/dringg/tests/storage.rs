//! Saved accounts and call history against a temp-file SQLite database (null audio, no SIP
//! server: calls go to an unreachable TCP destination and end at once).
mod common;

use std::{
    sync::mpsc,
    time::{Duration, SystemTime},
};

use common::*;
use dringg::*;

const WAIT: Duration = Duration::from_secs(20);

fn saved(user: &str, domain: &str) -> SavedAccount {
    SavedAccount::new(user, domain)
}

/// Places a call that fails at once and waits until the core recorded it.
fn failed_call(engine: &Engine, rx: &mpsc::Receiver<Event>, account: AccountId, dest: &str) -> CallId {
    let call = engine.make_call(account, dest).unwrap();
    let (ok, seen) = wait_for(rx, WAIT, |e| matches!(e, Event::HistoryChanged));
    assert!(ok, "no HistoryChanged for the ended call; saw {seen:?}");
    assert!(
        seen.iter().any(|e| matches!(e, Event::CallState { call: c, state: CallState::Ended, .. } if *c == call)),
        "{seen:?}"
    );
    call
}

#[test]
fn saved_accounts_round_trip_update_order_delete() {
    let _g = serial();
    let db = TempDb::new("saved");
    let (engine, _rx) = Engine::with_channel(&db.config()).unwrap();
    assert!(engine.saved_accounts().unwrap().is_empty());

    // Insert with a generated uuid.
    let mut a = saved("alice", "sip.example.com:5061");
    a.display_name = Some("Alice Ünï ✓".into());
    a.auth_username = Some("alice-auth".into());
    a.outbound_proxy = Some("proxy.example.com:5061".into());
    a.transport = Transport::Tls;
    a.srtp = SrtpMode::Mandatory;
    a.registration_expiry_sec = 600;
    a.enabled = false;
    a.sort_order = 5;
    let ua = engine.save_account(&a).unwrap();
    assert_eq!(ua.len(), 36, "{ua}");
    assert_eq!(ua, ua.to_lowercase());
    let list = engine.saved_accounts().unwrap();
    assert_eq!(list.len(), 1);
    let got = &list[0];
    assert_eq!(got.uuid.as_deref(), Some(ua.as_str()));
    assert_eq!(got.display_name.as_deref(), Some("Alice Ünï ✓"));
    assert_eq!(got.username, "alice");
    assert_eq!(got.domain, "sip.example.com:5061");
    assert_eq!(got.auth_username.as_deref(), Some("alice-auth"));
    assert_eq!(got.outbound_proxy.as_deref(), Some("proxy.example.com:5061"));
    assert_eq!((got.transport, got.srtp), (Transport::Tls, SrtpMode::Mandatory));
    assert_eq!((got.registration_expiry_sec, got.enabled, got.sort_order), (600, false, 5));
    let created = got.created_at.expect("created_at");
    assert!(created > SystemTime::UNIX_EPOCH && got.updated_at.is_some());

    // Explicit upper-case uuid is stored lower case; sort_order orders the list.
    let mut b = saved("bob", "127.0.0.1:5060");
    b.uuid = Some("123E4567-E89B-42D3-A456-426614174000".into());
    b.sort_order = 1;
    assert_eq!(engine.save_account(&b).unwrap(), "123e4567-e89b-42d3-a456-426614174000");
    let mut c = saved("carol", "127.0.0.1:5060");
    c.sort_order = 1; // ties with bob: creation time decides
    let uc = engine.save_account(&c).unwrap();
    let names: Vec<_> = engine.saved_accounts().unwrap().into_iter().map(|a| a.username).collect();
    assert_eq!(names, ["bob", "carol", "alice"]);

    // Update the same uuid: fields change, created_at is kept, no new row.
    std::thread::sleep(Duration::from_millis(5));
    let mut a2 = got.clone();
    a2.display_name = None;
    a2.domain = "other.example.com".into();
    a2.transport = Transport::Tcp;
    a2.srtp = SrtpMode::Disabled;
    a2.enabled = true;
    a2.sort_order = 0;
    assert_eq!(engine.save_account(&a2).unwrap(), ua);
    let list = engine.saved_accounts().unwrap();
    assert_eq!(list.len(), 3);
    assert_eq!(list[0].uuid.as_deref(), Some(ua.as_str()), "sort_order 0 first");
    assert_eq!(list[0].domain, "other.example.com");
    assert_eq!(list[0].display_name, None);
    assert_eq!(list[0].created_at, Some(created));
    assert!(list[0].updated_at >= Some(created));

    // Delete: gone, unknown => NotFound, bad syntax => InvalidArgument; others untouched.
    engine.delete_saved_account(&uc).unwrap();
    assert_eq!(engine.delete_saved_account(&uc).unwrap_err().code, ErrorCode::NotFound);
    assert_eq!(engine.delete_saved_account("nope").unwrap_err().code, ErrorCode::InvalidArgument);
    assert_eq!(engine.saved_accounts().unwrap().len(), 2);

    // Saved accounts never create live accounts: registering is the app's job.
    assert_eq!(engine.hang_up(CallId(1), 0).unwrap_err().code, ErrorCode::NotFound);
    engine.shutdown().unwrap();

    // They survive an engine restart (the file is the database).
    let (engine, _rx) = Engine::with_channel(&db.config()).unwrap();
    assert_eq!(engine.saved_accounts().unwrap().len(), 2);
    engine.shutdown().unwrap();
}

#[test]
fn saved_account_validation_and_length_limits() {
    let _g = serial();
    let db = TempDb::new("limits");
    let (engine, _rx) = Engine::with_channel(&db.config()).unwrap();

    // Over-long strings: rejected by the binding (no call reaches the core), never truncated.
    let mut a = saved("alice", "example.com");
    a.username = "u".repeat(128);
    let e = engine.save_account(&a).unwrap_err();
    assert_eq!(e.code, ErrorCode::InvalidArgument);
    assert!(e.message.contains("username") && e.message.contains("127"), "{e}");
    let mut a = saved("alice", &"d".repeat(256));
    assert_eq!(engine.save_account(&a).unwrap_err().code, ErrorCode::InvalidArgument);
    a = saved("alice", "example.com");
    a.display_name = Some("é".repeat(64)); // 128 bytes
    assert!(engine.save_account(&a).unwrap_err().message.contains("display_name"));
    a.display_name = None;
    a.outbound_proxy = Some("p".repeat(256));
    assert!(engine.save_account(&a).unwrap_err().message.contains("outbound_proxy"));
    a.outbound_proxy = None;
    a.auth_username = Some("x".repeat(128));
    assert!(engine.save_account(&a).unwrap_err().message.contains("auth_username"));
    a.auth_username = None;
    a.uuid = Some("a".repeat(40));
    assert_eq!(engine.save_account(&a).unwrap_err().code, ErrorCode::InvalidArgument);
    assert_eq!(engine.saved_accounts().unwrap().len(), 0, "nothing was stored by any failed save");

    // Exactly-fitting values pass the binding; the core then judges the syntax itself (an
    // exact 127-byte username may be refused by its own rules, but never truncated).
    let mut a = saved("alice", "example.com");
    a.username = "u".repeat(127);
    match engine.save_account(&a) {
        Ok(_) => assert_eq!(engine.saved_accounts().unwrap()[0].username, "u".repeat(127)),
        Err(e) => assert_eq!(e.code, ErrorCode::InvalidArgument, "{e}"),
    }

    // The core's own validation (same rules as add_account) carries a message.
    let a = saved("", "example.com");
    let e = engine.save_account(&a).unwrap_err();
    assert_eq!(e.code, ErrorCode::InvalidArgument);
    assert!(!e.message.is_empty());
    let mut a = saved("alice", "example.com");
    a.srtp = SrtpMode::Mandatory; // SRTP needs TLS
    assert_eq!(engine.save_account(&a).unwrap_err().code, ErrorCode::InvalidArgument);
    a.srtp_allow_insecure_signaling = true;
    engine.save_account(&a).unwrap();
    let mut a = saved("alice", "example.com");
    a.registration_expiry_sec = 86401;
    assert_eq!(engine.save_account(&a).unwrap_err().code, ErrorCode::InvalidArgument);
    a.registration_expiry_sec = 86400;
    engine.save_account(&a).unwrap();
    // NUL bytes cannot be stored.
    let a = saved("al\0ice", "example.com");
    assert_eq!(engine.save_account(&a).unwrap_err().code, ErrorCode::InvalidArgument);

    // The limit of 64 saved accounts.
    for e in engine.saved_accounts().unwrap() {
        engine.delete_saved_account(e.uuid.as_deref().unwrap()).unwrap();
    }
    for i in 0..MAX_SAVED_ACCOUNTS {
        engine.save_account(&saved(&format!("user{i}"), "example.com")).unwrap();
    }
    let e = engine.save_account(&saved("one-too-many", "example.com")).unwrap_err();
    assert_eq!(e.code, ErrorCode::Limit, "{e}");
    assert_eq!(engine.saved_accounts().unwrap().len(), MAX_SAVED_ACCOUNTS);
    engine.shutdown().unwrap();
}

#[test]
fn hostile_strings_are_stored_verbatim() {
    let _g = serial();
    let db = TempDb::new("hostile");
    let (engine, _rx) = Engine::with_channel(&db.config()).unwrap();
    let hostile = [
        "Robert'); DROP TABLE saved_accounts;--",
        "\" OR 1=1 --",
        "<script>alert(1)</script> & %s %n {0}",
        "emoji 😀 and RTL \u{202e}gnp.exe",
        "back\\slash 'quote' \"dq\" ; --",
        "  leading and trailing  ",
    ];
    for (i, name) in hostile.iter().enumerate() {
        let mut a = saved("alice", "example.com");
        a.display_name = Some((*name).to_string());
        a.sort_order = i as i32;
        engine.save_account(&a).unwrap_or_else(|e| panic!("{name:?}: {e}"));
    }
    let back: Vec<_> = engine.saved_accounts().unwrap().into_iter().map(|a| a.display_name.unwrap()).collect();
    assert_eq!(back, hostile);
    // The table is intact after all of that.
    assert_eq!(engine.saved_accounts().unwrap().len(), hostile.len());
    engine.shutdown().unwrap();
}

#[test]
fn a_call_to_an_unreachable_destination_records_exactly_one_history_row() {
    let _g = serial();
    let db = TempDb::new("history");
    let (engine, rx) = Engine::with_channel(&db.config()).unwrap();
    assert_eq!(engine.history_count().unwrap(), 0);
    assert!(engine.history(0, 10).unwrap().is_empty());

    let mut cfg = unreachable_account(false);
    cfg.uuid = Some("123e4567-e89b-42d3-a456-426614174000".into());
    let account = engine.add_account(&cfg).unwrap();
    let call = failed_call(&engine, &rx, account, "600");
    // Exactly one: nothing more arrives, and the count is 1.
    let more = drain_for(&rx, Duration::from_millis(800));
    assert!(!more.iter().any(|e| matches!(e, Event::HistoryChanged)), "second HistoryChanged: {more:?}");
    assert_eq!(engine.history_count().unwrap(), 1);
    let rows = engine.history(0, 10).unwrap();
    assert_eq!(rows.len(), 1);
    let r = &rows[0];
    eprintln!("history row: {r:?} (call {call:?})");
    assert_eq!(r.direction, CallDirection::Outgoing);
    assert!(!r.answered && !r.missed && !r.srtp);
    assert_eq!(r.duration, Duration::ZERO);
    assert!(r.started_at.is_some() && r.ended_at.is_some() && r.answered_at.is_none());
    assert!(r.remote_uri.contains("600"), "{r:?}");
    assert_eq!(r.account_uuid.as_deref(), Some("123e4567-e89b-42d3-a456-426614174000"));
    assert_eq!(r.account_label, "1002@127.0.0.1:9");
    assert!(r.end_sip_status != 0 || !r.end_reason.is_empty(), "{r:?}");
    engine.shutdown().unwrap();

    // The row survives a restart.
    let (engine, _rx) = Engine::with_channel(&db.config()).unwrap();
    assert_eq!(engine.history(0, 10).unwrap(), rows);
    engine.shutdown().unwrap();
}

#[test]
fn history_paging_order_delete_clear() {
    let _g = serial();
    let db = TempDb::new("paging");
    let (engine, rx) = Engine::with_channel(&db.config()).unwrap();
    let account = engine.add_account(&unreachable_account(false)).unwrap();
    for n in 0..5 {
        failed_call(&engine, &rx, account, &format!("70{n}"));
    }
    assert_eq!(engine.history_count().unwrap(), 5);
    let all = engine.history(0, 100).unwrap();
    assert_eq!(all.len(), 5);
    // Newest first: the last call is row 0; ids strictly decrease; the dialled number tells the order.
    assert!(all.windows(2).all(|w| w[0].id > w[1].id), "{all:?}");
    for (i, row) in all.iter().enumerate() {
        assert!(row.remote_uri.contains(&format!("70{}", 4 - i)), "row {i}: {}", row.remote_uri);
    }
    // Pages.
    assert_eq!(engine.history(0, 2).unwrap(), all[0..2]);
    assert_eq!(engine.history(2, 2).unwrap(), all[2..4]);
    assert_eq!(engine.history(4, 10).unwrap(), all[4..5]);
    assert!(engine.history(5, 10).unwrap().is_empty());
    assert!(engine.history(0, 0).unwrap().is_empty());
    assert!(engine.history(1_000_000, 3).unwrap().is_empty());
    assert!(engine.history(0, usize::MAX).unwrap().len() == 5);
    assert_eq!(engine.history(usize::MAX, 1).unwrap_err().code, ErrorCode::InvalidArgument);

    // Delete one row by id: HistoryChanged, the others stay in order.
    let victim = all[2].id;
    engine.delete_history_entry(victim).unwrap();
    let (ok, seen) = wait_for(&rx, WAIT, |e| matches!(e, Event::HistoryChanged));
    assert!(ok, "{seen:?}");
    let left = engine.history(0, 10).unwrap();
    assert_eq!(left.iter().map(|r| r.id).collect::<Vec<_>>(), [all[0].id, all[1].id, all[3].id, all[4].id]);
    assert_eq!(engine.delete_history_entry(victim).unwrap_err().code, ErrorCode::NotFound);

    // Clear: one HistoryChanged; clearing an empty history emits none.
    engine.clear_history().unwrap();
    let (ok, _) = wait_for(&rx, WAIT, |e| matches!(e, Event::HistoryChanged));
    assert!(ok);
    assert_eq!(engine.history_count().unwrap(), 0);
    let _ = drain_for(&rx, Duration::from_millis(300));
    engine.clear_history().unwrap();
    let seen = drain_for(&rx, Duration::from_millis(700));
    assert!(!seen.iter().any(|e| matches!(e, Event::HistoryChanged)), "{seen:?}");
    engine.shutdown().unwrap();
}

#[test]
fn history_paging_tolerates_a_concurrent_shrink() {
    let _g = serial();
    let db = TempDb::new("shrink");
    let (engine, rx) = Engine::with_channel(&db.config()).unwrap();
    let account = engine.add_account(&unreachable_account(false)).unwrap();
    for n in 0..6 {
        failed_call(&engine, &rx, account, &format!("80{n}"));
    }
    let reader = {
        let e = engine.clone();
        std::thread::spawn(move || {
            let mut pages = 0;
            for _ in 0..300 {
                // Must never fail: a row vanishing mid-read ends the page early.
                let rows = e.history(0, 50).expect("paging while rows disappear");
                assert!(rows.len() <= 6);
                pages += 1;
            }
            pages
        })
    };
    std::thread::sleep(Duration::from_millis(5));
    engine.clear_history().unwrap();
    assert_eq!(reader.join().unwrap(), 300);
    assert_eq!(engine.history_count().unwrap(), 0);
    engine.shutdown().unwrap();
}

#[test]
fn database_errors_never_modify_foreign_files() {
    let _g = serial();
    let db = TempDb::new("foreign");
    std::fs::write(&db.0, b"this is definitely not a sqlite database, just text\n".repeat(20)).unwrap();
    let before = std::fs::read(&db.0).unwrap();
    let e = Engine::with_channel(&db.config()).expect_err("a non-database file must be refused");
    assert_eq!(e.code, ErrorCode::Storage, "{e}");
    assert!(!e.message.is_empty());
    assert_eq!(std::fs::read(&db.0).unwrap(), before, "the file must not be modified");
}
