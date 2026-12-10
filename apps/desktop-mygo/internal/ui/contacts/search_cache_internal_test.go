package contacts

import (
	"fmt"
	"reflect"
	"testing"

	"dringgphone/desktop/internal/app"
	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/ui/shell"
)

// syncJobSvc executes SlowJob work immediately on the supplied Env and collects apply callbacks.
type syncJobSvc struct {
	shell.Services
	env *app.Env
}

func (s *syncJobSvc) SlowJob(work func(*app.Env), apply func()) {
	work(s.env)
	apply()
}

func make10kEnv(tb testing.TB) *app.Env {
	tb.Helper()
	repo := &ccontacts.MemoryContactsRepository{}
	ids := &ccontacts.SequentialIDs{}
	list := make([]ccontacts.Contact, ccontacts.MaxContacts)
	for i := range list {
		list[i] = ccontacts.Contact{
			ID:      ids.NewUUID(),
			Name:    fmt.Sprintf("Contact %05d", i),
			Address: fmt.Sprintf("+1555%07d", i),
			Email:   fmt.Sprintf("user%05d@example.org", i),
			Notes:   fmt.Sprintf("Department %d notes", i%100),
		}
	}
	if err := repo.Save(list); err != nil {
		tb.Fatal(err)
	}
	model := ccontacts.NewContactsModel(repo, ids)
	if err := model.Load(); err != nil {
		tb.Fatal(err)
	}
	return &app.Env{Contacts: model}
}

func TestSearchDoesNotRebuildByAddressAndMutationsDo(t *testing.T) {
	repo := &ccontacts.MemoryContactsRepository{}
	ids := &ccontacts.SequentialIDs{}
	model := ccontacts.NewContactsModel(repo, ids)
	if err := model.Load(); err != nil {
		t.Fatal(err)
	}
	alice, err := model.Create(ccontacts.ContactDraft{Name: "Alice", Address: "+33 (1) 23-45"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.Create(ccontacts.ContactDraft{Name: "Bob", Address: "sip:bob@example.org"}); err != nil {
		t.Fatal(err)
	}

	svc := &syncJobSvc{env: &app.Env{Contacts: model}}
	d := New(svc)
	d.load(false)

	if !d.loaded || d.total != 2 {
		t.Fatalf("after load: loaded=%v total=%d", d.loaded, d.total)
	}
	if d.byAddress[present.Sanitize(alice.Address, 160)] != alice.ID {
		t.Fatalf("byAddress missing Alice after load: %+v", d.byAddress)
	}
	ptrBefore := reflect.ValueOf(d.byAddress).Pointer()

	// Multiple searches must not rebuild or replace d.byAddress.
	for _, tc := range []struct {
		query string
		want  int
	}{
		{"ali", 1},
		{"(1) 23-45", 1},
		{"zzzz", 0},
		{"", 2},
	} {
		d.query = tc.query
		d.search()
		if len(d.rows) != tc.want {
			t.Fatalf("search(%q) rows=%d, want %d", tc.query, len(d.rows), tc.want)
		}
		if d.total != 2 || !d.loaded {
			t.Fatalf("search(%q) mutated book metadata: total=%d loaded=%v", tc.query, d.total, d.loaded)
		}
		if got := reflect.ValueOf(d.byAddress).Pointer(); got != ptrBefore {
			t.Fatalf("search(%q) rebuilt d.byAddress map (ptr %x != %x)", tc.query, got, ptrBefore)
		}
	}

	// Book mutations via d.write must atomically replace d.byAddress and update d.total.
	var created ccontacts.Contact
	d.write(func(e *app.Env) error {
		var err error
		created, err = e.Contacts.Create(ccontacts.ContactDraft{Name: "Carol", Address: "700"})
		return err
	}, func(err error) {
		if err != nil {
			t.Fatalf("create failed: %v", err)
		}
	})
	if d.total != 3 {
		t.Fatalf("after create: total=%d, want 3", d.total)
	}
	ptrAfterCreate := reflect.ValueOf(d.byAddress).Pointer()
	if ptrAfterCreate == ptrBefore {
		t.Fatal("d.write did not replace d.byAddress with a new immutable map")
	}
	if d.byAddress[present.Sanitize(created.Address, 160)] != created.ID {
		t.Fatalf("byAddress missing Carol after create: %+v", d.byAddress)
	}
}

func TestSnapSearch10kAllocationsRegression(t *testing.T) {
	env := make10kEnv(t)
	for _, tc := range []struct {
		name  string
		query string
		want  int
	}{
		{"text", "contact 09999", 1},
		{"phone", "+1 (555) 000-9999", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(snapSearch(env, tc.query)); got != tc.want {
				t.Fatalf("snapSearch(%q) returned %d, want %d", tc.query, got, tc.want)
			}
			allocs := testing.AllocsPerRun(20, func() {
				_ = snapSearch(env, tc.query)
			})
			if allocs >= 100 {
				t.Fatalf("snapSearch(%q) allocated %.1f objects/op at 10,000 contacts, want < 100", tc.query, allocs)
			}
		})
	}
}

func BenchmarkSnapFull10kText(b *testing.B) {
	env := make10kEnv(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = snap(env, "contact 09999")
	}
}

func BenchmarkSnapSearch10kText(b *testing.B) {
	env := make10kEnv(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = snapSearch(env, "contact 09999")
	}
}

func BenchmarkSnapSearch10kPhone(b *testing.B) {
	env := make10kEnv(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = snapSearch(env, "+1 (555) 000-9999")
	}
}
