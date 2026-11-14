use crate::domain::Uuid;
use std::collections::HashMap;
use std::fmt;
use std::sync::Mutex;

/// A failure of the OS credential store. Never contains a secret.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SecretStoreError {
    pub operation: String,
    pub status: Option<i64>,
    pub message: String,
}

impl fmt::Display for SecretStoreError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "credential store {} failed: {}", self.operation, self.message)
    }
}

impl std::error::Error for SecretStoreError {}

/// Passwords by account UUID (Windows Credential Locker, libsecret, ...). The core has no "has password" field, so
/// this store is the only truth about whether a password exists.
pub trait SecretStore: Send + Sync {
    /// `Ok(None)` when no item exists.
    fn password(&self, account: Uuid) -> Result<Option<String>, SecretStoreError>;
    fn set_password(&self, password: &str, account: Uuid) -> Result<(), SecretStoreError>;
    /// Deleting a missing item is not an error.
    fn delete_password(&self, account: Uuid) -> Result<(), SecretStoreError>;
}

#[derive(Default)]
struct Mem {
    items: HashMap<Uuid, String>,
    failure: Option<SecretStoreError>,
    /// Failures only for one operation ("read", "write", "delete").
    failing_op: Option<(String, SecretStoreError)>,
}

/// In-memory fake with failure injection.
#[derive(Default)]
pub struct InMemorySecretStore {
    inner: Mutex<Mem>,
}

impl InMemorySecretStore {
    pub fn new() -> Self {
        Self::default()
    }
    fn g(&self) -> std::sync::MutexGuard<'_, Mem> {
        self.inner.lock().unwrap_or_else(|p| p.into_inner())
    }
    /// Every operation fails with `e` until cleared.
    pub fn set_failure(&self, e: Option<SecretStoreError>) {
        self.g().failure = e;
    }
    /// Only the given operation ("read", "write", "delete") fails.
    pub fn set_failing_op(&self, op: &str, message: &str) {
        let e = SecretStoreError { operation: op.to_string(), status: Some(-1), message: message.to_string() };
        self.g().failing_op = Some((op.to_string(), e));
    }
    pub fn clear_failing_op(&self) {
        self.g().failing_op = None;
    }
    pub fn contains(&self, account: Uuid) -> bool {
        self.g().items.contains_key(&account)
    }
    pub fn count(&self) -> usize {
        self.g().items.len()
    }
    fn check(g: &Mem, op: &str) -> Result<(), SecretStoreError> {
        if let Some(e) = &g.failure {
            return Err(e.clone());
        }
        match &g.failing_op {
            Some((o, e)) if o == op => Err(e.clone()),
            _ => Ok(()),
        }
    }
}

impl SecretStore for InMemorySecretStore {
    fn password(&self, account: Uuid) -> Result<Option<String>, SecretStoreError> {
        let g = self.g();
        Self::check(&g, "read")?;
        Ok(g.items.get(&account).cloned())
    }
    fn set_password(&self, password: &str, account: Uuid) -> Result<(), SecretStoreError> {
        let mut g = self.g();
        Self::check(&g, "write")?;
        g.items.insert(account, password.to_string());
        Ok(())
    }
    fn delete_password(&self, account: Uuid) -> Result<(), SecretStoreError> {
        let mut g = self.g();
        Self::check(&g, "delete")?;
        g.items.remove(&account);
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // From AccountTests.KeychainSecretStoreTests (against the in-memory fake).
    #[test]
    fn round_trip_and_errors_are_surfaced() {
        let s = InMemorySecretStore::new();
        let a = Uuid(1);
        assert_eq!(s.password(a), Ok(None));
        s.set_password("first", a).unwrap();
        s.set_password("second", a).unwrap();
        assert_eq!(s.password(a).unwrap().as_deref(), Some("second"));
        s.delete_password(a).unwrap();
        assert_eq!(s.password(a), Ok(None));
        s.delete_password(a).unwrap();
        s.set_failure(Some(SecretStoreError { operation: "read".into(), status: Some(-25293), message: "denied".into() }));
        assert!(s.password(a).is_err());
        assert!(!format!("{}", s.password(a).unwrap_err()).contains("second"));
    }
}
