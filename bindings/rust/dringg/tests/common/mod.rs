//! Helpers shared by the integration tests. Every engine here uses null audio: no sound
//! device and no microphone is ever opened.
#![allow(dead_code)]

use std::{
    path::{Path, PathBuf},
    sync::{mpsc, Mutex, MutexGuard},
    time::{Duration, Instant},
};

use dringg::*;

/// One engine per process: every test that creates one holds this for its whole body.
pub fn serial() -> MutexGuard<'static, ()> {
    static LOCK: Mutex<()> = Mutex::new(());
    LOCK.lock().unwrap_or_else(|e| e.into_inner())
}

pub fn config() -> EngineConfig {
    EngineConfig { null_audio: true, log_level: LogLevel::Warn, ..EngineConfig::default() }
}

/// A database file in the system temp dir, removed (with its -wal/-shm) on drop.
pub struct TempDb(pub PathBuf);

impl TempDb {
    pub fn new(tag: &str) -> Self {
        let n = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).unwrap().as_nanos();
        TempDb(std::env::temp_dir().join(format!("dringg-test-{tag}-{}-{n}.sqlite3", std::process::id())))
    }
    pub fn config(&self) -> EngineConfig {
        EngineConfig { db_path: Some(self.0.clone()), ..config() }
    }
    fn sibling(&self, suffix: &str) -> PathBuf {
        let mut s = self.0.clone().into_os_string();
        s.push(suffix);
        PathBuf::from(s)
    }
}

impl Drop for TempDb {
    fn drop(&mut self) {
        for p in [self.0.clone(), self.sibling("-wal"), self.sibling("-shm")] {
            let _ = std::fs::remove_file(p);
        }
    }
}

pub fn exists(p: &Path) -> bool {
    p.exists()
}

/// Waits for the first event matching `pred`; returns whether it was seen and every event
/// consumed (including the match).
pub fn wait_for(
    rx: &mpsc::Receiver<Event>,
    timeout: Duration,
    mut pred: impl FnMut(&Event) -> bool,
) -> (bool, Vec<Event>) {
    let deadline = Instant::now() + timeout;
    let mut seen = Vec::new();
    while let Some(left) = deadline.checked_duration_since(Instant::now()) {
        match rx.recv_timeout(left) {
            Ok(e) => {
                let hit = pred(&e);
                seen.push(e);
                if hit {
                    return (true, seen);
                }
            }
            Err(_) => break,
        }
    }
    (false, seen)
}

/// Everything that arrives within `d`.
pub fn drain_for(rx: &mpsc::Receiver<Event>, d: Duration) -> Vec<Event> {
    let (_, seen) = wait_for(rx, d, |_| false);
    seen
}

/// An account whose registrar refuses connections at once (TCP to the discard port).
pub fn unreachable_account(register: bool) -> AccountConfig {
    let mut a = AccountConfig::new("1002", "127.0.0.1:9");
    a.transport = Transport::Tcp;
    a.password = Some("not-a-real-password".into());
    a.register_on_add = register;
    a
}
