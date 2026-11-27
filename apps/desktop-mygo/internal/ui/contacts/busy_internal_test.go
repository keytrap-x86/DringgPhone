package contacts

import (
	"testing"

	"dringgphone/desktop/internal/app"
	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/shell"
)

// jobSvc is the services of a Dest that only queues the jobs of the slow lane: a test decides when each answer comes back.
type jobSvc struct {
	shell.Services
	jobs []func() // the apply of each queued job, in order
}

func (s *jobSvc) SlowJob(_ func(*app.Env), apply func()) { s.jobs = append(s.jobs, apply) }

// A Delete confirmed while the book is busy with another operation does not close the dialog and do nothing: the dialog stays, so
// the contact is not taken for deleted, and the confirmation works once the book is free.
func TestConfirmDeleteWhileBusyKeepsTheDialogOpen(t *testing.T) {
	loc := i18n.NewLocalizer(i18n.LanguageFor("en"))
	svc := &jobSvc{}
	d := New(svc)
	d.delTarget = ccontacts.Contact{ID: ccontacts.Uuid{1}, Name: "Bob", Address: "1"}
	d.delOpen = true
	if !d.write(func(*app.Env) error { return nil }, func(error) {}) { // something else is being written
		t.Fatal("the book was busy before anything started")
	}
	d.confirmDelete(loc)
	if !d.delOpen {
		t.Fatal("the dialog closed on a confirmation that did nothing")
	}
	if len(svc.jobs) != 1 {
		t.Fatalf("%d jobs: a delete was queued behind the running write", len(svc.jobs))
	}
	svc.jobs[0]() // the write is done and shown
	d.confirmDelete(loc)
	if d.delOpen || len(svc.jobs) != 2 {
		t.Fatalf("once the book is free the delete goes: open %v, jobs %d", d.delOpen, len(svc.jobs))
	}
}
