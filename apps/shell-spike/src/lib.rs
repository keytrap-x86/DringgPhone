//! SPIKE-001: the smallest DringgPhone UI on Native Shell (NSH 0.4.0 crates).
//!
//! One window: account status, a destination field, Call / Hang up, a call-state line.
//!
//! Threading (the point of the spike):
//! * The core calls `dringg`'s event handler on ITS event thread. The handler only
//!   forwards the owned `Event` into a `tokio::sync::mpsc` unbounded channel
//!   (`Send`, never blocks).
//! * NSH runs components, signals and tasks on its own engine thread. A task
//!   started with `spawn` in the root component awaits the channel and writes the
//!   signals there; NSH then commits the changed views to the platform's UI thread.
//!   NSH documents this as the way: tasks "change what they want by writing
//!   signals" (`nsh_core::element::spawn`, website/docs/rust.md "An app written in
//!   Rust"), sources from other threads are listened to "the way it listens to any
//!   other source (a channel, a watch...)" (website/docs/linux.md "Several windows
//!   sharing data"), and NSH's own runtime feeds thread work into signals with
//!   tokio channels the same way (crates/nsh-core/src/runtime/process.rs).
//!   Signals are not `Send`; nothing but the channel crosses threads.
//! * Button handlers call the engine directly: `dg_*` functions never wait on the
//!   network, only on the core's engine thread (see dringg.h).
pub mod model;

use std::{
    sync::{Mutex, OnceLock},
    time::Duration,
};

use dringg::{AccountId, Engine, Event};
use nsh_base::{input, theme};
use nsh_core::prelude::*;
use tokio::sync::mpsc::UnboundedReceiver;

use crate::model::Model;

/// Set by `main` before the window opens.
pub struct Wiring {
    pub engine: Engine,
    pub account: Option<AccountId>,
    pub events: Mutex<Option<UnboundedReceiver<Event>>>,
    /// SPIKE_AUTOPILOT=1: drive the UI's own actions (see README.md).
    pub autopilot: Option<String>,
}

pub static WIRING: OnceLock<Wiring> = OnceLock::new();

/// The UI's state, as signals (engine-thread only).
#[derive(Clone, Copy)]
struct Ui {
    model: Signal<ModelCell>,
    destination: Signal<String>,
    error: Signal<String>,
}

/// `Signal` needs `PartialEq`; the model is replaced as a whole on every event.
#[derive(Clone, PartialEq)]
struct ModelCell(Model);

impl Ui {
    fn call(self) {
        let Some(w) = WIRING.get() else { return };
        let Some(account) = w.account else {
            self.error.set("No account configured".into());
            return;
        };
        let destination = self.destination.get();
        log::info!(target: "spike", "action: call {destination}");
        match w.engine.make_call(account, destination.trim()) {
            Ok(id) => {
                self.error.set(String::new());
                log::info!(target: "spike", "make_call -> {id:?}");
            }
            Err(e) => self.error.set(format!("Call failed: {e}")),
        }
    }

    fn hang_up(self) {
        let Some(w) = WIRING.get() else { return };
        let Some(call) = self.model.get().0.call else { return };
        log::info!(target: "spike", "action: hang up {call:?}");
        if let Err(e) = w.engine.hang_up(call, 0) {
            self.error.set(format!("Hang up failed: {e}"));
        }
    }
}

fn pill(label: &'static str, enabled: impl Fn() -> bool + Copy + 'static, on_press: impl Fn() + 'static) -> impl IntoElement {
    view()
        .px_5()
        .py_3()
        .rounded(px(8.0))
        .bg(move || if enabled() { theme().primary } else { theme().muted })
        .active(|s| s.opacity(0.6))
        .test_id(label)
        .on_press(move || {
            if enabled() {
                on_press()
            }
        })
        .child(text(label).text_color(move || theme().primary_foreground))
}

#[component]
pub fn App() -> impl IntoElement {
    let ui = Ui {
        model: signal(ModelCell(Model::default())),
        destination: signal(String::from("600")),
        error: signal(String::new()),
    };

    // Core events -> signals, on NSH's engine thread.
    if let Some(mut rx) = WIRING.get().and_then(|w| w.events.lock().ok()?.take()) {
        spawn(async move {
            while let Some(event) = rx.recv().await {
                let mut m = ui.model.get().0;
                m.apply(&event);
                log::info!(target: "spike", "event {event:?} => status={:?} line={:?}", m.account_status, m.call_line);
                ui.model.set(ModelCell(m));
            }
        });
    }
    if let Some(script) = WIRING.get().and_then(|w| w.autopilot.clone()) {
        spawn(autopilot(ui, script));
    }

    let can_call = move || ui.model.get().0.can_call();
    let can_hang_up = move || ui.model.get().0.can_hang_up();
    view()
        .flex_1()
        .p_6()
        .gap_4()
        .bg(move || theme().background)
        .text_color(move || theme().foreground)
        .child(text(move || format!("Account 1002: {}", ui.model.get().0.account_status)).test_id("account-status"))
        .child(
            input()
                .value(move || ui.destination.get())
                .placeholder("Number or SIP URI")
                .on_change(move |t: &str| ui.destination.set(t.to_owned()))
                .px_3()
                .py_2()
                .rounded(px(6.0))
                .border_1()
                .border_color(move || theme().border)
                .test_id("destination"),
        )
        .child(
            view()
                .flex_row()
                .gap_3()
                .child(pill("Call", can_call, move || ui.call()))
                .child(pill("Hang up", can_hang_up, move || ui.hang_up())),
        )
        .child(text(move || format!("Call: {}", ui.model.get().0.call_line)).test_id("call-state"))
        .child(text(move || ui.error.get()).text_color(move || theme().destructive))
}

/// Waits (on NSH's clock) until `pred` holds or `max` passes.
async fn until(max: Duration, pred: impl Fn() -> bool) -> bool {
    let mut waited = Duration::ZERO;
    while !pred() {
        if waited >= max {
            return false;
        }
        timer(Duration::from_millis(50)).await;
        waited += Duration::from_millis(50);
    }
    true
}

/// SPIKE_AUTOPILOT: performs what a user would, through the SAME `Ui::call` /
/// `Ui::hang_up` the buttons' `on_press` handlers call, then reports and exits.
/// It does not synthesize a mouse click (nsh-testing, which can, is not in the
/// local cargo cache; see README.md).
async fn autopilot(ui: Ui, destination: String) {
    let step = |s: &str| log::info!(target: "spike", "AUTOPILOT {s}");
    let ok = until(Duration::from_secs(8), || ui.model.get().0.registered).await;
    step(&format!("registered={ok} status={:?}", ui.model.get().0.account_status));
    if ok {
        ui.destination.set(destination);
        step("press Call");
        ui.call();
        let active = until(Duration::from_secs(8), || ui.model.get().0.call_line.starts_with("Active, media")).await;
        step(&format!("active+media={active} line={:?}", ui.model.get().0.call_line));
        timer(Duration::from_millis(1500)).await;
        if let (Some(w), Some(c)) = (WIRING.get(), ui.model.get().0.call) {
            step(&format!("stats {:?}", w.engine.call_stats(c)));
        }
        step("press Hang up");
        ui.hang_up();
        let ended = until(Duration::from_secs(5), || ui.model.get().0.call.is_none()).await;
        step(&format!("ended={ended} line={:?}", ui.model.get().0.call_line));
    }
    step("done; shutting down");
    if let Some(w) = WIRING.get() {
        let _ = w.engine.shutdown();
    }
    std::process::exit(if ok { 0 } else { 1 });
}
