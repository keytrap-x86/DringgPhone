//! The History view's state: a read-through of the core's call history. Only the pages that were loaded are held (newest
//! first, `PAGE_SIZE` per page); nothing is mirrored into `AppState`. The list is re-read when the core emits
//! `Event::HistoryChanged` (`needs_reload`). Ported from `HistoryModel.swift`.
//!
//! The model is synchronous and takes `&mut self`: a caller that runs it on a worker thread serialises access (a mutex),
//! which also coalesces concurrent reload requests; `needs_reload` tells it when to call `reload`.

use super::Store;
use crate::domain::*;
use crate::presentation::dial;
use crate::presentation::history_row::{HistoryRowPresentation, TimeContext};
use crate::presentation::text::sanitize_default;
use crate::state::{AccountProfile, AppState};

pub const PAGE_SIZE: usize = 50;

#[derive(Debug, Default)]
pub struct HistoryModel {
    entries: Vec<HistoryEntry>,
    total: usize,
    loaded: bool,
    error: Option<PresentableError>,
    calling_back: bool,
}

impl HistoryModel {
    pub fn new() -> Self {
        Self::default()
    }
    pub fn entries(&self) -> &[HistoryEntry] {
        &self.entries
    }
    pub fn total(&self) -> usize {
        self.total
    }
    /// The first read finished (successfully or not).
    pub fn loaded(&self) -> bool {
        self.loaded
    }
    pub fn error(&self) -> Option<&PresentableError> {
        self.error.as_ref()
    }
    pub fn dismiss_error(&mut self) {
        self.error = None;
    }
    pub fn can_load_more(&self) -> bool {
        self.entries.len() < self.total
    }
    pub fn entry(&self, id: i64) -> Option<&HistoryEntry> {
        self.entries.iter().find(|e| e.id == id)
    }
    pub fn rows(&self, ctx: TimeContext) -> Vec<HistoryRowPresentation> {
        self.entries.iter().map(|e| HistoryRowPresentation::make(e, ctx)).collect()
    }

    /// Set when no database is open: the History view explains that calls are not recorded.
    pub fn unavailable_reason(store: &Store) -> Option<String> {
        match store.meta().persistence {
            PersistenceStatus::Enabled { .. } => None,
            PersistenceStatus::Unknown => Some("The phone engine has not started yet.".into()),
            PersistenceStatus::Disabled => Some("Call history is not recorded because no database is configured.".into()),
            PersistenceStatus::Unavailable { path, reason } => Some(format!(
                "Call history is off because the database could not be opened ({}): {}",
                sanitize_default(&path),
                sanitize_default(&reason)
            )),
        }
    }

    /// Follows `AppState::history_revision` (the core emitted `HistoryChanged`).
    pub fn needs_reload(old: &AppState, new: &AppState) -> bool {
        old.history_revision != new.history_revision
    }

    /// Re-reads the pages currently shown (at least the first page) and the total.
    pub fn reload(&mut self, store: &Store) {
        if !store.meta().persistence.is_enabled() {
            self.entries.clear();
            self.total = 0;
            self.loaded = true;
            return;
        }
        let limit = self.entries.len().max(PAGE_SIZE);
        let r = store.perform_result("Load call history", |e| Ok((e.history(0, limit)?, e.history_count()?)));
        match r {
            Ok((page, count)) => {
                self.entries = page;
                self.total = count;
                self.loaded = true;
                self.error = None;
            }
            Err(e) => {
                self.loaded = true;
                self.error = Some(e);
            }
        }
    }

    /// Paging on scroll: call when the row with `id` appears; loads the next page when it is (near) the last loaded row.
    pub fn load_more_if_needed(&mut self, store: &Store, after: i64) {
        let n = self.entries.len();
        if self.can_load_more() && self.entries[n.saturating_sub(5)..].iter().any(|e| e.id == after) {
            self.load_more(store);
        }
    }

    pub fn load_more(&mut self, store: &Store) {
        if !self.can_load_more() || !store.meta().persistence.is_enabled() {
            return;
        }
        let offset = self.entries.len();
        match store.perform_result("Load call history", |e| e.history(offset, PAGE_SIZE)) {
            Ok(page) => {
                let known: std::collections::HashSet<i64> = self.entries.iter().map(|e| e.id).collect();
                let fresh: Vec<HistoryEntry> = page.iter().filter(|e| !known.contains(&e.id)).cloned().collect();
                if page.is_empty() {
                    self.total = self.entries.len(); // the table shrank; nothing more to load
                }
                self.entries.extend(fresh);
            }
            Err(e) => self.error = Some(e),
        }
    }

    // ---- intents ----

    /// Deletes one row in the core. The list is re-read (the core also emits `HistoryChanged`).
    pub fn delete(&mut self, store: &Store, id: i64) {
        match store.perform_result("Delete call history entry", |e| e.delete_history_entry(id)) {
            Ok(()) => {}
            Err(e) if e.code == Some(ErrorKind::NotFound) => {} // already gone
            Err(e) => self.error = Some(e),
        }
        self.reload(store);
    }

    pub fn clear(&mut self, store: &Store) {
        if let Err(e) = store.perform_result("Clear call history", |e| e.clear_history()) {
            self.error = Some(e);
        }
        self.reload(store);
    }

    /// Why a call back is not possible right now, `None` when it is. Same rules as the Dial view's Call button.
    pub fn call_back_disabled_reason(&self, store: &Store, e: &HistoryEntry) -> Option<String> {
        let s = store.state();
        dial::call_disabled_reason(&s.engine, !s.profiles.is_empty(), !s.dialable_profiles().is_empty(), &e.remote_uri, self.calling_back, s.live_calls().len())
    }

    /// Calls the entry's remote party back through the same rules as the Dial view. Returns the new call id; errors show
    /// in `error`.
    pub fn call_back(&mut self, store: &Store, e: &HistoryEntry) -> Option<CallId> {
        if let Some(reason) = self.call_back_disabled_reason(store, e) {
            self.error = Some(PresentableError::new("Call back failed", reason));
            return None;
        }
        let s = store.state();
        let profile = match account_for_call_back(e.account_uuid, &s.profiles, &s.dialable_profiles()) {
            Ok(p) => p.clone(),
            Err(err) => {
                self.error = Some(err);
                return None;
            }
        };
        let account = profile.engine_id?;
        self.calling_back = true;
        self.error = None;
        let r = store.place_call_on(account, &dial::destination(&e.remote_uri));
        self.calling_back = false;
        match r {
            Ok(id) => Some(id),
            Err(err) => {
                self.error = Some(err);
                None
            }
        }
    }
}

/// The account a call back should use: the entry's own account when it still exists (it must be registered, else the call
/// would fail and silently using another account would surprise the user); when it was deleted or the entry has none,
/// the default account (the first registered one, as on the Dial view).
pub fn account_for_call_back<'a>(
    account_uuid: Option<Uuid>,
    profiles: &'a [AccountProfile],
    dialable: &[&'a AccountProfile],
) -> Result<&'a AccountProfile, PresentableError> {
    if let Some(uuid) = account_uuid {
        if let Some(own) = profiles.iter().find(|p| p.id() == uuid) {
            if let Some(ok) = dialable.iter().find(|p| p.id() == own.id()) {
                return Ok(ok);
            }
            return Err(PresentableError::new(
                "Call back failed",
                format!("The account \u{201C}{}\u{201D} is not registered.", sanitize_default(&own.settings.title())),
            ));
        }
    }
    dialable.first().copied().ok_or_else(|| PresentableError::new("Call back failed", "No account is registered."))
}
