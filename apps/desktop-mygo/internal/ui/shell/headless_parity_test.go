package shell_test

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/realtime"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
	"fmt"
	"github.com/egoist/mygo/ui"
	"slices"
	"strings"
	"testing"
)

// Mod+L must deliver the keyboard to the actual destination input, on every
// supported modifier convention and from a different mounted screen.
// Parity rows: UI-240.
func TestFocusDialShortcutFocusesTheActualField(t *testing.T) {
	for _, os := range []kit.OS{kit.Darwin, kit.Windows, kit.Linux} {
		t.Run(string(os), func(t *testing.T) {
			h := uitest.NewMounted(t, uitest.Options{Lang: "en", OS: os, W: 1040, H: 800})
			uitest.Office(h)
			h.Win.Go(shell.DestContacts)
			h.Settle()
			h.Key(h.Win.Mod(), ui.KeyL)
			if h.Win.Current() != shell.DestDial || !h.TT.Focused(uistr.T(h.Fake.Localizer(), uistr.DialPlaceholder)) {
				t.Fatalf("shortcut did not focus Dial: %v %v", h.Win.Current(), h.TT.Texts())
			}
			h.Type("602")
			if h.Dial.Text() != "602" {
				t.Fatalf("text was not delivered: %q", h.Dial.Text())
			}
		})
	}
}

// The two ringing calls have one banner each in turn, while only the second
// ringing call appears in the actionable rows under the first banner.
// Parity rows: UI-091.
func TestIncomingBannerExcludesItsOwnRowThenAdvances(t *testing.T) {
	h, a := newH(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Fake.Incoming(21, a, uitest.Bob)
	h.Fake.Incoming(22, a, uitest.Carl)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	rowName := func(n string) string {
		return uistr.T(tr(h), uistr.CallStateAndName, i18n.A("name", n), i18n.A("state", tr(h).T(i18n.IncomingCall)))
	}
	if _, ok := h.TT.AccessByRole(ui.RoleListItem, rowName("Bob Durand")); ok {
		t.Fatal("banner call duplicated in rows")
	}
	if _, ok := h.TT.AccessByRole(ui.RoleListItem, rowName("Carl Dupont")); !ok {
		t.Fatalf("second ringing call lacks row: %v", h.TT.Texts())
	}
	h.Fake.End(21, a, uitest.Bob, domain.DirectionIncoming, 487, "Request Terminated")
	h.Settle()
	if _, ok := h.TT.AccessByRole(ui.RoleListItem, rowName("Carl Dupont")); ok {
		t.Fatal("promoted banner still duplicated in rows")
	}
	answer := tr(h).Tr(i18n.AnswerCallFrom, i18n.A("name", "Carl Dupont"))
	h.Click(answer)
	if !slices.Contains(h.Fake.Asked(), "answer 22") {
		t.Fatalf("next banner is not actionable: %v", h.Fake.Asked())
	}
}

// Automatic uses the same account UUID and selection intent as Receive here.
// Its redesigned popover placement is documented separately from this action.
// Parity rows: UI-083 (functional action only).
func TestRealtimeAutomaticActionSendsTheSelection(t *testing.T) {
	h, _ := newH(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	id := h.Fake.Rig.Store.State().Profiles[0].ID()
	h.Fake.Realtime = realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine"), Links: []realtime.Link{{ID: "h1", ClientAccountID: id.String()}},
		Observation: domain.Some(realtime.Observation{Accounts: []realtime.Account{{AccountID: "h1", Master: domain.Some(realtime.Master{InstallationID: "laptop", Name: "Laptop", Kind: "desktop"})}}})}
	h.Fake.Publish()
	h.Settle()
	h.Key(ui.Super|ui.Shift, ui.KeyS)
	h.Settle()
	h.Click(tr(h).T(i18n.AutomaticSelection))
	if !slices.Equal(h.Fake.Asked(), []string{"realtime automatic"}) {
		t.Fatalf("selection asked %v", h.Fake.Asked())
	}
}

// Shortcut-modified keys cannot leak their digits to the tone route while a
// non-text control holds focus, in either Dial or Calls.
// Parity rows: UI-246.
func TestModifiedCharacterKeysNeverSendTones(t *testing.T) {
	for _, dest := range []shell.DestID{shell.DestDial, shell.DestCalls} {
		for _, mod := range []ui.Modifiers{ui.Ctrl, ui.Alt, ui.Super} {
			h, a := newH(t, uitest.Options{Lang: "en", W: 1040, H: 800})
			h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
			h.Win.Go(dest)
			h.Settle()
			// the phone item takes the focus (a control that takes no text); two presses go to the other screen and come back
			h.Click(h.PhoneItem())
			h.Click(h.PhoneItem())
			if h.Win.Current() != dest {
				t.Fatalf("two presses of the phone item did not come back to %v: %v", dest, h.Win.Current())
			}
			h.Key(mod, ui.Key5)
			h.Key(mod, ui.KeyA)
			h.Lanes()
			for _, s := range h.Fake.Asked() {
				if len(s) >= 4 && s[:4] == "dtmf" {
					t.Fatalf("modified key sent tone: %v", h.Fake.Asked())
				}
			}
		}
	}
}

// The master name can be much longer than a phone-width status panel. At the
// two Rust regression widths every action remains reachable inside the window.
// Parity rows: UI-256.
func TestLongFrenchMasterNoticeFits320And344(t *testing.T) {
	for _, w := range []int{320, 344} {
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			h, _ := newH(t, uitest.Options{Lang: "fr", W: w, H: 700})
			id := h.Fake.Rig.Store.State().Profiles[0].ID()
			name := "Ordinateur portable de Jean-Baptiste de la Fontaine-Beauregard"
			h.Fake.Realtime = realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine"), Links: []realtime.Link{{ID: "h1", ClientAccountID: id.String()}},
				Observation: domain.Some(realtime.Observation{Accounts: []realtime.Account{{AccountID: "h1", Master: domain.Some(realtime.Master{InstallationID: "laptop", Name: name, Kind: "desktop"})}}})}
			h.Fake.Publish()
			h.Settle()
			h.Key(ui.Super|ui.Shift, ui.KeyS)
			h.Settle()
			if p, ok := statusPanel(h); !ok || p.Bounds.X < 0 || p.Bounds.X+p.Bounds.W > float32(w)+0.5 {
				t.Fatalf("panel outside %d: %+v", w, p)
			}
			if !h.Has(h.Fake.Localizer().Tr(i18n.CallsRingOn, i18n.A("name", name))) {
				t.Fatalf("master name absent: %v", h.TT.Texts())
			}
			for _, a := range h.TT.AccessAll() {
				if a.Focusable && strings.Contains(a.Name, h.Fake.Localizer().T(i18n.AutomaticSelection)) {
					if a.Bounds.X < 0 || a.Bounds.X+a.Bounds.W > float32(w)+0.5 || a.Bounds.H < 28 {
						t.Fatalf("reset inaccessible: %+v", a)
					}
				}
			}
			h.Click(h.Fake.Localizer().T(i18n.AutomaticSelection))
			if !slices.Contains(h.Fake.Asked(), "realtime automatic") {
				t.Fatal("reset not actionable")
			}
			kittest.Snapshot(t, h.TT, fmt.Sprintf("parity-master-fr-%d", w))
		})
	}
}
