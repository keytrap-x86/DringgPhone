package contacts

import (
	"slices"

	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/ui/shell"
)

// Suggestions is the Dial screen's suggestion source with the availability of the contacts added: it asks the source it wraps
// and, on the UI goroutine, gives each contact suggestion the availability the Contacts screen holds for that address. Contacts
// are only watched while that screen is shown (UI-170), so a suggestion has a glyph for the contacts that are watched at that
// moment and none for the others: nothing is claimed that was not read.
type Suggestions struct {
	inner shell.SuggestionSource
	d     *Dest
}

// NewSuggestions wraps inner (shell.NewCoreSuggestions in the application) with the availability known to d.
func NewSuggestions(inner shell.SuggestionSource, d *Dest) *Suggestions {
	return &Suggestions{inner: inner, d: d}
}

// Query implements shell.SuggestionSource.
func (s *Suggestions) Query(text string, limit int, done func(string, []shell.Suggestion)) {
	s.inner.Query(text, limit, func(answered string, items []shell.Suggestion) {
		out := slices.Clone(items)
		loc := s.d.svc.Loc()
		for i := range out {
			if out[i].Kind != shell.SuggestContact {
				continue
			}
			for _, c := range s.d.rows[:min(len(s.d.rows), 64)] {
				if present.Sanitize(c.Address, 160) == out[i].Address {
					out[i].Presence, _ = s.d.status(loc, c.ID)
					break
				}
			}
		}
		done(answered, out)
	})
}

var _ shell.SuggestionSource = (*Suggestions)(nil)
