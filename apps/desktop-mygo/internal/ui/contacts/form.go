package contacts

import (
	"errors"
	"time"

	"dringgphone/desktop/internal/app"
	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
)

// The fields of the form.
const (
	fName = iota
	fAddress
	fEmail
	fNotes
	numFields
)

// form is the add / edit form: the texts being typed, what they were, what is wrong with each, and the state of its dialogs.
type form struct {
	// id is the contact being edited, none for a new one.
	id   domain.Option[ccontacts.Uuid]
	orig ccontacts.ContactDraft
	cur  ccontacts.ContactDraft
	// touched: the field was edited (an error is shown for a field once it was, or holds text)
	touched [numFields]bool
	// checked is the draft errs was computed for
	checked   ccontacts.ContactDraft
	checkedOK bool
	errs      [numFields]error
	// saveErr is what the book answered to the last Save (a duplicate address, a book that went away...)
	saveErr error
	// discard: the dialog that asks before changes are thrown away
	discard bool
	// leave is the move of the window that waits for the answer of the question (shell.Leaver): called once when the changes are
	// discarded; it lives and dies with the form, so no other way the form goes can leave it behind.
	leave func()
	// focus is the generation that makes the first field take the keyboard when the form opens
	focus int
}

// dirty: the form holds changes that were not saved.
func (f *form) dirty() bool { return f.cur != f.orig }

// check validates the draft with the book's own rules (the model's, on a model of nothing: nothing is shared with the lane, and a
// rule the model changes follows). One field at a time: the others are given values that pass, so each field gets its own
// answer. A duplicate address needs the whole book: it is the answer of the Save.
func (f *form) check() {
	if f.checkedOK && f.checked == f.cur {
		return
	}
	f.checked, f.checkedOK = f.cur, true
	f.errs = [numFields]error{}
	base := ccontacts.ContactDraft{Name: "x", Address: "1"}
	probe := func(t ccontacts.ContactDraft, want ccontacts.ErrorKind) error {
		m := ccontacts.NewContactsModel(&ccontacts.MemoryContactsRepository{}, &platform.SequentialIDs{})
		if m.Load() != nil {
			return nil
		}
		_, err := m.Create(t)
		if ccontacts.IsKind(err, want) {
			return err
		}
		return nil
	}
	t := base
	t.Name = f.cur.Name
	f.errs[fName] = probe(t, ccontacts.KindInvalidName)
	t = base
	t.Address = f.cur.Address
	f.errs[fAddress] = probe(t, ccontacts.KindInvalidAddress)
	t = base
	t.Email = f.cur.Email
	f.errs[fEmail] = probe(t, ccontacts.KindInvalidEmail)
	t = base
	t.Notes = f.cur.Notes
	f.errs[fNotes] = probe(t, ccontacts.KindInvalidNotes)
}

// canSave: every field passes the rules (the duplicate is the book's to say).
func (f *form) canSave() bool {
	f.check()
	for _, e := range f.errs {
		if e != nil {
			return false
		}
	}
	return true
}

// shown is the error of field i when it is to be shown: the field was edited or holds text. A duplicate address says so under
// the address.
func (f *form) shown(i int) error {
	f.check()
	if i == fAddress && f.saveErr != nil && ccontacts.IsKind(f.saveErr, ccontacts.KindDuplicateAddress) {
		return f.saveErr
	}
	vals := [numFields]string{f.cur.Name, f.cur.Address, f.cur.Email, f.cur.Notes}
	if f.errs[i] != nil && (f.touched[i] || vals[i] != "") {
		return f.errs[i]
	}
	return nil
}

// generalErr is the Save's answer when no field owns it (the book is not loaded, it is full, it could not be written).
func (f *form) generalErr() error {
	if f.saveErr != nil && !ccontacts.IsKind(f.saveErr, ccontacts.KindDuplicateAddress) {
		return f.saveErr
	}
	return nil
}

// errText is the translated message of an error of the book (the catalogue has one per kind); a detail that comes from a file or
// from the system is sanitised.
func errText(loc i18n.Localizer, err error) string {
	var ce ccontacts.ContactsError
	if !errors.As(err, &ce) {
		return present.Sanitize(err.Error(), 300)
	}
	switch ce.Kind {
	case ccontacts.KindNotLoaded:
		return loc.T(i18n.ContactsNotLoaded)
	case ccontacts.KindInvalidName:
		return loc.T(i18n.ContactInvalidName)
	case ccontacts.KindInvalidAddress:
		return loc.T(i18n.ContactInvalidAddress)
	case ccontacts.KindInvalidEmail:
		return loc.T(i18n.ContactInvalidEmail)
	case ccontacts.KindInvalidNotes:
		return loc.T(i18n.ContactInvalidNotes)
	case ccontacts.KindDuplicateAddress:
		return loc.T(i18n.ContactDuplicateAddress)
	case ccontacts.KindNotFound:
		return loc.T(i18n.ContactNotFound)
	case ccontacts.KindTooManyContacts:
		return loc.T(i18n.ContactsTooMany)
	case ccontacts.KindTooLarge:
		return loc.T(i18n.ContactsTooLarge)
	case ccontacts.KindCsv:
		return loc.Tr(i18n.ContactsCsvError, i18n.A("row", ce.Row), i18n.A("detail", present.Sanitize(ce.Detail, 200)))
	case ccontacts.KindStorage:
		return loc.Tr(i18n.ContactsStorageError, i18n.A("detail", present.Sanitize(ce.Detail, 200)))
	case ccontacts.KindInvalidStorage:
		return loc.Tr(i18n.ContactsInvalidStorage, i18n.A("detail", present.Sanitize(ce.Detail, 200)))
	}
	return present.Sanitize(ce.Error(), 300)
}

// ---- opening, saving, closing ----

// openForm opens the form, empty or on a contact: not while the book is busy, not loaded or a file is being chosen (UI-172).
func (d *Dest) openForm(c domain.Option[ccontacts.Contact]) {
	if d.form != nil {
		return // one form at a time: what is typed in it is never replaced behind the user's back
	}
	if d.busy || d.placing || d.picking || !d.loaded {
		return
	}
	f := &form{}
	if ct, ok := c.Get(); ok {
		f.id = domain.Some(ct.ID)
		f.orig = ccontacts.DraftOf(ct)
		f.cur = f.orig
	}
	f.focus = 1
	d.form = f
	d.delOpen = false
	d.err, d.notice = nil, ""
	d.callErr, d.callRefusal = domain.None[domain.PresentableError](), ""
}

// closeForm asks before throwing changes away, else closes.
func (d *Dest) closeForm() {
	if d.form == nil {
		return
	}
	if d.form.dirty() {
		d.form.discard = true
		return
	}
	d.form = nil
}

// discardForm throws the changes away and goes on with the move that waited for the answer (a navigation of the window), once.
func (d *Dest) discardForm() {
	var l func()
	if d.form != nil {
		l = d.form.leave
	}
	d.form = nil
	if l != nil {
		l()
	}
}

// save validates and writes the draft: Create or Update on the book (slow lane). A duplicate or a book that went away stays in the
// form; success closes it, says so and chooses the saved contact.
func (d *Dest) save(loc i18n.Localizer) {
	f := d.form
	if f == nil || d.busy || !f.canSave() {
		return
	}
	f.saveErr = nil
	draft := f.cur
	id := f.id
	var saved ccontacts.Contact
	d.write(func(e *app.Env) error {
		var err error
		if cid, ok := id.Get(); ok {
			saved, err = e.Contacts.Update(cid, draft)
		} else {
			saved, err = e.Contacts.Create(draft)
		}
		return err
	}, func(err error) {
		if err != nil {
			if d.form == f {
				f.saveErr = err
			}
			return
		}
		if d.form == f {
			d.form = nil
		}
		d.notice = loc.T(i18n.ContactSaved)
		d.noticeUntil = time.Time{}
		d.wantSel = domain.Some(saved.ID)
		d.sel = domain.Some(saved.ID)
	})
}
