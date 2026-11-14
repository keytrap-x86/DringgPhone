//! Smallest useful client: register from environment variables, optionally place a call,
//! print every event as one line, quit on Enter. Handy as a smoke test of a fresh core build
//! (also on Windows). Uses a null sound device: no microphone, no audio, signalling only.
//!
//! ```text
//! DRINGG_USER=1002 DRINGG_PASSWORD=... DRINGG_DOMAIN=127.0.0.1:5060 \
//!     cargo run --offline --example cli -- call 600
//! ```
//! Environment: `DRINGG_DOMAIN` (required, `host[:port]`), `DRINGG_USER` (required),
//! `DRINGG_PASSWORD`, `DRINGG_TRANSPORT` (`udp` default, `tcp`, `tls`), `DRINGG_AUDIO=1` to
//! use the real sound device instead of the null one, `DRINGG_LOG=debug` for the core's log.
//! Arguments: `call <destination>` places a call once the account is registered.
use std::{
    env,
    io::{self, BufRead},
    process::ExitCode,
    sync::mpsc,
    thread,
};

use dringg::*;

fn main() -> ExitCode {
    let args: Vec<String> = env::args().skip(1).collect();
    let destination = match args.as_slice() {
        [] => None,
        [cmd, dest] if cmd == "call" => Some(dest.clone()),
        _ => {
            eprintln!("usage: cli [call <destination>]   (configuration: see the file header)");
            return ExitCode::from(2);
        }
    };
    let (Ok(user), Ok(domain)) = (env::var("DRINGG_USER"), env::var("DRINGG_DOMAIN")) else {
        eprintln!("set DRINGG_USER and DRINGG_DOMAIN (and DRINGG_PASSWORD)");
        return ExitCode::from(2);
    };

    println!("core {} (abi {})", version(), abi_version());
    let config = EngineConfig {
        null_audio: env::var("DRINGG_AUDIO").as_deref() != Ok("1"),
        log_level: match env::var("DRINGG_LOG").as_deref() {
            Ok("debug") => LogLevel::Debug,
            Ok("info") => LogLevel::Info,
            _ => LogLevel::Warn,
        },
        enable_tls: env::var("DRINGG_TRANSPORT").as_deref() == Ok("tls"),
        ..EngineConfig::default()
    };
    let log: LogHandler = Box::new(|level, msg| eprintln!("[core {level:?}] {msg}"));
    let (engine, events) = match Engine::with_channel_and_log(&config, Some(log)) {
        Ok(x) => x,
        Err(e) => {
            eprintln!("cannot create the engine: {e}");
            return ExitCode::FAILURE;
        }
    };

    let mut account = AccountConfig::new(user, domain);
    account.password = env::var("DRINGG_PASSWORD").ok();
    account.transport = match env::var("DRINGG_TRANSPORT").as_deref() {
        Ok("tcp") => Transport::Tcp,
        Ok("tls") => Transport::Tls,
        _ => Transport::Udp,
    };
    let account_id = match engine.add_account(&account) {
        Ok(id) => id,
        Err(e) => {
            eprintln!("cannot add the account: {e}");
            let _ = engine.shutdown();
            return ExitCode::FAILURE;
        }
    };
    println!("account {account_id:?} added; press Enter to quit");

    // Quit on Enter: a thread blocks on stdin and wakes the main loop through a channel.
    let (quit_tx, quit_rx) = mpsc::channel::<()>();
    thread::spawn(move || {
        let _ = io::stdin().lock().lines().next();
        let _ = quit_tx.send(());
    });

    let mut pending_call = destination;
    loop {
        if quit_rx.try_recv().is_ok() {
            break;
        }
        let Ok(event) = events.recv_timeout(std::time::Duration::from_millis(100)) else { continue };
        println!("{event:?}");
        if let Event::Registration { state: RegistrationState::Registered, .. } = event {
            if let Some(dest) = pending_call.take() {
                match engine.make_call(account_id, &dest) {
                    Ok(call) => println!("calling {dest}: {call:?}"),
                    Err(e) => eprintln!("cannot call {dest}: {e}"),
                }
            }
        }
    }
    println!("shutting down");
    let _ = engine.shutdown();
    ExitCode::SUCCESS
}
