package shell

import (
	"strings"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
)

// CoreSuggestions is the default SuggestionSource: the contacts of the address book matching the text, then the recent
// destinations of the call history matching it, each read on the SLOW lane (the models belong to it) and handed back on the
// UI goroutine. The history is read once (its first page) when it has not been loaded yet. A later lot can wrap it to add
// presence to the contacts.
type CoreSuggestions struct {
	svc Services
}

// NewCoreSuggestions builds the source over the window's services.
func NewCoreSuggestions(svc Services) *CoreSuggestions { return &CoreSuggestions{svc: svc} }

// Query implements SuggestionSource.
func (s *CoreSuggestions) Query(text string, limit int, done func(string, []Suggestion)) {
	if limit <= 0 {
		limit = 5
	}
	loc := s.svc.Loc()
	var out []Suggestion
	s.svc.SlowJob(func(e *app.Env) { out = collect(e, loc, text, limit) }, func() { done(text, out) })
}

// collect runs on the slow lane.
func collect(e *app.Env, loc i18n.Localizer, text string, limit int) []Suggestion {
	var out []Suggestion
	seen := map[string]bool{}
	for _, c := range e.Contacts.Search(text) {
		if len(out) >= limit {
			break
		}
		addr := present.Sanitize(c.Address, 160)
		out = append(out, Suggestion{Kind: SuggestContact, Name: present.Sanitize(c.Name, present.RemoteNameLimit), Address: addr})
		seen[strings.ToLower(addr)] = true
	}
	if len(out) >= limit {
		return out
	}
	if !e.History.Loaded() {
		e.History.Reload(e.Store)
	}
	q := strings.ToLower(strings.TrimSpace(text))
	for _, h := range e.History.Entries() {
		if len(out) >= limit {
			break
		}
		row := present.MakeHistoryRow(loc, h, present.TimeContext{})
		addr, ok := row.CopyText.Get()
		if !ok || seen[strings.ToLower(addr)] {
			continue
		}
		if !strings.Contains(strings.ToLower(addr), q) && !strings.Contains(strings.ToLower(row.Title), q) {
			continue
		}
		seen[strings.ToLower(addr)] = true
		out = append(out, Suggestion{Kind: SuggestRecent, Name: row.Title, Address: addr})
	}
	return out
}
