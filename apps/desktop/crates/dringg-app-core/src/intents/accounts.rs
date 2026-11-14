use super::store::{lock, Store};
use super::IntentResult;
use crate::domain::*;
use crate::state::{AccountProfile, AccountSummary};
use crate::storage::{load_accounts, AccountStorageMode, PasswordHints};

fn secret_error(action: &str, e: &crate::platform::SecretStoreError) -> PresentableError {
    PresentableError::new(format!("{action} failed"), e.to_string())
}

impl Store {
    fn hints(&self) -> PasswordHints<'_> {
        PasswordHints { prefs: self.cfg.prefs.as_ref(), identity: &self.cfg.identity }
    }

    /// Hands an account to the engine. `password` is forwarded to the engine only; it is not stored anywhere in the store.
    pub fn add_account(&self, config: &AccountConfiguration, password: Option<&str>) -> IntentResult<AccountId> {
        let id = self.perform("Add account", |e| e.add_account(config, password))?;
        self.update(|s| s.account_added(id, AccountSummary::from_config(config)));
        Ok(id)
    }

    pub fn remove_account(&self, id: AccountId) -> IntentResult {
        self.perform("Remove account", |e| e.remove_account(id))?;
        self.update(|s| s.account_removed(id));
        Ok(())
    }

    pub fn set_registered(&self, registered: bool, id: AccountId) -> IntentResult {
        self.perform(if registered { "Register" } else { "Unregister" }, |e| e.set_registered(id, registered))
    }

    /// Writes one account's settings to the core database (no-op without a database). Never writes a password.
    fn persist_save(&self, s: &StoredAccount) -> Option<PresentableError> {
        if lock(&self.meta).account_storage_mode != AccountStorageMode::Core {
            return None;
        }
        let saved = s.saved();
        match self.perform_result("Save account", |e| e.save_account(&saved)) {
            Ok(_) => None,
            Err(e) => Some(PresentableError::new("Save account failed", format!("The account could not be written to the database: {}", e.detail))),
        }
    }

    fn persist_delete(&self, id: Uuid) -> Option<PresentableError> {
        if lock(&self.meta).account_storage_mode != AccountStorageMode::Core {
            return None;
        }
        match self.perform_result("Delete account", |e| e.delete_saved_account(id)) {
            Ok(()) => None,
            Err(e) if e.code == Some(ErrorKind::NotFound) => None,
            Err(e) => Some(PresentableError::new("Delete account failed", format!("The account could not be removed from the database: {}", e.detail))),
        }
    }

    /// Reads the saved accounts from the core database, fetches each password from the secret store and hands the account
    /// to the engine. A missing/unreadable password leaves the account visible as "password required"; nothing fails
    /// silently.
    pub(super) fn restore_accounts(&self) {
        let load = load_accounts(self.cfg.engine.as_ref(), self.cfg.secrets.as_ref(), &self.hints());
        {
            let mut m = lock(&self.meta);
            m.account_storage_mode = load.mode.unwrap_or(AccountStorageMode::SessionOnly);
            m.storage_issues = load.issues.clone();
        }
        if let Some(e) = load.errors.last() {
            self.update(|s| s.last_error = Some(e.clone()));
        }
        for a in load.accounts {
            if a.password_required {
                self.update(|s| {
                    let mut p = AccountProfile::new(a.settings.clone());
                    p.password_required = true;
                    s.profile_upserted(p);
                });
                continue;
            }
            let cfg = a.settings.configuration();
            match self.perform_result("Add account", |e| e.add_account(&cfg, a.password.as_deref())) {
                Ok(id) => self.update(|s| {
                    s.account_added(id, AccountSummary::from_config(&cfg));
                    s.profile_upserted(AccountProfile::with_engine(a.settings.clone(), id));
                }),
                Err(e) => self.update(|s| {
                    let mut p = AccountProfile::new(a.settings.clone());
                    p.engine_error = Some(e.detail.clone());
                    s.profile_upserted(p);
                }),
            }
        }
    }

    /// Re-adds the previous version of an edited account after a failure.
    fn restore_old(&self, existing: &Option<AccountProfile>, old_password: &Option<String>) {
        let Some(ex) = existing else { return };
        let cfg = ex.settings.configuration();
        match self.perform_result("Add account", |e| e.add_account(&cfg, old_password.as_deref())) {
            Ok(nid) => self.update(|s| {
                s.account_added(nid, AccountSummary::from_config(&cfg));
                s.profile_upserted(AccountProfile::with_engine(ex.settings.clone(), nid));
            }),
            Err(_) => self.update(|s| {
                let mut p = AccountProfile::new(ex.settings.clone());
                p.engine_error = Some("Could not be restored after a failed edit.".into());
                s.profile_upserted(p);
            }),
        }
    }

    /// Adds a new account or replaces an existing one (same `settings.id`). A non-empty `password` sets a new one; `None`
    /// or empty keeps the saved password (edit). Returns the error to show inline, `None` on success. The engine has no
    /// "update account", so an edit removes and re-adds the engine account.
    pub fn save_account(&self, settings: &StoredAccount, password: Option<&str>) -> Option<PresentableError> {
        if self.state().engine != crate::state::EngineStatus::Running {
            return Some(PresentableError::new("Save account failed", "The phone engine is not running."));
        }
        let state = self.state();
        let existing: Option<AccountProfile> = state.profiles.iter().find(|p| p.id() == settings.id).cloned();
        let id = settings.id;
        let mut s = settings.clone();
        s.sort_order = match &existing {
            Some(e) => e.settings.sort_order,
            None => state.profiles.iter().map(|p| p.settings.sort_order).max().map(|m| m + 1).unwrap_or(0),
        };
        let mut pw: Option<String> = password.filter(|p| !p.is_empty()).map(str::to_string);
        let new_password = pw.is_some();
        if pw.is_none() && existing.as_ref().map(|e| e.settings.has_password).unwrap_or(false) {
            match self.cfg.secrets.password(id) {
                Ok(Some(p)) => pw = Some(p),
                Ok(None) => return Some(PresentableError::new("Save account failed", "The saved password is missing. Enter the password again.")),
                Err(e) => return Some(secret_error("Read saved password", &e)),
            }
        }
        s.has_password = pw.is_some();

        // Remove the old engine account first (keeps user@domain unique in the engine).
        let mut old_password: Option<String> = None;
        if let Some(old) = existing.as_ref().and_then(|e| e.engine_id) {
            if existing.as_ref().map(|e| e.settings.has_password).unwrap_or(false) {
                old_password = if new_password { self.cfg.secrets.password(id).ok().flatten() } else { pw.clone() };
            }
            if let Err(e) = self.perform_result("Update account", |e| e.remove_account(old)) {
                return Some(e);
            }
            self.update(|st| st.account_removed(old));
        }

        let cfg = s.configuration();
        let new_id = match self.perform_result("Add account", |e| e.add_account(&cfg, pw.as_deref())) {
            Ok(nid) => nid,
            Err(e) => {
                self.restore_old(&existing, &old_password);
                return Some(e);
            }
        };
        if new_password {
            if let Some(p) = &pw {
                if let Err(e) = self.cfg.secrets.set_password(p, id) {
                    let _ = self.perform_result("Update account", |en| en.remove_account(new_id));
                    self.update(|st| st.account_removed(new_id));
                    self.restore_old(&existing, &old_password);
                    return Some(secret_error("Save password", &e));
                }
            }
        }
        self.hints().set(id, s.has_password);
        self.update(|st| {
            st.account_added(new_id, AccountSummary::from_config(&cfg));
            st.profile_upserted(AccountProfile::with_engine(s.clone(), new_id));
        });
        self.persist_save(&s)
    }

    /// Enable = register, disable = unregister. Persists the flag.
    pub fn set_account_enabled(&self, enabled: bool, profile: Uuid) -> Option<PresentableError> {
        let state = self.state();
        let Some(p) = state.profiles.iter().find(|p| p.id() == profile) else {
            return Some(PresentableError::new("Account unavailable", "The account is not known to the phone engine."));
        };
        let Some(eid) = p.engine_id else {
            return Some(PresentableError::new("Account unavailable", "The account is not known to the phone engine."));
        };
        if let Err(e) = self.perform_result(if enabled { "Register" } else { "Unregister" }, |en| en.set_registered(eid, enabled)) {
            self.update(|s| s.last_error = Some(e.clone()));
            return Some(e);
        }
        let mut np = p.clone();
        np.settings.enabled = enabled;
        let settings = np.settings.clone();
        self.update(|s| s.profile_upserted(np));
        self.persist_save(&settings) // session-only (no write) when there is no database
    }

    /// Deletes the account, its engine account and its secret-store item. Aborts without changes if the secret cannot be
    /// deleted, so no orphaned password is left behind unnoticed.
    pub fn delete_account(&self, profile: Uuid) -> Option<PresentableError> {
        let state = self.state();
        let p = state.profiles.iter().find(|p| p.id() == profile)?.clone();
        if let Err(e) = self.cfg.secrets.delete_password(profile) {
            return Some(secret_error("Delete saved password", &e));
        }
        self.hints().set(profile, false);
        if let Some(eid) = p.engine_id {
            if let Err(e) = self.perform_result("Remove account", |en| en.remove_account(eid)) {
                // The engine does not know it anymore: continue, the saved settings must still go.
                if e.code != Some(ErrorKind::NotFound) {
                    self.update(|s| s.last_error = Some(e.clone()));
                }
            }
            self.update(|s| s.account_removed(eid));
        }
        self.update(|s| s.profile_removed(profile));
        self.persist_delete(profile)
    }
}
