package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
)

// openFromOpener focuses the opener with the keyboard, opens the dialog with Enter and returns the tester.
func openFromOpener(t *testing.T, h *dialogHarness, o kittest.Options) *ui.Tester {
	t.Helper()
	if o.W == 0 {
		o.W, o.H = 1040, 680
	}
	tt := kittest.New(t, h.view, o)
	kittest.Settle(tt)
	for i := 0; i < 8 && !tt.Focused("opener"); i++ {
		kittest.Tab(tt)
	}
	if !tt.Focused("opener") {
		t.Fatal("could not focus the opener")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	kittest.Settle(tt)
	if !h.open {
		t.Fatal("Enter on the opener must open the dialog")
	}
	return tt
}

// The focus returns to the element that opened the dialog on EVERY way out: Escape, a click on the backdrop, the close
// button, and the application clearing its own flag (a footer button).
func TestDialogReturnsFocusToTheOpenerOnEveryClosePath(t *testing.T) {
	paths := []struct {
		name  string
		close func(t *testing.T, h *dialogHarness, tt *ui.Tester)
	}{
		{"escape", func(t *testing.T, h *dialogHarness, tt *ui.Tester) { tt.Key(0, ui.KeyEscape) }},
		{"backdrop", func(t *testing.T, h *dialogHarness, tt *ui.Tester) { tt.ClickAt(8, 8) }},
		{"close button", func(t *testing.T, h *dialogHarness, tt *ui.Tester) {
			if err := tt.Click("Fermer"); err != nil {
				t.Fatal(err)
			}
		}},
		{"application closes it", func(t *testing.T, h *dialogHarness, tt *ui.Tester) {
			if err := tt.Click("Terminer"); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, dark := range []bool{false, true} {
		for _, reduce := range []bool{false, true} {
			for _, pc := range paths {
				h := &dialogHarness{props: DialogProps{Title: "Titre", CloseLabel: "Fermer"}, withButton: true}
				h.props.Footer = func() {
					if ovCtx != nil && ui.Button(ovCtx, "Terminer").Clicked() {
						h.open = false
					}
				}
				tt := openFromOpener(t, h, kittest.Options{Dark: dark, ReduceMotion: reduce})
				pc.close(t, h, tt)
				tt.Frame()
				kittest.Settle(tt)
				if h.open {
					t.Fatalf("%s dark=%v reduce=%v: the dialog stayed open", pc.name, dark, reduce)
				}
				if !tt.Focused("opener") {
					t.Errorf("%s dark=%v reduce=%v: the focus did not return to the opener", pc.name, dark, reduce)
				}
			}
		}
	}
}

// reopenerHarness has an opener that is a NEW element each time the dialog closes (its key changes), the case where the
// focus MyGo restores is lost, and shows the kit handing it back through DialogProps.Opener.
type reopenerHarness struct {
	open   bool
	gen    int
	opener ui.Handle
	use    bool
}

func (h *reopenerHarness) view(c *ui.Context) {
	ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Children(func() {
		b := Button(c, ButtonProps{Key: h.gen, Label: "Ouvrir"}).Bind(&h.opener)
		if b.Clicked() {
			h.open = true
		}
		p := DialogProps{Open: &h.open, Key: "dlg", Title: "Titre", CloseLabel: "Fermer", Body: func() { ui.Text(c, "Contenu") }}
		if h.use {
			p.Opener = &h.opener
		}
		r := Dialog(c, p)
		if r.Closed != CloseNone {
			h.gen++ // the opener is rebuilt as another element
		}
	})
}

func TestDialogOpenerHandleRestoresFocusToARebuiltOpener(t *testing.T) {
	for _, use := range []bool{false, true} {
		h := &reopenerHarness{use: use}
		tt := kittest.New(t, h.view, kittest.Options{W: 600, H: 400, ReduceMotion: true})
		kittest.Settle(tt)
		kittest.Tab(tt)
		if !tt.Focused("Ouvrir") {
			t.Fatal("could not focus the opener")
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		kittest.Settle(tt)
		if !h.open {
			t.Fatal("did not open")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		kittest.Settle(tt)
		kittest.Settle(tt)
		got := tt.Focused("Ouvrir")
		t.Logf("Opener set=%v: focus on the rebuilt opener = %v", use, got)
		if use && !got {
			t.Error("with Opener the focus must return to the rebuilt opener")
		}
	}
}

// Dialog.Actions gives the same spacing in every dialog: tokens.DialogActionsTop from the description to the first button
// and tokens.DialogActionsGap between the buttons, with the buttons as wide as the dialog's content.
func TestDialogActionsSpacing(t *testing.T) {
	for _, v := range []DialogVariant{DialogSmall, DialogGeneric} {
		h := &dialogHarness{open: true, props: DialogProps{Variant: v, Title: "Confirmer", Description: "Cette action est définitive.", CloseLabel: "Fermer", Body: func() {}}}
		h.props.Actions = func() {
			Button(ovCtx, ButtonProps{Key: "cancel", Label: "Annuler", Variant: VariantOutline})
			Button(ovCtx, ButtonProps{Key: "ok", Label: "Supprimer", Variant: VariantDestructive})
		}
		tt := kittest.New(t, h.view, kittest.Options{W: 800, H: 600, ReduceMotion: true})
		kittest.Settle(tt)
		a, _ := tt.Access("Annuler")
		b, _ := tt.Access("Supprimer")
		if a.Bounds.W == 0 || b.Bounds.W == 0 {
			t.Fatalf("variant %d: the actions were not built", v)
		}
		if gap := b.Bounds.Y - (a.Bounds.Y + a.Bounds.H); gap < 7.5 || gap > 8.5 {
			t.Errorf("variant %d: gap between the buttons %.1f, want 8", v, gap)
		}
		if a.Bounds.W != b.Bounds.W {
			t.Errorf("variant %d: the buttons are %.0f and %.0f wide, want a stretched column", v, a.Bounds.W, b.Bounds.W)
		}
		if v == DialogSmall {
			desc, ok := tt.Find("Cette action est définitive.")
			if !ok {
				t.Fatal("no description")
			}
			if gap := a.Bounds.Y - (desc.Y + desc.H); gap < 15.5 || gap > 20 {
				t.Errorf("gap description to first button %.1f, want about 16", gap)
			}
		}
	}
}
