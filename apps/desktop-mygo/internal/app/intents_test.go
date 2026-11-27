package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/realtime"
)

func await[T any](t *testing.T, start func(func(T))) T {
	t.Helper()
	ch := make(chan T, 1)
	start(func(v T) { ch <- v })
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatal("no result")
		var z T
		return z
	}
}

// Contacts: CRUD, search, CSV export and import through the queue; the address book file lives in the identity's data
// folder and the export refuses to overwrite it.
func TestContactsThroughTheQueue(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	type cr struct {
		d   ContactsData
		err error
	}
	cd := func(start func(func(ContactsData, error))) cr {
		return await(t, func(f func(cr)) { start(func(d ContactsData, err error) { f(cr{d, err}) }) })
	}
	if r := cd(c.ContactsLoad); r.err != nil || !r.d.Loaded || len(r.d.Contacts) != 0 {
		t.Fatalf("load: %+v", r)
	}
	r := cd(func(f func(ContactsData, error)) {
		c.ContactCreate(contacts.ContactDraft{Name: "Ada", Address: "sip:ada@example.com"}, f)
	})
	if r.err != nil || len(r.d.Contacts) != 1 {
		t.Fatalf("create: %+v", r)
	}
	id := r.d.Contacts[0].ID
	r = cd(func(f func(ContactsData, error)) {
		c.ContactUpdate(id, contacts.ContactDraft{Name: "Ada L.", Address: "sip:ada@example.com"}, f)
	})
	if r.err != nil || r.d.Contacts[0].Name != "Ada L." {
		t.Fatalf("update: %+v", r)
	}
	if got := await(t, func(f func([]contacts.Contact)) { c.ContactsSearch("ada", f) }); len(got) != 1 {
		t.Errorf("search: %v", got)
	}
	if got := await(t, func(f func([]contacts.Contact)) { c.ContactsSearch("zzz", f) }); len(got) != 0 {
		t.Errorf("search: %v", got)
	}
	file := filepath.Join(h.core.Locations().DataDirectory, contacts.FileName)
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the address book is not in the identity's folder: %v", err)
	}
	// export: the user's file is written, the app's own data file is refused
	out := filepath.Join(t.TempDir(), "export.csv")
	if err := await(t, func(f func(error)) { c.ContactsExport(out, f) }); err != nil {
		t.Fatalf("export: %v", err)
	}
	if b, _ := os.ReadFile(out); !strings.Contains(string(b), "Ada L.") {
		t.Errorf("export: %q", b)
	}
	if err := await(t, func(f func(error)) { c.ContactsExport(file, f) }); err == nil {
		t.Error("the export overwrote the app's own address book")
	}
	// delete, then import the export back
	if r = cd(func(f func(ContactsData, error)) { c.ContactDelete(id, f) }); r.err != nil || len(r.d.Contacts) != 0 {
		t.Fatalf("delete: %+v", r)
	}
	type ir struct {
		sum contacts.ImportSummary
		d   ContactsData
		err error
	}
	imp := await(t, func(f func(ir)) {
		c.ContactsImport(out, func(s contacts.ImportSummary, d ContactsData, err error) { f(ir{s, d, err}) })
	})
	if imp.err != nil || imp.sum.Imported != 1 || len(imp.d.Contacts) != 1 {
		t.Fatalf("import: %+v", imp)
	}
	h.quit()
}

// History paging, audio selection and the presence / realtime wrappers run on the queue against the fake engine.
func TestHistoryAudioPresenceRealtime(t *testing.T) {
	h := newHarness(t)
	var rows []domain.HistoryEntry
	for i := 1; i <= 120; i++ {
		rows = append(rows, domain.HistoryEntry{ID: int64(i), RemoteURI: "sip:x@y"})
	}
	h.fe.SetHistory(rows)
	h.fe.SetDevices([]domain.AudioDevice{{ID: 0, Name: "Mic", Driver: "d", InputChannels: 1, IsDefaultInput: true}, {ID: 1, Name: "Spk", Driver: "d", OutputChannels: 2, IsDefaultOutput: true}})
	c := h.up()
	h.waitRunning()

	d := await(t, c.HistoryReload)
	if !d.Loaded || d.Total != 120 || len(d.Entries) != 50 || !d.CanLoadMore {
		t.Fatalf("history page 1: loaded=%v total=%d entries=%d more=%v", d.Loaded, d.Total, len(d.Entries), d.CanLoadMore)
	}
	d = await(t, c.HistoryLoadMore)
	if len(d.Entries) != 100 {
		t.Errorf("page 2: %d", len(d.Entries))
	}
	d = await(t, func(f func(HistoryData)) { c.HistoryDelete(d.Entries[0].ID, f) })
	if d.Total != 119 {
		t.Errorf("after delete: %d", d.Total)
	}
	d = await(t, c.HistoryClear)
	if len(d.Entries) != 0 {
		t.Errorf("after clear: %d", len(d.Entries))
	}

	a := await(t, c.AudioRead)
	if len(a.Devices) != 2 || len(a.InputChoices) == 0 {
		t.Fatalf("audio: %+v", a)
	}
	// presence: nothing watched without a dialable account, but the call runs on the queue and answers
	if s := await(t, func(f func(snap2)) { c.PresenceReconcile(nil, domain.None[domain.UUID](), true, f) }); len(s) != 0 {
		t.Errorf("presence: %v", s)
	}
	// realtime: the wrapper reaches the client
	type sv struct {
		v   realtime.View
		err error
	}
	r := await(t, func(f func(sv)) {
		c.RealtimeSelect(domain.UUIDFromUint64(1), realtime.ThisDevice, func(v realtime.View, err error) { f(sv{v, err}) })
	})
	if r.err != nil {
		t.Errorf("realtime select: %v", r.err)
	}
	c.RealtimeRefresh()
	h.quit()
	// after the quit, a late intent is answered with an error, not dropped
	late := await(t, func(f func(error)) { c.HangUp(1, f) })
	if late != ErrQueueClosed {
		t.Errorf("late intent: %v", late)
	}
}

// Under --no-os-integration there is no realtime: the wrapper says so.
func TestRealtimeWrapperWithoutRealtime(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	type sv struct{ err error }
	r := await(t, func(f func(sv)) {
		c.RealtimeSelect(domain.UUIDFromUint64(1), realtime.Automatic, func(_ realtime.View, err error) { f(sv{err}) })
	})
	if r.err == nil {
		t.Error("no error without realtime")
	}
	h.quit()
}

// Aborting a boot (the process ends before a Core exists) releases the instance server and the watchdog.
func TestBootAbortReleases(t *testing.T) {
	h := newHarness(t)
	var stopped bool
	h.deps.AfterFunc = func(time.Duration, func()) Timer { return stopFunc(func() bool { stopped = true; return true }) }
	r := h.bootWith("--watchdog", "30")
	if r.Exit {
		t.Fatal("exit")
	}
	r.Boot.Abort()
	r.Boot.Abort() // idempotent
	if !stopped || !h.mgr.Server().Closed() {
		t.Errorf("watchdog stopped %v, server closed %v", stopped, h.mgr.Server().Closed())
	}
	if _, err := r.Boot.Build(); err == nil {
		t.Error("Build after Abort")
	}
}
