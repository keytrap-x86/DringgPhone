package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
)

var longDeviceOptions = []SelectOption{
	{Value: "default", Label: "Par défaut"},
	{Value: "airpods", Label: "AirPods Pro de Jean-Baptiste", Suffix: "(non connecté)"},
	{Value: "usb", Label: "Casque USB très long nom de produit de la marque Exemple Audio Pro Max", Suffix: "(occupé)"},
}

// naturalWidth is the width a one-line text of the control's style has when nothing cuts it.
func naturalWidth(t *testing.T, s string) float32 {
	t.Helper()
	var w float32
	tt := kittest.New(t, func(c *ui.Context) {
		ui.Column(c).Fill().AlignItems(ui.Start).Children(func() { w = Text(c, s, tokens.SelectText).SingleLine().Bounds().W })
	}, kittest.Options{W: 800, H: 100})
	kittest.Settle(tt)
	return w
}

// A long chosen value never loses its trailing status: the label is cut, the suffix is whole.
func TestSelectSuffixIsNeverTruncated(t *testing.T) {
	suffixW := naturalWidth(t, "(non connecté)")
	for _, dark := range []bool{false, true} {
		for _, w := range []float32{240, 280, 320} {
			h, tt := newSelectHarness(t, SelectProps{Options: longDeviceOptions, AccessLabel: "Sortie audio", Key: "out"}, "airpods", kittest.Options{W: int(w) + 48, H: 200, Dark: dark})
			kittest.Settle(tt)
			s, ok := tt.Find("(non connecté)")
			if !ok {
				t.Fatalf("w=%v: the suffix is not drawn", w)
			}
			if s.W < suffixW-0.5 {
				t.Errorf("dark=%v w=%v: the suffix is %.1f wide, its natural width is %.1f: truncated", dark, w, s.W, suffixW)
			}
			if s.X+s.W > h.bounds.X+h.bounds.W {
				t.Errorf("dark=%v w=%v: the suffix %+v leaves the trigger %+v", dark, w, s, h.bounds)
			}
			a, _ := tt.Access("Sortie audio")
			if a.Value != "AirPods Pro de Jean-Baptiste (non connecté)" {
				t.Errorf("accessible value %q", a.Value)
			}
		}
	}
}

// With Wrap the value takes two lines (the suffix under it) and the long rows of the list wrap at the width of the trigger.
func TestSelectWrapShowsTheWholeValueAndWrapsRows(t *testing.T) {
	for _, dark := range []bool{false, true} {
		h, tt := newSelectHarness(t, SelectProps{Options: longDeviceOptions, AccessLabel: "Sortie audio", Key: "out", Wrap: true}, "usb", kittest.Options{W: 300, H: 420, Dark: dark})
		kittest.Settle(tt)
		if h.bounds.H <= tokens.SelectMinHeight+4 {
			t.Errorf("dark=%v: the wrapping trigger did not grow (%.1f high)", dark, h.bounds.H)
		}
		suf, ok := tt.Find("(occupé)")
		if !ok || suf.X+suf.W > h.bounds.X+h.bounds.W || suf.Y+suf.H > h.bounds.Y+h.bounds.H+0.5 {
			t.Errorf("dark=%v: the suffix %+v is not inside the trigger %+v", dark, suf, h.bounds)
		}
		// open the list: the long row wraps at the trigger's width
		tt.Click("Sortie audio")
		kittest.Settle(tt)
		row, ok := tt.AccessByRole(ui.RoleOption, "Casque USB très long nom de produit de la marque Exemple Audio Pro Max (occupé)")
		if !ok || row.Bounds.W == 0 {
			t.Fatalf("dark=%v: the long option is not in the list", dark)
		}
		if row.Bounds.W > h.bounds.W+0.5 {
			t.Errorf("dark=%v: the long row is %.1f wide, the trigger %.1f: it widened the list", dark, row.Bounds.W, h.bounds.W)
		}
		if row.Bounds.H <= SelectItemHeight+4 {
			t.Errorf("dark=%v: the long row did not wrap (%.1f high)", dark, row.Bounds.H)
		}
		kittest.AssertAllNamed(t, tt)
	}
}
