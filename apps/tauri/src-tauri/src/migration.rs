//! Explicit native macOS import. Preparation only reads the native store and builds a
//! private SQLite online-backup snapshot; installation requires a stopped engine.
//! Passwords remain in this worker's memory and the OS keychain, never in staged files.

use crate::{contacts_file::FileContactsRepository, dto, prefs_file};
use dringg_app_core::{
    contacts::{encode_storage, ContactsRepository as _},
    domain::Uuid,
    platform::AppIdentity,
};
use rusqlite::{
    backup::{Backup, StepResult},
    Connection, OpenFlags,
};
use serde::Serialize;
use std::{
    collections::{BTreeMap, BTreeSet},
    fs,
    io::{Read, Write},
    path::{Path, PathBuf},
    sync::atomic::{AtomicU64, Ordering},
    time::{Duration, Instant},
};
#[cfg(target_os = "macos")]
use tauri::Manager;

const APPLICATION_ID: i64 = 1_146_244_679;
const MAX_DB_BYTES: u64 = 1024 * 1024 * 1024;
const MAX_PREF_BYTES: usize = 1024 * 1024;
const CREDENTIAL_ERROR: &str = "Migration could not access the native credential store. Unlock the keychain and retry; no native data was changed.";
static SEQUENCE: AtomicU64 = AtomicU64::new(0);

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct MigrationSummary {
    pub accounts: usize,
    pub history: usize,
    pub contacts: usize,
    pub passwords: usize,
    pub missing_passwords: usize,
}

// Deliberately neither Debug nor Serialize: contains transient passwords.
pub struct PreparedMigration {
    stage: PathBuf,
    database: PathBuf,
    contacts: PathBuf,
    preferences: PathBuf,
    original_preferences: Option<Vec<u8>>,
    service: String,
    secrets: Vec<(Uuid, Option<String>)>,
    summary: MigrationSummary,
    // Keep recovery copies if rollback itself encounters an IO failure.
    keep_stage: bool,
}
impl PreparedMigration {
    pub fn summary(&self) -> &MigrationSummary {
        &self.summary
    }
}
impl Drop for PreparedMigration {
    fn drop(&mut self) {
        if !self.keep_stage {
            let _ = fs::remove_dir_all(&self.stage);
        }
    }
}

/// Must run on the serial intent worker, before stopping the current engine.
pub fn prepare(app: &tauri::AppHandle) -> Result<PreparedMigration, String> {
    #[cfg(target_os = "macos")]
    {
        let source = app
            .path()
            .home_dir()
            .map_err(|_| "Home folder is unavailable")?
            .join("Library/Application Support/DringgPhone");
        let base = app
            .path()
            .app_data_dir()
            .map_err(|_| "Application data folder is unavailable")?;
        let identity = AppIdentity::new(Some(&app.config().identifier));
        if identity.credential_service() == "org.dringg.phone.sip" {
            return Err("Migration requires the separate Tauri application identity".into());
        }
        let json = crate::macos::migration_preferences()?.unwrap_or_else(|| "{}".into());
        if json.len() > MAX_PREF_BYTES {
            return Err("Native preferences exceed the migration limit".into());
        }
        let native =
            serde_json::from_str(&json).map_err(|_| "Native preferences could not be decoded")?;
        prepare_paths(
            &source,
            &base,
            &identity,
            &native,
            &NativeCredentials {
                service: identity.credential_service(),
            },
        )
    }
    #[cfg(not(target_os = "macos"))]
    {
        let _ = app;
        Err("Native macOS data migration is available on macOS only".into())
    }
}

trait Credentials {
    fn source(&self, id: Uuid) -> Result<Option<String>, String>;
    fn target(&self, id: Uuid) -> Result<Option<String>, String>;
    fn write(&self, id: Uuid, password: &str) -> Result<(), String>;
    fn delete(&self, id: Uuid) -> Result<(), String>;
}
struct NativeCredentials {
    service: String,
}
impl Credentials for NativeCredentials {
    fn source(&self, id: Uuid) -> Result<Option<String>, String> {
        // Foundation UUID.uuidString is uppercase; Rust's Display is lowercase.
        read_credential("org.dringg.phone.sip", &source_account_key(id))
    }
    fn target(&self, id: Uuid) -> Result<Option<String>, String> {
        read_credential(&self.service, &id.to_string())
    }
    fn write(&self, id: Uuid, password: &str) -> Result<(), String> {
        keyring::Entry::new(&self.service, &id.to_string())
            .and_then(|entry| entry.set_password(password))
            .map_err(|_| CREDENTIAL_ERROR.into())
    }
    fn delete(&self, id: Uuid) -> Result<(), String> {
        match keyring::Entry::new(&self.service, &id.to_string())
            .and_then(|entry| entry.delete_credential())
        {
            Ok(()) | Err(keyring::Error::NoEntry) => Ok(()),
            Err(_) => Err(CREDENTIAL_ERROR.into()),
        }
    }
}
fn source_account_key(id: Uuid) -> String {
    id.to_string().to_ascii_uppercase()
}
fn read_credential(service: &str, account: &str) -> Result<Option<String>, String> {
    match keyring::Entry::new(service, account).and_then(|entry| entry.get_password()) {
        Ok(password) => Ok(Some(password)),
        Err(keyring::Error::NoEntry) => Ok(None),
        Err(_) => Err(CREDENTIAL_ERROR.into()),
    }
}

fn io_error(_: std::io::Error) -> String {
    "Migration could not read or install its files. Check application data folder access; the native files were left intact.".into()
}
fn db_error(_: rusqlite::Error) -> String {
    "Migration could not read a valid DringgPhone database. The native database was left intact."
        .into()
}
fn regular_file(path: &Path) -> Result<bool, String> {
    match fs::symlink_metadata(path) {
        Ok(metadata) if metadata.file_type().is_file() => Ok(true),
        Ok(_) => Err("Migration refuses symbolic links and non-file data paths".into()),
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => Ok(false),
        Err(error) => Err(io_error(error)),
    }
}
fn private_directory(path: &Path) -> Result<(), String> {
    if let Ok(metadata) = fs::symlink_metadata(path) {
        if !metadata.is_dir() || metadata.file_type().is_symlink() {
            return Err("Migration refuses symbolic links and non-directory data folders".into());
        }
    }
    fs::create_dir_all(path).map_err(io_error)?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        fs::set_permissions(path, fs::Permissions::from_mode(0o700)).map_err(io_error)?;
    }
    Ok(())
}
fn private_write(path: &Path, bytes: &[u8]) -> Result<(), String> {
    let mut options = fs::OpenOptions::new();
    options.write(true).create_new(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.mode(0o600);
    }
    let mut file = options.open(path).map_err(io_error)?;
    file.write_all(bytes).map_err(io_error)?;
    file.sync_all().map_err(io_error)
}
fn bounded_preferences(path: &Path) -> Result<Option<Vec<u8>>, String> {
    if !regular_file(path)? {
        return Ok(None);
    }
    let mut bytes = Vec::new();
    fs::File::open(path)
        .map_err(io_error)?
        .take(MAX_PREF_BYTES as u64 + 1)
        .read_to_end(&mut bytes)
        .map_err(io_error)?;
    if bytes.len() > MAX_PREF_BYTES {
        return Err("Preferences exceed the migration limit".into());
    }
    Ok(Some(bytes))
}
fn open_readonly(path: &Path) -> Result<Connection, String> {
    if !regular_file(path)? {
        return Err("The native DringgPhone database was not found. Open the native app to upgrade any legacy accounts store, then retry.".into());
    }
    if fs::metadata(path).map_err(io_error)?.len() > MAX_DB_BYTES {
        return Err("Database exceeds the migration limit".into());
    }
    let connection = Connection::open_with_flags(
        path,
        OpenFlags::SQLITE_OPEN_READ_ONLY | OpenFlags::SQLITE_OPEN_NO_MUTEX,
    )
    .map_err(db_error)?;
    connection
        .busy_timeout(Duration::from_secs(2))
        .map_err(db_error)?;
    connection
        .execute_batch("PRAGMA query_only=ON; PRAGMA trusted_schema=OFF;")
        .map_err(db_error)?;
    Ok(connection)
}
fn inventory(connection: &Connection) -> Result<(Vec<Uuid>, usize), String> {
    let app: i64 = connection
        .query_row("PRAGMA application_id", [], |row| row.get(0))
        .map_err(db_error)?;
    let version: i64 = connection
        .query_row("PRAGMA user_version", [], |row| row.get(0))
        .map_err(db_error)?;
    if app != APPLICATION_ID || version != 1 {
        return Err("Migration requires a DringgPhone schema version 1 database; foreign or newer databases are refused".into());
    }
    let check: String = connection
        .query_row("PRAGMA quick_check", [], |row| row.get(0))
        .map_err(db_error)?;
    if check != "ok" {
        return Err("Database integrity validation failed; no data was replaced".into());
    }
    let unexpected: i64 = connection.query_row("SELECT count(*) FROM sqlite_schema WHERE (type IN ('table','view','trigger')) AND name NOT IN ('accounts','call_history','sqlite_sequence')", [], |row| row.get(0)).map_err(db_error)?;
    if unexpected != 0 {
        return Err("Database contains an unsupported schema".into());
    }
    // Resolving these columns also rejects a stamped but incompatible database.
    connection.prepare("SELECT uuid,display_name,username,domain,auth_username,outbound_proxy,transport,srtp,srtp_allow_insecure_signaling,reg_expiry_sec,enabled,sort_order,created_at,updated_at FROM accounts LIMIT 0").map_err(db_error)?;
    connection.prepare("SELECT id,account_uuid,account_label,direction,remote_uri,remote_display,started_at,answered_at,ended_at,duration_ms,end_sip_status,end_reason,answered,missed,srtp,codec FROM call_history LIMIT 0").map_err(db_error)?;
    let count: i64 = connection
        .query_row("SELECT count(*) FROM accounts", [], |row| row.get(0))
        .map_err(db_error)?;
    let history: i64 = connection
        .query_row("SELECT count(*) FROM call_history", [], |row| row.get(0))
        .map_err(db_error)?;
    if !(0..=10_000).contains(&count) || !(0..=1_000_000).contains(&history) {
        return Err("Database record count exceeds the migration limit".into());
    }
    let mut ids = BTreeSet::new();
    let mut statement = connection
        .prepare("SELECT uuid FROM accounts")
        .map_err(db_error)?;
    for row in statement
        .query_map([], |row| row.get::<_, String>(0))
        .map_err(db_error)?
    {
        let text = row.map_err(db_error)?;
        let id = Uuid::parse(&text)
            .filter(|_| text.len() == 36)
            .ok_or("Database contains an invalid account UUID")?;
        if !ids.insert(id) {
            return Err("Database contains duplicate account identities".into());
        }
    }
    let mut statement = connection
        .prepare("SELECT DISTINCT account_uuid FROM call_history WHERE account_uuid IS NOT NULL")
        .map_err(db_error)?;
    for row in statement
        .query_map([], |row| row.get::<_, String>(0))
        .map_err(db_error)?
    {
        let text = row.map_err(db_error)?;
        if text.len() != 36 || Uuid::parse(&text).is_none() {
            return Err("History contains an invalid account UUID".into());
        }
    }
    Ok((ids.into_iter().collect(), history as usize))
}
fn empty_target(database: &Path, contacts: &Path) -> Result<(), String> {
    if regular_file(database)? {
        let (accounts, history) = inventory(&open_readonly(database)?)?;
        if !accounts.is_empty() || history != 0 {
            return Err("Migration requires an empty Tauri account and history store".into());
        }
    } else {
        for suffix in ["-wal", "-shm", "-journal"] {
            if regular_file(&database_sidecar(database, suffix))? {
                return Err("Tauri database recovery files exist without their database; migration refuses to replace them".into());
            }
        }
    }
    regular_file(contacts)?;
    let contacts = FileContactsRepository::new(contacts.to_path_buf())
        .load()
        .map_err(|_| "Target contacts could not be validated")?;
    if !contacts.is_empty() {
        return Err("Migration requires an empty Tauri contacts book".into());
    }
    Ok(())
}
fn online_snapshot(source: &Path, target_path: &Path) -> Result<(), String> {
    let source = open_readonly(source)?;
    // Hold one read snapshot throughout validation and backup, including committed WAL pages.
    source.execute_batch("BEGIN;").map_err(db_error)?;
    inventory(&source)?;
    let page_size: u32 = source
        .query_row("PRAGMA page_size", [], |row| row.get(0))
        .map_err(db_error)?;
    private_write(target_path, &[])?;
    let mut target = Connection::open(target_path).map_err(db_error)?;
    {
        let backup = Backup::new(&source, &mut target).map_err(db_error)?;
        let deadline = Instant::now() + Duration::from_secs(20);
        loop {
            if Instant::now() > deadline {
                return Err(
                    "Native database snapshot timed out; retry when the native app is idle".into(),
                );
            }
            match backup.step(256).map_err(db_error)? {
                StepResult::Done => break,
                StepResult::Busy | StepResult::Locked => {
                    std::thread::sleep(Duration::from_millis(10))
                }
                StepResult::More => {}
                _ => return Err("Native database snapshot could not be completed".into()),
            }
            if backup.progress().pagecount as u64 * u64::from(page_size) > MAX_DB_BYTES {
                return Err("Database snapshot exceeds the migration limit".into());
            }
        }
    }
    // Standalone destination: installing it must never depend on an uninstalled WAL file.
    target
        .execute_batch("PRAGMA journal_mode=DELETE;")
        .map_err(db_error)?;
    inventory(&target)?;
    drop(target);
    fs::File::open(target_path)
        .map_err(io_error)?
        .sync_all()
        .map_err(io_error)?;
    Ok(())
}

fn database_sidecar(database: &Path, suffix: &str) -> PathBuf {
    let mut path = database.as_os_str().to_os_string();
    path.push(suffix);
    PathBuf::from(path)
}

fn mapped_preferences(
    original: Option<&[u8]>,
    native: &serde_json::Value,
    identity: &AppIdentity,
) -> Result<BTreeMap<String, String>, String> {
    let mut map = match original {
        None => BTreeMap::new(),
        Some(bytes) => prefs_file::parse(
            std::str::from_utf8(bytes).map_err(|_| "Target preferences are not valid UTF-8")?,
        )
        .ok_or("Target preferences have an unsupported format")?,
    };
    let object = native
        .as_object()
        .ok_or("Native preferences must be an object")?;
    let mut preferences = map
        .get(&identity.pref_key("tauriPreferences"))
        .map(|value| {
            serde_json::from_str::<dto::Preferences>(value)
                .map_err(|_| "Target preferences could not be decoded")
        })
        .transpose()?
        .unwrap_or_default();
    if let Some(value) = object.get("appearance") {
        preferences.theme = value
            .as_str()
            .filter(|value| matches!(*value, "system" | "light" | "dark"))
            .ok_or("Native appearance preference is invalid")?
            .into();
    }
    for (key, target) in [
        ("showMenuBarItem", &mut preferences.show_tray_icon),
        (
            "keepRunningInMenuBar",
            &mut preferences.keep_running_in_tray,
        ),
    ] {
        if let Some(value) = object.get(key) {
            *target = value
                .as_bool()
                .ok_or("Native menu bar preference is invalid")?;
        }
    }
    map.insert(
        identity.pref_key("tauriPreferences"),
        serde_json::to_string(&preferences).map_err(|_| "Preferences could not be encoded")?,
    );
    if let Some(audio) = object.get("audioDevices") {
        let audio = audio
            .as_object()
            .ok_or("Native audio preference is invalid")?;
        for (key, target) in [("input", "audioInput"), ("output", "audioOutput")] {
            let Some(device) = audio.get(key).filter(|value| !value.is_null()) else {
                map.remove(&identity.pref_key(target));
                continue;
            };
            let name = device
                .get("name")
                .and_then(|value| value.as_str())
                .ok_or("Native audio device is invalid")?;
            let driver = device
                .get("driver")
                .and_then(|value| value.as_str())
                .ok_or("Native audio driver is invalid")?;
            if name.is_empty()
                || name.len() > 4096
                || driver.len() > 4096
                || name.chars().any(char::is_control)
                || driver.chars().any(char::is_control)
            {
                return Err("Native audio device is invalid".into());
            }
            map.insert(identity.pref_key(target), format!("{driver}\u{1f}{name}"));
        }
    }
    Ok(map)
}

fn prepare_paths(
    source: &Path,
    base: &Path,
    identity: &AppIdentity,
    native: &serde_json::Value,
    credentials: &dyn Credentials,
) -> Result<PreparedMigration, String> {
    let resolved_source = source.canonicalize().map_err(io_error)?;
    let resolved_base = resolved_path(base).map_err(io_error)?;
    if resolved_source == resolved_base
        || resolved_base.starts_with(&resolved_source)
        || resolved_source.starts_with(&resolved_base)
    {
        return Err("Native and Tauri data folders must be separate".into());
    }
    let database = identity.database_path(base);
    let contacts = base.join("contacts.csv");
    let preferences = base.join(prefs_file::FILE_NAME);
    empty_target(&database, &contacts)?;
    regular_file(&contacts)?;
    let original_preferences = bounded_preferences(&preferences)?;
    let mut map = mapped_preferences(original_preferences.as_deref(), native, identity)?;
    private_directory(base)?;
    let stage = loop {
        let stage = base.join(format!(
            ".native-migration-{}-{}",
            std::process::id(),
            SEQUENCE.fetch_add(1, Ordering::Relaxed)
        ));
        match fs::create_dir(&stage) {
            Ok(()) => break stage,
            Err(error) if error.kind() == std::io::ErrorKind::AlreadyExists => continue,
            Err(error) => return Err(io_error(error)),
        }
    };
    // Construct the cleanup guard before any subsequent fallible work.
    let mut prepared = PreparedMigration {
        stage,
        database,
        contacts,
        preferences,
        original_preferences,
        service: identity.credential_service(),
        secrets: Vec::new(),
        keep_stage: false,
        summary: MigrationSummary {
            accounts: 0,
            history: 0,
            contacts: 0,
            passwords: 0,
            missing_passwords: 0,
        },
    };
    private_directory(&prepared.stage)?;
    online_snapshot(
        &source.join("dringg.sqlite"),
        &prepared.stage.join("database"),
    )?;
    let (ids, history) = inventory(&open_readonly(&prepared.stage.join("database"))?)?;
    prepared.summary.accounts = ids.len();
    prepared.summary.history = history;
    regular_file(&source.join("contacts.csv"))?;
    let contacts = FileContactsRepository::new(source.join("contacts.csv"))
        .load()
        .map_err(|_| "Native contacts could not be validated; no target data was replaced")?;
    prepared.summary.contacts = contacts.len();
    private_write(
        &prepared.stage.join("contacts"),
        encode_storage(&contacts).as_bytes(),
    )?;
    for id in ids {
        if credentials.target(id)?.is_some() {
            return Err("A Tauri credential already exists for a native account; migration refuses to overwrite it".into());
        }
        let password = credentials.source(id)?;
        if password.as_ref().is_some_and(|value| value.len() > 65_536) {
            return Err("A native credential exceeds the migration limit".into());
        }
        if password.is_some() {
            prepared.summary.passwords += 1;
        } else {
            prepared.summary.missing_passwords += 1;
        }
        // Missing passwords must prompt on the first launch of the imported accounts.
        // A false explicit native hint preserves a deliberate passwordless account.
        let explicit_passwordless = native
            .get("hasPassword")
            .and_then(|value| value.get(source_account_key(id)))
            .and_then(|value| value.as_bool())
            == Some(false);
        if password.is_some() || !explicit_passwordless {
            map.insert(
                identity.pref_key(&format!("hasPassword.{id}")),
                "true".into(),
            );
        } else {
            map.remove(&identity.pref_key(&format!("hasPassword.{id}")));
        }
        prepared.secrets.push((id, password));
    }
    private_write(
        &prepared.stage.join("preferences"),
        prefs_file::serialize(&map).as_bytes(),
    )?;
    Ok(prepared)
}

fn resolved_path(path: &Path) -> std::io::Result<PathBuf> {
    let mut ancestor = path.to_path_buf();
    let mut missing = Vec::new();
    loop {
        match ancestor.canonicalize() {
            Ok(mut resolved) => {
                for name in missing.iter().rev() {
                    resolved.push(name);
                }
                return Ok(resolved);
            }
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => {
                missing.push(
                    ancestor
                        .file_name()
                        .ok_or_else(|| std::io::Error::other("No path ancestor"))?
                        .to_os_string(),
                );
                if !ancestor.pop() {
                    return Err(error);
                }
            }
            Err(error) => return Err(error),
        }
    }
}

/// Call only after engine destruction and event-pump shutdown. Every replaced file
/// is first moved into the private staging folder, and restored on a failed install.
pub fn commit(prepared: PreparedMigration) -> Result<(), String> {
    let credentials = NativeCredentials {
        service: prepared.service.clone(),
    };
    commit_with(prepared, &credentials)
}

fn commit_with(
    mut prepared: PreparedMigration,
    credentials: &dyn Credentials,
) -> Result<(), String> {
    empty_target(&prepared.database, &prepared.contacts)?;
    if bounded_preferences(&prepared.preferences)? != prepared.original_preferences {
        return Err(
            "Tauri preferences changed while migration was prepared; retry migration".into(),
        );
    }
    for (id, _) in &prepared.secrets {
        if credentials.target(*id)?.is_some() {
            return Err(
                "A Tauri credential appeared while migration was prepared; nothing was replaced"
                    .into(),
            );
        }
    }
    let operations = [
        (prepared.stage.join("database"), prepared.database.clone()),
        (prepared.stage.join("contacts"), prepared.contacts.clone()),
        (
            prepared.stage.join("preferences"),
            prepared.preferences.clone(),
        ),
    ];
    private_directory(
        prepared
            .database
            .parent()
            .ok_or("Database folder is unavailable")?,
    )?;
    let mut backups = Vec::<(PathBuf, PathBuf)>::new();
    let mut installed = Vec::<PathBuf>::new();
    let mut written_secrets = Vec::<Uuid>::new();
    let install = (|| {
        // Include the old empty engine's SQLite sidecars. They must never be applied
        // to the newly installed snapshot on engine restart.
        let mut old_paths: Vec<PathBuf> = operations
            .iter()
            .map(|(_, target)| target.clone())
            .collect();
        for suffix in ["-wal", "-shm", "-journal"] {
            old_paths.push(database_sidecar(&prepared.database, suffix));
        }
        for (index, target) in old_paths.iter().enumerate() {
            if regular_file(target)? {
                let backup = prepared.stage.join(format!("previous-{index}"));
                fs::rename(target, &backup).map_err(io_error)?;
                backups.push((backup, target.clone()));
            }
        }
        for (source, target) in &operations {
            // hard_link is an atomic no-replace install on the same filesystem.
            // In contrast rename would silently replace a file created concurrently.
            fs::hard_link(source, target).map_err(io_error)?;
            installed.push(target.clone());
        }
        for (id, password) in &prepared.secrets {
            if let Some(password) = password {
                // Record before writing: a failing native write can still have taken effect.
                written_secrets.push(*id);
                credentials.write(*id, password)?;
            }
        }
        Ok(())
    })();
    if let Err(error) = install {
        let mut restored = true;
        for id in written_secrets.into_iter().rev() {
            restored &= credentials.delete(id).is_ok();
        }
        for path in installed.into_iter().rev() {
            restored &= fs::remove_file(path).is_ok();
        }
        for (backup, target) in backups.into_iter().rev() {
            // Keep backup intact if another actor occupied the target during rollback.
            if target.exists() {
                restored = false;
            } else {
                restored &= fs::rename(backup, target).is_ok();
            }
        }
        if !restored {
            prepared.keep_stage = true;
            return Err("Migration failed and automatic rollback could not finish. Private recovery copies were retained in the Tauri data folder; the native source is intact.".into());
        }
        return Err(error);
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg_app_core::contacts::Contact;
    use std::cell::{Cell, RefCell};

    struct TestDir(PathBuf);
    impl TestDir {
        fn new() -> Self {
            let path = std::env::temp_dir().join(format!(
                "dringg-migration-test-{}-{}",
                std::process::id(),
                SEQUENCE.fetch_add(1, Ordering::Relaxed)
            ));
            fs::create_dir(&path).unwrap();
            Self(path)
        }
        fn source(&self) -> PathBuf {
            self.0.join("native")
        }
        fn base(&self) -> PathBuf {
            self.0.join("tauri")
        }
        fn database(&self) -> PathBuf {
            AppIdentity::default().database_path(&self.base())
        }
        fn create_source(&self) -> Connection {
            fs::create_dir(self.source()).unwrap();
            database(&self.source().join("dringg.sqlite"))
        }
        fn prepare(
            &self,
            native: serde_json::Value,
            credentials: &dyn Credentials,
        ) -> Result<PreparedMigration, String> {
            prepare_paths(
                &self.source(),
                &self.base(),
                &AppIdentity::default(),
                &native,
                credentials,
            )
        }
    }
    impl Drop for TestDir {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }
    fn database(path: &Path) -> Connection {
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        let database = Connection::open(path).unwrap();
        // Exercise the actual core schema, rather than a migration-only approximation.
        let source = include_str!("../../../../core/src/storage/schema.cpp");
        let schema = source
            .split("R\"sql(")
            .nth(1)
            .unwrap()
            .split(")sql\"")
            .next()
            .unwrap();
        database.execute_batch(schema).unwrap();
        database.execute_batch("PRAGMA user_version=1;").unwrap();
        database
    }
    fn account(database: &Connection, id: Uuid) {
        database.execute("INSERT INTO accounts(uuid,username,domain,transport,srtp,created_at,updated_at) VALUES (?1,'alice','pbx.invalid',0,0,1,1)", [source_account_key(id)]).unwrap();
    }
    fn history(database: &Connection, id: Uuid) {
        database.execute("INSERT INTO call_history(id,account_uuid,direction,started_at,ended_at) VALUES (27,?1,0,1000,2000)", [source_account_key(id)]).unwrap();
    }
    #[derive(Default)]
    struct FakeCredentials {
        source: RefCell<BTreeMap<Uuid, String>>,
        target: RefCell<BTreeMap<Uuid, String>>,
        fail_read: Cell<bool>,
        fail_write: Cell<bool>,
    }
    impl Credentials for FakeCredentials {
        fn source(&self, id: Uuid) -> Result<Option<String>, String> {
            if self.fail_read.get() {
                return Err(CREDENTIAL_ERROR.into());
            }
            Ok(self.source.borrow().get(&id).cloned())
        }
        fn target(&self, id: Uuid) -> Result<Option<String>, String> {
            Ok(self.target.borrow().get(&id).cloned())
        }
        fn write(&self, id: Uuid, password: &str) -> Result<(), String> {
            // Simulate the OS changing a key even when its return status is failure.
            self.target.borrow_mut().insert(id, password.into());
            if self.fail_write.get() {
                Err(CREDENTIAL_ERROR.into())
            } else {
                Ok(())
            }
        }
        fn delete(&self, id: Uuid) -> Result<(), String> {
            self.target.borrow_mut().remove(&id);
            Ok(())
        }
    }
    fn native_preferences() -> serde_json::Value {
        serde_json::json!({"appearance":"dark", "showMenuBarItem":false, "keepRunningInMenuBar":false,
            "audioDevices":{"input":{"name":"USB microphone","driver":"CoreAudio"},"output":null}})
    }

    #[test]
    fn wal_snapshot_preserves_accounts_history_contacts_preferences_and_source() {
        let dir = TestDir::new();
        let source = dir.create_source();
        source
            .execute_batch("PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0;")
            .unwrap();
        let id = Uuid(0xAABBCCDD_1234_4567_89AB_123456ABCDEF);
        account(&source, id);
        history(&source, id);
        let contact = Contact {
            id: Uuid(9),
            name: "Alice".into(),
            address: "sip:alice@pbx.invalid".into(),
            email: String::new(),
            notes: "Preserve UUID".into(),
        };
        FileContactsRepository::new(dir.source().join("contacts.csv"))
            .save(&[contact])
            .unwrap();
        let db_before = fs::read(dir.source().join("dringg.sqlite")).unwrap();
        let wal_before = fs::read(dir.source().join("dringg.sqlite-wal")).unwrap();
        let contacts_before = fs::read(dir.source().join("contacts.csv")).unwrap();
        let credentials = FakeCredentials::default();
        credentials
            .source
            .borrow_mut()
            .insert(id, "TEST_SECRET_DO_NOT_SERIALIZE".into());
        let prepared = dir.prepare(native_preferences(), &credentials).unwrap();
        assert_eq!(
            (
                prepared.summary.accounts,
                prepared.summary.history,
                prepared.summary.contacts,
                prepared.summary.passwords
            ),
            (1, 1, 1, 1)
        );
        for entry in fs::read_dir(&prepared.stage).unwrap() {
            let bytes = fs::read(entry.unwrap().path()).unwrap();
            assert!(!bytes
                .windows(b"TEST_SECRET_DO_NOT_SERIALIZE".len())
                .any(|window| window == b"TEST_SECRET_DO_NOT_SERIALIZE"));
        }
        assert!(!dir.database().exists());
        commit_with(prepared, &credentials).unwrap();
        let target = open_readonly(&dir.database()).unwrap();
        assert_eq!(inventory(&target).unwrap(), (vec![id], 1));
        assert_eq!(
            target
                .query_row("SELECT id FROM call_history", [], |row| row
                    .get::<_, i64>(0))
                .unwrap(),
            27
        );
        let target_contacts = FileContactsRepository::new(dir.base().join("contacts.csv"))
            .load()
            .unwrap();
        assert_eq!(target_contacts[0].id, Uuid(9));
        let map =
            prefs_file::parse(&fs::read_to_string(dir.base().join("preferences.txt")).unwrap())
                .unwrap();
        let identity = AppIdentity::default();
        let preferences: dto::Preferences =
            serde_json::from_str(map.get(&identity.pref_key("tauriPreferences")).unwrap()).unwrap();
        assert_eq!(preferences.theme, "dark");
        assert!(!preferences.show_tray_icon && !preferences.keep_running_in_tray);
        assert_eq!(
            map[&identity.pref_key("audioInput")],
            "CoreAudio\u{1f}USB microphone"
        );
        assert_eq!(
            credentials.target.borrow().get(&id).unwrap(),
            "TEST_SECRET_DO_NOT_SERIALIZE"
        );
        assert_eq!(
            fs::read(dir.source().join("dringg.sqlite")).unwrap(),
            db_before
        );
        assert_eq!(
            fs::read(dir.source().join("dringg.sqlite-wal")).unwrap(),
            wal_before
        );
        assert_eq!(
            fs::read(dir.source().join("contacts.csv")).unwrap(),
            contacts_before
        );
        assert!(fs::read_dir(dir.base()).unwrap().all(|entry| !entry
            .unwrap()
            .file_name()
            .to_string_lossy()
            .starts_with(".native-migration")));
    }

    #[test]
    fn rejects_foreign_newer_and_corrupt_sources_without_creating_target_data() {
        for sql in [
            "PRAGMA application_id=42",
            "PRAGMA user_version=2",
            "DROP TABLE accounts",
        ] {
            let dir = TestDir::new();
            let source = dir.create_source();
            source.execute_batch(sql).unwrap();
            assert!(dir
                .prepare(serde_json::json!({}), &FakeCredentials::default())
                .is_err());
            assert!(!dir.database().exists());
        }
    }

    #[test]
    fn refuses_nonempty_target_accounts_history_and_contacts() {
        for kind in 0..3 {
            let dir = TestDir::new();
            let _source = dir.create_source();
            let target = database(&dir.database());
            if kind == 0 {
                account(&target, Uuid(7));
            }
            if kind == 1 {
                history(&target, Uuid(7));
            }
            if kind == 2 {
                FileContactsRepository::new(dir.base().join("contacts.csv"))
                    .save(&[Contact {
                        id: Uuid(7),
                        name: "Keep me".into(),
                        address: "7".into(),
                        email: String::new(),
                        notes: String::new(),
                    }])
                    .unwrap();
            }
            let before = fs::read(dir.database()).unwrap();
            assert!(dir
                .prepare(serde_json::json!({}), &FakeCredentials::default())
                .is_err());
            assert_eq!(fs::read(dir.database()).unwrap(), before);
        }
    }

    #[test]
    fn credentials_use_uppercase_native_uuid_and_missing_password_prompts() {
        let dir = TestDir::new();
        let source = dir.create_source();
        let id = Uuid(0xABCDEFAB_1234_4567_89AB_ABCDEFABCDEF);
        account(&source, id);
        assert_eq!(
            source_account_key(id),
            "ABCDEFAB-1234-4567-89AB-ABCDEFABCDEF"
        );
        assert_eq!(id.to_string(), "abcdefab-1234-4567-89ab-abcdefabcdef");
        let prepared = dir
            .prepare(serde_json::json!({}), &FakeCredentials::default())
            .unwrap();
        assert_eq!(prepared.summary.missing_passwords, 1);
        let map =
            prefs_file::parse(&fs::read_to_string(prepared.stage.join("preferences")).unwrap())
                .unwrap();
        assert_eq!(
            map[&AppIdentity::default().pref_key(&format!("hasPassword.{id}"))],
            "true"
        );
        drop(prepared);
        let prepared = dir
            .prepare(
                serde_json::json!({"hasPassword":{source_account_key(id):false}}),
                &FakeCredentials::default(),
            )
            .unwrap();
        let map =
            prefs_file::parse(&fs::read_to_string(prepared.stage.join("preferences")).unwrap())
                .unwrap();
        assert!(!map.contains_key(&AppIdentity::default().pref_key(&format!("hasPassword.{id}"))));
    }

    #[test]
    fn credential_failure_cleans_stage_and_does_not_stop_at_a_partial_copy() {
        let dir = TestDir::new();
        let source = dir.create_source();
        account(&source, Uuid(1));
        let credentials = FakeCredentials::default();
        credentials.fail_read.set(true);
        assert!(dir.prepare(serde_json::json!({}), &credentials).is_err());
        assert!(!dir.database().exists());
        assert_eq!(fs::read_dir(dir.base()).unwrap().count(), 0);
    }

    #[test]
    fn failed_keychain_install_restores_empty_database_contacts_and_preferences() {
        let dir = TestDir::new();
        let source = dir.create_source();
        account(&source, Uuid(1));
        let target = database(&dir.database());
        drop(target);
        FileContactsRepository::new(dir.base().join("contacts.csv"))
            .save(&[])
            .unwrap();
        let original = b"# dringg-preferences 1\nkeep=this\n";
        fs::write(dir.base().join("preferences.txt"), original).unwrap();
        let database_before = fs::read(dir.database()).unwrap();
        let contacts_before = fs::read(dir.base().join("contacts.csv")).unwrap();
        let credentials = FakeCredentials::default();
        credentials
            .source
            .borrow_mut()
            .insert(Uuid(1), "Test password".into());
        let prepared = dir.prepare(native_preferences(), &credentials).unwrap();
        credentials.fail_write.set(true);
        assert!(commit_with(prepared, &credentials).is_err());
        assert!(credentials.target.borrow().is_empty());
        assert_eq!(fs::read(dir.database()).unwrap(), database_before);
        assert_eq!(
            fs::read(dir.base().join("contacts.csv")).unwrap(),
            contacts_before
        );
        assert_eq!(
            fs::read(dir.base().join("preferences.txt")).unwrap(),
            original
        );
    }

    #[test]
    fn target_changes_and_existing_credentials_are_never_overwritten() {
        let dir = TestDir::new();
        let source = dir.create_source();
        account(&source, Uuid(1));
        let credentials = FakeCredentials::default();
        credentials
            .target
            .borrow_mut()
            .insert(Uuid(1), "Existing target".into());
        assert!(dir.prepare(serde_json::json!({}), &credentials).is_err());
        credentials.target.borrow_mut().clear();
        let prepared = dir.prepare(serde_json::json!({}), &credentials).unwrap();
        let target = database(&dir.database());
        history(&target, Uuid(2));
        drop(target);
        assert!(commit_with(prepared, &credentials).is_err());
        assert_eq!(
            inventory(&open_readonly(&dir.database()).unwrap())
                .unwrap()
                .1,
            1
        );
        assert!(credentials.target.borrow().is_empty());
    }

    #[test]
    fn changed_preferences_and_new_target_credentials_abort_before_install() {
        for kind in 0..2 {
            let dir = TestDir::new();
            let source = dir.create_source();
            account(&source, Uuid(1));
            let credentials = FakeCredentials::default();
            let prepared = dir.prepare(serde_json::json!({}), &credentials).unwrap();
            if kind == 0 {
                fs::write(
                    dir.base().join("preferences.txt"),
                    b"# dringg-preferences 1\nnew=value\n",
                )
                .unwrap();
            } else {
                credentials
                    .target
                    .borrow_mut()
                    .insert(Uuid(1), "Added after preparation".into());
            }
            assert!(commit_with(prepared, &credentials).is_err());
            assert!(!dir.database().exists());
            assert!(!dir.base().join("contacts.csv").exists());
            if kind == 0 {
                assert_eq!(
                    fs::read_to_string(dir.base().join("preferences.txt")).unwrap(),
                    "# dringg-preferences 1\nnew=value\n"
                );
            } else {
                assert_eq!(
                    credentials.target.borrow()[&Uuid(1)],
                    "Added after preparation"
                );
            }
        }
    }

    #[test]
    fn malformed_contacts_and_orphaned_target_wal_are_preserved() {
        for kind in 0..2 {
            let dir = TestDir::new();
            let _source = dir.create_source();
            let path = if kind == 0 {
                dir.source().join("contacts.csv")
            } else {
                fs::create_dir_all(dir.database().parent().unwrap()).unwrap();
                database_sidecar(&dir.database(), "-wal")
            };
            fs::write(&path, b"Unrecognized data must survive").unwrap();
            assert!(dir
                .prepare(serde_json::json!({}), &FakeCredentials::default())
                .is_err());
            assert_eq!(fs::read(path).unwrap(), b"Unrecognized data must survive");
            assert!(!dir.database().exists());
        }
    }

    #[cfg(unix)]
    #[test]
    fn symlinked_target_cannot_resolve_to_native_store() {
        let dir = TestDir::new();
        let _source = dir.create_source();
        std::os::unix::fs::symlink(dir.source(), dir.base()).unwrap();
        assert!(dir
            .prepare(serde_json::json!({}), &FakeCredentials::default())
            .is_err());
        assert_eq!(
            inventory(&open_readonly(&dir.source().join("dringg.sqlite")).unwrap()).unwrap(),
            (vec![], 0)
        );
    }
}
