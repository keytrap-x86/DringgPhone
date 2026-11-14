//! Creating the real core engine after the window is up: on the intent queue (it blocks ~50-100 ms and opens the
//! database), installed into the store's `DeferredEngine`, its events pumped into the store by a dedicated thread, then
//! `Store::start` restores the saved accounts (credential store reads included, all off the UI thread). A failure is
//! shown by the views (`Store::fail_start`).

use super::IntentContext;
use dringg_app_core::domain::Event;
use dringg_app_core::engine::EngineClient;
use dringg_app_engine::{create_engine, DeferredEngine, EngineOptions, EventPump};
use gpui_kit::App;
use std::sync::{Arc, Mutex};
use std::time::Duration;

/// A thread-safe trace sink (`--trace`).
pub type TraceSink = Arc<dyn Fn(&str) + Send + Sync>;

static PUMP: Mutex<Option<EventPump>> = Mutex::new(None);

/// `trace`: print every core event (autopilot `--trace`); remote strings are printed as data, never secrets.
pub fn start_engine(deferred: Arc<DeferredEngine>, opts: EngineOptions, trace: Option<TraceSink>, cx: &App) {
    let store = cx.global::<IntentContext>().store.clone();
    let queue = cx.global::<IntentContext>().queue.clone();
    queue.submit(move || match create_engine(&opts) {
        Ok(created) => {
            let client: Arc<dyn EngineClient> = created.client.clone();
            deferred.set(client);
            let observer = trace.map(|t| Box::new(move |e: &Event| t(&format!("event {e:?}"))) as Box<dyn Fn(&Event) + Send>);
            let pump = EventPump::start(created.events, Arc::downgrade(&store), observer);
            *PUMP.lock().unwrap_or_else(|p| p.into_inner()) = Some(pump);
            store.start();
        }
        Err(e) => store.fail_start(e),
    });
}

/// After `Store::shutdown`: waits (bounded) for the event thread to end.
pub fn join_event_thread() -> bool {
    match PUMP.lock().unwrap_or_else(|p| p.into_inner()).take() {
        Some(p) => p.join(Duration::from_secs(3)),
        None => true,
    }
}
