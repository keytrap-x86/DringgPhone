//! `AppModel`: the UI thread's copy of the store (state + meta), refreshed from `Store::subscribe`, plus the long-lived
//! models that outlive a window (audio devices) and the duration ticker. Views `observe` it and render display models
//! from `presentation::*` over `AppModel::state`.
//!
//! Store -> UI: the subscriber runs on whatever thread changed the state (intent worker or core event thread); it only
//! pings an unbounded channel. A foreground task (`cx.spawn`) drains the pings (coalescing bursts), reads one snapshot
//! and `cx.notify()`s. Nothing else crosses threads.

use super::intents;
use dringg_app_core::domain::{PresentableError, Timestamp};
use dringg_app_core::intents::{AudioDeviceModel, Consultation, Meta, Store, SupervisedTransferModel};
use dringg_app_core::presentation::call_window::CallWindowPolicy;
use dringg_app_core::presentation::audio::{AudioChoice, AudioPreference};
use dringg_app_core::presentation::history_row::TimeContext;
use dringg_app_core::state::{AppState, EngineStatus};
use futures::channel::mpsc::unbounded;
use futures::StreamExt;
use gpui_kit::{App, AppContext, Context, Entity};
use std::sync::{Arc, Mutex};
use std::time::Duration;

/// What the audio pane renders (copied from `AudioDeviceModel` after each job).
#[derive(Clone, Debug, Default, PartialEq)]
pub struct AudioSnapshot {
    pub input_choices: Vec<AudioChoice>,
    pub output_choices: Vec<AudioChoice>,
    pub preference: AudioPreference,
    pub notices: Vec<String>,
    pub error: Option<PresentableError>,
    pub loaded: bool,
}

impl AudioSnapshot {
    fn of(m: &AudioDeviceModel) -> Self {
        AudioSnapshot {
            input_choices: m.input_choices(),
            output_choices: m.output_choices(),
            preference: m.preference().clone(),
            notices: m.notices().to_vec(),
            error: m.error().cloned(),
            loaded: true,
        }
    }
}

/// A UI-thread trace sink.
pub type UiTrace = std::rc::Rc<dyn Fn(&str)>;
type SupervisionJob = Box<dyn FnOnce(&mut SupervisedTransferModel, &Store) -> Result<(), PresentableError> + Send>;

pub struct AppModel {
    pub realtime: dringg_app_realtime::View,
    pub realtime_client: Option<dringg_app_realtime::Client>,
    pub store: Arc<Store>,
    pub supervision: Arc<Mutex<SupervisedTransferModel>>,
    pub consultation: Option<Consultation>,
    pub consultation_error: Option<PresentableError>,
    supervision_pending: usize,
    pub supervision_busy: bool,
    supervision_dirty: bool,
    call_window: CallWindowPolicy,
    pub state: AppState,
    pub meta: Meta,
    /// Bumped every second while a call shows a running duration (views re-render the duration text).
    pub tick: u64,
    ticking: bool,
    /// Only intent jobs touch the audio model (it blocks on the engine); views read `audio`.
    audio_model: Arc<Mutex<AudioDeviceModel>>,
    pub audio: AudioSnapshot,
    audio_started: bool,
    last_audio_revision: u64,
    /// Optional trace sink (autopilot `--trace`).
    pub trace: Option<UiTrace>,
}

impl AppModel {
    pub fn new(store: Arc<Store>, cx: &mut Context<Self>) -> Self {
        let (tx, mut rx) = unbounded::<()>();
        store.subscribe(Arc::new(move |_, _| {
            let _ = tx.unbounded_send(());
        }));
        cx.spawn(async move |this, cx| {
            while rx.next().await.is_some() {
                while rx.try_recv().is_ok() {} // coalesce a burst into one refresh
                if this.update(cx, |m, cx| m.refresh(cx)).is_err() {
                    break;
                }
            }
        })
        .detach();
        let audio_model = Arc::new(Mutex::new(AudioDeviceModel::new(&store)));
        let mut m = AppModel {
            realtime: dringg_app_realtime::View::default(),
            realtime_client: None,
            supervision: Arc::new(Mutex::new(SupervisedTransferModel::default())),
            consultation: None,
            consultation_error: None,
            supervision_pending: 0,
            supervision_busy: false,
            supervision_dirty: false,
            call_window: CallWindowPolicy::default(),
            state: store.state(),
            meta: store.meta(),
            store,
            tick: 0,
            ticking: false,
            audio_model,
            audio: AudioSnapshot::default(),
            audio_started: false,
            last_audio_revision: 0,
            trace: None,
        };
        m.refresh(cx);
        m
    }

    pub fn now(&self) -> Timestamp {
        self.store.clock().now()
    }
    pub fn attach_realtime(&mut self, client: dringg_app_realtime::Client, cx: &mut Context<Self>) {
        self.realtime_client = Some(client.clone());
        cx.spawn(async move |this, cx| loop {
            cx.background_executor().timer(Duration::from_millis(100)).await;
            let view = client.view();
            if this.update(cx, |m, cx| {
                if m.realtime != view { m.realtime = view; cx.notify(); }
            }).is_err() { client.stop(); break; }
        }).detach();
    }

    /// "Now" and the local zone offset, for history times ("Today at 14:32").
    pub fn time_context(&self) -> TimeContext {
        let now = self.now();
        TimeContext { now, utc_offset_minutes: self.store.clock().utc_offset_minutes(now) }
    }

    /// Re-reads the store; starts the audio model once the engine runs; reloads devices after `AudioDevicesChanged`;
    /// starts the duration ticker while needed.
    pub fn refresh(&mut self, cx: &mut Context<Self>) {
        self.state = self.store.state();
        self.meta = self.store.meta();
        let change = self.call_window.observe(&self.state);
        if change.show { cx.defer(super::show_call_window); }
        else if change.close { cx.defer(super::close_call_window); }
        if self.supervision_pending > 0 { self.supervision_dirty = true; }
        else { self.reconcile_supervision(cx); }
        if self.state.engine == EngineStatus::Running && !self.audio_started {
            self.audio_started = true;
            self.last_audio_revision = self.state.audio_devices_revision;
            self.audio_job(cx, |m, s| m.engine_started(s));
        } else if self.audio_started && self.state.audio_devices_revision != self.last_audio_revision {
            self.last_audio_revision = self.state.audio_devices_revision;
            self.audio_job(cx, |m, s| m.reload(s, false));
        }
        if !self.ticking && dringg_app_core::presentation::app_status::needs_duration_ticker(&self.state) {
            self.start_ticker(cx);
        }
        cx.notify();
    }

    pub fn supervision_job(&mut self, cx: &mut Context<Self>, work: impl FnOnce(&mut SupervisedTransferModel, &Store) -> Result<(), PresentableError> + Send + 'static) {
        if self.supervision_busy { return; }
        self.supervision_busy = true;
        self.consultation_error = None;
        self.supervision_job_boxed(cx, Box::new(work), true);
        cx.notify();
    }

    fn reconcile_supervision(&mut self, cx: &mut Context<Self>) {
        self.supervision_job_boxed(cx, Box::new(|model, store| model.reconcile(store)), false);
    }

    fn supervision_job_boxed(&mut self, cx: &mut Context<Self>, work: SupervisionJob, user: bool) {
        let model = self.supervision.clone();
        self.supervision_pending += 1;
        intents::run(cx, move |store| {
            let mut model = model.lock().unwrap_or_else(|p| p.into_inner());
            let result = work(&mut model, store);
            (model.snapshot(&store.state()), result.err())
        }, move |this: &mut AppModel, (session, error), cx| {
            this.consultation = session;
            if user || error.is_some() { this.consultation_error = error; }
            this.supervision_pending -= 1;
            if user { this.supervision_busy = false; }
            if this.supervision_pending == 0 && std::mem::take(&mut this.supervision_dirty) {
                this.reconcile_supervision(cx);
            }
            cx.notify();
        });
    }

    /// Runs `f` on the audio model on the intent queue, then publishes a snapshot.
    pub fn audio_job(&mut self, cx: &mut Context<Self>, f: impl FnOnce(&mut AudioDeviceModel, &Store) + Send + 'static) {
        let model = self.audio_model.clone();
        intents::run(
            cx,
            move |store| {
                let mut m = model.lock().unwrap_or_else(|p| p.into_inner());
                f(&mut m, store);
                AudioSnapshot::of(&m)
            },
            |this: &mut AppModel, snap, cx| {
                this.audio = snap;
                cx.notify();
            },
        );
    }

    /// A 1 s timer that runs only while some call shows a running duration; it stops itself afterwards. No busy redraw:
    /// one notify per second, nothing when idle.
    fn start_ticker(&mut self, cx: &mut Context<Self>) {
        self.ticking = true;
        cx.spawn(async move |this, cx| loop {
            cx.background_executor().timer(Duration::from_secs(1)).await;
            let keep = this
                .update(cx, |m, cx| {
                    m.state = m.store.state();
                    if dringg_app_core::presentation::app_status::needs_duration_ticker(&m.state) {
                        m.tick += 1;
                        cx.notify();
                        true
                    } else {
                        m.ticking = false;
                        false
                    }
                })
                .unwrap_or(false);
            if !keep {
                break;
            }
        })
        .detach();
    }

    pub fn is_ticking(&self) -> bool {
        self.ticking
    }

    pub fn trace(&self, msg: &str) {
        if let Some(t) = &self.trace {
            t(msg);
        }
    }
}

/// Creates the model entity.
pub fn new_model(store: Arc<Store>, cx: &mut App) -> Entity<AppModel> {
    cx.new(|cx| AppModel::new(store, cx))
}
