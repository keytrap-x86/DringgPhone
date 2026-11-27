package contacts

import (
	"strings"
	"testing"
)

// CORE-102: the limits and the storage header.
func TestParityALimitsAndStorageHeader(t *testing.T) {
	if MaxImportBytes != 5*1024*1024 || MaxStorageBytes != 8*1024*1024 || MaxContacts != 10000 {
		t.Errorf("limits %d %d %d", MaxImportBytes, MaxStorageBytes, MaxContacts)
	}
	if !strings.HasPrefix(EncodeStorage(nil), "# dringg-contacts 1\n") {
		t.Error("storage header")
	}
}

// CORE-105: the email is optional, at most 320 bytes, and has no control or whitespace characters.
func TestParityAEmailRules(t *testing.T) {
	model, _ := newModel(t)
	d := draft("A", "600")
	d.Email = strings.Repeat("e", 320)
	if _, err := model.Create(d); err != nil {
		t.Errorf("320 bytes: %v", err)
	}
	for _, bad := range []string{strings.Repeat("e", 321), "a\x07b", "a\tb", "a\nb"} {
		d := draft("B", "601")
		d.Email = bad
		_, err := model.Create(d)
		wantKind(t, err, KindInvalidEmail, bad)
	}
	d = draft("C", "602")
	if _, err := model.Create(d); err != nil {
		t.Errorf("empty email: %v", err)
	}
}

// CORE-125: the English Display texts of every error kind.
func TestParityAErrorTexts(t *testing.T) {
	for kind, want := range map[ErrorKind]string{
		KindNotLoaded:        "Load contacts successfully before making changes.",
		KindInvalidName:      "Enter a name of at most 256 UTF-8 bytes without control characters.",
		KindInvalidAddress:   "Enter a phone number or SIP address of at most 1024 UTF-8 bytes without whitespace or control characters.",
		KindInvalidEmail:     "Email must be at most 320 UTF-8 bytes without whitespace or control characters.",
		KindInvalidNotes:     "Notes must be at most 4096 UTF-8 bytes without control characters other than line breaks or tabs.",
		KindDuplicateAddress: "A contact with this number or SIP address already exists.",
		KindNotFound:         "This contact no longer exists.",
		KindTooManyContacts:  "The address book can contain at most 10,000 contacts.",
		KindTooLarge:         "Contact data exceeds the 5 MiB CSV size limit.",
		KindStorage:          "Could not access contacts: d",
		KindInvalidStorage:   "The saved contacts file is invalid: d",
	} {
		if got := (ContactsError{Kind: kind, Detail: "d"}).Error(); got != want {
			t.Errorf("%d: %q, want %q", kind, got, want)
		}
	}
	if got := (ContactsError{Kind: KindCsv, Row: 4, Detail: "x"}).Error(); got != "CSV record 4: x" {
		t.Errorf("csv: %q", got)
	}
}
