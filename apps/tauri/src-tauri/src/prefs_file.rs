//! `Preferences` in a small versioned text file (std only): one `key=value` per line after a `# dringg-preferences 1`
//! header; `\`, newline, carriage return and `=` in keys/values are escaped. Every write replaces the file atomically
//! (temporary file in the same folder, flushed, then renamed) with mode 0600 on Unix. The file lives in the identity's
//! own config folder, so dev and production never share it. Unreadable or unknown-version files read as empty (and are
//! replaced on the next write); a write failure is reported once on stderr and the value stays in memory.

use dringg_app_core::platform::Preferences;
use std::collections::BTreeMap;
use std::io::Write;
use std::path::{Path, PathBuf};
use std::sync::Mutex;

pub const HEADER: &str = "# dringg-preferences 1";
pub const FILE_NAME: &str = "preferences.txt";

pub struct FilePreferences {
    path: PathBuf,
    map: Mutex<BTreeMap<String, String>>,
}

fn escape(s: &str) -> String {
    let mut o = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '\\' => o.push_str("\\\\"),
            '\n' => o.push_str("\\n"),
            '\r' => o.push_str("\\r"),
            '=' => o.push_str("\\e"),
            c => o.push(c),
        }
    }
    o
}

fn unescape(s: &str) -> String {
    let mut o = String::with_capacity(s.len());
    let mut it = s.chars();
    while let Some(c) = it.next() {
        if c != '\\' {
            o.push(c);
            continue;
        }
        match it.next() {
            Some('n') => o.push('\n'),
            Some('r') => o.push('\r'),
            Some('e') => o.push('='),
            Some('\\') => o.push('\\'),
            Some(other) => o.push(other),
            None => {}
        }
    }
    o
}

/// Parses the file text; `None` for a missing/unknown header (another format or version).
pub fn parse(text: &str) -> Option<BTreeMap<String, String>> {
    let mut lines = text.lines();
    if lines.next()? != HEADER {
        return None;
    }
    let mut m = BTreeMap::new();
    for l in lines {
        if l.is_empty() || l.starts_with('#') {
            continue;
        }
        if let Some((k, v)) = l.split_once('=') {
            m.insert(unescape(k), unescape(v));
        }
    }
    Some(m)
}

pub fn serialize(m: &BTreeMap<String, String>) -> String {
    let mut s = String::from(HEADER);
    s.push('\n');
    for (k, v) in m {
        s.push_str(&escape(k));
        s.push('=');
        s.push_str(&escape(v));
        s.push('\n');
    }
    s
}

impl FilePreferences {
    /// Loads `<dir>/preferences.txt` (the directory is created on the first write).
    pub fn open(dir: &Path) -> FilePreferences {
        let path = dir.join(FILE_NAME);
        let map = std::fs::read_to_string(&path)
            .ok()
            .and_then(|t| parse(&t))
            .unwrap_or_default();
        FilePreferences {
            path,
            map: Mutex::new(map),
        }
    }

    pub fn path(&self) -> &Path {
        &self.path
    }

    pub fn try_set_string(&self, key: &str, value: &str) -> std::io::Result<()> {
        let mut current = self
            .map
            .lock()
            .map_err(|_| std::io::Error::other("preferences unavailable"))?;
        let mut next = current.clone();
        next.insert(key.to_string(), value.to_string());
        write_atomically(&self.path, serialize(&next).as_bytes())?;
        *current = next;
        Ok(())
    }

    fn persist(&self, m: &BTreeMap<String, String>) {
        if let Err(e) = write_atomically(&self.path, serialize(m).as_bytes()) {
            eprintln!(
                "[dringg] preferences could not be saved to {}: {e}",
                self.path.display()
            );
        }
    }
}

/// Writes `bytes` to `path` via a temporary sibling + rename (atomic on the same file system). Mode 0600 on Unix.
pub fn write_atomically(path: &Path, bytes: &[u8]) -> std::io::Result<()> {
    let dir = path
        .parent()
        .ok_or_else(|| std::io::Error::other("no parent folder"))?;
    std::fs::create_dir_all(dir)?;
    let tmp = dir.join(format!(
        ".{}.tmp-{}",
        path.file_name().and_then(|n| n.to_str()).unwrap_or("prefs"),
        std::process::id()
    ));
    {
        let mut o = std::fs::OpenOptions::new();
        o.write(true).create(true).truncate(true);
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            o.mode(0o600);
        }
        let mut f = o.open(&tmp)?;
        f.write_all(bytes)?;
        f.sync_all()?;
    }
    std::fs::rename(&tmp, path)
}

impl Preferences for FilePreferences {
    fn get_string(&self, key: &str) -> Option<String> {
        self.map.lock().ok()?.get(key).cloned()
    }
    fn set_string(&self, key: &str, value: &str) {
        let Ok(mut m) = self.map.lock() else { return };
        if m.get(key).map(String::as_str) == Some(value) {
            return;
        }
        m.insert(key.to_string(), value.to_string());
        self.persist(&m);
    }
    fn remove(&self, key: &str) {
        let Ok(mut m) = self.map.lock() else { return };
        if m.remove(key).is_some() {
            self.persist(&m);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn tmp(name: &str) -> PathBuf {
        // Inside the git-ignored build output, never in a system folder.
        let d = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(format!(
            "../../../build/tauri/test-tmp/prefs-{name}-{}",
            std::process::id()
        ));
        let _ = std::fs::remove_dir_all(&d);
        d
    }

    #[test]
    fn hosted_reservation_write_failure_is_reported_without_in_memory_commit() {
        let dir = tmp("hosted-failure");
        std::fs::create_dir_all(&dir).unwrap();
        let blocker = dir.join("not-a-directory");
        std::fs::write(&blocker, b"occupied").unwrap();
        let p = FilePreferences::open(&blocker);
        assert!(p.try_set_string("hostedProfileIDs", "reserved").is_err());
        assert_eq!(p.get_string("hostedProfileIDs"), None);
        std::fs::remove_dir_all(dir).unwrap();
    }

    #[test]
    fn round_trips_escaped_values_and_survives_reopen() {
        let dir = tmp("rt");
        let p = FilePreferences::open(&dir);
        p.set_string("org.dringg.phone.desktop.dev.pref.appearance", "dark");
        p.set_string("weird=key", "a=b\\c\nd\re");
        p.set_bool("flag", true);
        let q = FilePreferences::open(&dir);
        assert_eq!(
            q.get_string("org.dringg.phone.desktop.dev.pref.appearance")
                .as_deref(),
            Some("dark")
        );
        assert_eq!(q.get_string("weird=key").as_deref(), Some("a=b\\c\nd\re"));
        assert_eq!(q.get_bool("flag"), Some(true));
        q.remove("flag");
        assert_eq!(FilePreferences::open(&dir).get_bool("flag"), None);
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let mode = std::fs::metadata(dir.join(FILE_NAME))
                .unwrap()
                .permissions()
                .mode()
                & 0o777;
            assert_eq!(mode, 0o600);
        }
        assert!(
            std::fs::read_dir(&dir).unwrap().all(|e| !e
                .unwrap()
                .file_name()
                .to_string_lossy()
                .contains(".tmp-")),
            "no temp file left"
        );
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn unknown_version_or_garbage_reads_as_empty() {
        assert_eq!(parse("# dringg-preferences 2\na=b\n"), None);
        assert_eq!(parse(""), None);
        let m = parse("# dringg-preferences 1\n\n# comment\nnoequals\nk=v\n").unwrap();
        assert_eq!(m.len(), 1);
        let dir = tmp("garbage");
        std::fs::create_dir_all(&dir).unwrap();
        std::fs::write(dir.join(FILE_NAME), b"\xff\xfe binary").unwrap();
        assert_eq!(FilePreferences::open(&dir).get_string("k"), None);
        std::fs::remove_dir_all(&dir).unwrap();
    }
}
