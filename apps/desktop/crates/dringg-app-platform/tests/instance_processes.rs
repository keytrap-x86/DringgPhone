//! Single instance across two real processes (this test binary re-runs itself as the second launch).
//! Unix only: RUN on macOS and in the Linux container. Windows: the named-pipe transport is not exercised here.
#![cfg(unix)]

use dringg_app_platform::instance::{acquire, Acquired, Endpoint, Forwarded};
use std::path::PathBuf;
use std::process::Command;
use std::sync::mpsc;
use std::sync::Mutex;
use std::time::Duration;

const SOCK_ENV: &str = "DRINGG_TEST_INSTANCE_SOCK";
const EXPECT_ENV: &str = "DRINGG_TEST_INSTANCE_EXPECT";

fn endpoint(path: PathBuf) -> Endpoint {
    Endpoint { address: path, mutex_name: String::new() }
}

/// The "second launch": does nothing unless the parent test started this process.
#[test]
fn child_second_launch() {
    let (Ok(sock), Ok(expect)) = (std::env::var(SOCK_ENV), std::env::var(EXPECT_ENV)) else { return };
    let msg = Forwarded { links: vec!["tel:+1 555 0100".into(), "sip:alice@example.com".into()] };
    match (acquire(&endpoint(sock.into()), &msg), expect.as_str()) {
        (Acquired::Forwarded, "forwarded") => {}
        (Acquired::Primary(_), "primary") => {}
        (Acquired::Unavailable(r), _) => panic!("unavailable: {r}"),
        (_, e) => panic!("unexpected outcome, expected {e}"),
    }
}

fn run_child(sock: &PathBuf, expect: &str) -> bool {
    Command::new(std::env::current_exe().unwrap())
        .args(["--exact", "child_second_launch", "--nocapture", "--test-threads", "1"])
        .env(SOCK_ENV, sock)
        .env(EXPECT_ENV, expect)
        .status()
        .unwrap()
        .success()
}

#[test]
fn second_process_forwards_its_links_and_a_later_one_takes_over() {
    let dir = std::env::temp_dir().join(format!("dringg-two-proc-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    let sock = dir.join("instance.sock");
    let Acquired::Primary(mut server) = acquire(&endpoint(sock.clone()), &Forwarded::default()) else { panic!("first process must be primary") };
    let (tx, rx) = mpsc::channel();
    let tx = Mutex::new(tx);
    server.serve(Box::new(move |m| {
        let _ = tx.lock().unwrap().send(m);
    }));
    assert!(run_child(&sock, "forwarded"), "the second process forwarded and exited 0");
    let got = rx.recv_timeout(Duration::from_secs(5)).expect("primary received the launch");
    assert_eq!(got.links, ["tel:+1 555 0100", "sip:alice@example.com"]);
    drop(server);
    // The primary is gone: the next launch becomes primary itself.
    assert!(run_child(&sock, "primary"));
    let _ = std::fs::remove_dir_all(&dir);
}
