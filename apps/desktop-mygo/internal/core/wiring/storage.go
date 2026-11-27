package wiring

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/store"
)

// Storage implements intents.AccountStorage over package store.
type Storage struct{}

var _ intents.AccountStorage = Storage{}

// LoadAccounts is store.LoadAccounts with the hints bound to prefs and identity.
func (Storage) LoadAccounts(loc i18n.Localizer, eng engine.EngineClient, secrets platform.SecretStore, prefs platform.Preferences, identity platform.AppIdentity) store.AccountLoad {
	return store.LoadAccounts(loc, eng, secrets, store.PasswordHints{Prefs: prefs, Identity: identity})
}

// SetPasswordHint is store.PasswordHints.Set.
func (Storage) SetPasswordHint(prefs platform.Preferences, identity platform.AppIdentity, account domain.UUID, hasPassword bool) {
	store.PasswordHints{Prefs: prefs, Identity: identity}.Set(account, hasPassword)
}
