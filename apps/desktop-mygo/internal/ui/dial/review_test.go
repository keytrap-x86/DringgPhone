package dial_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// What the user types AFTER pressing Call is theirs: the field is cleared only when it still holds what was submitted.
func TestDraftTypedAfterTheSubmitIsKept(t *testing.T) {
	h := registered(t, uitest.Options{W: 480, H: 800})
	h.Type("602")
	h.Key(0, ui.KeyEnter)
	h.Type("1") // before the lane ran
	h.Lanes()
	h.Settle()
	if got := h.Dial.Text(); got != "6021" {
		t.Fatalf("the text typed after the submit was thrown away: %q", got)
	}
	// and an untouched draft is cleared as before
	h2 := registered(t, uitest.Options{W: 480, H: 800})
	h2.Type("602")
	h2.Key(0, ui.KeyEnter)
	h2.Lanes()
	h2.Settle()
	if got := h2.Dial.Text(); got != "" {
		t.Fatalf("an unchanged draft stays: %q", got)
	}
}

// A user who went to another destination while the call was being placed is not pulled back to Calls.
func TestPlacedCallDoesNotPullTheUserBack(t *testing.T) {
	h := registered(t, uitest.Options{W: 480, H: 800})
	h.Type("602")
	h.Key(0, ui.KeyEnter)
	h.Win.Go(shell.DestHistory) // before the lane ran
	h.Lanes()
	h.Settle()
	if h.Win.Current() != shell.DestHistory {
		t.Fatalf("pulled to %v", h.Win.Current())
	}
	// when the user stayed, Calls comes forward
	h2 := registered(t, uitest.Options{W: 480, H: 800})
	h2.Type("602")
	h2.Key(0, ui.KeyEnter)
	h2.Lanes()
	h2.CallAppears()
	if h2.Win.Current() != shell.DestCalls {
		t.Fatalf("a call placed from Dial did not bring Calls forward: %v", h2.Win.Current())
	}
}

// Typed characters pass through the same sanitiser and cap as the field: control characters are dropped, a pasted number loses its
// separators, and the draft never grows past the cap.
func TestTypedCharactersAreSanitisedAndCapped(t *testing.T) {
	h := registered(t, uitest.Options{W: 480, H: 800})
	h.Click("5") // the focus is on a pad key
	for i := 0; i < 400; i++ {
		h.Dial.Typed(h.Win.Frame(), '7')
	}
	if n := len([]rune(h.Dial.Text())); n != 256 {
		t.Fatalf("the draft is %d characters long, want the cap of 256", n)
	}
	h.Dial.Prefill("")
	h.Dial.Typed(h.Win.Frame(), '\n') // a control character is not a draft
	h.Dial.Typed(h.Win.Frame(), '\t')
	if got := h.Dial.Text(); got != "" {
		t.Errorf("control characters in the draft: %q", got)
	}
}

// The placeholder is never cut: the short text at the widths that cannot hold the long one.
func TestPlaceholderIsNeverCut(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		h := uitest.New(t, uitest.Options{W: 320, H: 700, Lang: lang})
		uitest.Office(h)
		h.Settle()
		loc := h.Fake.Localizer()
		if !h.Has(uistr.T(loc, uistr.DialPlaceholderShort)) {
			t.Errorf("%s 320: no short placeholder: %v", lang, h.TT.Texts())
		}
		h = uitest.New(t, uitest.Options{W: 480, H: 700, Lang: lang})
		uitest.Office(h)
		h.Settle()
		if !h.Has(uistr.T(loc, uistr.DialPlaceholder)) {
			t.Errorf("%s 480: no full placeholder", lang)
		}
	}
}

func center(a ui.AccessInfo) float32 { return a.Bounds.X + a.Bounds.W/2 }

func access(h *uitest.Harness, role ui.Role, name string) (ui.AccessInfo, bool) {
	return h.TT.AccessByRole(role, name)
}

// M9: at the medium and wide sizes the dial is ONE centred column in the detail pane (selector, field, keypad, Call), and the list
// pane shows the recent calls, each one gesture from a call back. The recents are there at the launch, with no visit to another
// destination first.
func TestWideDialIsOneColumnWithRecents(t *testing.T) {
	for _, w := range []int{760, 1040, 1600} {
		h := uitest.New(t, uitest.Options{W: w, H: 800, Lang: "en"})
		uitest.Office(h)
		h.Fake.Rig.Engine.SetHistory([]domain.HistoryEntry{
			{ID: 1, Direction: domain.DirectionIncoming, Missed: true, StartedAt: domain.Some(domain.Timestamp(h.Fake.Now().Millis() - 600000)), RemoteURI: "sip:+33123456789@sip.example.org", RemoteDisplay: "Alicia Keys"},
			{ID: 2, Direction: domain.DirectionOutgoing, Answered: true, StartedAt: domain.Some(domain.Timestamp(h.Fake.Now().Millis() - 7200000)), RemoteURI: "sip:710@sip.example.org", RemoteDisplay: "Carl Dupont"},
		})
		h.Settle() // Dial is the destination of the launch: Entered is never called, Observe asks for the recents
		loc := h.Fake.Localizer()
		field, ok1 := access(h, ui.RoleTextField, uistr.T(loc, uistr.DialPlaceholder))
		call, ok2 := access(h, ui.RoleButton, loc.T(i18n.Call))
		key5, ok3 := h.TT.Access("5, J K L")
		if !ok1 || !ok2 || !ok3 {
			t.Fatalf("%d: field %v call %v key %v", w, ok1, ok2, ok3)
		}
		// one column: the three share the same axis (the keypad is centred under the field)
		if d := center(field) - center(key5); d > 2 || d < -2 {
			t.Errorf("%d: the keypad is not centred under the field: %.1f vs %.1f", w, center(field), center(key5))
		}
		if d := center(field) - center(call); d > 2 || d < -2 {
			t.Errorf("%d: the Call button is not under the field", w)
		}
		if field.Bounds.W > 560+2 {
			t.Errorf("%d: the column is %.0f wide, past its token", w, field.Bounds.W)
		}
		// the list pane: the title and a recent call with its call-back
		if !h.Has(uistr.T(loc, uistr.RecentsTitle)) {
			t.Fatalf("%d: no recents title: %v", w, h.TT.Texts())
		}
		back := uistr.T(loc, uistr.RecentsCall, i18n.A("name", "Carl Dupont"))
		b, ok := access(h, ui.RoleButton, back)
		if !ok || b.Bounds.X+b.Bounds.W > navW(w)+320 {
			t.Fatalf("%d: no call-back button in the list pane (%v %+v)", w, ok, b.Bounds)
		}
		h.Click(back)
		var placed string
		for _, a := range h.Fake.Asked() {
			if strings.HasPrefix(a, "place ") {
				placed = a
			}
		}
		if placed != "place sip:710@sip.example.org" { // the entry's own URI: the core refuses a bare "user@host"
			t.Fatalf("%d: one gesture placed %q (asked %v)", w, placed, h.Fake.Asked())
		}
	}
}

// Without a history the list pane says so.
func TestRecentsEmptyText(t *testing.T) {
	h := registered(t, uitest.Options{W: 1040, H: 800, Lang: "fr"})
	if !h.Has(uistr.T(h.Fake.Localizer(), uistr.RecentsEmpty)) {
		t.Fatalf("no empty text: %v", h.TT.Texts())
	}
}

// First launch with no account: the empty state spans the whole content area, beside the navigation.
func TestNoAccountSpansTheContentWidth(t *testing.T) {
	for _, w := range []int{760, 1040, 1600} {
		h := uitest.New(t, uitest.Options{W: w, H: 800})
		loc := h.Fake.Localizer()
		b, ok := access(h, ui.RoleButton, loc.T(i18n.AddAccountEllipsis))
		if !ok {
			t.Fatalf("%d: no Add account", w)
		}
		nav := float32(56)
		if w >= 1000 {
			nav = 176
		}
		want := nav + (float32(w)-nav)/2
		if d := center(b) - want; d > 3 || d < -3 {
			t.Errorf("%d: the empty state is centred at %.0f, the content area's centre is %.0f", w, center(b), want)
		}
	}
}

func navW(w int) float32 {
	if w >= 1000 {
		return 176
	}
	return 56
}

// The recents follow the history: a call the core writes while Dial is shown (the history changed) is in the pane at once, with no
// visit to another destination, even though the history model had already been read.
func TestRecentsFollowTheHistory(t *testing.T) {
	h := uitest.New(t, uitest.Options{W: 1040, H: 800, Lang: "en"})
	uitest.Office(h)
	at := func(ago int64) domain.Option[domain.Timestamp] {
		return domain.Some(domain.Timestamp(h.Fake.Now().Millis() - ago))
	}
	first := domain.HistoryEntry{ID: 1, Direction: domain.DirectionOutgoing, Answered: true, StartedAt: at(7200000), RemoteURI: "sip:710@sip.example.org", RemoteDisplay: "Carl Dupont"}
	h.Fake.Rig.Engine.SetHistory([]domain.HistoryEntry{first})
	h.Settle()
	loc := h.Fake.Localizer()
	fresh := uistr.T(loc, uistr.RecentsCall, i18n.A("name", "Alicia Keys"))
	if _, ok := access(h, ui.RoleButton, fresh); ok {
		t.Fatal("the new call is there before it was made")
	}
	h.Fake.Rig.Engine.SetHistory([]domain.HistoryEntry{
		{ID: 2, Direction: domain.DirectionOutgoing, Answered: true, StartedAt: at(60000), RemoteURI: "sip:+33123456789@sip.example.org", RemoteDisplay: "Alicia Keys"},
		first,
	})
	h.Fake.Send(domain.NewHistoryChangedEvent())
	h.Settle()
	if _, ok := access(h, ui.RoleButton, fresh); !ok {
		t.Fatalf("the recents did not follow the history: %v", h.TT.Texts())
	}
}
