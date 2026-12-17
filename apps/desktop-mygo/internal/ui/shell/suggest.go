package shell

import (
	"strings"
	"time"

	"dringgphone/desktop/internal/kit"
	uistr "dringgphone/desktop/internal/ui"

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
	if !e.Contacts.Loaded() {
		_ = e.Contacts.Load()
	}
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

// Recent is one recent call of the list pane of Dial: already sanitised and translated.
type Recent struct {
	Name, Address string
	// Label is the direction word ("Missed", "Outgoing"); Time the short time the row shows ("14:32", "Yesterday",
	// "Sep 13"), TimeFull the whole one for the accessible name ("Today at 14:32").
	Label, Time, TimeFull string
	// Destination is what a call back dials: the entry's own URI when it is a sip:/sips: one (its scheme is kept), else
	// empty and Address is dialled.
	Destination string
	Direction   kit.HistoryDirection
}

// RecentSource is the OPTIONAL second interface of a SuggestionSource: the last calls of the history, for the list pane of Dial. A
// source that does not have it leaves the pane with its empty text. done is called on the UI goroutine, never inline.
type RecentSource interface {
	Recents(limit int, done func([]Recent))
}

// Recents implements RecentSource: the newest history entries that have an address, read on the SLOW lane. The history model is
// re-read every time: the pane asks when a call has just been written to the history, and a model loaded before that would
// answer without it.
func (s *CoreSuggestions) Recents(limit int, done func([]Recent)) {
	if limit <= 0 {
		limit = 10
	}
	loc := s.svc.Loc()
	_, off := time.Now().Zone()
	ctx := present.TimeContext{Now: s.svc.Frame().Now, UTCOffsetMinutes: int32(off / 60)}
	var out []Recent
	s.svc.SlowJob(func(e *app.Env) {
		e.History.Reload(e.Store)
		for _, h := range e.History.Entries() {
			if len(out) >= limit {
				break
			}
			row := present.MakeHistoryRow(loc, h, ctx)
			addr, ok := row.CopyText.Get()
			if !ok {
				continue
			}
			dir := kit.DirOutgoing
			switch row.Kind {
			case present.HistoryMissed:
				dir = kit.DirMissed
			case present.HistoryNotAnswered:
				dir = kit.DirNotAnswered
			case present.HistoryIncoming:
				dir = kit.DirIncoming
			}
			at := h.StartedAt
			if !at.IsSome() {
				at = h.EndedAt
			}
			short := uistr.ShortTime(loc, present.MakeShortTime(at, ctx))
			dest := ""
			if uri := present.Destination(h.RemoteURI); present.HasSipScheme(uri) && !strings.ContainsAny(uri, " <>\"") {
				dest = uri
			}
			out = append(out, Recent{Name: row.Title, Address: addr, Label: row.Label, Time: short, TimeFull: row.TimeText, Direction: dir, Destination: dest})
		}
	}, func() { done(out) })
}
