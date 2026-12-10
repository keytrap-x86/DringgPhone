package contacts

import (
	"slices"

	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/ui/shell"
)

// Suggestions is the Dial screen's suggestion source with the availability of the contacts added: it asks the source it wraps
// (which searches the whole address book on the slow lane) and gives each contact suggestion the availability the Contacts screen
// holds for that address. Contacts are only watched while that screen is shown (UI-170), so a suggestion has a glyph for the
// contacts that are watched at that moment and none for the others: nothing is claimed that was not read. Before the Contacts
// screen was ever shown nothing is watched and the suggestions pass through as they are.
//
// Which contact an address belongs to is looked up in the WHOLE book (as the last job of the lane showed it), not in the list the
// Contacts search currently shows. The wrapper reads the screen's state at the call of Query, which runs on the UI goroutine, and
// keeps only what it read: the answer may then arrive on any goroutine and the wrapper touches no state of the screen.
type Suggestions struct {
	inner shell.SuggestionSource
	d     *Dest
}

// NewSuggestions wraps inner (shell.NewCoreSuggestions in the application) with the availability known to d.
func NewSuggestions(inner shell.SuggestionSource, d *Dest) *Suggestions {
	return &Suggestions{inner: inner, d: d}
}

// Query implements shell.SuggestionSource. It must be called on the UI goroutine (the Dial screen does).
func (s *Suggestions) Query(text string, limit int, done func(string, []shell.Suggestion)) {
	// what is read of the screen: values that are replaced as a whole and never changed in place
	var avail intents.PresenceSnapshot = s.d.avail
	byAddress, loc := s.d.byAddress, s.d.svc.Loc()
	s.inner.Query(text, limit, func(answered string, items []shell.Suggestion) {
		out := slices.Clone(items)
		for i := range out {
			if out[i].Kind != shell.SuggestContact {
				continue
			}
			if id, ok := byAddress[out[i].Address]; ok {
				out[i].Presence, out[i].PresenceLabel = statusIn(loc, avail, id)
			}
		}
		done(answered, out)
	})
}

var _ shell.SuggestionSource = (*Suggestions)(nil)

// Recents implements shell.RecentSource when the source it wraps does (the dial list pane shows the recent calls through this
// wrapper): the wrapper adds nothing to them. Without it the wrapped source's recents would be hidden behind the wrapper and the
// pane would always say "no recent calls". A wrapped source that has none answers an empty list, through the window's Post, never
// inline.
func (s *Suggestions) Recents(limit int, done func([]shell.Recent)) {
	if rs, ok := s.inner.(shell.RecentSource); ok {
		rs.Recents(limit, done)
		return
	}
	s.d.svc.Post(func() { done(nil) })
}

var _ shell.RecentSource = (*Suggestions)(nil)
