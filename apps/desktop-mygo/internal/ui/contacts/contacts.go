// Package contacts is the Contacts destination of the main window: the address book as a list (search, count, alphabetical
// groups, availability of the first contacts), the detail of a contact, the form that adds or edits one with its live validation
// and its guard against losing changes, the deletion with its confirmation, the import and the export of CSV files, and the
// call of a contact. It also holds the suggestion source that adds the availability to the Dial screen's suggestions.
//
// The address book belongs to the SLOW lane of the application core: the UI goroutine never touches the model. Every read and
// write is a job (Services.SlowJob) that runs one method of the model and hands back a copy of what it left (the contacts the
// search shows, how many the book holds, whether it is loaded) together with the error of the method; the view reads the copy.
// The presence watches belong to the same lane (intents.ContactsPresence) and follow the destination: they start when Contacts
// is shown and the list is loaded, are reconciled whenever the list or the account state changes, and are dropped when the user
// leaves.
//
// A call is the CALL lane's: Services.PlaceDialCall shares Dial's placement guard, once per press, the failure inline.
package contacts

import (
	"hash/fnv"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

const (
	// noticeLife is how long a confirmation stays.
	noticeLife = 6 * time.Second
	// exportName is the name proposed for the export file.
	exportName = "contacts-export.csv"
	// pageSize is how many contacts the list shows to begin with and how many more "Show more" adds (UI-186). Search puts the
	// count back to it.
	pageSize = 50
)

// Option configures New.
type Option func(*Dest)

// WithPicker replaces the system's file dialogs (tests).
func WithPicker(p Picker) Option {
	return func(d *Dest) {
		if p != nil {
			d.picker = p
		}
	}
}

// WithPresence says where the presence watches of a job are found. The default is the Env of the lane; a headless run whose Env has
// none gives its own.
func WithPresence(fn func(*app.Env) *intents.ContactsPresence) Option {
	return func(d *Dest) {
		if fn != nil {
			d.presence = fn
		}
	}
}

// WithRowObserver has fn called with the index of every row the view builds (tests count what a frame builds).
func WithRowObserver(fn func(index int)) Option { return func(d *Dest) { d.rowSeen = fn } }

// book is the copy of the address book the view reads.
type book struct {
	rows   []ccontacts.Contact
	total  int
	loaded bool
	// byAddress is every contact of the WHOLE book by its address as the screens write it (sanitised), whatever the search shows:
	// the Dial screen's suggestions find the availability of a contact through it.
	byAddress map[string]ccontacts.Uuid
}

func snap(e *app.Env, query string) book {
	all := e.Contacts.Contacts()
	idx := make(map[string]ccontacts.Uuid, len(all))
	for _, c := range all {
		idx[present.Sanitize(c.Address, 160)] = c.ID
	}
	return book{rows: e.Contacts.Search(query), total: len(all), loaded: e.Contacts.Loaded(), byAddress: idx}
}

func snapSearch(e *app.Env, query string) []ccontacts.Contact {
	return e.Contacts.Search(query)
}

type presenceKey struct {
	account domain.Option[domain.AccountID]
	rev     uint64
	n       int
	hash    uint64
}

// Dest is the Contacts destination.
type Dest struct {
	svc      shell.Services
	picker   Picker
	presence func(*app.Env) *intents.ContactsPresence

	// the book, as the slow lane last showed it. byAddress is replaced as a whole and never changed in place, so a reader that took
	// it may keep it.
	rows      []ccontacts.Contact
	total     int
	loaded    bool
	byAddress map[string]ccontacts.Uuid
	// visible is how many of the rows the list shows: pageSize, and pageSize more at each "Show more".
	visible int
	// state of the work
	query     string
	searchSeq uint64
	hiddenGen uint64
	pickGen   uint64
	busy      bool
	picking   bool
	placing   bool
	// feedback
	err         error
	notice      string
	noticeUntil time.Time
	callErr     domain.Option[domain.PresentableError]
	callRefusal string

	// the choice and what is open
	list       kit.RowListState
	sel        domain.Option[ccontacts.Uuid]
	wantSel    domain.Option[ccontacts.Uuid]
	detailOpen bool
	form       *form
	delOpen    bool
	// delByButton: the question was asked with the Delete button of the detail (not the Delete key of the list); delOpener is bound
	// to that button.
	delByButton bool
	delWasOpen  bool
	// refocusDelete: the question asked with the Delete button was cancelled: the button takes the keyboard when it is built next.
	refocusDelete bool
	// wantListFocus: the keyboard goes to the list when it is built next.
	wantListFocus bool
	delTarget     ccontacts.Contact
	// ringSeen are the ringing calls already noticed (see noticeRinging).
	ringSeen    map[domain.CallID]bool
	handoffSeen map[string]bool

	// keyboard
	focusSearch bool
	searchGen   int
	pendingCopy string
	listFocus   bool
	pointer     bool
	// ctx is the window's context, kept to ask a shortcut whether its key is an auto-repeat; it answers only while a frame runs,
	// which is when shortcut actions run.
	ctx *ui.Context

	// availability
	active    bool
	st        *state.AppState
	presKey   presenceKey
	presKeyOK bool
	presSeq   uint64
	avail     intents.PresenceSnapshot
	watching  bool
	// reading: a read of the availability is on the slow lane; readSeq names the read that set it, so that the answer of a read
	// started before the user left (or before the watches were made again) never clears the flag of a newer one. rereads: the core
	// published another presence revision while a read ran, so one more read follows it. seenRev is the Snapshot.PresenceRevision
	// the view has read for: the core bumps it whenever a presence event was applied to the watches and wakes the screens, so the
	// view never polls.
	reading  bool
	rereads  bool
	readSeq  uint64
	seenRev  uint64
	wantRead bool // a revision was published that no read has answered yet (kept while the watches are being made)

	// groups cache
	groups    []string
	groupsFor uint64
	rowsVer   uint64
	rowSeen   func(int)
	built     int
}

// New builds the destination over the window's services.
func New(svc shell.Services, opts ...Option) *Dest {
	d := &Dest{svc: svc, picker: nativePicker{svc: svc}, visible: pageSize,
		presence: func(e *app.Env) *intents.ContactsPresence { return e.Presence }}
	for _, o := range opts {
		o(d)
	}
	return d
}

// ID implements shell.Destination.
func (d *Dest) ID() shell.DestID { return shell.DestContacts }

// Title implements shell.Destination.
func (d *Dest) Title(loc i18n.Localizer) string { return loc.T(i18n.TabContacts) }

// Entered loads the book once (a book that failed to load is loaded again), refreshes the list and starts the availability.
func (d *Dest) Entered(f shell.Frame) {
	d.active = true
	d.st = f.Snap.State
	d.detailOpen = false
	d.presKeyOK = false
	if !d.loaded {
		d.load(false)
	} else {
		d.search()
	}
	d.syncPresence()
}

// Left drops every presence watch: availability is only watched while Contacts is shown (UI-170). A form with changes is never left
// behind a move of the window (CanLeave asks first); one that is open and clean stays as it is for when the user comes back.
func (d *Dest) Left() {
	d.active = false
	d.presSeq++
	d.avail, d.watching, d.reading, d.rereads, d.presKeyOK = nil, false, false, false, false
	d.readSeq++ // a read still on the lane belongs to the visit that ended
	d.callErr, d.callRefusal = domain.None[domain.PresentableError](), ""
	d.delOpen, d.delWasOpen, d.refocusDelete, d.wantListFocus = false, false, false, false
	pf := d.presence
	d.svc.SlowJob(func(e *app.Env) {
		if p := pf(e); p != nil {
			p.Clear(e.Store)
		}
	}, func() {})
}

// Hidden implements shell.Hider: clears in-flight flags whose SlowJob/picker callbacks may be dropped when the window closes to tray,
// releases the closed window's Context, and stops SIP presence watches while hidden.
func (d *Dest) Hidden() {
	d.hiddenGen++
	d.pickGen++
	d.busy = false
	d.picking = false
	d.reading = false
	d.rereads = false
	d.readSeq++
	d.ctx = nil
	if d.active {
		d.presSeq++
		d.avail, d.watching, d.presKeyOK = nil, false, false
		pf := d.presence
		d.svc.SlowJob(func(e *app.Env) {
			if p := pf(e); p != nil {
				p.Clear(e.Store)
			}
		}, func() {})
	}
}

// Observe follows the account state: the watches are made again when the account, the registration or the presence revision
// changed.
func (d *Dest) Observe(f shell.Frame) {
	d.st = f.Snap.State
	d.noticeRinging(f)
	d.syncPresence()
	if f.Snap.PresenceRevision != d.seenRev {
		d.seenRev, d.wantRead = f.Snap.PresenceRevision, true
	}
	d.readAvailability()
}

// ShowsDetail: in the compact layout the form, or the detail of a contact, is the top of the stack.
func (d *Dest) ShowsDetail() bool {
	return d.form != nil || (d.detailOpen && d.sel.IsSome() && d.contact(d.sel.UnwrapOr(ccontacts.Uuid{})).IsSome())
}

// Back pops the compact stack: the form (asking first when it holds changes), then the detail.
func (d *Dest) Back() bool {
	switch {
	case d.form != nil:
		d.closeForm()
		return true
	case d.detailOpen:
		d.detailOpen = false
		return true
	}
	return false
}

// Escape closes the topmost layer: a confirmation, the form (asking first when it holds changes), the compact detail.
func (d *Dest) Escape() bool {
	switch {
	case d.form != nil && d.form.discard:
		d.keepEditing()
		return true
	case d.delOpen:
		d.delOpen = false
		return true
	}
	return d.Back()
}

// Typed: a typed digit or letter is never a tone here and never dials (UI-183).
func (d *Dest) Typed(shell.Frame, rune) bool { return true }

// TypedAsTones implements shell.TonesTyper: never here.
func (d *Dest) TypedAsTones(shell.Frame, bool) bool { return false }

// ---- the slow lane ----

// write runs op on the address book, then shows the book it left; one at a time (a second press while one runs does nothing).
// after gets the error of op.
func (d *Dest) write(op func(*app.Env) error, after func(error)) bool {
	if d.busy {
		return false
	}
	gen := d.hiddenGen
	d.busy = true
	d.err, d.notice = nil, ""
	d.searchSeq++
	seq, q := d.searchSeq, d.query
	var b book
	var err error
	d.svc.SlowJob(func(e *app.Env) {
		err = op(e)
		b = snap(e, q)
	}, func() {
		if gen != d.hiddenGen {
			return
		}
		d.busy = false
		d.show(b, seq)
		after(err)
	})
	return true
}

// show applies a copy of the book; the rows only when no newer search was asked for meanwhile.
func (d *Dest) show(b book, seq uint64) {
	d.total, d.loaded = b.total, b.loaded
	d.byAddress = b.byAddress
	if seq == d.searchSeq {
		d.rows = b.rows
		d.rowsVer++
	}
	d.syncPresence()
}

// showSearch applies search results without touching total, loaded, or byAddress.
func (d *Dest) showSearch(rows []ccontacts.Contact, seq uint64) {
	if seq == d.searchSeq {
		d.rows = rows
		d.rowsVer++
		d.syncPresence()
	}
}

// search asks the model for the contacts matching the query (the last asked wins: an older answer is dropped).
func (d *Dest) search() {
	d.searchSeq++
	seq, q := d.searchSeq, d.query
	var rows []ccontacts.Contact
	d.svc.SlowJob(func(e *app.Env) { rows = snapSearch(e, q) }, func() { d.showSearch(rows, seq) })
}

// load reads the book from its file when it is not loaded (force: again).
func (d *Dest) load(force bool) {
	d.write(func(e *app.Env) error {
		if force || !e.Contacts.Loaded() {
			return e.Contacts.Load()
		}
		return nil
	}, func(err error) { d.err = err })
}

func (d *Dest) contact(id ccontacts.Uuid) domain.Option[ccontacts.Contact] {
	for _, c := range d.rows {
		if c.ID == id {
			return domain.Some(c)
		}
	}
	return domain.None[ccontacts.Contact]()
}

// ---- availability ----

// syncPresence makes the presence watches match the list (UI-168, 170): only while Contacts is shown and the book is loaded,
// for the first MaxContactPresence contacts, on the account the calls leave from. A request equal to the last one is not sent
// again.
func (d *Dest) syncPresence() {
	if d.st == nil {
		return
	}
	active := d.active && d.loaded
	account := domain.None[domain.AccountID]()
	if active {
		account = intents.PresenceAccount(d.st, domain.None[domain.UUID]())
	}
	var list []ccontacts.Contact
	if account.IsSome() {
		list = slices.Clone(d.rows[:min(len(d.rows), intents.MaxContactPresence)])
	}
	h := fnv.New64a()
	for _, c := range list {
		h.Write(c.ID[:])
		h.Write([]byte(c.Address))
		h.Write([]byte{0})
	}
	key := presenceKey{account: account, rev: d.st.PresenceRevision, n: len(list), hash: h.Sum64()}
	if d.presKeyOK && key == d.presKey {
		return
	}
	d.presKey, d.presKeyOK = key, true
	d.presSeq++
	seq := d.presSeq
	d.avail, d.watching = nil, false
	pf := d.presence
	var out intents.PresenceSnapshot
	d.svc.SlowJob(func(e *app.Env) {
		if p := pf(e); p != nil {
			p.Reconcile(e.Store, list, domain.None[domain.UUID](), active)
			out = p.Snapshot()
		}
	}, func() {
		if seq == d.presSeq {
			d.avail, d.watching = out, len(out) > 0
			d.readAvailability() // a revision that came while the watches were being made
		}
	})
}

// readAvailability reads the availability the lane holds, at most one read at a time (a revision that arrives during a read asks
// for one more). The core folds a presence event into the watches on the lane and then publishes Snapshot.PresenceRevision.
func (d *Dest) readAvailability() {
	if !d.wantRead || !d.active || !d.watching {
		return
	}
	if d.reading {
		d.rereads = true
		return
	}
	d.wantRead = false
	d.reading = true
	d.readSeq++
	read, seq := d.readSeq, d.presSeq
	pf := d.presence
	var out intents.PresenceSnapshot
	d.svc.SlowJob(func(e *app.Env) {
		if p := pf(e); p != nil {
			out = p.Snapshot()
		}
	}, func() {
		if read != d.readSeq {
			return // the visit that asked is over: the flag, and the answer, are not its to touch
		}
		d.reading = false
		if seq == d.presSeq && d.active {
			d.avail = out
		}
		if d.rereads {
			d.rereads = false
			d.wantRead = true
			d.readAvailability()
		}
	})
}

// status is the availability of a contact as the glyph and the word the views show (none for Unknown: nothing is claimed).
func (d *Dest) status(loc i18n.Localizer, id ccontacts.Uuid) (kit.PresenceStatus, string) {
	return statusIn(loc, d.avail, id)
}

// statusIn is status over an availability snapshot (it reads no state of the screen).
func statusIn(loc i18n.Localizer, avail intents.PresenceSnapshot, id ccontacts.Uuid) (kit.PresenceStatus, string) {
	s, ok := avail[id]
	if !ok {
		return kit.StatusNone, ""
	}
	switch s {
	case domain.PresenceAvailable:
		return kit.StatusAvailable, loc.T(i18n.ContactAvailable)
	case domain.PresenceBusy:
		return kit.StatusBusy, loc.T(i18n.ContactBusy)
	case domain.PresenceAway:
		return kit.StatusAway, loc.T(i18n.ContactAway)
	case domain.PresenceOffline:
		return kit.StatusOffline, loc.T(i18n.ContactOffline)
	case domain.PresenceRinging:
		// busy-like colour; the ring-and-dot glyph tells it from Busy, and the word does as well
		return kit.StatusRinging, loc.P(i18n.PickupRinging)
	case domain.PresenceInCall:
		return kit.StatusBusy, loc.P(i18n.PickupInCall)
	}
	return kit.StatusNone, ""
}

// ---- call ----

// reason is why a contact cannot be called now, the same rule as the Dial screen's Call button.
func (d *Dest) reason(f shell.Frame, loc i18n.Localizer, address string) domain.Option[string] {
	s := f.Snap.State
	return present.CallDisabledReason(loc, s.Engine, len(s.Profiles) > 0, len(s.DialableProfiles()) > 0, address, d.placing, len(s.LiveCalls()))
}

// call places the call once, on the account the dial rules choose; the dial draft is not touched and no tone is sent. A refusal
// or a failure stays here as a line; success shows Calls.
func (d *Dest) call(f shell.Frame, c ccontacts.Contact) {
	if d.placing || d.busy {
		return
	}
	loc := d.svc.Loc()
	d.callErr, d.callRefusal, d.notice = domain.None[domain.PresentableError](), "", ""
	if r, ok := d.reason(f, loc, c.Address).Get(); ok {
		d.callRefusal = r
		return
	}
	d.placing = true
	d.svc.PlaceDialCall(present.Destination(c.Address), domain.None[domain.UUID](), d.placed(loc))
}

// ---- delete ----

func (d *Dest) askDelete(c ccontacts.Contact, byButton bool) {
	if d.busy || d.ringing() { // a ringing call's card is never covered by the question
		return
	}
	d.delTarget, d.delOpen, d.delByButton = c, true, byButton
	d.err, d.notice = nil, ""
}

// confirmDelete deletes the contact the dialog names. While the book is busy with something else the dialog stays open (the
// Delete button is disabled then, and this is the guard behind it): a confirmation that closes the dialog and does nothing would
// tell the user the contact is gone.
func (d *Dest) confirmDelete(loc i18n.Localizer) {
	id, byButton := d.delTarget.ID, d.delByButton
	if d.busy {
		return
	}
	d.write(func(e *app.Env) error { return e.Contacts.Delete(id) }, func(err error) {
		if err != nil {
			d.err = err
			return
		}
		d.notice = loc.T(i18n.ContactDeleted)
		d.noticeUntil = time.Time{}
		if d.sel == domain.Some(id) {
			d.sel, d.detailOpen = domain.None[ccontacts.Uuid](), false
		}
		if byButton {
			// the Delete button of the detail is gone with the contact: the keyboard goes to the row now at its index
			d.wantListFocus = true // asked of the list in the frame that builds it
		}
	})
	d.delOpen = false
}

// ---- import and export ----

func (d *Dest) startImport(loc i18n.Localizer) {
	if d.picking || d.busy || !d.loaded {
		return
	}
	d.picking = true
	d.pickGen++
	gen := d.pickGen
	d.picker.Open(tr(loc, strImportTitle), tr(loc, strCsvFilter), func(path string, err error) {
		if gen != d.pickGen {
			return
		}
		d.picking = false
		switch {
		case err != nil:
			d.err = ccontacts.ContactsError{Kind: ccontacts.KindStorage, Detail: err.Error()}
		case path != "":
			d.importPath(loc, path)
		}
	})
}

// importPath reads the file (bounded) and imports it atomically: the whole file is checked before the book changes.
func (d *Dest) importPath(loc i18n.Localizer, path string) {
	var sum ccontacts.ImportSummary
	d.write(func(e *app.Env) error {
		text, err := ccontacts.ReadCSV(path)
		if err != nil {
			return err
		}
		sum, err = e.Contacts.ImportCSV(text)
		return err
	}, func(err error) {
		if err != nil {
			d.err = err
			return
		}
		d.notice = loc.Tr(i18n.ContactsImported, i18n.A("imported", sum.Imported), i18n.A("skipped", sum.Skipped))
		d.noticeUntil = time.Time{}
	})
}

func (d *Dest) startExport(loc i18n.Localizer) {
	if d.picking || d.busy || !d.loaded {
		return
	}
	d.picking = true
	d.pickGen++
	gen := d.pickGen
	d.picker.Save(tr(loc, strExportTitle), exportName, tr(loc, strCsvFilter), func(path string, err error) {
		if gen != d.pickGen {
			return
		}
		d.picking = false
		switch {
		case err != nil:
			d.err = ccontacts.ContactsError{Kind: ccontacts.KindStorage, Detail: err.Error()}
		case path != "":
			d.exportPath(loc, path)
		}
	})
}

// exportPath writes the book as CSV; the file of the app's own book is refused (the model's own check).
func (d *Dest) exportPath(loc i18n.Localizer, path string) {
	d.write(func(e *app.Env) error {
		text, err := e.Contacts.ExportCSV()
		if err != nil {
			return err
		}
		var protected *string
		if r, ok := e.ContactsRepo.(interface{ Path() (string, error) }); ok {
			if p, err := r.Path(); err == nil {
				protected = &p
			}
		}
		return ccontacts.WriteCSV(path, text, protected)
	}, func(err error) {
		if err != nil {
			d.err = err
			return
		}
		d.notice = loc.T(i18n.ContactsExported)
		d.noticeUntil = time.Time{}
	})
}

// ---- keyboard ----

// Shortcuts are the keyboard shortcuts of Contacts: Mod+F searches, Mod+N adds a contact, Delete asks to delete the contact of the
// row and Mod+C copies its number, both only while the list has the keyboard focus (a Delete typed in a field is the field's).
// Enter on a row calls and needs no shortcut (the list's own).
func (d *Dest) Shortcuts(os kit.OS, loc i18n.Localizer) []shell.Shortcut {
	mod, modName := ui.Ctrl, "Ctrl"
	if os == kit.Darwin {
		mod, modName = ui.Super, "Cmd"
	}
	del, delCap := ui.KeyDelete, tr(loc, strKeyCapDelete)
	if os == kit.Darwin {
		del = ui.KeyBackspace // the Delete key of a Mac keyboard deletes backwards
	}
	return []shell.Shortcut{
		{Mods: mod, Key: ui.KeyF, Caps: []string{modName, "F"}, Label: tr(loc, strShortcutSearch), New: true, Run: func() { d.FocusSearch() }},
		{Mods: mod, Key: ui.KeyN, Caps: []string{modName, "N"}, Label: tr(loc, strShortcutNew), New: true, Run: func() { d.AddContact() }},
		{Mods: 0, Key: del, Caps: []string{delCap}, Label: tr(loc, strShortcutDelete), New: true, Run: d.deleteSelected},
		{Mods: mod, Key: ui.KeyC, Caps: []string{modName, "C"}, Label: tr(loc, strShortcutCopy), New: true, Run: d.copySelected},
	}
}

// FocusSearch moves the keyboard to the search field (Mod+F). Behind a form there is no field: it does nothing.
func (d *Dest) FocusSearch() bool {
	if d.svc.Frame().Compact() && d.ShowsDetail() {
		return false // the field is not on screen
	}
	d.focusSearch = true
	d.searchGen++
	return true
}

// AddContact opens the empty form (Mod+N, the Add button): not while the book is busy, not loaded or a file is being chosen. It
// reports whether the form is open now.
func (d *Dest) AddContact() bool {
	d.openForm(domain.None[ccontacts.Contact]())
	return d.form != nil
}

// New is AddContact for the window's Mod+N (shell.Newer).
func (d *Dest) New() bool { return d.AddContact() }

// CanLeave implements shell.Leaver: a form with changes is never dropped by a move of the window. It asks the discard question and
// goes on (proceed) only if the user discards.
func (d *Dest) CanLeave(proceed func()) bool {
	if d.form == nil || !d.form.dirty() {
		return true
	}
	d.form.leave, d.form.discard = proceed, true
	return false
}

// ForgetMove implements shell.MoveForgetter: the question closes unanswered and the move that waited for it never runs.
func (d *Dest) ForgetMove() { d.keepEditing() }

// keepEditing closes the discard question and keeps the form; a move that waited for it is forgotten.
func (d *Dest) keepEditing() {
	if d.form != nil {
		d.form.discard, d.form.leave = false, nil
	}
}

// noticeRinging answers a call that has just started to ring: its card must never be hidden behind a question of this destination,
// so the questions close and take their safe answer (the contact is kept, the changes are kept). Edge triggered: a ringing call that
// was not ringing in the previous snapshot.
func (d *Dest) noticeRinging(f shell.Frame) {
	now := map[domain.CallID]bool{}
	fresh := false
	for _, c := range f.Snap.State.LiveCalls() {
		if c.State != domain.CallIncoming {
			continue
		}
		now[c.ID] = true
		fresh = fresh || !d.ringSeen[c.ID]
	}
	d.ringSeen = now
	nowH := map[string]bool{}
	for _, h := range vm.HandoffRinging(f.Snap.Handoff) {
		nowH[h] = true
		fresh = fresh || !d.handoffSeen[h]
	}
	d.handoffSeen = nowH
	if fresh {
		d.delOpen, d.delWasOpen, d.refocusDelete, d.wantListFocus = false, false, false, false
		d.keepEditing()
	}
}

// ringing reports whether a call or incoming handoff rings in the frame's state.
func (d *Dest) ringing() bool {
	f := d.svc.Frame()
	if len(vm.HandoffRinging(f.Snap.Handoff)) > 0 {
		return true
	}
	for _, c := range f.Snap.State.LiveCalls() {
		if c.State == domain.CallIncoming {
			return true
		}
	}
	return false
}

func (d *Dest) selectedContact() (ccontacts.Contact, bool) {
	id, ok := d.sel.Get()
	if !ok {
		return ccontacts.Contact{}, false
	}
	return d.contact(id).Get()
}

// deleteSelected is the Delete key: it asks first, once per PRESS (a held key repeats, and would ask again as soon as a dialog
// was answered).
func (d *Dest) deleteSelected() {
	if d.ctx != nil && d.ctx.ShortcutRepeated() {
		return
	}
	if !d.listFocus || d.form != nil || d.delOpen {
		return
	}
	if c, ok := d.selectedContact(); ok {
		d.askDelete(c, false)
	}
}

func (d *Dest) copySelected() {
	if !d.listFocus || d.form != nil || d.delOpen {
		return
	}
	if c, ok := d.selectedContact(); ok {
		d.pendingCopy = c.Address
	}
}

// groupOf is the heading letter of a contact (an initial that is not a letter falls under "#").
func groupOf(c ccontacts.Contact) string {
	for _, r := range strings.TrimSpace(c.Name) {
		if unicode.IsLetter(r) {
			return string(unicode.ToUpper(r))
		}
		break
	}
	return "#"
}

// headings returns the heading of the group every row opens ("" for a row in the group of the one above), cached for the rows.
func (d *Dest) headings() []string {
	if d.groups != nil && d.groupsFor == d.rowsVer && len(d.groups) == len(d.rows) {
		return d.groups
	}
	out := make([]string, len(d.rows))
	prev := ""
	for i, c := range d.rows {
		if g := groupOf(c); g != prev {
			out[i], prev = g, g
		}
	}
	d.groups, d.groupsFor = out, d.rowsVer
	return out
}

// Rows is the number of rows the view built since the destination was made (for tests).
func (d *Dest) Rows() int { return d.built }

var (
	_ shell.Destination   = (*Dest)(nil)
	_ shell.Leaver        = (*Dest)(nil)
	_ shell.SearchFocuser = (*Dest)(nil)
	_ shell.Newer         = (*Dest)(nil)
)

// placed is the answer of a call placed from the list: a failure stays here as a line, success shows Calls.
func (d *Dest) placed(loc i18n.Localizer) func(domain.CallID, error) {
	return func(_ domain.CallID, err error) {
		d.placing = false
		if err != nil {
			p, ok := intents.Presentable(err)
			if !ok {
				p = domain.NewPresentableError(loc.T(i18n.ActionPlaceCall), err.Error())
			}
			d.callErr = domain.Some(p)
			return
		}
		d.svc.Go(shell.DestCalls)
	}
}

// pickup is the action of a ringing contact (vm.PickupActionOf): an ordinary outgoing call on the account of the presence
// subscription to "<code><extension>", once per press (the placing guard of "call"), shown as a call with the contact. Whatever
// the call does, it does as any call: a failure or an end without an answer is the usual call-failure presentation.
func (d *Dest) pickup(f shell.Frame, c ccontacts.Contact, a vm.PickupAction) {
	if d.placing || d.busy || !a.Shown {
		return
	}
	loc := d.svc.Loc()
	d.callErr, d.callRefusal, d.notice = domain.None[domain.PresentableError](), "", ""
	if r, ok := d.reason(f, loc, a.Dial).Get(); ok {
		d.callRefusal = r
		return
	}
	d.placing = true
	name := present.Sanitize(c.Name, present.RemoteNameLimit)
	d.svc.PlacePartyCall(present.Destination(a.Dial), domain.Some(a.Account), vm.PickupParty(loc, name, a.Extension), d.placed(loc))
}

// pickupOf is the pickup action of a contact now: its presence, the account its subscription belongs to and the frame's state.
func (d *Dest) pickupOf(f shell.Frame, c ccontacts.Contact) vm.PickupAction {
	if !d.presKeyOK || !d.watching {
		return vm.PickupAction{}
	}
	state, ok := d.avail[c.ID]
	if !ok {
		return vm.PickupAction{}
	}
	return vm.PickupActionOf(f.Snap.State, f.Snap.PickupCodes, f.Snap.PickupAlone, d.presKey.account, state, c.Address)
}
