package contacts

import "testing"

// new (review MINOR-1): invalid UTF-8 is rejected with the field's own error kind, in Create and Update.
func TestInvalidUTF8IsRejectedInEveryField(t *testing.T) {
	bad := "x\xffy"
	good := ContactDraft{Name: "Alice", Address: "1001", Email: "a@b.c", Notes: "n"}
	cases := []struct {
		field string
		mod   func(*ContactDraft)
		want  ErrorKind
	}{
		{"name", func(d *ContactDraft) { d.Name = bad }, KindInvalidName},
		{"address", func(d *ContactDraft) { d.Address = bad }, KindInvalidAddress},
		{"email", func(d *ContactDraft) { d.Email = bad }, KindInvalidEmail},
		{"notes", func(d *ContactDraft) { d.Notes = bad }, KindInvalidNotes},
	}
	for _, c := range cases {
		model := NewContactsModel(&MemoryContactsRepository{}, &SequentialIDs{})
		ok(t, model.Load())
		existing := must(model.Create(good))
		draft := good
		c.mod(&draft)
		if _, err := model.Create(draft); !IsKind(err, c.want) {
			t.Errorf("Create %s: %v", c.field, err)
		}
		if _, err := model.Update(existing.ID, draft); !IsKind(err, c.want) {
			t.Errorf("Update %s: %v", c.field, err)
		}
		if got := model.Contacts(); len(got) != 1 || got[0] != existing {
			t.Errorf("%s: book changed: %v", c.field, got)
		}
	}
}

// sharedRepository hands out its internal slice, as a careless repository might.
type sharedRepository struct{ data []Contact }

func (r *sharedRepository) Load() ([]Contact, error) { return r.data, nil }
func (r *sharedRepository) Save(c []Contact) error   { r.data = c; return nil }

// new (review MINOR-1): Load sorts a copy, never the repository's own slice.
func TestLoadDoesNotMutateTheRepositorySlice(t *testing.T) {
	a := Contact{ID: Uuid{15: 1}, Name: "Zed", Address: "1001"}
	b := Contact{ID: Uuid{15: 2}, Name: "Alice", Address: "1002"}
	repo := &sharedRepository{data: []Contact{a, b}}
	model := NewContactsModel(repo, &SequentialIDs{})
	ok(t, model.Load())
	if got := model.Contacts(); got[0].Name != "Alice" {
		t.Errorf("model not sorted: %v", got)
	}
	if repo.data[0] != a || repo.data[1] != b {
		t.Errorf("repository slice was reordered: %v", repo.data)
	}
}

// new: pins the lowercase mapping where Rust's and Go's Unicode tables or special cases could differ (the Rust
// std lowercases per character, with U+0130 and the final-sigma rule). A Unicode-version skew shows up here.
func TestRustToLowerPinnedCodePoints(t *testing.T) {
	cases := []struct{ in, want string }{
		{"İ", "i̇"}, // İ -> i + combining dot above
		{"İİ", "i̇i̇"},
		{"ΑΣ", "ας"},             // final sigma
		{"ΑΣ.", "ας."},           // followed by case-ignorable punctuation only
		{"ΑΣΑ", "ασα"},           // medial
		{"Σ", "σ"},               // alone: not preceded by a cased letter
		{"ΑΣ Β", "ας β"},         // word boundary
		{"A\u00ADΣ", "a\u00ADς"}, // soft hyphen is case-ignorable
		{"ΑΣ́", "ας́"},           // combining accent after
		{"ẞ", "ß"},               // capital sharp s
		{"Ⅰ", "ⅰ"},               // Roman numeral one
		{"ϴ", "θ"},               // capital theta symbol
		{"ǅ", "ǆ"},               // titlecase digraph
		{"Ᲊ", "ᲊ"},               // Cyrillic tje, Unicode 16
		{"Ა", "ა"},               // Georgian Mtavruli
	}
	for _, c := range cases {
		if got := rustToLower(c.in); got != c.want {
			t.Errorf("rustToLower(%+q) = %+q, want %+q", c.in, got, c.want)
		}
	}
}
