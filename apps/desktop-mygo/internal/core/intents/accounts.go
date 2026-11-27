package intents

import (
	"errors"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
)

// secretText is the localised text of a secret-store failure (Rust `e.to_string()`). It never contains a secret.
func secretText(loc i18n.Localizer, err error) string {
	var se platform.SecretStoreError
	if errors.As(err, &se) {
		return se.Localize(loc)
	}
	// Go-only fallback (Rust's error type is closed): the raw text of a foreign error never reaches the UI.
	return loc.T(i18n.ErrEngineGeneric)
}

func (s *Store) secretError(action i18n.Msg, err error) error {
	return failure(s.cfg.Loc, action, secretText(s.cfg.Loc, err))
}

// RefreshAccountRouteIfIdle re-adds the engine account of a profile (a new route), only when it has no live call.
// Blocks on the engine and the secret store.
//
// As in Rust (kept): the two first error messages are hard-coded English ("SIP account unavailable" / "Account
// changed during connection"); when the re-add fails, the profile has already lost its engine id and nothing
// restores the old engine account (no rollback).
func (s *Store) RefreshAccountRouteIfIdle(id domain.UUID) error {
	var profile state.AccountProfile
	found := false
	for _, p := range s.State().Profiles {
		if p.ID() == id {
			profile, found = p, true
			break
		}
	}
	if !found {
		return fail(domain.NewPresentableError("SIP account unavailable", "Account changed during connection"))
	}
	password, err := s.cfg.Secrets.Password(id)
	if err != nil {
		return s.secretError(i18n.ActionReadSavedPassword, err)
	}
	if old, ok := profile.EngineID.Get(); ok {
		if err := s.cfg.Engine.RemoveAccountIfIdle(old); err != nil {
			ee := asEngineError(err)
			if ee.Kind != domain.ErrNotFound {
				return fail(domain.PresentableErrorFromEngine(s.cfg.Loc, ee, i18n.ActionUpdateAccount))
			}
		}
		s.update(func(st *state.AppState) {
			st.AccountRemoved(old)
			for i := range st.Profiles {
				if st.Profiles[i].ID() == id {
					st.Profiles[i].EngineID = domain.None[domain.AccountID]()
				}
			}
		})
	}
	config := profile.Settings.Configuration()
	var newID domain.AccountID
	if err := s.perform(i18n.ActionAddAccount, func(e engine.EngineClient) (err error) {
		newID, err = e.AddAccount(config, password)
		return err
	}); err != nil {
		return err
	}
	s.update(func(st *state.AppState) {
		st.AccountAdded(newID, state.AccountSummaryFromConfig(config))
		st.ProfileUpserted(state.AccountProfileWithEngine(profile.Settings, newID))
	})
	return nil
}

// AddAccount hands an account to the engine. password is forwarded to the engine only; it is not stored anywhere in
// the store. Failures also go to the global error banner. Blocks on the engine.
func (s *Store) AddAccount(config domain.AccountConfiguration, password domain.Option[domain.Secret]) (domain.AccountID, error) {
	var id domain.AccountID
	if err := s.perform(i18n.ActionAddAccount, func(e engine.EngineClient) (err error) {
		id, err = e.AddAccount(config, password)
		return err
	}); err != nil {
		return 0, err
	}
	s.update(func(st *state.AppState) { st.AccountAdded(id, state.AccountSummaryFromConfig(config)) })
	return id, nil
}

// RemoveAccount removes an engine account (no database write). On failure the state is unchanged. Blocks on the
// engine.
func (s *Store) RemoveAccount(id domain.AccountID) error {
	if err := s.perform(i18n.ActionRemoveAccount, func(e engine.EngineClient) error { return e.RemoveAccount(id) }); err != nil {
		return err
	}
	s.update(func(st *state.AppState) { st.AccountRemoved(id) })
	return nil
}

// SetRegistered registers or unregisters an engine account. No state flag changes (the registration events do).
// Blocks on the engine.
func (s *Store) SetRegistered(registered bool, id domain.AccountID) error {
	action := i18n.ActionUnregister
	if registered {
		action = i18n.ActionRegister
	}
	return s.perform(action, func(e engine.EngineClient) error { return e.SetRegistered(id, registered) })
}

// persistSave writes one account's settings to the core database (no-op unless the storage mode is Core). Never
// writes a password. nil = success or nothing to do.
func (s *Store) persistSave(a domain.StoredAccount) error {
	s.metaMu.Lock()
	mode := s.meta.AccountStorageMode
	s.metaMu.Unlock()
	if mode != store.StorageCore {
		return nil
	}
	saved := a.Saved()
	err := s.performResult(i18n.ActionSaveAccount, func(e engine.EngineClient) error {
		_, err := e.SaveAccount(saved)
		return err
	})
	if err != nil {
		p, _ := Presentable(err)
		return failure(s.cfg.Loc, i18n.ActionSaveAccount, s.cfg.Loc.Tr(i18n.AccountNotWritten, i18n.A("reason", p.Detail)))
	}
	return nil
}

func (s *Store) persistDelete(id domain.UUID) error {
	s.metaMu.Lock()
	mode := s.meta.AccountStorageMode
	s.metaMu.Unlock()
	if mode != store.StorageCore {
		return nil
	}
	err := s.performResult(i18n.ActionDeleteAccount, func(e engine.EngineClient) error { return e.DeleteSavedAccount(id) })
	if err == nil {
		return nil
	}
	p, _ := Presentable(err)
	if p.Code == domain.Some(domain.ErrNotFound) {
		return nil
	}
	return failure(s.cfg.Loc, i18n.ActionDeleteAccount, s.cfg.Loc.Tr(i18n.AccountNotRemoved, i18n.A("reason", p.Detail)))
}

func (s *Store) setHint(id domain.UUID, has bool) {
	s.cfg.Storage.SetPasswordHint(s.cfg.Prefs, s.cfg.Identity, id, has)
}

// restoreAccounts reads the saved accounts from the core database, fetches each password from the secret store and
// hands the account to the engine. A missing or unreadable password leaves the account visible as "password
// required"; nothing fails silently. Blocks on the engine and the secret store.
func (s *Store) restoreAccounts() {
	load := s.cfg.Storage.LoadAccounts(s.cfg.Loc, s.cfg.Engine, s.cfg.Secrets, s.cfg.Prefs, s.cfg.Identity)
	func() {
		s.metaMu.Lock()
		defer s.metaMu.Unlock()
		s.meta.AccountStorageMode = load.Mode.UnwrapOr(store.StorageSessionOnly)
		s.meta.StorageIssues = append([]store.AccountStorageIssue(nil), load.Issues...)
	}()
	if n := len(load.Errors); n > 0 {
		last := load.Errors[n-1]
		s.update(func(st *state.AppState) { st.LastError = domain.Some(last) })
	}
	for _, a := range load.Accounts {
		if a.PasswordRequired {
			s.update(func(st *state.AppState) {
				p := state.NewAccountProfile(a.Settings)
				p.PasswordRequired = true
				st.ProfileUpserted(p)
			})
			continue
		}
		cfg := a.Settings.Configuration()
		var id domain.AccountID
		err := s.performResult(i18n.ActionAddAccount, func(e engine.EngineClient) (err error) {
			id, err = e.AddAccount(cfg, a.Password)
			return err
		})
		if err == nil {
			s.update(func(st *state.AppState) {
				st.AccountAdded(id, state.AccountSummaryFromConfig(cfg))
				st.ProfileUpserted(state.AccountProfileWithEngine(a.Settings, id))
			})
		} else {
			p, _ := Presentable(err)
			s.update(func(st *state.AppState) {
				pr := state.NewAccountProfile(a.Settings)
				pr.EngineError = domain.Some(p.Detail)
				st.ProfileUpserted(pr)
			})
		}
	}
}

// restoreOld re-adds the previous version of an edited account after a failure.
func (s *Store) restoreOld(existing domain.Option[state.AccountProfile], oldPassword domain.Option[domain.Secret]) {
	ex, ok := existing.Get()
	if !ok {
		return
	}
	cfg := ex.Settings.Configuration()
	var nid domain.AccountID
	err := s.performResult(i18n.ActionAddAccount, func(e engine.EngineClient) (err error) {
		nid, err = e.AddAccount(cfg, oldPassword)
		return err
	})
	if err == nil {
		s.update(func(st *state.AppState) {
			st.AccountAdded(nid, state.AccountSummaryFromConfig(cfg))
			st.ProfileUpserted(state.AccountProfileWithEngine(ex.Settings, nid))
		})
		return
	}
	s.update(func(st *state.AppState) {
		p := state.NewAccountProfile(ex.Settings)
		p.EngineError = domain.Some(s.cfg.Loc.T(i18n.AccountNotRestored))
		st.ProfileUpserted(p)
	})
}

// SaveAccount adds a new account or replaces an existing one (same settings.ID). A non-empty password sets a new one;
// absent or empty keeps the saved password (edit). Returns the error to show inline, nil on success. The engine has
// no "update account", so an edit removes and re-adds the engine account. Blocks on the engine and the secret store.
//
// Order of effects (kept from Rust): engine remove of the old account, state removal, engine add, secret-store write,
// password hint, state upsert, and only then the database write. When the database write fails the error is returned
// but the account stays live in the engine and in the state (suspected defect (b)).
func (s *Store) SaveAccount(settings domain.StoredAccount, password domain.Option[domain.Secret]) error {
	if s.State().Engine != state.EngineRunningStatus() {
		return fail(domain.EngineNotRunning(s.cfg.Loc, i18n.ActionSaveAccount))
	}
	st := s.State()
	var existing domain.Option[state.AccountProfile]
	for _, p := range st.Profiles {
		if p.ID() == settings.ID {
			existing = domain.Some(p)
			break
		}
	}
	id := settings.ID
	acc := settings
	var maxOrder int32
	if ex, ok := existing.Get(); ok {
		acc.SortOrder = ex.Settings.SortOrder
	} else {
		// max(sort_order) + 1, or 0 for the first account (i32 arithmetic wraps here; Rust would panic in debug).
		acc.SortOrder = 0
		for i, p := range st.Profiles {
			if i == 0 || p.Settings.SortOrder > maxOrder {
				maxOrder = p.Settings.SortOrder
			}
			acc.SortOrder = maxOrder + 1
		}
	}
	var pw domain.Option[domain.Secret]
	if p, ok := password.Get(); ok && !p.IsEmpty() {
		pw = password
	}
	newPassword := pw.IsSome()
	exHasPassword := existing.IsSome() && existing.Unwrap().Settings.HasPassword
	if pw.IsNone() && exHasPassword {
		saved, err := s.cfg.Secrets.Password(id)
		switch {
		case err != nil:
			return s.secretError(i18n.ActionReadSavedPassword, err)
		case saved.IsSome():
			pw = saved
		default:
			return failure(s.cfg.Loc, i18n.ActionSaveAccount, s.cfg.Loc.T(i18n.SavedPasswordMissing))
		}
	}
	acc.HasPassword = pw.IsSome()

	// Remove the old engine account first (keeps user@domain unique in the engine).
	var oldPassword domain.Option[domain.Secret]
	if ex, ok := existing.Get(); ok {
		if old, ok := ex.EngineID.Get(); ok {
			if ex.Settings.HasPassword {
				if newPassword {
					if v, err := s.cfg.Secrets.Password(id); err == nil {
						oldPassword = v
					}
				} else {
					oldPassword = pw
				}
			}
			if err := s.performResult(i18n.ActionUpdateAccount, func(e engine.EngineClient) error { return e.RemoveAccount(old) }); err != nil {
				return err
			}
			s.update(func(st *state.AppState) { st.AccountRemoved(old) })
		}
	}

	cfg := acc.Configuration()
	var newID domain.AccountID
	if err := s.performResult(i18n.ActionAddAccount, func(e engine.EngineClient) (err error) {
		newID, err = e.AddAccount(cfg, pw)
		return err
	}); err != nil {
		s.restoreOld(existing, oldPassword)
		return err
	}
	if newPassword {
		if p, ok := pw.Get(); ok {
			if err := s.cfg.Secrets.SetPassword(p, id); err != nil {
				_ = s.performResult(i18n.ActionUpdateAccount, func(e engine.EngineClient) error { return e.RemoveAccount(newID) })
				s.update(func(st *state.AppState) { st.AccountRemoved(newID) })
				s.restoreOld(existing, oldPassword)
				return s.secretError(i18n.ActionSavePassword, err)
			}
		}
	}
	s.setHint(id, acc.HasPassword)
	s.update(func(st *state.AppState) {
		st.AccountAdded(newID, state.AccountSummaryFromConfig(cfg))
		st.ProfileUpserted(state.AccountProfileWithEngine(acc, newID))
	})
	return s.persistSave(acc)
}

// SetAccountEnabled: enable = register, disable = unregister. Persists the flag (database write only in Core mode).
// Returns the error to show, nil on success. Blocks on the engine.
//
// As in Rust (kept): the profile written back is the snapshot read BEFORE the engine call, and the state is updated
// before the database write, whose failure is returned while the new flag stays in the state (suspected defect (b)).
func (s *Store) SetAccountEnabled(enabled bool, profile domain.UUID) error {
	st := s.State()
	var p state.AccountProfile
	found := false
	for _, x := range st.Profiles {
		if x.ID() == profile {
			p, found = x, true
			break
		}
	}
	unknown := func() error {
		return fail(domain.NewPresentableError(s.cfg.Loc.T(i18n.AccountUnavailable), s.cfg.Loc.T(i18n.AccountUnknownToEngine)))
	}
	if !found {
		return unknown()
	}
	eid, ok := p.EngineID.Get()
	if !ok {
		return unknown()
	}
	action := i18n.ActionUnregister
	if enabled {
		action = i18n.ActionRegister
	}
	if err := s.performResult(action, func(e engine.EngineClient) error { return e.SetRegistered(eid, enabled) }); err != nil {
		pe, _ := Presentable(err)
		s.update(func(st *state.AppState) { st.LastError = domain.Some(pe) })
		return err
	}
	np := p
	np.Settings.Enabled = enabled
	settings := np.Settings
	s.update(func(st *state.AppState) { st.ProfileUpserted(np) })
	return s.persistSave(settings) // session-only (no write) when there is no database
}

// DeleteAccount deletes the account, its engine account and its secret-store item. Aborts without changes if the
// secret cannot be deleted, so no orphaned password is left behind unnoticed. An unknown profile is a no-op (nil).
// Blocks on the engine and the secret store.
//
// As in Rust (kept): the secret and the password hint are gone and the engine account and profile are removed from
// the state BEFORE the database delete, whose failure is returned (suspected defect (b)); a non-NotFound engine
// removal error is shown in the banner but does not stop the deletion.
func (s *Store) DeleteAccount(profile domain.UUID) error {
	st := s.State()
	var p state.AccountProfile
	found := false
	for _, x := range st.Profiles {
		if x.ID() == profile {
			p, found = x, true
			break
		}
	}
	if !found {
		return nil
	}
	if err := s.cfg.Secrets.DeletePassword(profile); err != nil {
		return s.secretError(i18n.ActionDeleteSavedPassword, err)
	}
	s.setHint(profile, false)
	if eid, ok := p.EngineID.Get(); ok {
		if err := s.performResult(i18n.ActionRemoveAccount, func(e engine.EngineClient) error { return e.RemoveAccount(eid) }); err != nil {
			// The engine does not know it anymore: continue, the saved settings must still go.
			pe, _ := Presentable(err)
			if pe.Code != domain.Some(domain.ErrNotFound) {
				s.update(func(st *state.AppState) { st.LastError = domain.Some(pe) })
			}
		}
		s.update(func(st *state.AppState) { st.AccountRemoved(eid) })
	}
	s.update(func(st *state.AppState) { st.ProfileRemoved(profile) })
	return s.persistDelete(profile)
}
