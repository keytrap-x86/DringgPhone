//! History tab (Mod+3): the call history newest first, a read-through of the core's database via `HistoryModel`
//! (core crate, `PAGE_SIZE` rows per page). Rows come from `presentation::history_row`: direction / missed icon and
//! word, sanitised remote name and address, account label, relative time, talk time for answered calls, a lock for
//! SRTP. Primary action = call back (double-click, or Enter on the focused row) through the same intent as the Dial
//! view with its inline error; row buttons Call back / Copy number / Delete; "Clear history…" asks for confirmation.
//!
//! Pattern for lists with paging (see ARCHITECTURE.md): the model lives behind a mutex that ONLY intent jobs touch,
//! the view renders a snapshot copied after each job. More pages load on scroll near the end, when keyboard focus
//! reaches one of the last rows, and with the "Show older calls" button. The list is re-read when the core emitted
//! `HistoryChanged` (`AppState::history_revision`). Rows are focusable in order (Tab); Up/Down/Home/End move between
//! rows (the rows are built directly instead of with gpui-component's virtualised `List`, so that every row keeps its
//! own element id, role and name and a focus handle).

use crate::app::{intents, AppModel};
use crate::widgets::Density;
use crate::theme::tokens;
use crate::widgets::{self, caption, icon_name, probed, text, IconName};
use dringg_app_core::design::{color, radius, space, typography};
use dringg_app_core::domain::PresentableError;
use dringg_app_core::i18n::{t, Msg};
use dringg_app_core::tr;
use dringg_app_core::intents::{HistoryModel, Store};
use dringg_app_core::presentation::history_row::{HistoryRowPresentation, TimeContext};
use dringg_app_core::presentation::text::sanitize;
use dringg_app_core::state::EngineStatus;
use gpui_kit::component::button::{Button, ButtonVariants};
use gpui_kit::component::{ActiveTheme, Disableable, Icon};
use gpui_kit::*;
use std::sync::{Arc, Mutex};

pub enum HistoryEvent {
    /// A call back was placed: the main window shows the Calls tab.
    CallPlaced,
}

/// What the view renders from the history model.
#[derive(Clone, Debug, Default)]
pub struct HistorySnapshot {
    pub rows: Vec<HistoryRowPresentation>,
    pub loaded: bool,
    pub error: Option<PresentableError>,
    pub can_load_more: bool,
    pub total: usize,
}

impl HistorySnapshot {
    fn of(m: &HistoryModel, ctx: TimeContext) -> Self {
        HistorySnapshot { rows: m.rows(ctx), loaded: m.loaded(), error: m.error().cloned(), can_load_more: m.can_load_more(), total: m.total() }
    }
}

pub struct HistoryView {
    model: Entity<AppModel>,
    hist: Arc<Mutex<HistoryModel>>,
    pub snap: HistorySnapshot,
    /// The first read was requested (once the engine runs) and the `history_revision` it saw.
    started: bool,
    revision: u64,
    loading_more: bool,
    pub confirm_clear: bool,
    /// "Number copied" and similar one-line feedback.
    notice: Option<String>,
    row_focus: Vec<FocusHandle>,
    focus: FocusHandle,
    /// After a delete / clear the focused row is gone: focus this row index (or the view) once the new rows are known.
    refocus: Option<usize>,
    refocus_ready: bool,
    scroll: ScrollHandle,
    _sub: Subscription,
}

impl EventEmitter<HistoryEvent> for HistoryView {}

impl HistoryView {
    pub fn new(cx: &mut Context<Self>) -> Self {
        let model = cx.global::<crate::app::DringgApp>().model.clone();
        let sub = cx.observe(&model, |this: &mut Self, _, cx| this.sync(cx));
        let mut v = HistoryView {
            model,
            hist: Arc::new(Mutex::new(HistoryModel::new())),
            snap: HistorySnapshot::default(),
            started: false,
            revision: 0,
            loading_more: false,
            confirm_clear: false,
            notice: None,
            row_focus: Vec::new(),
            focus: cx.focus_handle(),
            refocus: None,
            refocus_ready: false,
            scroll: ScrollHandle::new(),
            _sub: sub,
        };
        v.sync(cx);
        v
    }

    /// Reads the list once the engine runs and again whenever the core reported `HistoryChanged`.
    fn sync(&mut self, cx: &mut Context<Self>) {
        let (running, revision) = {
            let s = &self.model.read(cx).state;
            (s.engine == EngineStatus::Running, s.history_revision)
        };
        if running && (!self.started || revision != self.revision) {
            self.started = true;
            self.revision = revision;
            self.job(cx, |m, store| m.reload(store));
        }
        cx.notify();
    }

    /// Runs `f` on the history model on the intent queue, then renders the new snapshot.
    fn job(&mut self, cx: &mut Context<Self>, f: impl FnOnce(&mut HistoryModel, &Store) + Send + 'static) {
        self.job_then(cx, move |m, s| {
            f(m, s);
        }, |_, _, _| {});
    }

    fn job_then<R: Send + 'static>(
        &mut self,
        cx: &mut Context<Self>,
        f: impl FnOnce(&mut HistoryModel, &Store) -> R + Send + 'static,
        done: impl FnOnce(&mut Self, R, &mut Context<Self>) + 'static,
    ) {
        let hist = self.hist.clone();
        let ctx = self.model.read(cx).time_context();
        intents::run(
            cx,
            move |store| {
                let mut m = hist.lock().unwrap_or_else(|p| p.into_inner());
                let r = f(&mut m, store);
                (r, HistorySnapshot::of(&m, ctx))
            },
            move |this: &mut Self, (r, snap), cx| {
                this.apply(snap, cx);
                done(this, r, cx);
            },
        );
    }

    fn apply(&mut self, snap: HistorySnapshot, cx: &mut Context<Self>) {
        self.row_focus.resize_with(snap.rows.len(), || cx.focus_handle());
        self.snap = snap;
        self.loading_more = false;
        cx.notify();
    }

    // ---- intents ----

    fn call_back(&mut self, id: i64, cx: &mut Context<Self>) {
        self.notice = None;
        self.job_then(
            cx,
            move |m, store| {
                let e = m.entry(id).cloned()?;
                m.call_back(store, &e)
            },
            |_, placed, cx| {
                if placed.is_some() {
                    cx.emit(HistoryEvent::CallPlaced);
                }
            },
        );
    }

    fn copy(&mut self, text: String, cx: &mut Context<Self>) {
        cx.write_to_clipboard(ClipboardItem::new_string(text));
        self.notice = Some(t(Msg::NumberCopied));
        cx.notify();
    }

    fn delete(&mut self, id: i64, index: usize, cx: &mut Context<Self>) {
        self.notice = None;
        self.refocus = Some(index);
        self.refocus_ready = false;
        self.job_then(cx, move |m, store| m.delete(store, id), |this, _, cx| this.focus_when_ready(cx));
    }

    fn clear(&mut self, cx: &mut Context<Self>) {
        self.confirm_clear = false;
        self.notice = None;
        self.refocus = Some(0);
        self.refocus_ready = false;
        self.job_then(cx, |m, store| m.clear(store), |this, _, cx| this.focus_when_ready(cx));
        cx.notify();
    }

    pub fn cancel_confirm(&mut self, cx: &mut Context<Self>) {
        if self.confirm_clear {
            self.confirm_clear = false;
            cx.notify();
        }
    }

    fn dismiss_error(&mut self, cx: &mut Context<Self>) {
        self.job(cx, |m, _| m.dismiss_error());
    }

    fn load_more(&mut self, cx: &mut Context<Self>) {
        if self.loading_more || !self.snap.can_load_more {
            return;
        }
        self.loading_more = true;
        self.job(cx, |m, store| m.load_more(store));
    }

    /// Paging when the row `index` is (near) the end of what is loaded.
    fn load_more_if_near(&mut self, index: usize, cx: &mut Context<Self>) {
        let n = self.snap.rows.len();
        if self.loading_more || !self.snap.can_load_more || index + 5 < n {
            return;
        }
        let Some(id) = self.snap.rows.get(index).map(|r| r.id) else { return };
        self.loading_more = true;
        self.job(cx, move |m, store| m.load_more_if_needed(store, id));
    }

    // ---- focus ----

    /// Focus after a delete: the row now at `index` (or the one before when it was the last), else the view itself.
    fn restore_focus_pending(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        if !self.refocus_ready {
            return;
        }
        let Some(i) = self.refocus.take() else { return };
        self.refocus_ready = false;
        let n = self.row_focus.len();
        match n {
            0 => self.focus.focus(window, cx),
            _ => self.row_focus[i.min(n - 1)].focus(window, cx),
        }
    }

    /// The delete / clear finished and the new rows are known: the next render moves the focus (it needs the window).
    fn focus_when_ready(&mut self, cx: &mut Context<Self>) {
        self.refocus_ready = true;
        cx.notify();
    }

    fn focus_row(&mut self, index: usize, window: &mut Window, cx: &mut Context<Self>) {
        if let Some(f) = self.row_focus.get(index) {
            f.focus(window, cx);
            self.load_more_if_near(index, cx);
        }
    }

    fn row_key(&mut self, index: usize, e: &KeyDownEvent, window: &mut Window, cx: &mut Context<Self>) {
        let Some(row) = self.snap.rows.get(index) else { return };
        let (id, can_call_back) = (row.id, row.can_call_back);
        let on_row = self.row_focus.get(index).map(|f| f.is_focused(window)).unwrap_or(false);
        let last = self.snap.rows.len().saturating_sub(1);
        match e.keystroke.key.as_str() {
            "enter" if on_row => {
                if can_call_back {
                    self.call_back(id, cx);
                }
            }
            "down" => self.focus_row((index + 1).min(last), window, cx),
            "up" => self.focus_row(index.saturating_sub(1), window, cx),
            "home" => self.focus_row(0, window, cx),
            "end" => self.focus_row(last, window, cx),
            _ => return,
        }
        cx.stop_propagation();
    }

    // ---- rendering ----

    fn header(&self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let clear = Button::new("history-clear")
            .label(t(Msg::ClearHistoryEllipsis))
            .dense()
            .disabled(self.snap.rows.is_empty())
            .accessibility_label(t(Msg::ClearCallHistory))
            .on_click(cx.listener(|this, _, _, cx| {
                this.confirm_clear = true;
                cx.notify();
            }));
        div()
            .flex()
            .flex_row()
            .items_center()
            .justify_between()
            .px(px(space::S3))
            .pt(px(space::S3))
            .pb(px(space::S1))
            .child(text(typography::TITLE, t(Msg::TabHistory)))
            .child(probed("history-clear", clear, window, cx))
            .into_any_element()
    }

    fn confirmation(&self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        div()
            .id("history-clear-confirmation")
            .role(Role::AlertDialog)
            .aria_label(t(Msg::ClearCallHistoryQuestion))
            .flex()
            .flex_col()
            .gap(px(space::S2))
            .mx(px(space::S3))
            .my(px(space::S1))
            .p(px(space::S3))
            .rounded(px(radius::LG))
            .bg(tokens(color::SURFACE_RAISED, cx))
            .border_1()
            .border_color(tokens(color::STATE_ERROR, cx))
            .child(text(typography::BODY, t(Msg::ClearHistoryConfirmText)))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .justify_end()
                    .gap(px(space::S2))
                    .child(Button::new("history-clear-cancel").label(t(Msg::Cancel)).dense().on_click(cx.listener(|this, _, _, cx| this.cancel_confirm(cx))))
                    .child(probed(
                        "history-clear-confirm",
                        Button::new("history-clear-confirm").label(t(Msg::ClearHistory)).dense().danger().on_click(cx.listener(|this, _, _, cx| this.clear(cx))),
                        window,
                        cx,
                    )),
            )
            .test_support()
            .into_any_element()
    }

    fn row(&self, i: usize, r: &HistoryRowPresentation, cx: &mut Context<Self>) -> AnyElement {
        let id = r.id;
        let focus = self.row_focus.get(i).cloned().unwrap_or_else(|| cx.focus_handle());
        let ring = cx.theme().ring;
        let (icon, tok) = if r.is_missed {
            (IconName::PhoneMissed, color::STATE_ERROR)
        } else {
            (icon_name(r.icon), color::TEXT_SECONDARY)
        };
        let mut meta: Vec<String> = vec![r.label.to_string()];
        meta.extend(r.note.clone());
        meta.extend(r.subtitle.clone());
        meta.extend(r.account_label.clone());
        meta.extend(r.duration_text.clone());
        let mut top = div()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(space::S2))
            .child(Icon::from(icon).size(px(16.)).text_color(tokens(tok, cx)))
            .child(div().flex_1().min_w_0().child(text(typography::BODY, r.title.clone()).overflow_hidden().text_ellipsis()));
        if r.srtp {
            top = top.child(
                div()
                    .id(ElementId::Name(format!("history-{i}-lock").into()))
                    .role(Role::Image)
                    .aria_label(t(Msg::EncryptedSrtp))
                    .child(Icon::from(IconName::Lock).size(px(14.)).text_color(tokens(color::STATE_OK, cx)))
                    .test_support(),
            );
        }
        top = top.child(caption(r.time_text.clone(), cx));
        let mut actions = div().flex().flex_row().flex_wrap().justify_end().gap(px(space::S1));
        let call = Button::new(ElementId::Name(format!("history-{i}-callback").into()))
            .label(t(Msg::CallBack))
            .tight()
            .primary()
            .disabled(!r.can_call_back)
            .accessibility_label(tr!(Msg::CallBackNamed, name = r.title))
            .on_click(cx.listener(move |this, _, _, cx| this.call_back(id, cx)));
        actions = actions.child(call);
        let copy_text = r.copy_text.clone();
        actions = actions.child(
            Button::new(ElementId::Name(format!("history-{i}-copy").into()))
                .label(t(Msg::CopyNumber))
                .tight()
                .disabled(copy_text.is_none())
                .accessibility_label(tr!(Msg::CopyNumberOf, name = r.title))
                .on_click(cx.listener(move |this, _, _, cx| {
                    if let Some(t) = copy_text.clone() {
                        this.copy(t, cx);
                    }
                })),
        );
        actions = actions.child(
            Button::new(ElementId::Name(format!("history-{i}-delete").into()))
                .label(t(Msg::Delete))
                .tight()
                .danger()
                .accessibility_label(tr!(Msg::DeleteCallFromHistory, name = r.title))
                .on_click(cx.listener(move |this, _, _, cx| this.delete(id, i, cx))),
        );
        let can_call_back = r.can_call_back;
        div()
            .id(ElementId::Name(format!("history-row-{i}").into()))
            .role(Role::ListItem)
            .aria_label(r.accessibility_label.clone())
            .test_support()
            .track_focus(&focus.tab_stop(true))
            .flex()
            .flex_col()
            .gap(px(space::S1))
            .px(px(space::S3))
            .py(px(space::S2 + 2.0))
            .rounded(px(radius::LG))
            .border_2()
            .border_color(gpui_kit::transparent_black())
            .focus(move |s| s.border_color(ring))
            .bg(tokens(color::SURFACE, cx))
            .on_key_down(cx.listener(move |this, e: &KeyDownEvent, window, cx| this.row_key(i, e, window, cx)))
            .on_click(cx.listener(move |this, e: &ClickEvent, _, cx| {
                if e.click_count() >= 2 && can_call_back {
                    this.call_back(id, cx);
                }
            }))
            .child(top)
            .child(caption(meta.join(" \u{00B7} "), cx))
            .child(actions)
            .into_any_element()
    }

    fn body(&self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let m = self.model.read(cx);
        let unavailable = HistoryModel::unavailable_reason(&m.store);
        let engine_running = m.state.engine == EngineStatus::Running;
        if let (Some(reason), true) = (unavailable, engine_running) {
            return centered(
                "history-unavailable",
                &t(Msg::CallsNotRecorded),
                &reason,
                IconName::TriangleAlert,
                cx,
            );
        }
        if !self.snap.loaded {
            let msg = t(if engine_running { Msg::Loading } else { Msg::HistoryAvailableOnceEngineStarted });
            return widgets::status_line("history-loading", msg.clone(), div().p(px(space::S4)).child(caption(msg, cx))).into_any_element();
        }
        if self.snap.rows.is_empty() {
            return centered("history-empty", &t(Msg::NoCallsYet), &t(Msg::NoCallsYetDetail), IconName::Phone, cx);
        }
        let mut list = div()
            .id("history-list")
            .role(Role::List)
            .aria_label(t(Msg::CallHistory))
            .flex()
            .flex_col()
            .gap(px(space::S1))
            .px(px(space::S3))
            .pb(px(space::S3))
            .size_full()
            .overflow_y_scroll()
            .track_scroll(&self.scroll)
            .on_scroll(cx.listener(|_, _, window, cx| {
                // The wheel moves the offset after this handler: look at it at the end of the effect cycle.
                cx.defer_in(window, |this, _, cx| this.scrolled(cx));
            }));
        for (i, r) in self.snap.rows.iter().enumerate() {
            list = list.child(self.row(i, r, cx));
        }
        if self.snap.can_load_more {
            let more = Button::new("history-load-more")
                .label(t(Msg::ShowOlderCalls))
                .dense()
                .accessibility_label(tr!(Msg::ShowOlderCallsCount, shown = self.snap.rows.len(), total = self.snap.total))
                .on_click(cx.listener(|this, _, _, cx| this.load_more(cx)));
            list = list.child(div().flex().flex_row().justify_center().p(px(space::S2)).child(probed("history-load-more", more, window, cx)));
        }
        list.test_support().into_any_element()
    }

    /// The list was scrolled: near the end, the next page loads.
    fn scrolled(&mut self, cx: &mut Context<Self>) {
        let max = self.scroll.max_offset().y;
        let at = -self.scroll.offset().y;
        if f32::from(max) > 0.0 && f32::from(at) + 120.0 >= f32::from(max) {
            self.load_more(cx);
        }
    }
}

fn centered(id: &'static str, title: &str, detail: &str, icon: IconName, cx: &App) -> AnyElement {
    div()
        .id(id)
        .role(Role::Status)
        .aria_label(tr!(Msg::TitleAndDetail, title = title, detail = detail))
        .flex()
        .flex_col()
        .items_center()
        .justify_center()
        .gap(px(space::S2))
        .p(px(space::S6))
        .child(Icon::from(icon).size(px(28.)).text_color(tokens(color::TEXT_SECONDARY, cx)))
        .child(text(typography::TITLE, title.to_string()))
        .child(caption(sanitize(detail, 400), cx).text_center())
        .test_support()
        .into_any_element()
}

impl Render for HistoryView {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        self.restore_focus_pending(window, cx);
        let mut col = div().id("history-view").track_focus(&self.focus).flex().flex_col().size_full().child(self.header(window, cx));
        if self.confirm_clear {
            col = col.child(self.confirmation(window, cx));
        }
        if let Some(e) = &self.snap.error {
            col = col.child(
                div()
                    .flex()
                    .flex_row()
                    .items_start()
                    .gap(px(space::S2))
                    .mx(px(space::S3))
                    .my(px(space::S1))
                    .child(div().flex_1().min_w_0().child(widgets::notice_line(
                        "history-error",
                        color::STATE_ERROR,
                        IconName::TriangleAlert,
                        tr!(Msg::ErrorLine, title = e.title, detail = sanitize(&e.detail, 300)),
                        Role::Alert,
                        cx,
                    )))
                    .child(Button::new("history-error-dismiss").label(t(Msg::Dismiss)).ghost().tight().on_click(cx.listener(|this, _, _, cx| this.dismiss_error(cx)))),
            );
        }
        if let Some(n) = &self.notice {
            col = col.child(div().mx(px(space::S3)).child(widgets::notice_line("history-notice", color::TEXT_SECONDARY, IconName::Copy, n.clone(), Role::Status, cx)));
        }
        col.child(div().flex_1().min_h_0().child(self.body(window, cx))).into_any_element()
    }
}
