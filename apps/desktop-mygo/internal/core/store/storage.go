// Package store is the persistence glue of the desktop app, ported from Rust: the account storage layer
// (dringg-app-core `storage/mod.rs`), the `preferences.txt` file store (`prefs_file.rs`) and the per-OS folder rules
// (`dirs.rs` and the folder arithmetic of `main.rs`).
//
// Account storage: the saved accounts come from the core database (engine.EngineClient.SavedAccounts), the passwords
// from the OS credential store (platform.SecretStore). The core has NO has-password field, so "this account is
// supposed to have a password" is remembered as a hint in platform.Preferences (PasswordHints, key
// `<app_id>.pref.hasPassword.<uuid>`, value "true", cleared by removing the key). A password never goes into
// preferences or the database. Resolution per account:
//   - secret present: the password is used (and the hint is trusted to be true);
//   - secret missing and the hint says a password was saved: "password required" (visible, never silent);
//   - secret missing and no hint: an account without password;
//   - secret unreadable (credential store error): "password required" plus an error for the user.
//
// No OS credential backend lives here: the Rust one is CredentialSecretStore over GPUI. Its item naming is exposed as
// the pure functions CredentialURL and CredentialUsername.
package store

import (
	"errors"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

// AccountStorageMode is how the account list of this session is stored.
//
// The zero value is StorageSessionOnly on purpose (Go-only deviation: the Rust enum's first variant is Core): an
// unset mode must never mean "write to the database".
type AccountStorageMode int

const (
	// StorageSessionOnly: no database (disabled, or it could not be opened): the list lives in memory for this
	// session only. The zero value.
	StorageSessionOnly AccountStorageMode = iota
	// StorageCore: the core database owns the settings; every change is written to it.
	StorageCore
)

func (m AccountStorageMode) String() string {
	if m == StorageSessionOnly {
		return "SessionOnly"
	}
	return "Core"
}

// AccountStorageIssueKind classifies an AccountStorageIssue.
type AccountStorageIssueKind int

const (
	// IssueDatabaseUnavailable: the database could not be opened (corrupt file, newer schema, no write access). It
	// was not touched.
	IssueDatabaseUnavailable AccountStorageIssueKind = iota
	// IssueLoadFailed: the saved accounts could not be read from the database.
	IssueLoadFailed
)

func (k AccountStorageIssueKind) String() string {
	if k == IssueLoadFailed {
		return "LoadFailed"
	}
	return "DatabaseUnavailable"
}

// AccountStorageIssue is a non-blocking problem with the stored accounts, shown in Settings > General. Never blocks
// the app.
type AccountStorageIssue struct {
	Kind   AccountStorageIssueKind
	Title  string
	Detail string
	// Path is the file the issue is about, for "Show in folder".
	Path domain.Option[string]
}

// PasswordHints remembers which accounts had a password saved (the core cannot tell). Value type; both fields are
// required.
type PasswordHints struct {
	Prefs    platform.Preferences
	Identity platform.AppIdentity
}

func (h PasswordHints) key(id domain.UUID) string {
	return h.Identity.PrefKey("hasPassword." + id.String())
}

// Get reports the hint (false when absent or not exactly "true").
func (h PasswordHints) Get(id domain.UUID) bool {
	return platform.GetBool(h.Prefs, h.key(id)).UnwrapOr(false)
}

// Set stores the hint "true", or removes the key when hasPassword is false.
func (h PasswordHints) Set(id domain.UUID, hasPassword bool) {
	if hasPassword {
		platform.SetBool(h.Prefs, h.key(id), true)
	} else {
		h.Prefs.Remove(h.key(id))
	}
}

// LoadedAccount is one saved account with what the secret store said about it. The password is transient: it is
// handed to the engine and dropped. It is a domain.Secret, so no form of formatting ever prints it.
type LoadedAccount struct {
	Settings domain.StoredAccount
	Password domain.Option[domain.Secret]
	// PasswordRequired: the user must enter the password again.
	PasswordRequired bool
}

// AccountLoad is the result of LoadAccounts.
type AccountLoad struct {
	Accounts []LoadedAccount
	Mode     domain.Option[AccountStorageMode]
	Issues   []AccountStorageIssue
	// Errors to show (credential store failures).
	Errors []domain.PresentableError
}

// LoadAccounts reads the saved accounts and resolves each one's password. Blocking (database and credential store):
// never call it on a UI goroutine. loc translates the issue and error texts (Rust uses the process language).
//
// Sequencing as in Rust: persistence status first (Enabled: mode Core; Unavailable: mode SessionOnly + issue with the
// file path, return; Disabled/Unknown: mode SessionOnly, return), then SavedAccounts (a failure leaves mode Core, adds
// a LoadFailed issue and returns with no accounts), then per row in the order the engine returned them: rows without a
// uuid are skipped, a password read error adds an error and the account becomes "password required".
func LoadAccounts(loc i18n.Localizer, eng engine.EngineClient, secrets platform.SecretStore, hints PasswordHints) AccountLoad {
	var load AccountLoad
	status := eng.PersistenceStatus()
	switch {
	case status.IsEnabled():
		load.Mode = domain.Some(StorageCore)
	case status.IsUnavailable():
		load.Mode = domain.Some(StorageSessionOnly)
		load.Issues = append(load.Issues, AccountStorageIssue{
			Kind:   IssueDatabaseUnavailable,
			Title:  loc.T(i18n.DatabaseNotOpened),
			Detail: loc.Tr(i18n.DatabaseNotOpenedDetail, i18n.A("reason", status.Reason())),
			Path:   domain.Some(status.Path()),
		})
		return load
	default: // Disabled, Unknown
		load.Mode = domain.Some(StorageSessionOnly)
		return load
	}
	saved, err := eng.SavedAccounts()
	if err != nil {
		var ee domain.EngineError
		if !errors.As(err, &ee) {
			ee = domain.NewEngineError(domain.ErrOther, "") // Go-only fallback: no raw text; the generic localised message shows
		}
		load.Issues = append(load.Issues, AccountStorageIssue{
			Kind:   IssueLoadFailed,
			Title:  loc.T(i18n.SavedAccountsNotRead),
			Detail: domain.PresentableErrorFromEngine(loc, ee, i18n.ActionReadSavedAccounts).Detail,
		})
		return load
	}
	for _, row := range saved {
		// A row the core returns always has a uuid; one without is unusable and skipped.
		s, ok := domain.StoredAccountFromSaved(row, false).Get()
		if !ok {
			continue
		}
		hint := hints.Get(s.ID)
		pw, err := secrets.Password(s.ID)
		switch {
		case err != nil:
			load.Errors = append(load.Errors, domain.NewPresentableError(
				domain.FailedTitle(loc, i18n.ActionReadSavedPassword), secretErrorText(loc, err)))
			s.HasPassword = true
			load.Accounts = append(load.Accounts, LoadedAccount{Settings: s, PasswordRequired: true})
		case pw.IsSome():
			s.HasPassword = true
			load.Accounts = append(load.Accounts, LoadedAccount{Settings: s, Password: pw})
		case hint:
			s.HasPassword = true
			load.Accounts = append(load.Accounts, LoadedAccount{Settings: s, PasswordRequired: true})
		default:
			s.HasPassword = false
			load.Accounts = append(load.Accounts, LoadedAccount{Settings: s})
		}
	}
	return load
}

func secretErrorText(loc i18n.Localizer, err error) string {
	var se platform.SecretStoreError
	if errors.As(err, &se) {
		return se.Localize(loc)
	}
	// Go-only fallback (Rust's error type is closed): the raw text of a foreign error never reaches the UI.
	return loc.T(i18n.ErrEngineGeneric)
}

// CredentialURL is the item key of the production credential bridge (Rust `CredentialSecretStore::url`):
// `<app_id>.sip/<lowercase-hyphenated uuid>`. Pure naming only; this package has no OS credential backend.
func CredentialURL(id platform.AppIdentity, account domain.UUID) string {
	return id.CredentialService() + "/" + account.String()
}

// CredentialUsername is the account name handed to the OS credential store: the account UUID string.
func CredentialUsername(account domain.UUID) string { return account.String() }
