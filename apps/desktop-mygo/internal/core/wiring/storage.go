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

// LoadAccounts is store.LoadAccounts with the hints bound to prefs and identity, converted to the intents types.
func (Storage) LoadAccounts(loc i18n.Localizer, eng engine.EngineClient, secrets platform.SecretStore, prefs platform.Preferences, identity platform.AppIdentity) intents.AccountLoad {
	return convertLoad(store.LoadAccounts(loc, eng, secrets, store.PasswordHints{Prefs: prefs, Identity: identity}))
}

// SetPasswordHint is store.PasswordHints.Set.
func (Storage) SetPasswordHint(prefs platform.Preferences, identity platform.AppIdentity, account domain.UUID, hasPassword bool) {
	store.PasswordHints{Prefs: prefs, Identity: identity}.Set(account, hasPassword)
}

func convertMode(m store.AccountStorageMode) intents.AccountStorageMode {
	if m == store.StorageSessionOnly {
		return intents.StorageSessionOnly
	}
	return intents.StorageCore
}

func convertIssueKind(k store.AccountStorageIssueKind) intents.AccountStorageIssueKind {
	if k == store.IssueLoadFailed {
		return intents.IssueLoadFailed
	}
	return intents.IssueDatabaseUnavailable
}

func convertIssue(i store.AccountStorageIssue) intents.AccountStorageIssue {
	return intents.AccountStorageIssue{Kind: convertIssueKind(i.Kind), Title: i.Title, Detail: i.Detail, Path: i.Path}
}

func convertAccount(a store.LoadedAccount) intents.LoadedAccount {
	return intents.LoadedAccount{Settings: a.Settings, Password: a.Password, PasswordRequired: a.PasswordRequired}
}

func convertLoad(l store.AccountLoad) intents.AccountLoad {
	out := intents.AccountLoad{Errors: l.Errors}
	if m, ok := l.Mode.Get(); ok {
		out.Mode = domain.Some(convertMode(m))
	}
	for _, a := range l.Accounts {
		out.Accounts = append(out.Accounts, convertAccount(a))
	}
	for _, i := range l.Issues {
		out.Issues = append(out.Issues, convertIssue(i))
	}
	return out
}
