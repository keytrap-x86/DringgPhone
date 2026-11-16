//! Local address book: validation, transactional CRUD, search and lossless UTF-8 CSV interchange.
//! The platform supplies persistence; callers run model operations on the serial intent queue.

use crate::domain::Uuid;
use crate::platform::IdGenerator;
use crate::presentation::dial::sanitise_paste;
use std::collections::HashSet;
use std::fmt;
use std::sync::{Arc, Mutex};

pub const MAX_IMPORT_BYTES: usize = 5 * 1024 * 1024;
pub const MAX_STORAGE_BYTES: usize = 8 * 1024 * 1024;
pub const MAX_CONTACTS: usize = 10_000;
pub const STORAGE_HEADER: &str = "# dringg-contacts 1\n";

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Contact {
    pub id: Uuid,
    pub name: String,
    pub address: String,
    pub email: String,
    pub notes: String,
}

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ContactDraft {
    pub name: String,
    pub address: String,
    pub email: String,
    pub notes: String,
}

impl From<&Contact> for ContactDraft {
    fn from(contact: &Contact) -> Self {
        Self { name: contact.name.clone(), address: contact.address.clone(), email: contact.email.clone(), notes: contact.notes.clone() }
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum ContactsError {
    NotLoaded,
    InvalidName,
    InvalidAddress,
    InvalidEmail,
    InvalidNotes,
    DuplicateAddress,
    NotFound,
    TooManyContacts,
    TooLarge,
    Csv { row: usize, detail: String },
    Storage(String),
    InvalidStorage(String),
}

impl fmt::Display for ContactsError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::NotLoaded => f.write_str("Load contacts successfully before making changes."),
            Self::InvalidName => f.write_str("Enter a name of at most 256 UTF-8 bytes without control characters."),
            Self::InvalidAddress => f.write_str("Enter a phone number or SIP address of at most 1024 UTF-8 bytes without whitespace or control characters."),
            Self::InvalidEmail => f.write_str("Email must be at most 320 UTF-8 bytes without whitespace or control characters."),
            Self::InvalidNotes => f.write_str("Notes must be at most 4096 UTF-8 bytes without control characters other than line breaks or tabs."),
            Self::DuplicateAddress => f.write_str("A contact with this number or SIP address already exists."),
            Self::NotFound => f.write_str("This contact no longer exists."),
            Self::TooManyContacts => f.write_str("The address book can contain at most 10,000 contacts."),
            Self::TooLarge => f.write_str("Contact data exceeds the 5 MiB CSV size limit."),
            Self::Csv { row, detail } => write!(f, "CSV record {row}: {detail}"),
            Self::Storage(detail) => write!(f, "Could not access contacts: {detail}"),
            Self::InvalidStorage(detail) => write!(f, "The saved contacts file is invalid: {detail}"),
        }
    }
}

impl std::error::Error for ContactsError {}

/// A save must either persist the entire list or leave the previous data intact.
pub trait ContactsRepository: Send + Sync {
    fn load(&self) -> Result<Vec<Contact>, ContactsError>;
    fn save(&self, contacts: &[Contact]) -> Result<(), ContactsError>;
}

#[derive(Default)]
pub struct MemoryContactsRepository(Mutex<Vec<Contact>>);

impl ContactsRepository for MemoryContactsRepository {
    fn load(&self) -> Result<Vec<Contact>, ContactsError> {
        Ok(self.0.lock().unwrap_or_else(|p| p.into_inner()).clone())
    }
    fn save(&self, contacts: &[Contact]) -> Result<(), ContactsError> {
        *self.0.lock().unwrap_or_else(|p| p.into_inner()) = contacts.to_vec();
        Ok(())
    }
}

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct ImportSummary {
    pub imported: usize,
    pub skipped: usize,
}

pub struct ContactsModel {
    repository: Arc<dyn ContactsRepository>,
    ids: Arc<dyn IdGenerator>,
    contacts: Vec<Contact>,
    loaded: bool,
}

impl ContactsModel {
    pub fn new(repository: Arc<dyn ContactsRepository>, ids: Arc<dyn IdGenerator>) -> Self {
        Self { repository, ids, contacts: Vec::new(), loaded: false }
    }

    /// A failed reload keeps the previous snapshot visible but disables writes until a successful retry.
    pub fn load(&mut self) -> Result<(), ContactsError> {
        self.loaded = false;
        let contacts = self.repository.load()?;
        validate_book(&contacts)?;
        self.contacts = contacts;
        self.sort();
        self.loaded = true;
        Ok(())
    }

    pub fn loaded(&self) -> bool { self.loaded }
    pub fn contacts(&self) -> &[Contact] { &self.contacts }

    /// Case-insensitive substring search in every visible field, with telephone-format matching too.
    pub fn search(&self, query: &str) -> Vec<Contact> {
        let query = query.trim().to_lowercase();
        let number = sanitise_paste(&query);
        self.contacts.iter().filter(|c| {
            query.is_empty() || [&c.name, &c.address, &c.email, &c.notes].iter().any(|s| s.to_lowercase().contains(&query))
                || (!number.is_empty() && number != query && c.address.to_lowercase().contains(&number))
        }).cloned().collect()
    }

    pub fn create(&mut self, draft: ContactDraft) -> Result<Contact, ContactsError> {
        self.require_loaded()?;
        let draft = validate_draft(draft)?;
        self.ensure_unique(&draft.address, None)?;
        let contact = from_draft(self.fresh_id(&self.contacts)?, draft);
        let mut contacts = self.contacts.clone();
        contacts.push(contact.clone());
        self.commit(contacts)?;
        Ok(contact)
    }

    pub fn update(&mut self, id: Uuid, draft: ContactDraft) -> Result<Contact, ContactsError> {
        self.require_loaded()?;
        let index = self.contacts.iter().position(|c| c.id == id).ok_or(ContactsError::NotFound)?;
        let draft = validate_draft(draft)?;
        self.ensure_unique(&draft.address, Some(id))?;
        let contact = from_draft(id, draft);
        let mut contacts = self.contacts.clone();
        contacts[index] = contact.clone();
        self.commit(contacts)?;
        Ok(contact)
    }

    pub fn delete(&mut self, id: Uuid) -> Result<(), ContactsError> {
        self.require_loaded()?;
        let mut contacts = self.contacts.clone();
        let index = contacts.iter().position(|c| c.id == id).ok_or(ContactsError::NotFound)?;
        contacts.remove(index);
        self.commit(contacts)
    }

    /// Validates the entire file before changing anything. Existing destinations win; duplicates are counted.
    pub fn import_csv(&mut self, text: &str) -> Result<ImportSummary, ContactsError> {
        self.require_loaded()?;
        if text.len() > MAX_IMPORT_BYTES { return Err(ContactsError::TooLarge); }
        let drafts = parse_import(text)?;
        let mut contacts = self.contacts.clone();
        let mut addresses: HashSet<_> = contacts.iter().map(|c| address_key(&c.address)).collect();
        let mut summary = ImportSummary::default();
        for draft in drafts {
            if !addresses.insert(address_key(&draft.address)) {
                summary.skipped += 1;
                continue;
            }
            let id = self.fresh_id(&contacts)?;
            contacts.push(from_draft(id, draft));
            summary.imported += 1;
        }
        if summary.imported > 0 { self.commit(contacts)?; }
        Ok(summary)
    }

    pub fn export_csv(&self) -> Result<String, ContactsError> {
        self.require_loaded()?;
        Ok(csv_for_contacts(&self.contacts, false))
    }

    fn require_loaded(&self) -> Result<(), ContactsError> {
        if self.loaded { Ok(()) } else { Err(ContactsError::NotLoaded) }
    }

    fn ensure_unique(&self, address: &str, except: Option<Uuid>) -> Result<(), ContactsError> {
        let key = address_key(address);
        if self.contacts.iter().any(|c| Some(c.id) != except && address_key(&c.address) == key) {
            Err(ContactsError::DuplicateAddress)
        } else { Ok(()) }
    }

    fn fresh_id(&self, contacts: &[Contact]) -> Result<Uuid, ContactsError> {
        // Deterministic test generators may restart while their repository survives.
        for _ in 0..=MAX_CONTACTS {
            let id = self.ids.new_uuid();
            if !contacts.iter().any(|c| c.id == id) { return Ok(id); }
        }
        Err(ContactsError::Storage("Could not allocate a unique contact identity.".into()))
    }

    fn commit(&mut self, contacts: Vec<Contact>) -> Result<(), ContactsError> {
        validate_book(&contacts)?;
        self.repository.save(&contacts)?;
        self.contacts = contacts;
        self.sort();
        Ok(())
    }

    fn sort(&mut self) {
        self.contacts.sort_by_cached_key(|c| (c.name.to_lowercase(), c.address.clone(), c.id));
    }
}

fn from_draft(id: Uuid, draft: ContactDraft) -> Contact {
    Contact { id, name: draft.name, address: draft.address, email: draft.email, notes: draft.notes }
}

fn validate_draft(mut draft: ContactDraft) -> Result<ContactDraft, ContactsError> {
    draft.name = draft.name.trim().to_string();
    draft.address = draft.address.trim().to_string();
    draft.email = draft.email.trim().to_string();
    if draft.name.is_empty() || draft.name.len() > 256 || draft.name.chars().any(char::is_control) {
        return Err(ContactsError::InvalidName);
    }
    // Reject injected line breaks, rather than silently joining them into a different destination.
    if draft.address.is_empty() || draft.address.len() > 1024 || draft.address.chars().any(char::is_control) {
        return Err(ContactsError::InvalidAddress);
    }
    draft.address = sanitise_paste(&draft.address);
    if draft.address.chars().any(char::is_whitespace) || draft.address.chars().any(|c| matches!(c, '<' | '>' | '"')) {
        return Err(ContactsError::InvalidAddress);
    }
    if draft.email.len() > 320 || draft.email.chars().any(|c| c.is_control() || c.is_whitespace()) {
        return Err(ContactsError::InvalidEmail);
    }
    if draft.notes.len() > 4096 || draft.notes.chars().any(|c| c.is_control() && !matches!(c, '\n' | '\r' | '\t')) {
        return Err(ContactsError::InvalidNotes);
    }
    Ok(draft)
}

/// SIP user parts are case-sensitive; only the scheme and host are case-insensitive.
fn address_key(address: &str) -> String {
    let normalized = sanitise_paste(address);
    let (scheme, rest) = normalized.split_once(':').filter(|(s, _)| s.eq_ignore_ascii_case("sip") || s.eq_ignore_ascii_case("sips"))
        .map(|(s, r)| (s.to_ascii_lowercase(), r)).unwrap_or_else(|| (String::new(), normalized.as_str()));
    if let Some((user, host_and_params)) = rest.rsplit_once('@') {
        let host_end = host_and_params.find([';', '?']).unwrap_or(host_and_params.len());
        let prefix = if scheme.is_empty() { "sip" } else { &scheme };
        format!("{prefix}:{user}@{}{}", host_and_params[..host_end].to_ascii_lowercase(), &host_and_params[host_end..])
    } else if !scheme.is_empty() {
        format!("{scheme}:{rest}")
    } else {
        if normalized.get(..4).is_some_and(|s| s.eq_ignore_ascii_case("tel:")) {
            sanitise_paste(&normalized[4..])
        } else { normalized }
    }
}

fn validate_book(contacts: &[Contact]) -> Result<(), ContactsError> {
    if contacts.len() > MAX_CONTACTS { return Err(ContactsError::TooManyContacts); }
    let mut ids = HashSet::new();
    let mut addresses = HashSet::new();
    for contact in contacts {
        let valid = validate_draft(ContactDraft::from(contact))?;
        if valid != ContactDraft::from(contact) {
            return Err(ContactsError::InvalidStorage("Contact fields are not normalized.".into()));
        }
        if !ids.insert(contact.id) { return Err(ContactsError::InvalidStorage("Duplicate contact identity.".into())); }
        if !addresses.insert(address_key(&contact.address)) { return Err(ContactsError::DuplicateAddress); }
    }
    if csv_for_contacts(contacts, false).len() > MAX_IMPORT_BYTES { return Err(ContactsError::TooLarge); }
    Ok(())
}

/// Storage uses a version marker and identities; the interchange CSV intentionally contains no internal IDs.
pub fn encode_storage(contacts: &[Contact]) -> String {
    let mut result = STORAGE_HEADER.to_string();
    result.push_str(&csv_for_contacts(contacts, true));
    result
}

pub fn decode_storage(text: &str) -> Result<Vec<Contact>, ContactsError> {
    if text.len() > MAX_STORAGE_BYTES { return Err(ContactsError::TooLarge); }
    let csv = text.strip_prefix(STORAGE_HEADER).ok_or_else(|| ContactsError::InvalidStorage("Missing or unsupported version.".into()))?;
    let rows = parse_csv(csv, MAX_CONTACTS + 1)?;
    if rows.first().map(|r| r.iter().map(String::as_str).collect::<Vec<_>>()) != Some(vec!["id", "name", "address", "email", "notes"]) {
        return Err(ContactsError::InvalidStorage("Unexpected columns.".into()));
    }
    let mut contacts = Vec::new();
    for row in rows.into_iter().skip(1) {
        if row.len() != 5 { return Err(ContactsError::InvalidStorage("Unexpected field count.".into())); }
        let id = Uuid::parse(&row[0]).ok_or_else(|| ContactsError::InvalidStorage("Invalid contact identity.".into()))?;
        contacts.push(Contact { id, name: row[1].clone(), address: row[2].clone(), email: row[3].clone(), notes: row[4].clone() });
    }
    validate_book(&contacts)?;
    Ok(contacts)
}

fn csv_for_contacts(contacts: &[Contact], include_ids: bool) -> String {
    let mut csv = if include_ids { "id,name,address,email,notes\r\n" } else { "name,address,email,notes\r\n" }.to_string();
    for c in contacts {
        if include_ids { csv.push_str(&c.id.to_string()); csv.push(','); }
        let fields = [&c.name, &c.address, &c.email, &c.notes];
        for (index, field) in fields.into_iter().enumerate() {
            if index > 0 { csv.push(','); }
            csv.push('"');
            for ch in field.chars() {
                if ch == '"' { csv.push('"'); }
                csv.push(ch);
            }
            csv.push('"');
        }
        csv.push_str("\r\n");
    }
    csv
}

fn csv_error(row: usize, detail: impl Into<String>) -> ContactsError { ContactsError::Csv { row, detail: detail.into() } }

fn parse_import(text: &str) -> Result<Vec<ContactDraft>, ContactsError> {
    let rows = parse_csv(text.strip_prefix('\u{feff}').unwrap_or(text), MAX_CONTACTS + 1)?;
    let header = rows.first().ok_or_else(|| csv_error(1, "The file is empty; a header with name and address columns is required."))?;
    let columns: Vec<_> = header.iter().map(|h| match h.trim().to_ascii_lowercase().as_str() {
        "phone" | "number" | "phone number" | "sip" | "sip address" => "address".to_string(),
        s => s.to_string(),
    }).collect();
    let mut seen = HashSet::new();
    if columns.iter().any(|c| c.is_empty() || !seen.insert(c)) { return Err(csv_error(1, "Column names must be nonempty and unique.")); }
    let name = columns.iter().position(|c| c == "name").ok_or_else(|| csv_error(1, "Missing name column."))?;
    let address = columns.iter().position(|c| c == "address").ok_or_else(|| csv_error(1, "Missing address (or phone/number) column."))?;
    let email = columns.iter().position(|c| c == "email");
    let notes = columns.iter().position(|c| c == "notes");
    let mut drafts = Vec::new();
    for (index, row) in rows.into_iter().enumerate().skip(1) {
        if row.len() != columns.len() { return Err(csv_error(index + 1, "The number of fields does not match the header.")); }
        let draft = ContactDraft { name: row[name].clone(), address: row[address].clone(), email: email.map(|i| row[i].clone()).unwrap_or_default(), notes: notes.map(|i| row[i].clone()).unwrap_or_default() };
        drafts.push(validate_draft(draft).map_err(|e| csv_error(index + 1, e.to_string()))?);
    }
    Ok(drafts)
}

/// Strict RFC-style comma-separated records. Embedded CR/LF and escaped quotes survive exactly.
fn parse_csv(text: &str, max_rows: usize) -> Result<Vec<Vec<String>>, ContactsError> {
    let mut chars = text.chars().peekable();
    let mut rows = Vec::new();
    let mut row = Vec::new();
    let mut field = String::new();
    let mut quoted = false;
    let mut closed_quote = false;
    let mut started = false;
    while let Some(ch) = chars.next() {
        if ch == '\0' { return Err(csv_error(rows.len() + 1, "NUL characters are not allowed.")); }
        if quoted {
            if ch == '"' {
                if chars.peek() == Some(&'"') { chars.next(); field.push('"'); }
                else { quoted = false; closed_quote = true; }
            } else { field.push(ch); }
            continue;
        }
        match ch {
            '"' if !started && field.is_empty() => { quoted = true; started = true; }
            '"' => return Err(csv_error(rows.len() + 1, "Unexpected quote in an unquoted field.")),
            ',' => {
                row.push(std::mem::take(&mut field));
                if row.len() >= 64 { return Err(csv_error(rows.len() + 1, "At most 64 columns are supported.")); }
                started = false; closed_quote = false;
            }
            '\r' | '\n' => {
                if ch == '\r' && chars.peek() == Some(&'\n') { chars.next(); }
                // Ignore physically blank lines, but never silently discard an explicit empty record.
                if started || !row.is_empty() || !field.is_empty() {
                    row.push(std::mem::take(&mut field));
                    rows.push(std::mem::take(&mut row));
                    if rows.len() > max_rows { return Err(ContactsError::TooManyContacts); }
                }
                started = false;
                closed_quote = false;
            }
            _ if closed_quote => return Err(csv_error(rows.len() + 1, "Unexpected text after a closing quote.")),
            _ => { field.push(ch); started = true; }
        }
    }
    if quoted { return Err(csv_error(rows.len() + 1, "Unclosed quoted field.")); }
    if started || !row.is_empty() || !field.is_empty() {
        row.push(field);
        rows.push(row);
    }
    if rows.len() > max_rows { return Err(ContactsError::TooManyContacts); }
    Ok(rows)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::platform::SequentialIds;
    use std::sync::atomic::{AtomicBool, Ordering};

    #[derive(Default)]
    struct Repository {
        data: Mutex<Vec<Contact>>,
        fail_load: AtomicBool,
        fail_save: AtomicBool,
    }
    impl ContactsRepository for Repository {
        fn load(&self) -> Result<Vec<Contact>, ContactsError> {
            if self.fail_load.load(Ordering::SeqCst) { return Err(ContactsError::Storage("unreadable".into())); }
            Ok(self.data.lock().unwrap().clone())
        }
        fn save(&self, contacts: &[Contact]) -> Result<(), ContactsError> {
            if self.fail_save.load(Ordering::SeqCst) { return Err(ContactsError::Storage("disk full".into())); }
            *self.data.lock().unwrap() = contacts.to_vec();
            Ok(())
        }
    }
    fn model() -> (ContactsModel, Arc<Repository>) {
        let repository = Arc::new(Repository::default());
        let mut model = ContactsModel::new(repository.clone(), Arc::new(SequentialIds::default()));
        model.load().unwrap();
        (model, repository)
    }
    fn draft(name: &str, address: &str) -> ContactDraft {
        ContactDraft { name: name.into(), address: address.into(), ..ContactDraft::default() }
    }

    #[test]
    fn crud_normalizes_and_persists_stable_identities() {
        let (mut model, repository) = model();
        let z = model.create(draft(" Zoe ", "+33 (1) 23-45")).unwrap();
        let a = model.create(draft("Alice", "sip:Alice@example.org")).unwrap();
        assert_eq!(z.address, "+3312345");
        assert_eq!(model.contacts()[0].id, a.id);
        let edited = model.update(z.id, draft("Aardvark", "600")).unwrap();
        assert_eq!(edited.id, z.id);
        assert_eq!(model.contacts()[0].id, z.id);
        model.delete(a.id).unwrap();
        assert_eq!(repository.load().unwrap(), vec![edited.clone()]);
        model.load().unwrap();
        assert_eq!(model.contacts(), &[edited]);
        assert_eq!(model.delete(a.id), Err(ContactsError::NotFound));
        assert_eq!(model.update(a.id, draft("Missing", "601")), Err(ContactsError::NotFound));
    }

    #[test]
    fn search_is_case_insensitive_and_matches_formatted_numbers() {
        let (mut model, _) = model();
        let mut d = draft("Élodie", "+33 1 23");
        d.email = "hello@example.org".into();
        d.notes = "Support équipe".into();
        model.create(d).unwrap();
        for query in ["éLO", "EXAMPLE", "équipe", "+33 (1) 23", " "] {
            assert_eq!(model.search(query).len(), 1, "{query}");
        }
        assert!(model.search("no match").is_empty());
    }

    #[test]
    fn duplicate_destinations_normalize_phone_but_preserve_sip_user_case() {
        let (mut model, _) = model();
        let original = model.create(draft("Alice", "SIP:Alice@EXAMPLE.org")).unwrap();
        assert_eq!(model.create(draft("Same", "sip:Alice@example.org")), Err(ContactsError::DuplicateAddress));
        assert_eq!(model.create(draft("Same", "Alice@example.org")), Err(ContactsError::DuplicateAddress));
        model.create(draft("Other user", "sip:alice@example.org")).unwrap();
        model.update(original.id, draft("Renamed", "sip:Alice@example.org")).unwrap();
        model.create(draft("Phone", "+33 (1) 23")).unwrap();
        assert_eq!(model.create(draft("Same phone", "tel:+33123")), Err(ContactsError::DuplicateAddress));
    }

    #[test]
    fn csv_round_trip_keeps_unicode_commas_quotes_and_multiline_notes() {
        let (mut source, _) = model();
        let mut d = draft("Élodie, \"Support\"", "sip:Élodie@example.org");
        d.email = "elodie@example.org".into();
        d.notes = "line 1\r\nline 2, \"quoted\"\nlast\tfield".into();
        let expected = source.create(d).unwrap();
        let csv = source.export_csv().unwrap();
        assert!(csv.starts_with("name,address,email,notes\r\n"));
        let (mut target, _) = model();
        assert_eq!(target.import_csv(&format!("\u{feff}{csv}")).unwrap(), ImportSummary { imported: 1, skipped: 0 });
        assert_eq!(ContactDraft::from(&target.contacts()[0]), ContactDraft::from(&expected));
        assert_eq!(target.import_csv(&csv).unwrap(), ImportSummary { imported: 0, skipped: 1 });
        assert_eq!(decode_storage(&encode_storage(source.contacts())).unwrap(), source.contacts());
    }

    #[test]
    fn import_accepts_aliases_reordered_columns_and_ignores_unknown_columns() {
        let (mut model, _) = model();
        let summary = model.import_csv("\u{feff}notes,Phone,Name,Company\r\n\"two\nlines\",(555) 123,Alice,Work\r\n,sip:b@example.org,Bob,Else\r\n").unwrap();
        assert_eq!(summary.imported, 2);
        assert_eq!(model.contacts()[0].address, "555123");
        assert_eq!(model.contacts()[0].notes, "two\nlines");
    }

    #[test]
    fn malformed_import_never_partially_saves() {
        let (mut model, repository) = model();
        model.create(draft("Existing", "600")).unwrap();
        let before = model.contacts().to_vec();
        for csv in [
            "", "name\nAlice", "address\n600", "name,name,address\nA,B,600",
            "name,address,phone\nA,601,602", "name,address\nAlice,601\nBob,", "name,address\nAlice,601\nBob",
            "name,address\nAlice,601\n\"Bob,602", "name,address\nAli\"ce,601", "name,address\n\"Alice\"oops,601",
            "name,address\nAlice,601\nBob,602,extra", "name,address\nAlice,601\nBob,\"602\nInjected\"",
            "name,address\nAlice,601\nBob,\0",
        ] {
            assert!(model.import_csv(csv).is_err(), "{csv:?}");
            assert_eq!(model.contacts(), before);
            assert_eq!(repository.load().unwrap(), before);
        }
    }

    #[test]
    fn importing_duplicates_counts_existing_and_same_file_rows() {
        let (mut model, _) = model();
        model.create(draft("Keep this name", "600")).unwrap();
        let summary = model.import_csv("name,address\nOther,600\nFirst,601\nSecond,601\n").unwrap();
        assert_eq!(summary, ImportSummary { imported: 1, skipped: 2 });
        assert!(model.contacts().iter().any(|c| c.name == "Keep this name"));
        assert!(model.contacts().iter().any(|c| c.name == "First"));
        assert_eq!(model.import_csv("name,address\r\n").unwrap(), ImportSummary::default());
    }

    #[test]
    fn failed_persistence_rolls_back_create_update_delete_and_import() {
        let (mut model, repository) = model();
        let existing = model.create(draft("Existing", "600")).unwrap();
        repository.fail_save.store(true, Ordering::SeqCst);
        assert!(model.create(draft("New", "601")).is_err());
        assert!(model.update(existing.id, draft("Renamed", "602")).is_err());
        assert!(model.delete(existing.id).is_err());
        assert!(model.import_csv("name,address\nImported,603").is_err());
        assert_eq!(model.contacts(), &[existing]);
        assert_eq!(repository.load().unwrap(), model.contacts());
    }

    #[test]
    fn unreadable_or_invalid_repository_blocks_writes_until_recovered() {
        let (mut model, repository) = model();
        let existing = model.create(draft("Existing", "600")).unwrap();
        repository.fail_load.store(true, Ordering::SeqCst);
        assert!(model.load().is_err());
        assert!(!model.loaded());
        assert_eq!(model.contacts(), std::slice::from_ref(&existing));
        assert_eq!(model.create(draft("New", "601")), Err(ContactsError::NotLoaded));
        assert_eq!(model.update(existing.id, draft("Edit", "601")), Err(ContactsError::NotLoaded));
        assert_eq!(model.delete(existing.id), Err(ContactsError::NotLoaded));
        assert_eq!(model.import_csv("name,address\nNew,601"), Err(ContactsError::NotLoaded));
        assert_eq!(model.export_csv(), Err(ContactsError::NotLoaded));
        repository.fail_load.store(false, Ordering::SeqCst);
        model.load().unwrap();
        assert!(model.loaded());
        repository.data.lock().unwrap().push(existing);
        assert!(model.load().is_err());
        assert!(!model.loaded());
    }

    #[test]
    fn invalid_saved_files_are_never_read_as_an_empty_address_book() {
        let (mut model, _) = model();
        model.create(draft("Alice", "600")).unwrap();
        let valid = encode_storage(model.contacts());
        for text in [String::new(), valid.replace("contacts 1", "contacts 2"), valid.replace("id,name", "key,name"), valid.replace(&model.contacts()[0].id.to_string(), "invalid"), format!("{valid}{}", valid.lines().last().unwrap())] {
            assert!(decode_storage(&text).is_err(), "{text:?}");
        }
        assert_eq!(decode_storage(&encode_storage(&[])).unwrap(), Vec::new());
    }

    #[test]
    fn rejects_invalid_fields_and_limits_before_saving() {
        let (mut model, _) = model();
        assert_eq!(model.create(draft(" ", "600")), Err(ContactsError::InvalidName));
        assert_eq!(model.create(draft("A\nB", "600")), Err(ContactsError::InvalidName));
        assert_eq!(model.create(draft("Valid", " ")), Err(ContactsError::InvalidAddress));
        assert_eq!(model.create(draft("Valid", "sip:a@x\nInjected:header")), Err(ContactsError::InvalidAddress));
        assert_eq!(model.create(draft("Valid", "sip:a b@x")), Err(ContactsError::InvalidAddress));
        let mut d = draft("Valid", "600"); d.email = "a b@x".into();
        assert_eq!(model.create(d), Err(ContactsError::InvalidEmail));
        let mut d = draft("Valid", "600"); d.notes = "x".repeat(4097);
        assert_eq!(model.create(d), Err(ContactsError::InvalidNotes));
        assert_eq!(model.import_csv(&"x".repeat(MAX_IMPORT_BYTES + 1)), Err(ContactsError::TooLarge));
        let mut csv = String::from("name,address\n");
        for _ in 0..=MAX_CONTACTS { csv.push_str("A,600\n"); }
        assert_eq!(model.import_csv(&csv), Err(ContactsError::TooManyContacts));
        assert!(model.contacts().is_empty());
    }

    #[test]
    fn restarted_id_generator_does_not_reuse_saved_identity() {
        let (mut initial, repository) = model();
        let first = initial.create(draft("First", "600")).unwrap();
        let mut restarted = ContactsModel::new(repository, Arc::new(SequentialIds::default()));
        restarted.load().unwrap();
        let second = restarted.create(draft("Second", "601")).unwrap();
        assert_ne!(first.id, second.id);
    }

    #[test]
    fn portable_fixture_matches_mobile_interchange_contract() {
        let (mut model, _) = model();
        let csv = include_str!("../../../../../tests/fixtures/contacts/portable.csv");
        assert_eq!(model.import_csv(csv).unwrap(), ImportSummary { imported: 3, skipped: 0 });
        let elodie = model.contacts().iter().find(|c| c.name == "Élodie, support").unwrap();
        assert_eq!(elodie.address, "+33123456789");
        assert_eq!(elodie.notes, "First line\nSecond line with \"quotes\"");
        assert_eq!(model.import_csv(csv).unwrap(), ImportSummary { imported: 0, skipped: 3 });
        let before = model.contacts().to_vec();
        assert!(model.import_csv(include_str!("../../../../../tests/fixtures/contacts/malformed.csv")).is_err());
        assert_eq!(model.contacts(), before);
    }
}
