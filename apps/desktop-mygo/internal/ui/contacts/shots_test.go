package contacts_test

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/kit/kittest"
)

// bigBook is an address book that looks like a real one: several letters, long names and addresses, an accent.
func bigBook() []ccontacts.ContactDraft {
	return []ccontacts.ContactDraft{
		{Name: "Alice Martin", Address: "602", Email: "alice.martin@example.org", Notes: "Reception desk, floor 2.\nReachable until 18:00."},
		{Name: "Alina Roy", Address: "710"},
		{Name: "Amélie Lefèvre-Hautmont", Address: "sip:amelie.lefevre-hautmont@sip.example-company.org"},
		{Name: "Bob Durand", Address: "sip:b@sip.example.org", Email: "bob@example.org"},
		{Name: "Carl Dupont", Address: "+33611223344"},
		{Name: "Chloé Bernard", Address: "1004"},
		{Name: "Dave Noel", Address: "999"},
		{Name: "Élodie Faure", Address: "1003", Email: "elodie@example.com"},
		{Name: "Zoé Petit", Address: "+442071234567"},
	}
}

// watched gives the first contacts an availability, as the server's notifications would.
func (e *env) watched() {
	h := e.h
	h.Fake.Submit(func(en *app.Env) {
		for i, st := range []domain.PresenceState{domain.PresenceAvailable, domain.PresenceBusy, domain.PresenceAway, domain.PresenceOffline} {
			e.pres.Apply(en.Store, domain.NewPresenceEvent(domain.PresenceID(i+1), e.a, st, "sip:x@sip.example.org", 200, ""))
		}
	})
	h.Fake.RunLanes()
	h.Fake.BumpPresence() // the core publishes Snapshot.PresenceRevision after it folded the event into the watches
	h.Settle()
}

type shotState struct {
	name  string
	heavy bool
	setup func(t *testing.T, lang string, w int, dark bool) *env
}

func texts(lang string) (add, importCSV, search, name, address, email, rowAlice string) {
	if lang == "fr" {
		return "Ajouter", "Importer un CSV…", "Rechercher un contact", "Nom", "Numéro de téléphone ou adresse SIP", "E-mail (facultatif)", "Alice Martin, 602, Disponible"
	}
	return "Add contact", "Import CSV…", "Search contacts", "Name", "Phone number or SIP address", "Email (optional)", "Alice Martin, 602, Available"
}

var shotStates = []shotState{
	{name: "contacts-list", setup: func(t *testing.T, lang string, w int, dark bool) *env {
		e := open(t, lang, w, 800, dark, bigBook()...)
		e.watched()
		return e
	}},
	{name: "contacts-search", setup: func(t *testing.T, lang string, w int, dark bool) *env {
		e := open(t, lang, w, 800, dark, bigBook()...)
		e.watched()
		_, _, search, _, _, _, _ := texts(lang)
		e.h.Click(search)
		e.h.Type("al")
		e.h.Settle()
		return e
	}},
	{name: "contacts-detail", setup: func(t *testing.T, lang string, w int, dark bool) *env {
		e := open(t, lang, w, 800, dark, bigBook()...)
		e.watched()
		_, _, _, _, _, _, row := texts(lang)
		e.h.Click(row)
		return e
	}},
	{name: "contacts-edit-with-errors", heavy: true, setup: func(t *testing.T, lang string, w int, dark bool) *env {
		e := open(t, lang, w, 800, dark, bigBook()...)
		add, _, _, name, address, email, _ := texts(lang)
		e.h.Click(add)
		clickField(e.h, name)
		e.h.Type("Zed")
		for i := 0; i < 3; i++ {
			e.h.Key(0, ui.KeyBackspace) // a name typed and emptied
		}
		clickField(e.h, address)
		e.h.Type("a b")
		clickField(e.h, email)
		e.h.Type("zed example.org")
		e.h.Elapse(100)
		return e
	}},
	{name: "contacts-import-result", heavy: true, setup: func(t *testing.T, lang string, w int, dark bool) *env {
		e := open(t, lang, w, 800, dark, bigBook()...)
		e.watched()
		_, imp, _, _, _, _, _ := texts(lang)
		e.pick.openPath = fixture(t, "portable.csv")
		e.h.Click(imp)
		e.h.Settle()
		return e
	}},
	{name: "contacts-selected", setup: func(t *testing.T, lang string, w int, dark bool) *env {
		e := open(t, lang, w, 800, dark, bigBook()...)
		e.watched()
		_, _, _, _, _, _, row := texts(lang)
		e.h.Click(row)
		return e
	}},
	{name: "contacts-show-more", setup: func(t *testing.T, lang string, w int, dark bool) *env {
		e := open(t, lang, w, 800, dark, many(120)...)
		e.h.TT.Scroll(float32(min(w/2, 250)), 400, 0, 100000) // the end of the first page, with the button under it
		e.h.Elapse(800)
		return e
	}},
	{name: "contacts-empty", setup: func(t *testing.T, lang string, w int, dark bool) *env { return open(t, lang, w, 800, dark) }},
}

type shot struct {
	dark  bool
	lang  string
	width int
}

func (s shot) name(state string) string {
	th := "light"
	if s.dark {
		th = "dark"
	}
	return fmt.Sprintf("screen-%s-%s-%s-%d", state, th, s.lang, s.width)
}

func shotsOf(heavy bool) []shot {
	out := []shot{{false, "fr", 360}, {false, "fr", 1040}, {true, "fr", 760}}
	if heavy {
		out = append(out, shot{false, "en", 480})
	}
	return out
}

// TestScreenshots draws the Contacts states (PNG files when DRINGGPHONE_SNAPSHOTS is set) and audits every one for unnamed
// controls.
func TestScreenshots(t *testing.T) {
	for _, st := range shotStates {
		for _, sh := range shotsOf(st.heavy) {
			t.Run(sh.name(st.name), func(t *testing.T) {
				e := st.setup(t, sh.lang, sh.width, sh.dark)
				e.h.Settle()
				kittest.Snapshot(t, e.h.TT, sh.name(st.name))
				kittest.AssertAllNamed(t, e.h.TT)
			})
		}
	}
}
