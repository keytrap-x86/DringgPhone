package contacts_test

import (
	"slices"
	"strings"
	"testing"

	"dringgphone/desktop/internal/app"
	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/ui/contacts"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
)

type retryBook struct {
	ccontacts.MemoryContactsRepository
	fail  bool
	loads int
}

func (r *retryBook) Load() ([]ccontacts.Contact, error) {
	r.loads++
	if r.fail {
		return nil, ccontacts.ContactsError{Kind: ccontacts.KindStorage, Detail: "test book unavailable"}
	}
	return r.MemoryContactsRepository.Load()
}

type bookService struct {
	shell.Services
	model *ccontacts.ContactsModel
}

func (s bookService) SlowJob(work func(*app.Env), apply func()) {
	s.Services.SlowJob(func(e *app.Env) { e.Contacts = s.model; work(e) }, apply)
}

// Failed loading never permits writes; retry loads the same repository once, and
// revisiting or unbinding the UI preserves the core-owned book without reloading.
// Parity rows: UI-167, UI-188, UI-275.
func TestBookLoadRetryAndWindowReopen(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	uitest.Office(h)
	repo := &retryBook{fail: true}
	model := ccontacts.NewContactsModel(repo, &ccontacts.SequentialIDs{})
	d := contacts.New(bookService{Services: h.Win, model: model})
	h.Win.Register(d)
	h.Win.Go(shell.DestContacts)
	h.Settle()
	if !h.Has("Try again") || !h.Has("test book unavailable") {
		t.Fatalf("failure not explained: %v", h.TT.Texts())
	}
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleButton && (strings.HasPrefix(a.Name, "Add contact") || strings.HasPrefix(a.Name, "Import") || strings.HasPrefix(a.Name, "Export")) && !a.Disabled {
			t.Fatalf("write allowed before load: %+v", a)
		}
	}
	repo.fail = false
	h.Click("Try again")
	h.Settle()
	if repo.loads != 2 || !model.Loaded() {
		t.Fatalf("retry loads=%d loaded=%v", repo.loads, model.Loaded())
	}
	h.Fake.Submit(func(*app.Env) {
		if _, err := model.Create(alice()); err != nil {
			t.Error(err)
		}
	})
	h.Fake.RunLanes()
	h.Win.Go(shell.DestDial)
	h.Settle()
	h.Win.Go(shell.DestContacts)
	h.Settle()
	if !h.Has("Alice Martin") {
		t.Fatalf("created row absent: %v", h.TT.Texts())
	}
	before := model.Contacts()
	h.Win.Unbind()
	h.Win.Bind(h.Fake.Window())
	h.Settle()
	if !h.Has("Alice Martin") || !slices.Equal(before, model.Contacts()) || repo.loads != 2 {
		t.Fatalf("reopen lost/reloaded book: loads=%d rows=%v", repo.loads, model.Contacts())
	}
}

// Unknown presence is a status, never a call-placement prerequisite.
// Parity rows: UI-171.
func TestUnknownPresenceStillAllowsCalling(t *testing.T) {
	e := open(t, "en", 1040, 800, false, alice())
	h := e.h
	if h.Has("Available") || h.Has("Busy") {
		t.Fatalf("unexpected server presence: %v", h.TT.Texts())
	}
	h.Click("Call Alice Martin")
	h.Lanes()
	if !slices.Contains(h.Fake.Asked(), "place 602") {
		t.Fatalf("unknown contact cannot be called: %v", h.Fake.Asked())
	}
}

// An old answer cannot replace a newer visit's presence snapshot, even when it
// arrives after that newer result is already shown.
// Parity rows: UI-043 (latest-result rule; app owns event filtering).
func TestPresenceAnswerFromPreviousVisitCannotReplaceCurrentStatus(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	account := uitest.Office(h)
	svc := &holdSvc{Services: h.Win}
	pres := &intents.ContactsPresence{}
	d := contacts.New(svc, contacts.WithPresence(func(*app.Env) *intents.ContactsPresence { return pres }))
	h.Win.Register(d)
	h.Fake.SetContacts(alice())
	h.Win.Go(shell.DestContacts)
	h.Settle()
	svc.hold = true
	h.Fake.BumpPresence()
	h.Step()
	h.Fake.RunLanes()
	h.Fake.PumpUI()
	svc.hold = false
	if len(svc.held) != 1 {
		t.Fatal("old presence result was not held")
	}
	h.Win.Go(shell.DestDial)
	h.Settle()
	h.Win.Go(shell.DestContacts)
	h.Settle()
	h.Fake.Submit(func(e *app.Env) {
		pres.Apply(e.Store, domain.NewPresenceEvent(2, account, domain.PresenceAvailable, "sip:602@sip.example.org", 200, ""))
	})
	h.Fake.RunLanes()
	h.Fake.BumpPresence()
	h.Settle()
	if !h.Has("Alice Martin, 602, Available") {
		t.Fatalf("new visit not available: %v", h.TT.Texts())
	}
	svc.held[0]()
	h.Step()
	if !h.Has("Alice Martin, 602, Available") {
		t.Fatal("old unknown answer replaced current availability")
	}
}
