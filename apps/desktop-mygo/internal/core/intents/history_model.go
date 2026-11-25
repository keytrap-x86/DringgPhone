package intents

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/state"
)

// PageSize is the number of history rows per page.
const PageSize = 50

// HistoryModel is the History view's state: a read-through of the core's call history. Only the pages that were
// loaded are held (newest first, PageSize per page); nothing is mirrored into the AppState. The list is re-read when
// the core emits HistoryChangedEvent ([HistoryNeedsReload]).
//
// The model is synchronous and not safe for concurrent use: a caller that runs it on a worker goroutine serialises
// access (a mutex), which also coalesces concurrent reload requests. Reload, LoadMore, LoadMoreIfNeeded, Delete,
// Clear and CallBack block on the engine.
type HistoryModel struct {
	entries     []domain.HistoryEntry
	total       int
	loaded      bool
	err         domain.Option[domain.PresentableError]
	callingBack bool
}

// NewHistoryModel is an empty model.
func NewHistoryModel() *HistoryModel { return &HistoryModel{} }

// Entries are the loaded rows, newest first.
func (m *HistoryModel) Entries() []domain.HistoryEntry { return m.entries }

// Total is the number of rows the core holds.
func (m *HistoryModel) Total() int { return m.total }

// Loaded: the first read finished (successfully or not).
func (m *HistoryModel) Loaded() bool { return m.loaded }

// Error is the last read or write error.
func (m *HistoryModel) Error() domain.Option[domain.PresentableError] { return m.err }

// DismissError clears the error.
func (m *HistoryModel) DismissError() { m.err = domain.None[domain.PresentableError]() }

// CanLoadMore is true while fewer rows are loaded than the core holds.
func (m *HistoryModel) CanLoadMore() bool { return len(m.entries) < m.total }

// Entry is the loaded row with this id.
func (m *HistoryModel) Entry(id int64) domain.Option[domain.HistoryEntry] {
	for _, e := range m.entries {
		if e.ID == id {
			return domain.Some(e)
		}
	}
	return domain.None[domain.HistoryEntry]()
}

// HistoryRows maps every loaded entry through row (Rust `HistoryModel::rows(ctx)` through
// `HistoryRowPresentation::make`; the presentation function is injected, with the Localizer bound).
func HistoryRows[R, C any](m *HistoryModel, ctx C, row func(domain.HistoryEntry, C) R) []R {
	out := make([]R, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, row(e, ctx))
	}
	return out
}

// HistoryUnavailableReason is set when no database is open: the History view explains that calls are not recorded.
func HistoryUnavailableReason(store *Store) domain.Option[string] {
	loc := store.cfg.Loc
	p := store.Meta().Persistence
	switch {
	case p.IsEnabled():
		return domain.None[string]()
	case p.IsUnknown():
		return domain.Some(loc.T(i18n.HistoryEngineNotStarted))
	case p.IsDisabled():
		return domain.Some(loc.T(i18n.HistoryNoDatabase))
	}
	return domain.Some(loc.Tr(i18n.HistoryDatabaseUnavailable,
		i18n.A("path", store.cfg.Rules.SanitizeDefault(p.Path())), i18n.A("reason", store.cfg.Rules.SanitizeDefault(p.Reason()))))
}

// HistoryNeedsReload follows AppState.HistoryRevision (the core emitted HistoryChangedEvent).
func HistoryNeedsReload(old, new *state.AppState) bool {
	return old.HistoryRevision != new.HistoryRevision
}

// Reload re-reads the pages currently shown (at least the first page) and the total. Without a database the list is
// emptied and no engine call is made.
func (m *HistoryModel) Reload(store *Store) {
	if !store.Meta().Persistence.IsEnabled() {
		m.entries = nil
		m.total = 0
		m.loaded = true
		return
	}
	limit := max(len(m.entries), PageSize)
	var page []domain.HistoryEntry
	var count int
	err := store.performResult(i18n.ActionLoadHistory, func(e engine.EngineClient) (err error) {
		if page, err = e.History(0, limit); err != nil {
			return err
		}
		count, err = e.HistoryCount()
		return err
	})
	if err != nil {
		m.loaded = true
		m.err = domain.Some(mustPresentable(err))
		return
	}
	m.entries = page
	m.total = count
	m.loaded = true
	m.err = domain.None[domain.PresentableError]()
}

func mustPresentable(err error) domain.PresentableError {
	p, _ := Presentable(err)
	return p
}

// LoadMoreIfNeeded is paging on scroll: call when the row with id after appears; loads the next page when it is
// (near) the last loaded row.
func (m *HistoryModel) LoadMoreIfNeeded(store *Store, after int64) {
	n := len(m.entries)
	if !m.CanLoadMore() {
		return
	}
	for _, e := range m.entries[max(n-5, 0):] {
		if e.ID == after {
			m.LoadMore(store)
			return
		}
	}
}

// LoadMore reads the next page; rows already held are dropped (dedupe by id); an empty page means the table shrank
// and nothing more can be loaded.
func (m *HistoryModel) LoadMore(store *Store) {
	if !m.CanLoadMore() || !store.Meta().Persistence.IsEnabled() {
		return
	}
	offset := len(m.entries)
	var page []domain.HistoryEntry
	err := store.performResult(i18n.ActionLoadHistory, func(e engine.EngineClient) (err error) {
		page, err = e.History(offset, PageSize)
		return err
	})
	if err != nil {
		m.err = domain.Some(mustPresentable(err))
		return
	}
	known := make(map[int64]struct{}, len(m.entries))
	for _, e := range m.entries {
		known[e.ID] = struct{}{}
	}
	var fresh []domain.HistoryEntry
	for _, e := range page {
		if _, ok := known[e.ID]; !ok {
			fresh = append(fresh, e)
		}
	}
	if len(page) == 0 {
		m.total = len(m.entries) // the table shrank; nothing more to load
	}
	m.entries = append(m.entries, fresh...)
}

// Delete deletes one row in the core (NotFound: already gone, not an error). The list is re-read (the core also emits
// HistoryChangedEvent).
func (m *HistoryModel) Delete(store *Store, id int64) {
	err := store.performResult(i18n.ActionDeleteHistoryEntry, func(e engine.EngineClient) error { return e.DeleteHistoryEntry(id) })
	if err != nil {
		p := mustPresentable(err)
		if p.Code != domain.Some(domain.ErrNotFound) {
			m.err = domain.Some(p)
		}
	}
	m.Reload(store)
}

// Clear deletes the whole history in the core, then re-reads.
func (m *HistoryModel) Clear(store *Store) {
	if err := store.performResult(i18n.ActionClearHistory, func(e engine.EngineClient) error { return e.ClearHistory() }); err != nil {
		m.err = domain.Some(mustPresentable(err))
	}
	m.Reload(store)
}

// CallBackDisabledReason is why a call back is not possible right now, absent when it is. Same rules as the Dial
// view's Call button.
func (m *HistoryModel) CallBackDisabledReason(store *Store, e domain.HistoryEntry) domain.Option[string] {
	s := store.State()
	return store.cfg.Rules.CallDisabledReason(store.cfg.Loc, s.Engine, len(s.Profiles) > 0, len(s.DialableProfiles()) > 0, e.RemoteURI, m.callingBack, len(s.LiveCalls()))
}

// CallBack calls the entry's remote party back through the same rules as the Dial view. Returns the new call id;
// errors show in Error. Blocks on the engine.
func (m *HistoryModel) CallBack(store *Store, e domain.HistoryEntry) domain.Option[domain.CallID] {
	loc := store.cfg.Loc
	if reason, ok := m.CallBackDisabledReason(store, e).Get(); ok {
		m.err = domain.Some(domain.NewPresentableError(domain.FailedTitle(loc, i18n.ActionCallBack), reason))
		return domain.None[domain.CallID]()
	}
	s := store.State()
	profile, err := AccountForCallBack(loc, store.cfg.Rules, e.AccountUUID, s.Profiles, s.DialableProfiles())
	if err != nil {
		m.err = domain.Some(mustPresentable(err))
		return domain.None[domain.CallID]()
	}
	account, ok := profile.EngineID.Get()
	if !ok {
		return domain.None[domain.CallID]()
	}
	m.callingBack = true
	m.err = domain.None[domain.PresentableError]()
	id, perr := store.PlaceCallOn(account, store.cfg.Rules.Destination(e.RemoteURI))
	m.callingBack = false
	if perr != nil {
		m.err = domain.Some(mustPresentable(perr))
		return domain.None[domain.CallID]()
	}
	return domain.Some(id)
}

// AccountForCallBack is the account a call back should use: the entry's own account when it still exists (it must be
// registered, else the call would fail and silently using another account would surprise the user); when it was
// deleted or the entry has none, the default account (the first registered one, as on the Dial view).
func AccountForCallBack(loc i18n.Localizer, rules Rules, accountUUID domain.Option[domain.UUID], profiles, dialable []state.AccountProfile) (state.AccountProfile, error) {
	if uuid, ok := accountUUID.Get(); ok {
		for _, own := range profiles {
			if own.ID() != uuid {
				continue
			}
			for _, d := range dialable {
				if d.ID() == own.ID() {
					return d, nil
				}
			}
			return state.AccountProfile{}, failure(loc, i18n.ActionCallBack,
				loc.Tr(i18n.AccountNotRegistered, i18n.A("account", rules.SanitizeDefault(own.Settings.Title()))))
		}
	}
	if len(dialable) == 0 {
		return state.AccountProfile{}, failure(loc, i18n.ActionCallBack, loc.T(i18n.NoAccountRegistered))
	}
	return dialable[0], nil
}
