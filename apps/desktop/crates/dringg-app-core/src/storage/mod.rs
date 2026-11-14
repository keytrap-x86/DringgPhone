//! Account storage: the saved accounts come from the core database (`EngineClient::saved_accounts`), the passwords from
//! the OS credential store (`SecretStore`). There is no legacy JSON migration (this app has no legacy data).
//!
//! The core has NO has-password field, so "this account is supposed to have a password" is remembered as a hint in
//! `Preferences` (`PasswordHints`). Resolution per account:
//! - secret present: the password is used (and the hint is trusted to be true);
//! - secret missing and the hint says a password was saved: "password required" (visible, never silent);
//! - secret missing and no hint: an account without password;
//! - secret unreadable (credential store error): "password required" plus an error for the user.

use crate::domain::*;
use crate::engine::EngineClient;
use crate::platform::{AppIdentity, Preferences, SecretStore};

/// How the account list of this session is stored.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum AccountStorageMode {
    /// The core database owns the settings; every change is written to it.
    Core,
    /// No database (disabled, or it could not be opened): the list lives in memory for this session only.
    SessionOnly,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum AccountStorageIssueKind {
    /// The database could not be opened (corrupt file, newer schema, no write access). It was not touched.
    DatabaseUnavailable,
    /// The saved accounts could not be read from the database.
    LoadFailed,
}

/// A non-blocking problem with the stored accounts, shown in Settings > General. Never blocks the app.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct AccountStorageIssue {
    pub kind: AccountStorageIssueKind,
    pub title: String,
    pub detail: String,
    /// The file the issue is about, for "Show in folder".
    pub path: Option<String>,
}

/// Remembers which accounts had a password saved (the core cannot tell).
pub struct PasswordHints<'a> {
    pub prefs: &'a dyn Preferences,
    pub identity: &'a AppIdentity,
}

impl PasswordHints<'_> {
    fn key(&self, id: Uuid) -> String {
        self.identity.pref_key(&format!("hasPassword.{id}"))
    }
    pub fn get(&self, id: Uuid) -> bool {
        self.prefs.get_bool(&self.key(id)).unwrap_or(false)
    }
    pub fn set(&self, id: Uuid, has_password: bool) {
        if has_password {
            self.prefs.set_bool(&self.key(id), true);
        } else {
            self.prefs.remove(&self.key(id));
        }
    }
}

/// One saved account with what the secret store said about it. The password is transient: it is handed to the engine and
/// dropped. `Debug` never prints it.
#[derive(Clone)]
pub struct LoadedAccount {
    pub settings: StoredAccount,
    pub password: Option<String>,
    /// The user must enter the password again.
    pub password_required: bool,
}

impl std::fmt::Debug for LoadedAccount {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("LoadedAccount")
            .field("settings", &self.settings)
            .field("password", &self.password.as_ref().map(|_| "<redacted>"))
            .field("password_required", &self.password_required)
            .finish()
    }
}

#[derive(Debug, Default)]
pub struct AccountLoad {
    pub accounts: Vec<LoadedAccount>,
    pub mode: Option<AccountStorageMode>,
    pub issues: Vec<AccountStorageIssue>,
    /// Errors to show (credential store failures).
    pub errors: Vec<PresentableError>,
}

/// Reads the saved accounts and resolves each one's password. Blocking (database and credential store).
pub fn load_accounts(engine: &dyn EngineClient, secrets: &dyn SecretStore, hints: &PasswordHints<'_>) -> AccountLoad {
    let mut load = AccountLoad::default();
    match engine.persistence_status() {
        PersistenceStatus::Enabled { .. } => load.mode = Some(AccountStorageMode::Core),
        PersistenceStatus::Unavailable { path, reason } => {
            load.mode = Some(AccountStorageMode::SessionOnly);
            load.issues.push(AccountStorageIssue {
                kind: AccountStorageIssueKind::DatabaseUnavailable,
                title: "Database could not be opened".into(),
                detail: format!(
                    "The phone engine runs without its database, so call history is off and accounts are not remembered after you quit. The file was not modified. {reason}"
                ),
                path: Some(path),
            });
            return load;
        }
        PersistenceStatus::Disabled | PersistenceStatus::Unknown => {
            load.mode = Some(AccountStorageMode::SessionOnly);
            return load;
        }
    }
    let saved = match engine.saved_accounts() {
        Ok(s) => s,
        Err(e) => {
            load.issues.push(AccountStorageIssue {
                kind: AccountStorageIssueKind::LoadFailed,
                title: "Saved accounts could not be read".into(),
                detail: PresentableError::from_engine(&e, "Read saved accounts").detail,
                path: None,
            });
            return load;
        }
    };
    for row in saved {
        // A row the core returns always has a uuid; one without is unusable and skipped.
        let Some(mut s) = StoredAccount::from_saved(&row, false) else { continue };
        let hint = hints.get(s.id);
        match secrets.password(s.id) {
            Ok(Some(p)) => {
                s.has_password = true;
                load.accounts.push(LoadedAccount { settings: s, password: Some(p), password_required: false });
            }
            Ok(None) if hint => {
                s.has_password = true;
                load.accounts.push(LoadedAccount { settings: s, password: None, password_required: true });
            }
            Ok(None) => {
                s.has_password = false;
                load.accounts.push(LoadedAccount { settings: s, password: None, password_required: false });
            }
            Err(e) => {
                load.errors.push(PresentableError::new("Read saved password failed", e.to_string()));
                s.has_password = true;
                load.accounts.push(LoadedAccount { settings: s, password: None, password_required: true });
            }
        }
    }
    load
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::engine::FakeEngine;
    use crate::platform::{InMemoryPreferences, InMemorySecretStore};

    fn row(n: u128, name: &str) -> SavedAccount {
        let mut s = SavedAccount::new(name, "pbx");
        s.uuid = Some(Uuid(n));
        s.sort_order = n as i32;
        s
    }
    fn run(engine: &FakeEngine, secrets: &InMemorySecretStore, prefs: &InMemoryPreferences) -> AccountLoad {
        let id = AppIdentity::production();
        load_accounts(engine, secrets, &PasswordHints { prefs, identity: &id })
    }

    // From AccountTests.testRestoreOnLaunchReadsCoreHandsPasswordToEngineAndUsesKeychainAsTruth.
    #[test]
    fn secret_store_is_the_truth_for_passwords() {
        let engine = FakeEngine::new();
        engine.seed_saved(vec![row(1, "a"), row(2, "b"), row(3, "c")]);
        let secrets = InMemorySecretStore::new();
        secrets.set_password("pw-a", Uuid(1)).unwrap();
        let prefs = InMemoryPreferences::new();
        let hints = PasswordHints { prefs: &prefs, identity: &AppIdentity::production() };
        hints.set(Uuid(2), true); // password was saved but the item is gone
        let l = run(&engine, &secrets, &prefs);
        assert_eq!(l.mode, Some(AccountStorageMode::Core));
        let [a, b, c] = &l.accounts[..] else { panic!("3 accounts") };
        assert_eq!((a.password.as_deref(), a.settings.has_password, a.password_required), (Some("pw-a"), true, false));
        assert_eq!((b.password.as_deref(), b.settings.has_password, b.password_required), (None, true, true), "password required");
        assert_eq!((c.password.as_deref(), c.settings.has_password, c.password_required), (None, false, false), "no password account");
        assert!(l.errors.is_empty() && l.issues.is_empty());
    }

    // From testRestoreWithUnreadableKeychainSurfacesError.
    #[test]
    fn unreadable_secret_store_surfaces_error_and_requires_password() {
        let engine = FakeEngine::new();
        engine.seed_saved(vec![row(1, "a")]);
        let secrets = InMemorySecretStore::new();
        secrets.set_failing_op("read", "denied");
        let l = run(&engine, &secrets, &InMemoryPreferences::new());
        assert!(l.accounts[0].password_required);
        assert_eq!(l.errors.len(), 1);
        assert!(l.errors[0].detail.contains("denied"));
    }

    // From testUnreadableDatabaseListIsReportedNotSilent.
    #[test]
    fn unreadable_database_list_is_reported_not_silent() {
        let engine = FakeEngine::new();
        engine.fail_op("savedAccounts", Some(EngineError::from_status(8, "disk I/O error")));
        let l = run(&engine, &InMemorySecretStore::new(), &InMemoryPreferences::new());
        assert!(l.accounts.is_empty());
        assert_eq!(l.issues[0].kind, AccountStorageIssueKind::LoadFailed);
        assert!(l.issues[0].detail.contains("disk I/O error"));
    }

    // From testWithoutDatabaseTheListIsSessionOnly + the unavailable-database case.
    #[test]
    fn without_database_the_list_is_session_only() {
        let engine = FakeEngine::new();
        engine.set_persistence(PersistenceStatus::Disabled);
        let l = run(&engine, &InMemorySecretStore::new(), &InMemoryPreferences::new());
        assert_eq!((l.mode, l.issues.len(), l.accounts.len()), (Some(AccountStorageMode::SessionOnly), 0, 0));
        engine.set_persistence(PersistenceStatus::Unavailable { path: "/x/dringg.sqlite".into(), reason: "file is not a database".into() });
        let l = run(&engine, &InMemorySecretStore::new(), &InMemoryPreferences::new());
        assert_eq!(l.mode, Some(AccountStorageMode::SessionOnly));
        assert_eq!(l.issues[0].kind, AccountStorageIssueKind::DatabaseUnavailable);
        assert_eq!(l.issues[0].path.as_deref(), Some("/x/dringg.sqlite"));
        assert!(l.issues[0].detail.contains("file is not a database"));
    }

    #[test]
    fn rows_without_uuid_are_skipped_and_debug_hides_the_password() {
        let engine = FakeEngine::new();
        engine.seed_saved(vec![SavedAccount::new("nouuid", "pbx"), row(1, "a")]);
        let secrets = InMemorySecretStore::new();
        secrets.set_password("hunter2", Uuid(1)).unwrap();
        let l = run(&engine, &secrets, &InMemoryPreferences::new());
        assert_eq!(l.accounts.len(), 1);
        assert!(!format!("{l:?}").contains("hunter2"));
    }

    #[test]
    fn password_hints_round_trip_per_identity() {
        let prefs = InMemoryPreferences::new();
        let prod = AppIdentity::production();
        let dev = AppIdentity::new(Some("org.dringg.phone.desktop.dev"));
        PasswordHints { prefs: &prefs, identity: &prod }.set(Uuid(1), true);
        assert!(PasswordHints { prefs: &prefs, identity: &prod }.get(Uuid(1)));
        assert!(!PasswordHints { prefs: &prefs, identity: &dev }.get(Uuid(1)));
        PasswordHints { prefs: &prefs, identity: &prod }.set(Uuid(1), false);
        assert!(prefs.is_empty());
    }
}
