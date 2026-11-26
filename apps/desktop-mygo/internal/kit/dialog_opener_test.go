package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
)

func openOpener(t *testing.T, tt *ui.Tester, open *bool) {
	t.Helper()
	kittest.Settle(tt)
	kittest.Tab(tt)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	kittest.Settle(tt)
	if !*open {
		t.Fatal("the dialog did not open")
	}
}

// (a) The screen moves the focus itself in the closing frame: Opener must not override it.
func TestDialogOpenerNeverOverridesTheScreensFocus(t *testing.T) {
	var open bool
	var opener, other ui.Handle
	focusOther := false
	view := func(c *ui.Context) {
		ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Gap(8).Children(func() {
			if Button(c, ButtonProps{Key: "o", Label: "Ouvrir"}).Bind(&opener).Clicked() {
				open = true
			}
			Button(c, ButtonProps{Key: "x", Label: "Autre"}).Bind(&other)
			r := Dialog(c, DialogProps{Open: &open, Key: "dlg", Title: "Titre", CloseLabel: "Fermer", Opener: &opener, Body: func() { ui.Text(c, "Contenu") }})
			if r.Closed != CloseNone && focusOther {
				other.Focus(c)
			}
		})
	}
	tt := kittest.New(t, view, kittest.Options{W: 600, H: 400, ReduceMotion: true})
	openOpener(t, tt, &open)
	focusOther = true
	tt.Key(0, ui.KeyEscape)
	for i := 0; i < 12; i++ {
		tt.Frame()
		tt.Advance(60 * time.Millisecond)
	}
	if !tt.Focused("Autre") {
		t.Errorf("the screen asked for Autre, focus is %v", focusedNames(tt))
	}
}

// (b) The opener is absent when the dialog closes: no request may stay armed and fire when it comes back later, after the user
// went elsewhere. Also with the exit animation on (the dialog is still leaving while the watch starts).
func TestDialogOpenerLeavesNoRequestArmed(t *testing.T) {
	for _, reduce := range []bool{true, false} {
		var open bool
		var opener ui.Handle
		absent := false
		view := func(c *ui.Context) {
			ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Gap(8).Children(func() {
				if !absent {
					if Button(c, ButtonProps{Key: "o", Label: "Ouvrir"}).Bind(&opener).Clicked() {
						open = true
					}
				}
				Button(c, ButtonProps{Key: "x", Label: "Autre"})
				Dialog(c, DialogProps{Open: &open, Key: "dlg", Title: "Titre", CloseLabel: "Fermer", Opener: &opener, Body: func() { ui.Text(c, "Contenu") }})
			})
		}
		tt := kittest.New(t, view, kittest.Options{W: 600, H: 400, ReduceMotion: reduce})
		openOpener(t, tt, &open)
		absent = true
		tt.Key(0, ui.KeyEscape)
		for i := 0; i < 12; i++ {
			tt.Frame()
			tt.Advance(60 * time.Millisecond)
		}
		if err := tt.Click("Autre"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		absent = false
		for i := 0; i < 4; i++ {
			tt.Frame()
			tt.Advance(60 * time.Millisecond)
		}
		if !tt.Focused("Autre") {
			t.Errorf("reduce=%v: a request made while the opener was absent fired when it came back: focus %v", reduce, focusedNames(tt))
		}
	}
}

// The case Opener exists for still works with the animation on: nothing holds the focus once the dialog has left, so it is asked
// for once and lands on the rebuilt opener.
func TestDialogOpenerStillRestoresARebuiltOpenerWithMotion(t *testing.T) {
	h := &reopenerHarness{use: true}
	tt := kittest.New(t, h.view, kittest.Options{W: 600, H: 400})
	kittest.Settle(tt)
	kittest.Tab(tt)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	kittest.Settle(tt)
	tt.Key(0, ui.KeyEscape)
	for i := 0; i < 12; i++ {
		tt.Frame()
		tt.Advance(60 * time.Millisecond)
	}
	if !tt.Focused("Ouvrir") {
		t.Errorf("the rebuilt opener has no focus: %v", focusedNames(tt))
	}
}
