package kit

import (
	"dringgphone/desktop/internal/kit/kittest"
	"github.com/egoist/mygo/ui"
	"strings"
	"testing"
)

// A focused choice accepts the activation keys even when it is already the
// selected value; activation never escapes the control or chooses a disabled one.
// Parity rows: UI-249.
func TestTabsAndSegmentedAcceptEnterAndSpace(t *testing.T) {
	for _, key := range []ui.Key{ui.KeyEnter, ui.KeySpace} {
		h, tt := newTabs(t, settingsTabs(), kittest.Options{})
		kittest.Tab(tt)
		tt.Key(0, key)
		tt.Frame()
		if h.presses != 1 || h.sel != 0 || !tt.Focused("Apparence") {
			t.Fatalf("tab key%v presses%d sel%d", key, h.presses, h.sel)
		}
		s, st := newSeg(t, transport(), kittest.Options{})
		kittest.Tab(st)
		st.Key(0, ui.KeyRight)
		st.Frame()
		kittest.Settle(st)
		if s.sel != 1 || !st.Focused("TCP") {
			t.Fatal("could not focus second choice")
		}
		// An external model update can change selection while focus remains
		// on the current choice. Activation must select that focused choice.
		s.sel = 0
		st.Frame()
		if !st.Focused("TCP") {
			t.Fatal("external selection stole keyboard focus")
		}
		st.Key(0, key)
		st.Frame()
		if s.sel != 1 || !st.Focused("TCP") {
			t.Fatalf("segment key%v selected%d", key, s.sel)
		}
	}
}

// The actual disabled Select item is dimmed to half opacity, including its
// custom text children. Identical labels isolate dimming from glyph differences.
// Parity rows: UI-206 (opacity; Settings owns the unavailable-choice actions).
func TestSelectDisabledItemPaintsAtHalfOpacity(t *testing.T) {
	_, tt := newSelectHarness(t, SelectProps{AccessLabel: "Devices", Options: []SelectOption{{Value: "default", Label: "Default"}, {Value: "on", Label: "Reference"}, {Value: "off", Label: "Reference", Disabled: true}}}, "default", kittest.Options{W: 400, H: 400})
	if err := tt.Click("Devices"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	kittest.Settle(tt)
	var enabled, disabled ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleOption && a.Name == "Reference" {
			if a.Disabled {
				disabled = a.Bounds
			} else {
				enabled = a.Bounds
			}
		}
	}
	if enabled.W == 0 || disabled.W == 0 {
		t.Fatal("comparison options absent")
	}
	img := tt.Image()
	darkest := func(r ui.Rect) int {
		v := 255
		for y := int(r.Y) + 3; y < int(r.Y+r.H)-3; y++ {
			for x := int(r.X) + 12; x < int(r.X+r.W)-24; x++ {
				v = min(v, int(img.RGBAAt(x, y).R))
			}
		}
		return v
	}
	on, off := darkest(enabled), darkest(disabled)
	want := (255 + on) / 2
	if off < want-5 || off > want+5 {
		t.Fatalf("disabled ink=%d enabled=%d want half over white=%d", off, on, want)
	}
}

// The caller is an individually named heading and its visual box stays within
// the card at minimum width even when the full accessible name is long.
// Parity rows: UI-097.
func TestCallCardCallerIsANamedBoundedHeading(t *testing.T) {
	p := frCard()
	p.Name = strings.Repeat("Anne-Sophie de la Fontaine ", 8)
	p.AccessLabel = p.Name + ", Connecté"
	h, tt := newCardHarness(t, p, kittest.Options{W: 320, H: 800})
	a, ok := tt.AccessByRole(ui.RoleHeading, p.Name)
	if !ok || a.Level != 2 || a.Bounds.W > h.res.Rect.W || a.Bounds.H > 60 {
		t.Fatalf("caller heading %+v present%v card%+v", a, ok, h.res.Rect)
	}
}

// Busy means no Cancel route from either visible cancel control; changing back
// to idle re-enables the ordinary actions with their distinct accessible name.
// Parity rows: UI-143.
func TestTransferBusyDisablesBothCancelControls(t *testing.T) {
	p := blindPanel()
	p.Busy = true
	p.CancelAccessLabel = "Annuler le transfert"
	h, tt := newTransferHarness(t, p, kittest.Options{W: 480, H: 700})
	n := 0
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && (a.Name == p.CloseLabel || a.Name == p.CancelAccessLabel) {
			n++
			if !a.Disabled {
				t.Fatal("busy cancel enabled")
			}
			clickRect(tt, a.Bounds)
		}
	}
	if n != 2 || h.seen["cancel"] != 0 || h.seen["close"] != 0 {
		t.Fatalf("cancel controls%d reports%v", n, h.seen)
	}
	h.props.Busy = false
	tt.Frame()
	kittest.Settle(tt)
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && (a.Name == p.CloseLabel || a.Name == p.CancelAccessLabel) && a.Disabled {
			t.Fatal("cancel remains disabled")
		}
	}
}
