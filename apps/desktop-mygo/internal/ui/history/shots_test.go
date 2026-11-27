package history_test

import (
	"fmt"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/wiring"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/history"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// busyDay is a history rich enough to look like a real one: today, yesterday and older days, every kind of call.
func busyDay() []domain.HistoryEntry {
	rows := people()
	more := []domain.HistoryEntry{
		entry(20, domain.DirectionIncoming, true, false, "sip:+33987654321@sip.example.org", "Émilie Lefèvre-Hautmont", noon-6*3600),
		entry(21, domain.DirectionOutgoing, true, false, "sip:+442071234567@sip.example.org", "", noon-7*3600),
		entry(22, domain.DirectionIncoming, false, true, "sip:+33456789012@sip.example.org", "Bob Durand", noon-8*3600),
		entry(23, domain.DirectionOutgoing, false, false, "sip:555@sip.example.org", "Standard", noon-30*3600),
	}
	rows = append(rows, more...)
	slicesSortByTime(rows)
	return rows
}

func slicesSortByTime(rows []domain.HistoryEntry) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && rows[j].StartedAt.UnwrapOr(0) > rows[j-1].StartedAt.UnwrapOr(0); j-- {
			rows[j], rows[j-1] = rows[j-1], rows[j]
		}
	}
}

type shotState struct {
	name  string
	heavy bool
	setup func(t *testing.T, lang string, w int, dark bool) *env
}

func listState(t *testing.T, lang string, w int, dark bool) *env {
	return open(t, lang, w, 800, dark, busyDay())
}

var shotStates = []shotState{
	{name: "history-list", setup: listState},
	{name: "history-missed-filter", setup: func(t *testing.T, lang string, w int, dark bool) *env {
		e := listState(t, lang, w, dark)
		if lang == "fr" {
			e.h.Click("Manqués")
		} else {
			e.h.Click("Missed")
		}
		return e
	}},
	{name: "history-detail", heavy: true, setup: func(t *testing.T, lang string, w int, dark bool) *env {
		e := listState(t, lang, w, dark)
		name := "Outgoing, Alice Martin, account alice@sip.example.org, Today at 08:00, duration 02:14, encrypted"
		if lang == "fr" {
			name = "Sortant, Alice Martin, compte alice@sip.example.org, Aujourd’hui à 08:00, durée 02:14, chiffré"
		}
		e.h.Click(name)
		return e
	}},
	{name: "history-selected", setup: func(t *testing.T, lang string, w int, dark bool) *env {
		rows := busyDay()
		for i := range rows { // a long account address: it is what gives way when a row is narrow (the duration stays)
			rows[i].AccountLabel = "alice.martin.reception@sip.example-company.org"
		}
		e := open(t, lang, w, 800, dark, rows)
		name := "Outgoing, Alice Martin, account alice.martin.reception@sip.example-company.org, Today at 08:00, duration 02:14, encrypted"
		if lang == "fr" {
			name = "Sortant, Alice Martin, compte alice.martin.reception@sip.example-company.org, Aujourd’hui à 08:00, durée 02:14, chiffré"
		}
		e.h.Click(name)
		return e
	}},
	{name: "history-empty", setup: func(t *testing.T, lang string, w int, dark bool) *env { return open(t, lang, w, 800, dark, nil) }},
	{name: "history-unavailable", setup: func(t *testing.T, lang string, w int, dark bool) *env {
		return unavailableUI(t, uitest.Options{Lang: lang, W: w, H: 800, Dark: dark})
	}},
	{name: "history-clear-confirm", heavy: true, setup: func(t *testing.T, lang string, w int, dark bool) *env {
		e := listState(t, lang, w, dark)
		if lang == "fr" {
			e.h.Click("Effacer l’historique…")
		} else {
			e.h.Click("Clear history…")
		}
		e.h.Elapse(300)
		return e
	}},
}

type shot struct {
	dark  bool
	lang  string
	width int
}

func (s shot) name(state string) string {
	th := "light"
	if s.dark {
		th = "dark"
	}
	return fmt.Sprintf("screen-%s-%s-%s-%d", state, th, s.lang, s.width)
}

func shotsOf(heavy bool) []shot {
	out := []shot{{false, "fr", 360}, {false, "fr", 1040}, {true, "fr", 760}}
	if heavy {
		out = append(out, shot{false, "en", 480})
	}
	return out
}

// TestScreenshots draws the History states (PNG files when DRINGGPHONE_SNAPSHOTS is set) and audits every one for unnamed
// controls.
func TestScreenshots(t *testing.T) {
	for _, st := range shotStates {
		for _, sh := range shotsOf(st.heavy) {
			t.Run(sh.name(st.name), func(t *testing.T) {
				e := st.setup(t, sh.lang, sh.width, sh.dark)
				e.h.Settle()
				kittest.Snapshot(t, e.h.TT, sh.name(st.name))
				kittest.AssertAllNamed(t, e.h.TT)
			})
		}
	}
}

func unavailable(t *testing.T, lang string, w int) *env {
	return unavailableUI(t, uitest.Options{Lang: lang, W: w, H: 800})
}

// unavailableUI is History on a database that could not be opened; its path must never reach the screen.
func unavailableUI(t *testing.T, o uitest.Options) *env {
	t.Helper()
	h := uitest.New(t, o)
	h.Fake.Rig = wiring.NewUnstartedRigIn(h.Fake.Localizer())
	h.Fake.Rig.Engine.SetPersistence(domain.PersistenceUnavailable("/data/dringg.sqlite", "disk is full"))
	h.Fake.Rig.Store.Start()
	a := uitest.Office(h)
	d := history.New(h.Win, history.WithUTCOffset(utc))
	h.Win.Register(d)
	h.Win.Go(shell.DestHistory)
	h.Settle()
	return &env{h: h, d: d, a: a}
}
