package uitest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
)

// stateByName finds a state of the matrix.
func stateByName(name string) State {
	for _, s := range append(append([]State{}, States...), MoreStates...) {
		if s.Name == name {
			return s
		}
	}
	panic("no state " + name)
}

// visible fails the test unless a button with this accessible name is wholly inside the window and, in the compact layout, above
// the bottom bar: "visible without scrolling".
func visible(t *testing.T, h *Harness, w, hgt int, name string) {
	t.Helper()
	var found []ui.AccessInfo
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == name && a.Bounds.W > 0 && a.Bounds.H > 0 {
			found = append(found, a)
		}
	}
	if len(found) == 0 {
		t.Errorf("%dx%d: no button %q", w, hgt, name)
		return
	}
	floor := float32(hgt)
	if w < int(tokens.BreakpointMedium) {
		floor -= tokens.NavBottomHeight
	}
	for _, a := range found {
		b := a.Bounds
		if b.Y < 0 || b.Y+b.H > floor+0.5 || b.X < -0.5 || b.X+b.W > float32(w)+0.5 {
			t.Errorf("%dx%d: %q is not visible without scrolling: %+v (floor %.0f)", w, hgt, name, b, floor)
		}
	}
}

// The primary call actions are visible without scrolling at the smallest sizes: Hang up on the card, the transfer panel and the
// keypad, Answer and Decline on the incoming surface, Call on the dial pad (M3, M4).
func TestPrimaryActionsAreVisibleWithoutScrolling(t *testing.T) {
	for _, size := range [][2]int{Min, Phone568, Phone640} {
		w, hgt := size[0], size[1]
		for _, lang := range []string{"en", "fr"} {
			run := func(state string, check func(h *Harness, loc i18n.Localizer)) {
				t.Run(fmt.Sprintf("%s-%s-%dx%d", state, lang, w, hgt), func(t *testing.T) {
					h := New(t, Options{W: w, H: hgt, Lang: lang})
					stateByName(state).Apply(h)
					check(h, h.Fake.Localizer())
					kittest.AssertAllNamed(t, h.TT)
				})
			}
			hang := func(who string) func(*Harness, i18n.Localizer) {
				return func(h *Harness, loc i18n.Localizer) {
					visible(t, h, w, hgt, loc.Tr(i18n.HangUpCallWith, i18n.A("name", who)))
				}
			}
			run("one-active", hang("Alice Martin"))
			run("dtmf-keypad", hang("Alice Martin"))
			run("transfer-blind", func(h *Harness, loc i18n.Localizer) {
				hang("Alice Martin")(h, loc)
				if !h.Has("02:14") {
					t.Errorf("the transfer panel shows no timer: %v", h.TT.Texts())
				}
			})
			run("attended-consulting", hang("Carl Dupont"))
			run("incoming-solo", func(h *Harness, loc i18n.Localizer) {
				visible(t, h, w, hgt, loc.Tr(i18n.AnswerCallFrom, i18n.A("name", "Bob Durand")))
				visible(t, h, w, hgt, loc.Tr(i18n.DeclineCallFrom, i18n.A("name", "Bob Durand")))
			})
			run("idle-dialer", func(h *Harness, loc i18n.Localizer) { visible(t, h, w, hgt, loc.T(i18n.Call)) })
			run("two-calls", hang("Carl Dupont"))
		}
	}
}

// The remote party of the consultation call hangs up in the middle of the transfer: the panel stays usable (Return to the original
// is offered, Complete is not) and nothing is left half-open.
func TestRemoteHangsUpDuringTheConsultation(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		h := New(t, Options{W: 480, H: 800, Lang: lang})
		stateByName("attended-consulting").Apply(h)
		loc := h.Fake.Localizer()
		a := h.Fake.Rig.Store.State().Profiles[0].EngineID.Unwrap()
		h.Fake.End(10, a, Carl, domain.DirectionOutgoing, 0, "")
		h.Settle()
		complete := h.TT.AccessAll()
		var done, ret bool
		for _, x := range complete {
			if x.Role != ui.RoleButton || x.Bounds.W == 0 {
				continue
			}
			switch x.Name {
			case loc.T(i18n.CompleteTransfer):
				done = true
				if !x.Disabled {
					t.Errorf("%s: Complete transfer is enabled with no consultation call to hand over", lang)
				}
			case uistr.T(loc, uistr.ConsultReturnTo, i18n.A("name", "Alice Martin")):
				ret = true
				if x.Disabled {
					t.Errorf("%s: Return to the original call is disabled", lang)
				}
			}
		}
		if !done || !ret {
			t.Errorf("%s: the consultation panel lost its buttons (complete %v, return %v): %v", lang, done, ret, h.TT.Texts())
		}
		kittest.AssertAllNamed(t, h.TT)
		if h.Fake.Rig.Store.State().Calls[20].State == domain.CallEnded {
			t.Errorf("%s: the original call ended with the consultation", lang)
		}
	}
}

const longName = "Dr Jean-Baptiste Emmanuel de la Tour d'Auvergne-Lauraguais Saint-Exupéry"
const longURI = `"` + longName + `" <sip:a.very.long.user.name.for.a.test@sip.extremely-long-subdomain.example-corporation.international>`

// Long names and addresses at 320 and 360: nothing overlaps or leaves the window, the whole address is in the accessible name, and
// the domain is on screen (the surface wraps the address on two lines instead of cutting its end).
func TestLongNamesAndAddresses(t *testing.T) {
	for _, w := range []int{320, 360} {
		for _, variant := range []string{"solo", "over-active"} {
			t.Run(fmt.Sprintf("%s-%d", variant, w), func(t *testing.T) {
				h := New(t, Options{W: w, H: 700})
				a := Office(h)
				if variant == "over-active" {
					active(h, 20, a, Alice, domain.DirectionOutgoing, 12)
				}
				h.Fake.Incoming(21, a, longURI)
				h.Settle()
				full := "a.very.long.user.name.for.a.test@sip.extremely-long-subdomain.example-corporation.international"
				found := false
				for _, x := range h.TT.AccessAll() {
					if x.Role == ui.RoleAlert && strings.Contains(x.Name, full) {
						found = true
					}
				}
				if !found {
					t.Errorf("the accessible name of the card does not carry the whole address")
				}
				for _, x := range h.TT.AccessAll() {
					b := x.Bounds
					if b.W > 0 && b.H > 0 && x.Role == ui.RoleButton && (b.X < -0.5 || b.X+b.W > float32(w)+0.5) {
						t.Errorf("%q leaves the window: %+v", x.Name, b)
					}
				}
				if variant == "solo" {
					// the address text is wrapped on more than one line: the domain's end is on screen, not cut
					for _, x := range h.TT.AccessAll() {
						if strings.Contains(x.Name, "international") && x.Role != ui.RoleAlert && x.Bounds.H > 2 {
							if x.Bounds.H < 30 {
								t.Errorf("the address is on one line (%v high): its end is cut", x.Bounds.H)
							}
						}
					}
				}
			})
		}
	}
}

// Four calls at once (two held, one active, one ringing) at the narrowest and the widest sizes: no overlap, no overflow.
func TestFourCallsAndTheExtremeWidths(t *testing.T) {
	for _, size := range [][2]int{Min, {360, 700}, Wide1040, Wide1600} {
		for _, name := range []string{"four-calls", "one-active", "idle-dialer", "no-account"} {
			t.Run(fmt.Sprintf("%s-%dx%d", name, size[0], size[1]), func(t *testing.T) {
				h := New(t, Options{W: size[0], H: size[1], Lang: "fr"})
				stateByName(name).Apply(h)
				for _, x := range h.TT.AccessAll() {
					b := x.Bounds
					if b.W > 0 && b.H > 0 && (x.Role == ui.RoleButton || x.Role == ui.RoleTextField) && (b.X < -0.5 || b.X+b.W > float32(size[0])+0.5) {
						t.Errorf("%q (%v) leaves the %d wide window: %+v", x.Name, x.Role, size[0], b)
					}
				}
				kittest.AssertAllNamed(t, h.TT)
			})
		}
	}
}

// The scroll viewport of a four-call compact surface ends above its pinned call bar, including when the audio action adds a row.
func TestFourCallsCompactScreenshot(t *testing.T) {
	h := New(t, Options{W: 360, H: 700, Lang: "fr"})
	stateByName("four-calls").Apply(h)
	kittest.Snapshot(t, h.TT, "four-calls-compact-audio-360x700")
	v, bar := h.Calls.CompactScrollViewport(), h.Calls.CompactPinnedBarBounds()
	if v.H == 0 || bar.H == 0 || v.Y+v.H > bar.Y+0.5 {
		t.Fatalf("scroll viewport %+v and pinned bar %+v overlap", v, bar)
	}
	// The clipped part of Carl's row geometrically extends beneath the pinned Mute button. Input must hit Bob's visible Mute.
	mute, ok := h.TT.AccessByRole(ui.RoleToggleButton, h.Fake.Localizer().T(i18n.Mute))
	if !ok {
		t.Fatal("no pinned Mute")
	}
	h.TT.ClickAt(mute.Bounds.X+mute.Bounds.W/2, mute.Bounds.Y+mute.Bounds.H/2)
	h.Step()
	if got := h.Fake.Asked(); len(got) != 1 || got[0] != "mute 22" {
		t.Fatalf("the clipped row intercepted the pinned control: %v", got)
	}
	h.TT.Scroll(v.X+v.W/2, v.Y+v.H/2, 0, 1000)
	h.Settle()
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "Carl Dupont,") && a.Bounds.Y >= v.Y && a.Bounds.Y+a.Bounds.H <= v.Y+v.H+0.5 {
			return
		}
	}
	t.Fatal("scrolling did not reveal Carl's complete row above the pinned bar")
}

// The high-contrast palettes: every state renders and is fully named.
func TestHighContrastSmoke(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, st := range append(append([]State{}, States...), MoreStates...) {
			t.Run(fmt.Sprintf("%s-dark%v", st.Name, dark), func(t *testing.T) {
				h := New(t, Options{W: 480, H: 800, Dark: dark, HighContrast: true})
				st.Apply(h)
				kittest.AssertAllNamed(t, h.TT)
				kittest.Snapshot(t, h.TT, fmt.Sprintf("screen-%s-hc-%s", st.Name, map[bool]string{true: "dark", false: "light"}[dark]))
			})
		}
	}
}

// Answer and Decline of the incoming surface stay visible at the small sizes whatever the caller and whatever is above the content:
// a long display name with a long address, and an error band on top.
func TestIncomingActionsVisibleWithLongCallerAndBands(t *testing.T) {
	for _, size := range [][2]int{Min, Phone568, Phone640} {
		for _, band := range []bool{false, true} {
			for _, long := range []bool{false, true} {
				w, hgt := size[0], size[1]
				t.Run(fmt.Sprintf("%dx%d-band%v-long%v", w, hgt, band, long), func(t *testing.T) {
					h := New(t, Options{W: w, H: hgt})
					a := Office(h)
					uri, who := Bob, "Bob Durand"
					if long {
						uri, who = longURI, longName
					}
					if band {
						h.Win.ShowError(fmt.Errorf("The call could not be ended. Try again."))
					}
					h.Fake.Incoming(21, a, uri)
					h.Settle()
					loc := h.Fake.Localizer()
					who = strings.TrimSpace(who)
					if long {
						who = longName[:len(longName)-1] + "…" // the display name is cut at the limit of the presentation
					}
					var answer, decline string
					for _, x := range h.TT.AccessAll() {
						if x.Role == ui.RoleButton && strings.HasPrefix(x.Name, loc.T(i18n.Answer)+" call from") {
							answer = x.Name
						}
						if x.Role == ui.RoleButton && strings.HasPrefix(x.Name, loc.T(i18n.Decline)+" call from") {
							decline = x.Name
						}
					}
					if answer == "" || decline == "" {
						t.Fatalf("no Answer or Decline: %v", h.TT.Texts())
					}
					visible(t, h, w, hgt, answer)
					visible(t, h, w, hgt, decline)
				})
			}
		}
	}
}

// visiblePrefix is visible for the one button whose accessible name starts with prefix.
func visiblePrefix(t *testing.T, h *Harness, w, hgt int, prefix string) {
	t.Helper()
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, prefix) && a.Bounds.W > 0 {
			visible(t, h, w, hgt, a.Name)
			return
		}
	}
	t.Errorf("%dx%d: no button starting with %q: %v", w, hgt, prefix, h.TT.Texts())
}

// Hang up is visible without scrolling at EVERY height from the smallest window to a roomy one, at three widths, with a two-line name, an
// unverified call and a transfer in progress: the switch between the compact surface and the kit card (tallPane) is where it could
// slip.
func TestHangUpIsVisibleAtEveryHeight(t *testing.T) {
	scenarios := []struct {
		name  string
		setup func(h *Harness, a domain.AccountID)
	}{
		{"plain", func(h *Harness, a domain.AccountID) { active(h, 20, a, Alice, domain.DirectionOutgoing, 134) }},
		{"long-name", func(h *Harness, a domain.AccountID) { active(h, 20, a, longURI, domain.DirectionOutgoing, 134) }},
		{"unverified", func(h *Harness, a domain.AccountID) {
			active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
			h.Fake.Unverified[20] = true
			h.Fake.Publish()
		}},
		{"transfer-in-progress", func(h *Harness, a domain.AccountID) {
			active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
			h.Win.Go(1)
			h.Settle()
			loc := h.Fake.Localizer()
			h.Click(loc.Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
			h.Click(loc.T(i18n.TransferDestination))
			h.Type("710")
			h.Click(loc.T(i18n.Transfer))
			h.Fake.Settle()
		}},
	}
	for _, sc := range scenarios {
		for _, w := range []int{320, 360, 480} {
			for hgt := 480; hgt <= 760; hgt += 40 {
				t.Run(fmt.Sprintf("%s-%dx%d", sc.name, w, hgt), func(t *testing.T) {
					h := New(t, Options{W: w, H: hgt})
					a := Office(h)
					h.Settle()
					sc.setup(h, a)
					h.Win.Go(1)
					h.Settle()
					visiblePrefix(t, h, w, hgt, "Hang up call with")
				})
			}
		}
	}
}
