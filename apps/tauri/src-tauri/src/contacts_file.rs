//! Local contacts and user-requested CSV files. All operations run on the intent queue.
//! Failed reads never become an empty address book; writes replace a sibling temporary file.

use dringg_app_core::contacts::{
    decode_storage, encode_storage, Contact, ContactsError, ContactsRepository, MAX_IMPORT_BYTES,
    MAX_STORAGE_BYTES, STORAGE_HEADER,
};
use dringg_app_core::platform::AppIdentity;
use std::io::{Read, Write};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicU64, Ordering};

pub const FILE_NAME: &str = "contacts.csv";
static TEMP_SEQUENCE: AtomicU64 = AtomicU64::new(0);

pub struct FileContactsRepository {
    path: Option<PathBuf>,
}

impl FileContactsRepository {
    pub fn new(path: PathBuf) -> Self {
        Self { path: Some(path) }
    }

    /// No filesystem access until the model loads on the background queue.
    pub fn for_identity(identity: &AppIdentity, base: Option<PathBuf>) -> Self {
        Self {
            path: base.map(|p| identity.data_directory(&p).join(FILE_NAME)),
        }
    }

    pub fn path(&self) -> Result<&Path, ContactsError> {
        self.path.as_deref().ok_or_else(|| {
            ContactsError::Storage("The application data folder is unavailable.".into())
        })
    }
}

impl ContactsRepository for FileContactsRepository {
    fn load(&self) -> Result<Vec<Contact>, ContactsError> {
        let file = match std::fs::File::open(self.path()?) {
            Ok(file) => file,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Ok(Vec::new()),
            Err(e) => return Err(storage_error(e)),
        };
        decode_storage(&read_bounded(file, MAX_STORAGE_BYTES)?)
    }

    fn save(&self, contacts: &[Contact]) -> Result<(), ContactsError> {
        let text = encode_storage(contacts);
        if text.len() > MAX_STORAGE_BYTES {
            return Err(ContactsError::TooLarge);
        }
        write_atomic(self.path()?, text.as_bytes()).map_err(storage_error)
    }
}

fn storage_error(e: std::io::Error) -> ContactsError {
    ContactsError::Storage(e.to_string())
}

fn read_bounded(file: std::fs::File, limit: usize) -> Result<String, ContactsError> {
    // `take` also bounds files that grow after they have been opened.
    let mut bytes = Vec::new();
    file.take(limit as u64 + 1)
        .read_to_end(&mut bytes)
        .map_err(storage_error)?;
    if bytes.len() > limit {
        return Err(ContactsError::TooLarge);
    }
    String::from_utf8(bytes)
        .map_err(|_| ContactsError::Storage("The contacts file must use UTF-8 text.".into()))
}

pub fn read_csv(path: &Path) -> Result<String, ContactsError> {
    read_bounded(
        std::fs::File::open(path).map_err(storage_error)?,
        MAX_IMPORT_BYTES,
    )
}

pub fn write_csv(
    path: &Path,
    text: &str,
    protected_path: Option<&Path>,
) -> Result<(), ContactsError> {
    if let Some(protected) = protected_path {
        let target = resolved_path(path).map_err(storage_error)?;
        let protected = resolved_path(protected).map_err(storage_error)?;
        let same = if cfg!(windows) {
            target
                .to_string_lossy()
                .eq_ignore_ascii_case(&protected.to_string_lossy())
        } else {
            target == protected
        };
        if same {
            return Err(ContactsError::Storage(
                "Choose an export file outside the app's contacts data file.".into(),
            ));
        }
    }
    // An export selected over the app's own data file would discard the persistent UUIDs.
    // Inspecting the target also covers aliases/symlinks to the same file.
    match std::fs::File::open(path) {
        Ok(file) => {
            let mut prefix = Vec::new();
            file.take(STORAGE_HEADER.len() as u64)
                .read_to_end(&mut prefix)
                .map_err(storage_error)?;
            if prefix == STORAGE_HEADER.as_bytes() {
                return Err(ContactsError::Storage(
                    "Choose an export file outside the app's contacts data file.".into(),
                ));
            }
        }
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => {}
        Err(e) => return Err(storage_error(e)),
    }
    write_atomic(path, text.as_bytes()).map_err(storage_error)
}

/// Resolve existing ancestors too: the protected file/directory may not have been created yet.
fn resolved_path(path: &Path) -> std::io::Result<PathBuf> {
    let mut ancestor = if path.is_absolute() {
        path.to_path_buf()
    } else {
        std::env::current_dir()?.join(path)
    };
    let mut missing = Vec::new();
    loop {
        match ancestor.canonicalize() {
            Ok(mut resolved) => {
                for suffix in missing.iter().rev() {
                    resolved.push(suffix);
                }
                return Ok(resolved);
            }
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                let Some(name) = ancestor.file_name().map(|s| s.to_os_string()) else {
                    return Err(e);
                };
                missing.push(name);
                if !ancestor.pop() {
                    return Err(e);
                }
            }
            Err(e) => return Err(e),
        }
    }
}

fn write_atomic(path: &Path, bytes: &[u8]) -> std::io::Result<()> {
    let parent = path
        .parent()
        .filter(|p| !p.as_os_str().is_empty())
        .unwrap_or_else(|| Path::new("."));
    std::fs::create_dir_all(parent)?;
    let (temp, mut file) = loop {
        let sequence = TEMP_SEQUENCE.fetch_add(1, Ordering::Relaxed);
        let temp = parent.join(format!(
            ".dringg-contacts-{}-{sequence}.tmp",
            std::process::id()
        ));
        let mut options = std::fs::OpenOptions::new();
        options.write(true).create_new(true);
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            options.mode(0o600);
        }
        match options.open(&temp) {
            Ok(file) => break (temp, file),
            Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists => continue,
            Err(e) => return Err(e),
        }
    };
    let result = (|| {
        file.write_all(bytes)?;
        file.sync_all()?;
        drop(file);
        std::fs::rename(&temp, path)
    })();
    if result.is_err() {
        let _ = std::fs::remove_file(&temp);
    }
    result
}

#[cfg(test)]
mod tests {
    use super::*;
    use dringg_app_core::contacts::{ContactDraft, ContactsModel};
    use dringg_app_core::platform::SequentialIds;
    use std::sync::Arc;

    struct TestDir(PathBuf);
    impl TestDir {
        fn new() -> Self {
            let id = TEMP_SEQUENCE.fetch_add(1, Ordering::Relaxed);
            let path = std::env::temp_dir()
                .join(format!("dringg-contacts-test-{}-{id}", std::process::id()));
            std::fs::create_dir(&path).unwrap();
            Self(path)
        }
    }
    impl Drop for TestDir {
        fn drop(&mut self) {
            let _ = std::fs::remove_dir_all(&self.0);
        }
    }
    fn draft(name: &str) -> ContactDraft {
        ContactDraft {
            name: name.into(),
            address: "1001".into(),
            email: String::new(),
            notes: "Line one\nLine two".into(),
        }
    }

    #[test]
    fn create_edit_delete_survive_restart_with_stable_identity() {
        let dir = TestDir::new();
        let repo = Arc::new(FileContactsRepository::new(dir.0.join(FILE_NAME)));
        let ids = Arc::new(SequentialIds::default());
        let mut model = ContactsModel::new(repo.clone(), ids.clone());
        model.load().unwrap();
        let contact = model.create(draft("Alice")).unwrap();
        model.update(contact.id, draft("Alice Martin")).unwrap();
        let mut reopened = ContactsModel::new(repo.clone(), ids);
        reopened.load().unwrap();
        assert_eq!(reopened.contacts()[0].id, contact.id);
        assert_eq!(reopened.contacts()[0].name, "Alice Martin");
        reopened.delete(contact.id).unwrap();
        assert!(repo.load().unwrap().is_empty());
        assert_eq!(std::fs::read_dir(&dir.0).unwrap().count(), 1);
    }

    #[test]
    fn corrupt_data_is_not_silently_overwritten() {
        let dir = TestDir::new();
        let path = dir.0.join(FILE_NAME);
        std::fs::write(&path, "corrupted address book").unwrap();
        let mut model = ContactsModel::new(
            Arc::new(FileContactsRepository::new(path.clone())),
            Arc::new(SequentialIds::default()),
        );
        assert!(model.load().is_err());
        assert!(model.create(draft("Alice")).is_err());
        assert_eq!(
            std::fs::read_to_string(path).unwrap(),
            "corrupted address book"
        );
    }

    #[test]
    fn exports_replace_only_interchange_files_and_preserve_book() {
        let dir = TestDir::new();
        let path = dir.0.join(FILE_NAME);
        let repo = FileContactsRepository::new(path.clone());
        repo.save(&[]).unwrap();
        let original = std::fs::read(&path).unwrap();
        assert!(write_csv(&path, "name,address\r\nAlice,1001\r\n", None).is_err());
        assert_eq!(std::fs::read(&path).unwrap(), original);
        let export = dir.0.join("export.csv");
        write_csv(&export, "name,address\r\nAlice,1001\r\n", Some(&path)).unwrap();
        write_csv(&export, "name,address\r\nBob,1002\r\n", Some(&path)).unwrap();
        assert!(read_csv(&export).unwrap().contains("Bob"));
    }

    #[test]
    fn export_cannot_replace_even_a_missing_or_corrupt_private_book() {
        let dir = TestDir::new();
        let path = dir.0.join("not-created").join(FILE_NAME);
        assert!(write_csv(&path, "name,address\r\n", Some(&path)).is_err());
        assert!(!path.exists());
        std::fs::create_dir(path.parent().unwrap()).unwrap();
        std::fs::write(&path, "damaged").unwrap();
        assert!(write_csv(&path, "name,address\r\n", Some(&path)).is_err());
        assert_eq!(std::fs::read_to_string(path).unwrap(), "damaged");
    }

    #[test]
    fn bounded_reads_and_failed_replace_do_not_leave_temporary_files() {
        let dir = TestDir::new();
        let path = dir.0.join("large.csv");
        std::fs::write(&path, vec![b'x'; MAX_IMPORT_BYTES + 1]).unwrap();
        assert!(matches!(read_csv(&path), Err(ContactsError::TooLarge)));
        let target = dir.0.join("directory");
        std::fs::create_dir(&target).unwrap();
        assert!(write_atomic(&target, b"data").is_err());
        assert_eq!(std::fs::read_dir(&dir.0).unwrap().count(), 2);
    }

    #[test]
    fn missing_data_directory_reports_failure() {
        let repo = FileContactsRepository::for_identity(&AppIdentity::default(), None);
        assert!(repo.load().is_err());
        assert!(repo.save(&[]).is_err());
    }
}
