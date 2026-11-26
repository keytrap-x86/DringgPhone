package kit

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// ctlHarness drives one protected control through the Tester clock. draw builds
// the component for the call h.id and reports into fired (the CallID of each
// report) and guarded.
type ctlHarness struct {
	id      any
	rearm   uint64
	fired   []any
	guarded int
}

func (h *ctlHarness) report(on, guarded bool) {
	if on {
		h.fired = append(h.fired, h.id)
	}
	if guarded {
		h.guarded++
	}
}

func (h *ctlHarness) reset() { h.fired, h.guarded = nil, 0 }

type ctlCase struct {
	name string
	btn  string // accessible name of the protected button
	draw func(c *ui.Context, h *ctlHarness)
}

var ringingStatus = CallStatus{Tone: ToneRinging, Glyph: GlyphRinging, Icon: IconPhoneIncoming, Text: "Appel entrant"}
var liveStatus = CallStatus{Tone: ToneLive, Icon: IconCircleCheck, Text: "En cours"}

func rowCase(name, btn string, ctl ControlKind, tone CallStatus, kind RowActionKind) ctlCase {
	return ctlCase{name: name, btn: btn, draw: func(c *ui.Context, h *ctlHarness) {
		res := CallRow(c, CallRowProps{Key: "row", Name: "Carl", Status: tone, CallID: h.id, Rearm: h.rearm, Width: 480,
			Actions: []RowAction{
				{Icon: IconArrowRightLeft, AccessLabel: "Basculer", Prominent: false},
				{Icon: IconPhone, AccessLabel: btn, Kind: kind, Control: ctl},
			}})
		h.report(res.ActionPressed && res.Action == 1, res.Guarded)
	}}
}

func protectedCases() []ctlCase {
	return []ctlCase{
		rowCase("row answer", "Répondre", ControlAnswer, ringingStatus, RowActionSuccess),
		rowCase("row decline", "Refuser", ControlDecline, ringingStatus, RowActionDanger),
		rowCase("row hang up", "Raccrocher", ControlHangUp, liveStatus, RowActionDanger),
		// No Control: the Kind alone is enough to protect the action.
		rowCase("row answer inferred from Kind", "Répondre", ControlNone, ringingStatus, RowActionSuccess),
		rowCase("row decline inferred from Kind", "Refuser", ControlNone, ringingStatus, RowActionDanger),
		rowCase("row hang up inferred from Kind", "Raccrocher", ControlNone, liveStatus, RowActionDanger),
		{name: "call bar hang up", btn: "Raccrocher", draw: func(c *ui.Context, h *ctlHarness) {
			res := CallBar(c, CallBarProps{Name: "Carl", Status: liveStatus, MuteLabel: "Muet", HangUpLabel: "Raccrocher", CallID: h.id, Rearm: h.rearm, Width: 480})
			h.report(res.HangUp, res.Guarded)
		}},
		{name: "call card hang up", btn: "Raccrocher", draw: func(c *ui.Context, h *ctlHarness) {
			res := CallCard(c, CallCardProps{Name: "Carl", Status: liveStatus, HangUp: ActionProps{Label: "Raccrocher"}, CallID: h.id, Rearm: h.rearm, Width: 480})
			h.report(res.HangUp, res.Guarded)
		}},
		{name: "standalone hang up", btn: "Raccrocher", draw: func(c *ui.Context, h *ctlHarness) {
			res := HangUpButton(c, HangUpProps{Label: "Raccrocher", CallID: h.id, Rearm: h.rearm})
			h.report(res.HangUp, res.Guarded)
		}},
		{name: "standalone compact hang up", btn: "Raccrocher", draw: func(c *ui.Context, h *ctlHarness) {
			res := HangUpButton(c, HangUpProps{Label: "Raccrocher", Compact: true, CallID: h.id, Rearm: h.rearm})
			h.report(res.HangUp, res.Guarded)
		}},
		{name: "call control row hang up", btn: "Raccrocher", draw: func(c *ui.Context, h *ctlHarness) {
			res := CallControlRow(c, CallControlRowProps{Mute: ActionProps{Label: "Muet", Icon: IconMic}, HangUp: ActionProps{Label: "Raccrocher"}, CallID: h.id, Rearm: h.rearm})
			h.report(res.HangUp, res.Guarded)
		}},
		{name: "consult panel complete", btn: "Terminer le transfert", draw: func(c *ui.Context, h *ctlHarness) {
			res := ConsultPanel(c, ConsultPanelProps{Title: "Consultation", Status: liveStatus, CompleteLabel: "Terminer le transfert", ReturnLabel: "Revenir",
				CallID: h.id, Rearm: h.rearm})
			h.report(res.Complete, res.Guarded)
		}},
	}
}

func newCtlHarness(t *testing.T, cs ctlCase) (*ctlHarness, *ui.Tester) {
	h := &ctlHarness{id: "A"}
	tt := stretchView(t, kittest.Options{W: 520, H: 700}, func(c *ui.Context, env theme.Env) { cs.draw(c, h) })
	return h, tt
}

// armed tabs to the button and lets its guard elapse.
func armed(t *testing.T, cs ctlCase) (*ctlHarness, *ui.Tester) {
	h, tt := newCtlHarness(t, cs)
	tabToExact(t, tt, cs.btn, 12)
	tt.Advance(tokens.IncomingGuard + 50*time.Millisecond)
	tt.Frame()
	h.reset()
	return h, tt
}

func TestCallControlsHeldKeyReportsAtMostOnce(t *testing.T) {
	for _, cs := range protectedCases() {
		for _, key := range []ui.Key{ui.KeyEnter, ui.KeySpace} {
			for _, hold := range []time.Duration{300 * time.Millisecond, 900 * time.Millisecond, 3 * time.Second} {
				h, tt := armed(t, cs)
				holdKey(tt, key, hold)
				if len(h.fired) != 1 {
					t.Errorf("%s: key %v held %v after the guard: %d reports, want 1", cs.name, key, hold, len(h.fired))
				}
			}
			// Pressed inside the guard window and held through it: nothing, and the guard says so.
			h, tt := newCtlHarness(t, cs)
			tabToExact(t, tt, cs.btn, 12)
			h.reset()
			holdKey(tt, key, 3*time.Second)
			if len(h.fired) != 0 || h.guarded == 0 {
				t.Errorf("%s: key %v pressed inside the guard and held: reports=%d guarded=%d, want 0 and >0", cs.name, key, len(h.fired), h.guarded)
			}
		}
	}
}

func TestCallControlsRapidTabEnterNeverActs(t *testing.T) {
	for _, cs := range protectedCases() {
		h, tt := newCtlHarness(t, cs)
		tabToExact(t, tt, cs.btn, 12)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		if len(h.fired) != 0 || h.guarded == 0 {
			t.Errorf("%s: Tab then Enter at once: reports=%d guarded=%d", cs.name, len(h.fired), h.guarded)
		}
	}
}

func TestCallControlsSeparatePressesAreOneReport(t *testing.T) {
	for _, cs := range protectedCases() {
		h, tt := armed(t, cs)
		for i := 0; i < 3; i++ {
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			tt.Frame()
		}
		if len(h.fired) != 1 {
			t.Errorf("%s: three presses on one call: %d reports, want 1", cs.name, len(h.fired))
		}
	}
}

func TestCallControlsPointerDoubleClickIsOneReport(t *testing.T) {
	for _, cs := range protectedCases() {
		h, tt := newCtlHarness(t, cs)
		a, ok := tt.Access(cs.btn)
		if !ok {
			t.Fatalf("%s: no %q", cs.name, cs.btn)
		}
		x, y := centre(a.Bounds)
		tt.ClickAt(x, y) // a pointer press is never guarded
		tt.ClickAt(x, y)
		tt.Frame()
		tt.Frame()
		if len(h.fired) != 1 {
			t.Errorf("%s: a double click reported %d times, want 1", cs.name, len(h.fired))
		}
		// And a key after the click on the same call is latched out too.
		tt.Advance(time.Second)
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if len(h.fired) != 1 {
			t.Errorf("%s: Enter after the click reported again: %d", cs.name, len(h.fired))
		}
	}
}

func TestCallControlsCallSwapRestartsGuardAndLatch(t *testing.T) {
	for _, cs := range protectedCases() {
		h, tt := armed(t, cs)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if len(h.fired) != 1 || h.fired[0] != "A" {
			t.Fatalf("%s: call A: %v", cs.name, h.fired)
		}
		// Call B comes to the same place while the button has the focus.
		h.reset()
		h.id = "B"
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if len(h.fired) != 0 || h.guarded == 0 {
			t.Errorf("%s: Enter right after B replaced A: reports=%v guarded=%d (the armed state of A reached B)", cs.name, h.fired, h.guarded)
		}
		tt.Advance(tokens.IncomingGuard + 10*time.Millisecond)
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if len(h.fired) != 1 || h.fired[0] != "B" {
			t.Errorf("%s: B after its own guard: %v (the latch must restart too)", cs.name, h.fired)
		}
	}
}

func TestCallControlsRearmAfterAFailedAttempt(t *testing.T) {
	for _, cs := range protectedCases() {
		h, tt := armed(t, cs)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if len(h.fired) != 1 {
			t.Fatalf("%s: first press: %d", cs.name, len(h.fired))
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if len(h.fired) != 1 {
			t.Fatalf("%s: latched press reported: %d", cs.name, len(h.fired))
		}
		// The app saw the attempt fail and re-arms: nothing is reported by itself...
		h.rearm++
		tt.Frame()
		tt.Frame()
		if len(h.fired) != 1 {
			t.Fatalf("%s: re-arming reported by itself: %d", cs.name, len(h.fired))
		}
		// ...and the next deliberate press goes through, once.
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if len(h.fired) != 2 {
			t.Errorf("%s: after Rearm: %d reports, want 2 in all", cs.name, len(h.fired))
		}
		// A pointer press is re-armed as well.
		h.rearm++
		tt.Frame()
		a, _ := tt.Access(cs.btn)
		clickRect(tt, a.Bounds)
		if len(h.fired) != 3 {
			t.Errorf("%s: pointer after Rearm: %d reports, want 3 in all", cs.name, len(h.fired))
		}
	}
}

// Rows that reorder under a focused, armed button: the report never goes to a different call.
func TestCallRowsReorderNeverTransfersAnArmedButton(t *testing.T) {
	for _, keyed := range []bool{false, true} {
		order := []string{"A", "B"}
		var fired []string
		guarded := 0
		tt := stretchView(t, kittest.Options{W: 520, H: 400}, func(c *ui.Context, env theme.Env) {
			for i, id := range order {
				k := any(i)
				if keyed {
					k = id
				}
				res := CallRow(c, CallRowProps{Key: k, Name: "Appel " + id, AccessLabel: "Appel " + id, Status: ringingStatus, CallID: id, Width: 480,
					Actions: []RowAction{{Icon: IconPhone, AccessLabel: "Répondre " + id, Kind: RowActionSuccess, Control: ControlAnswer}}})
				if res.ActionPressed {
					fired = append(fired, id)
				}
				if res.Guarded {
					guarded++
				}
			}
		})
		tabToExact(t, tt, "Répondre A", 12)
		tt.Advance(time.Second) // A's Answer is armed
		tt.Frame()
		order = []string{"B", "A"} // B comes first; A moves down
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		for _, id := range fired {
			if id != "A" {
				t.Errorf("keyed=%v: the focused button of A reported call %s", keyed, id)
			}
		}
		if !keyed && (len(fired) != 0 || guarded == 0) {
			// Keyed by position the element now shows B: its guard must have restarted.
			t.Errorf("keyed=false: reports=%v guarded=%d after the reorder, want none and a guard", fired, guarded)
		}
		if keyed && len(fired) != 1 {
			t.Errorf("keyed=true: the armed button follows its call: reports=%v", fired)
		}
	}
}

// Non-critical actions: key auto-repeat never repeats them.
func TestCallActionsIgnoreKeyAutoRepeat(t *testing.T) {
	cases := []struct {
		name, btn string
		draw      func(c *ui.Context, n *int)
	}{
		{"row switch", "Basculer", func(c *ui.Context, n *int) {
			res := CallRow(c, CallRowProps{Name: "Carl", Status: liveStatus, Width: 480, CallID: "A",
				Actions: []RowAction{{Icon: IconArrowRightLeft, AccessLabel: "Basculer"}, {Icon: IconPause, AccessLabel: "Attente"}}})
			if res.ActionPressed && res.Action == 0 {
				*n++
			}
		}},
		{"call bar mute", "Muet", func(c *ui.Context, n *int) {
			if CallBar(c, CallBarProps{Name: "Carl", Status: liveStatus, MuteLabel: "Muet", HangUpLabel: "Raccrocher", Width: 480}).Mute {
				*n++
			}
		}},
		{"call control row hold", "Attente", func(c *ui.Context, n *int) {
			if CallControlRow(c, CallControlRowProps{Hold: ActionProps{Label: "Attente", Icon: IconPause}, HangUp: ActionProps{Label: "Raccrocher"}}).Hold {
				*n++
			}
		}},
		{"call card action", "Clavier", func(c *ui.Context, n *int) {
			res := CallCard(c, CallCardProps{Name: "Carl", Status: liveStatus, HangUp: ActionProps{Label: "Raccrocher"}, Width: 480,
				Actions: []ActionProps{{Label: "Clavier", Icon: IconPhone}}})
			if res.ActionPressed {
				*n++
			}
		}},
		{"consult return", "Revenir", func(c *ui.Context, n *int) {
			if ConsultPanel(c, ConsultPanelProps{Title: "Consultation", Status: liveStatus, CompleteLabel: "Terminer", ReturnLabel: "Revenir"}).Return {
				*n++
			}
		}},
	}
	for _, cs := range cases {
		n := 0
		tt := stretchView(t, kittest.Options{W: 520, H: 700}, func(c *ui.Context, env theme.Env) { cs.draw(c, &n) })
		tabToExact(t, tt, cs.btn, 12)
		n = 0
		holdKey(tt, ui.KeyEnter, 3*time.Second)
		if n != 1 {
			t.Errorf("%s: Enter held for 3 s reported %d times, want 1 (the first press only)", cs.name, n)
		}
		n = 0
		holdKey(tt, ui.KeySpace, 3*time.Second)
		if n != 1 {
			t.Errorf("%s: Space held for 3 s reported %d times, want 1", cs.name, n)
		}
	}
}

// tabToExact presses Tab until the focused element is named exactly name.
func tabToExact(t *testing.T, tt *ui.Tester, name string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		for _, f := range focusedNames(tt) {
			if f == name {
				return
			}
		}
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	t.Fatalf("Tab did not reach %q in %d presses: focus %v", name, n, focusedNames(tt))
}

// A ringing call in a RowList: Enter on the row only activates it; the Answer
// button is armed by its own focus clock.
func TestRingingRowInARowListEnterNeverAnswers(t *testing.T) {
	var st RowListState
	var answered, activated []int
	guarded := 0
	ids := []string{"X", "R", "Z"}
	tt := stretchView(t, kittest.Options{W: 520, H: 500}, func(c *ui.Context, env theme.Env) {
		ui.Column(c.Key("page")).Grow(1).AlignSelf(ui.Stretch).Gap(8).Children(func() {
			res := RowList(c, RowListProps{State: &st, Count: len(ids), ListLabel: "Appels",
				Key:   func(i int) any { return ids[i] },
				Label: func(i int) string { return fmt.Sprint("Appel ", ids[i]) },
				Row: func(r RowListRow) {
					id := ids[r.Index]
					tone := liveStatus
					acts := []RowAction{{Icon: IconPause, AccessLabel: "Attente " + id}}
					if id == "R" {
						tone = ringingStatus
						acts = []RowAction{{Icon: IconPhone, AccessLabel: "Répondre " + id, Kind: RowActionSuccess, Control: ControlAnswer},
							{Icon: IconPhoneOff, AccessLabel: "Refuser " + id, Kind: RowActionDanger, Control: ControlDecline}}
					}
					res := CallRow(c, CallRowProps{Key: id, Name: "Appel " + id, AccessLabel: "Appel " + id, Status: tone, CallID: id, List: &r, Width: 480, Actions: acts})
					if res.ActionPressed {
						answered = append(answered, r.Index)
					}
					if res.Guarded {
						guarded++
					}
				}})
			if res.Activated >= 0 {
				activated = append(activated, res.Activated)
			}
		})
	})
	tt.Key(0, ui.KeyTab) // into the list
	tt.Frame()
	for i := 0; i < 3 && st.Selected() < 1; i++ {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	if st.Selected() != 1 {
		t.Fatalf("Down chose row %d, want 1 (focus %v)", st.Selected(), focusedNames(tt))
	}
	tt.Key(0, ui.KeyEnter) // Enter on the ROW, long after anything: opens it, never answers
	tt.Frame()
	tt.Frame()
	holdKey(tt, ui.KeyEnter, 2*time.Second)
	holdKey(tt, ui.KeySpace, time.Second)
	if len(answered) != 0 {
		t.Fatalf("Enter on the ringing row acted on its buttons: %v", answered)
	}
	if len(activated) == 0 || activated[0] != 1 {
		t.Errorf("Enter on the row should activate it: %v", activated)
	}
	// Arrow to the row, then Tab onto Answer: the guard runs from the focus.
	tabToExact(t, tt, "Répondre R", 6)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if len(answered) != 0 || guarded == 0 {
		t.Errorf("Enter on Answer right after Tab: answered=%v guarded=%d", answered, guarded)
	}
	tt.Advance(tokens.IncomingGuard + 20*time.Millisecond)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(answered) != 1 || answered[0] != 1 {
		t.Errorf("Answer after its guard: %v, want exactly one on row 1", answered)
	}
}
