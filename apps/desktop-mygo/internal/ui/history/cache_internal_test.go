package history

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/shell"
)

// The rows and the day headings are texts of a language: a change of language shows in them at the next frame, not at the next
// change of the data.
func TestLanguageChangeRebuildsTheRowsAndHeadings(t *testing.T) {
	const noon = int64(1741780800)
	d := New(nil, WithUTCOffset(func(domain.Timestamp) int32 { return 0 }))
	d.data = data{loaded: true, entries: []domain.HistoryEntry{
		{ID: 1, Direction: domain.DirectionIncoming, Missed: true, RemoteURI: "sip:bob@sip.example.org", RemoteDisplay: "Bob", StartedAt: domain.Some(domain.TimestampFromSecs(noon - 3600))},
	}}
	f := shell.Frame{Now: domain.TimestampFromSecs(noon)}
	en := i18n.NewLocalizer(i18n.LanguageFor("en"))
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))

	a := d.items(en, f)
	if len(a) != 1 || a[0].heading != "Today" || a[0].p.Label != "Missed" {
		t.Fatalf("english: %+v", a)
	}
	b := d.items(fr, f)
	if len(b) != 1 || b[0].heading != "Aujourd’hui" {
		t.Fatalf("a change of language did not rebuild the headings: %q", b[0].heading)
	}
	if b[0].p.Label == a[0].p.Label || b[0].p.Label != "Manqué" {
		t.Fatalf("a change of language did not rebuild the rows: %q", b[0].p.Label)
	}
	// same language, same data: still built once
	if c := d.items(fr, f); &c[0] != &b[0] {
		t.Error("the rows were built again with nothing changed")
	}
}
