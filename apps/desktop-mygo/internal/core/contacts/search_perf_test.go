package contacts

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// referenceSearch implements the original unindexed search semantics directly over raw fields
// to verify exact equivalence with the pre-normalized index.
func referenceSearch(all []Contact, query string) []Contact {
	query = rustToLower(strings.TrimSpace(query))
	number := sanitisePaste(query)
	out := []Contact{}
	for _, c := range all {
		match := query == ""
		if !match {
			for _, s := range [...]string{c.Name, c.Address, c.Email, c.Notes} {
				if strings.Contains(rustToLower(s), query) {
					match = true
					break
				}
			}
		}
		if !match && number != "" && number != query && strings.Contains(rustToLower(c.Address), number) {
			match = true
		}
		if match {
			out = append(out, c)
		}
	}
	return out
}

func TestSearchEquivalenceUnicodePhoneAndMutations(t *testing.T) {
	model, repo := newModel(t)

	assertEquiv := func(label string, queries ...string) {
		t.Helper()
		all := model.Contacts()
		for _, q := range queries {
			got := model.Search(q)
			want := referenceSearch(all, q)
			if !slices.Equal(got, want) {
				t.Fatalf("%s query %q:\n got %+v\nwant %+v", label, q, got, want)
			}
		}
	}

	// Empty book
	assertEquiv("empty", "", "   ", "alice", "+33 (1) 23")

	// Create contacts with Unicode (accented, Turkish dotted I U+0130, Greek final sigma U+03A3) and phone numbers.
	c1 := must(model.Create(ContactDraft{
		Name:    "Élodie İstanbul",
		Address: "+33 (1) 23-45",
		Email:   "Elodie@Example.ORG",
		Notes:   "Support équipe",
	}))
	c2 := must(model.Create(ContactDraft{
		Name:    "ΟΔΥΣΣΕΥΣ",
		Address: "sip:Odysseus@EXAMPLE.org",
		Email:   "odysseus@ithaca.gr",
		Notes:   "Greek Σ final sigma test",
	}))
	c3 := must(model.Create(ContactDraft{
		Name:    "Bob Smith",
		Address: "(555) 123-4567",
		Email:   "bob@example.com",
		Notes:   "Sales",
	}))

	queries := []string{
		"",
		"   \t\n ",
		"éLO",
		"i\u0307stanbul",
		"İSTANBUL",
		"οδυσσευς", // final sigma ς (U+03C2)
		"ΟΔΥΣΣΕΥΣ",
		"οδυσσευσ", // non-final sigma should NOT match final sigma
		"example.org",
		"ÉQUIPE",
		"+33 (1) 23-45",
		"(1) 23-45",
		"555-123-4567",
		"5551234567",
		"no-match-xyz",
	}
	assertEquiv("after-create", queries...)

	// Update contact and verify index updates atomically.
	must(model.Update(c1.ID, ContactDraft{
		Name:    "Zara Updated",
		Address: "+44 (20) 7946-0958",
		Email:   "zara@newdomain.io",
		Notes:   "Updated notes",
	}))
	assertEquiv("after-update", append(queries, "zara", "newdomain", "+44 (20) 7946", "élodie", "istanbul")...)

	// Import CSV and verify imported entries are indexed.
	summary := must(model.ImportCSV("name,address,email,notes\r\nCharlie,+1 (800) 555-0199,charlie@corp.test,VIP\r\n"))
	if summary.Imported != 1 {
		t.Fatalf("expected 1 imported, got %+v", summary)
	}
	assertEquiv("after-import", append(queries, "charlie", "(800) 555-0199", "vip")...)

	// Failed save rollback must leave search index unchanged.
	repo.failSave.Store(true)
	if _, err := model.Update(c3.ID, ContactDraft{Name: "Should Not Stick", Address: "999"}); err == nil {
		t.Fatal("expected save failure")
	}
	repo.failSave.Store(false)
	assertEquiv("after-failed-save", "should not stick", "bob", "555-123-4567")

	// Delete contact and verify removed from search results.
	ok(t, model.Delete(c2.ID))
	assertEquiv("after-delete", append(queries, "οδυσσευς", "odysseus", "zara", "charlie")...)

	// Reload from repository and verify index is rebuilt cleanly.
	ok(t, model.Load())
	assertEquiv("after-reload", append(queries, "zara", "charlie", "(800) 555-0199", "bob")...)
}

func make10kContactsModel(tb testing.TB) *ContactsModel {
	tb.Helper()
	repo := &MemoryContactsRepository{}
	ids := &SequentialIDs{}
	list := make([]Contact, MaxContacts)
	for i := range list {
		list[i] = Contact{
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
	m := NewContactsModel(repo, ids)
	if err := m.Load(); err != nil {
		tb.Fatal(err)
	}
	return m
}

func TestSearch10kAllocationsRegression(t *testing.T) {
	m := make10kContactsModel(t)

	for _, tc := range []struct {
		name  string
		query string
		want  int
	}{
		{"text", "contact 09999", 1},
		{"phone", "+1 (555) 000-9999", 1},
		{"nomatch", "zzzz-no-match", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(m.Search(tc.query)); got != tc.want {
				t.Fatalf("Search(%q) returned %d matches, want %d", tc.query, got, tc.want)
			}
			allocs := testing.AllocsPerRun(20, func() {
				_ = m.Search(tc.query)
			})
			if allocs >= 100 {
				t.Fatalf("Search(%q) allocated %.1f objects/op at 10,000 contacts, want < 100", tc.query, allocs)
			}
		})
	}
}

func BenchmarkContactsSearch10kText(b *testing.B) {
	m := make10kContactsModel(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = m.Search("contact 09999")
	}
}

func BenchmarkContactsSearch10kPhone(b *testing.B) {
	m := make10kContactsModel(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = m.Search("+1 (555) 000-9999")
	}
}

func BenchmarkContactsSearch10kEmpty(b *testing.B) {
	m := make10kContactsModel(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = m.Search("")
	}
}
