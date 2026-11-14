//! Running intents off the UI thread.
//!
//! Every `Store` intent and every `*Model` method of `dringg_app_core` that may block (engine, database, credential
//! store) runs as a job on ONE serial queue: a long-lived task on GPUI's background executor that executes jobs in
//! submission order (so "press 1, press 2, call" can never be reordered). The result travels back through a oneshot to
//! a foreground task (`cx.spawn`), which updates the view on the UI thread. In headless tests the background executor
//! is GPUI's deterministic test scheduler, so `run_until_parked` runs the jobs.

use dringg_app_core::intents::Store;
use futures::channel::mpsc::{unbounded, UnboundedSender};
use futures::channel::oneshot;
use futures::StreamExt;
use gpui_kit::{App, Context, Window};
use std::sync::Arc;

type Job = Box<dyn FnOnce() + Send>;

#[derive(Clone)]
pub struct IntentQueue {
    tx: UnboundedSender<Job>,
}

impl IntentQueue {
    pub fn start(cx: &App) -> IntentQueue {
        let (tx, mut rx) = unbounded::<Job>();
        cx.background_executor()
            .spawn(async move {
                while let Some(job) = rx.next().await {
                    job();
                }
            })
            .detach();
        IntentQueue { tx }
    }

    pub fn submit(&self, job: impl FnOnce() + Send + 'static) {
        let _ = self.tx.unbounded_send(Box::new(job));
    }
}

/// The store and the queue every view submits to (a GPUI global, set once by `app::init`).
pub struct IntentContext {
    pub store: Arc<Store>,
    pub queue: IntentQueue,
}

impl gpui_kit::Global for IntentContext {}

fn parts(cx: &App) -> (Arc<Store>, IntentQueue) {
    let c = cx.global::<IntentContext>();
    (c.store.clone(), c.queue.clone())
}

/// Runs `work` on the intent queue, then `done` on the UI thread with the view.
pub fn run<V: 'static, R: Send + 'static>(
    cx: &mut Context<V>,
    work: impl FnOnce(&Store) -> R + Send + 'static,
    done: impl FnOnce(&mut V, R, &mut Context<V>) + 'static,
) {
    let (store, queue) = parts(cx);
    let (tx, rx) = oneshot::channel();
    queue.submit(move || {
        let _ = tx.send(work(&store));
    });
    cx.spawn(async move |this, cx| {
        if let Ok(r) = rx.await {
            let _ = this.update(cx, |v, cx| done(v, r, cx));
        }
    })
    .detach();
}

/// Like [`run`], with the view's window available in `done` (to update input fields, move focus).
pub fn run_in<V: 'static, R: Send + 'static>(
    window: &Window,
    cx: &mut Context<V>,
    work: impl FnOnce(&Store) -> R + Send + 'static,
    done: impl FnOnce(&mut V, R, &mut Window, &mut Context<V>) + 'static,
) {
    let (store, queue) = parts(cx);
    let (tx, rx) = oneshot::channel();
    queue.submit(move || {
        let _ = tx.send(work(&store));
    });
    cx.spawn_in(window, async move |this, cx| {
        if let Ok(r) = rx.await {
            let _ = this.update_in(cx, |v, window, cx| done(v, r, window, cx));
        }
    })
    .detach();
}

/// Fire and forget (the result reaches the views through the store subscription, e.g. hold, hang up).
pub fn submit(cx: &App, work: impl FnOnce(&Store) + Send + 'static) {
    let (store, queue) = parts(cx);
    queue.submit(move || work(&store));
}
