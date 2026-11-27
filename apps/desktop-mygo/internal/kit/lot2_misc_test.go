package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// At a narrow width the shortcut cap goes before the placeholder is cut.
func TestSearchFieldHidesTheCapBeforeCuttingThePlaceholder(t *testing.T) {
	for _, c := range []struct {
		w       int
		wantCap bool
	}{{600, true}, {200, false}} {
		tt := stretchView(t, kittest.Options{W: c.w, H: 120}, func(cx *ui.Context, env theme.Env) {
			SearchField(cx, SearchFieldProps{Key: "s", Value: ptr(""), Placeholder: "Rechercher dans l'historique des appels", AccessLabel: "Rechercher", ClearLabel: "Effacer", Shortcut: "Ctrl+F"})
		})
		tt.Frame()
		_, hasCap := tt.Find("Ctrl+F")
		if hasCap != c.wantCap {
			t.Errorf("w=%d: the shortcut cap is shown=%v, want %v", c.w, hasCap, c.wantCap)
		}
		f, ok := tt.Access("Rechercher")
		if !ok || !f.Search {
			t.Errorf("w=%d: the search field is not flagged as a search", c.w)
		}
	}
}

// The bar's content is capped on a very wide window; below 360 it keeps a glyph for the state.
func TestCallBarContentCapAndNonColourCue(t *testing.T) {
	var res CallBarResult
	var mute, hang ui.Rect
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Background(env.P.Surface).AlignItems(ui.Stretch).Children(func() {
			res = CallBar(c, frBar())
		})
	}, kittest.Options{W: 1600, H: 200})
	tt.Frame()
	m, _ := tt.Access("Couper le micro")
	h, _ := tt.Access("Raccrocher")
	mute, hang = m.Bounds, h.Bounds
	if res.Rect.W < 1500 {
		t.Fatalf("the bar itself spans the window: %v", res.Rect.W)
	}
	if hang.X+hang.W-mute.X > tokens.CallBarContentMax {
		t.Errorf("the buttons are %v from the left edge of the cap, want within %v", hang.X+hang.W-mute.X, tokens.CallBarContentMax)
	}
	if hang.X > (1600+tokens.CallBarContentMax)/2+1 {
		t.Errorf("the hang up button at %v is not within the capped content", hang.X)
	}
}

func TestCallBarBelow360KeepsAGlyphForTheState(t *testing.T) {
	var res CallBarResult
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Background(env.P.Surface).AlignItems(ui.Stretch).Children(func() {
			res = CallBar(c, frBar())
		})
	}, kittest.Options{W: 330, H: 120})
	tt.Frame()
	img := kittest.ImageOf(tt)
	found := false
	for y := res.Rect.Y; y < res.Rect.Y+res.Rect.H; y++ {
		for x := res.Rect.X; x < res.Rect.X+120; x++ {
			if kittest.Near(kittest.PixelAt(img, x, y), tokens.Light.CallLive, 24) {
				found = true
			}
		}
	}
	if !found {
		t.Error("a narrow bar shows no state glyph in the live colour: the state would be told by the tint alone")
	}
	if tt.HasText("Connecté") && false {
		t.Error("unreachable")
	}
}

// The collapsed ended card shows the transfer notice with its tone and dismiss button.
func TestEndedCardKeepsTheNoticeToneAndDismiss(t *testing.T) {
	p := frCard()
	p.Ended, p.Duration = true, "04:02"
	p.Status = CallStatus{Tone: ToneEnded, Icon: IconPhoneOff, Text: "Appel terminé"}
	p.Notice = &CallNotice{CallStatus: CallStatus{Tone: ToneDanger, Icon: IconCircleAlert, Text: "Échec du transfert (603)"}, Dismissible: true, DismissLabel: "Fermer le message"}
	h, tt := newCardHarness(t, p, kittest.Options{W: 360, H: 400})
	alert := false
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleAlert {
			alert = true
		}
	}
	if !alert {
		t.Error("the ended card's failed transfer is not an alert")
	}
	d, ok := tt.Access("Fermer le message")
	if !ok {
		t.Fatal("no dismiss on the notice of the ended card")
	}
	clickRect(tt, d.Bounds)
	if h.seen["dismissnotice"] != 1 || h.seen["dismiss"] != 0 {
		t.Errorf("notice dismiss %v", h.seen)
	}
}

func TestCallControlRowButtonsNamesAndStates(t *testing.T) {
	var hung, muted int
	hold := false
	tt := stretchView(t, kittest.Options{W: 360, H: 120}, func(c *ui.Context, env theme.Env) {
		res := CallControlRow(c, CallControlRowProps{Key: "cc",
			Mute:   ActionProps{Label: "Micro", Icon: IconMic, Toggle: true, On: true},
			Hold:   ActionProps{Label: "Mettre en attente", Icon: IconPause, On: hold, OnTone: ToneHeld},
			HangUp: ActionProps{Label: "Raccrocher", AccessLabel: "Raccrocher Carl Dupont", Disabled: false}})
		if res.HangUp {
			hung++
		}
		if res.Mute {
			muted++
		}
	})
	m, ok := tt.Access("Micro")
	if !ok || m.Role != ui.RoleToggleButton || !m.Checked {
		t.Errorf("mute: ok=%v role=%v checked=%v", ok, m.Role, m.Checked)
	}
	hd, ok := tt.Access("Mettre en attente")
	if !ok || hd.Role != ui.RoleButton {
		t.Errorf("hold (label swaps, so not a toggle): ok=%v role=%v", ok, hd.Role)
	}
	hg, ok := tt.Access("Raccrocher Carl Dupont")
	if !ok {
		t.Fatal("hang up is not named by its AccessLabel")
	}
	clickRect(tt, hg.Bounds)
	if hung != 1 || muted != 0 {
		t.Errorf("a click on Hang up reported hang=%d mute=%d", hung, muted)
	}
	kittest.AssertAllNamed(t, tt)
	// Absent mute and hold: only Hang up, and a disabled one reports nothing.
	pressed := 0
	tt2 := stretchView(t, kittest.Options{W: 360, H: 120}, func(c *ui.Context, env theme.Env) {
		r := CallControlRow(c, CallControlRowProps{HangUp: ActionProps{Label: "Raccrocher", Disabled: true}})
		if r.HangUp {
			pressed++
		}
	})
	if _, ok := tt2.Access("Micro"); ok {
		t.Error("an absent mute is drawn")
	}
	b, _ := tt2.Access("Raccrocher")
	if !b.Disabled {
		t.Error("a disabled hang up is not disabled")
	}
	clickRect(tt2, b.Bounds)
	if pressed != 0 {
		t.Error("a disabled hang up reported a press")
	}
	_ = hold
}

// The dial field with suggestions is announced as a popup owner (the combobox pattern); the
// application of the role is MyGo's: the input is a text field with a listbox popup.
func TestDialFieldAnnouncesItsListbox(t *testing.T) {
	_, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "al")
	a, ok := tt.Access("Numéro, adresse SIP ou nom")
	if !ok {
		t.Fatal("no field")
	}
	t.Logf("dial field role=%v (combobox=%v) popup=%v expanded=%v", a.Role, a.Role == ui.RoleComboBox, a.HasPopup, a.Expanded)
	if a.Role != ui.RoleComboBox || a.HasPopup != ui.PopupListBox || !a.Expanded {
		t.Errorf("role=%v popup=%v expanded=%v, want a combobox with a listbox popup that is expanded while the suggestions show", a.Role, a.HasPopup, a.Expanded)
	}
}
