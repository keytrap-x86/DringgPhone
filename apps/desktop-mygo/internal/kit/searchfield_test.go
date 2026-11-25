package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type searchHarness struct {
	props SearchFieldProps
	value string
	res   SearchFieldResult
	seen  map[string]int
}

func newSearchHarness(t *testing.T, p SearchFieldProps, o kittest.Options) (*searchHarness, *ui.Tester) {
	if p.AccessLabel == "" {
		p.AccessLabel = "Rechercher dans l'historique"
	}
	if p.ClearLabel == "" {
		p.ClearLabel = "Effacer la recherche"
	}
	h := &searchHarness{props: p, seen: map[string]int{}}
	tt := stretchView(t, o, func(c *ui.Context, env theme.Env) {
		pp := h.props
		pp.Value = &h.value
		h.res = SearchField(c, pp)
		for n, on := range map[string]bool{"changed": h.res.Changed, "cleared": h.res.Cleared, "blurred": h.res.Blurred, "submitted": h.res.Submitted} {
			if on {
				h.seen[n]++
			}
		}
	})
	return h, tt
}

func TestSearchFieldHeightAndHint(t *testing.T) {
	h, tt := newSearchHarness(t, SearchFieldProps{Placeholder: "Rechercher", Shortcut: "Ctrl+F"}, kittest.Options{})
	if h.res.Rect.H != tokens.SearchFieldHeight {
		t.Errorf("height %v, want %v", h.res.Rect.H, tokens.SearchFieldHeight)
	}
	if _, ok := tt.Access("Ctrl+F"); !ok {
		t.Error("the shortcut hint is not shown on an empty, unfocused field")
	}
	if _, ok := tt.Access("Effacer la recherche"); ok {
		t.Error("the clear button shows on an empty field")
	}
	clickRect(tt, h.res.Rect)
	if !h.res.Focused {
		t.Fatal("click did not focus")
	}
	if _, ok := tt.Access("Ctrl+F"); ok {
		t.Error("the hint stays while the field has the focus")
	}
}

func TestSearchFieldClearButton(t *testing.T) {
	h, tt := newSearchHarness(t, SearchFieldProps{}, kittest.Options{})
	clickRect(tt, h.res.Rect)
	tt.Type("dup")
	tt.Frame()
	tt.Frame()
	if h.value != "dup" || h.seen["changed"] == 0 {
		t.Fatalf("typing: %q changed=%d", h.value, h.seen["changed"])
	}
	if !h.res.Focused {
		t.Error("the clear button appearing took the focus (the field must keep its place in the tree)")
	}
	cl, ok := tt.Access("Effacer la recherche")
	if !ok {
		t.Fatal("no clear button with text")
	}
	clickRect(tt, cl.Bounds)
	if h.value != "" || h.seen["cleared"] != 1 {
		t.Errorf("clear: %q cleared=%d", h.value, h.seen["cleared"])
	}
	if !h.res.Focused {
		t.Error("clearing left the field without the focus")
	}
	if _, ok := tt.Access("Effacer la recherche"); ok {
		t.Error("the clear button stays on an empty field")
	}
}

func TestSearchFieldEscapeClearsThenBlurs(t *testing.T) {
	h, tt := newSearchHarness(t, SearchFieldProps{}, kittest.Options{})
	clickRect(tt, h.res.Rect)
	tt.Type("dup")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if h.value != "" || h.seen["cleared"] != 1 || h.seen["blurred"] != 0 {
		t.Errorf("first escape: value %q cleared=%d blurred=%d", h.value, h.seen["cleared"], h.seen["blurred"])
	}
	if !h.res.Focused {
		t.Error("the first escape left the field")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if h.seen["blurred"] != 1 || h.res.Focused {
		t.Errorf("second escape: blurred=%d focused=%v", h.seen["blurred"], h.res.Focused)
	}
}

func TestSearchFieldAccessibilityAndDescription(t *testing.T) {
	_, tt := newSearchHarness(t, SearchFieldProps{Placeholder: "Rechercher", ResultsLabel: "3 résultats"}, kittest.Options{})
	in, ok := tt.Access("Rechercher dans l'historique")
	if !ok || in.Role != ui.RoleTextField || in.Placeholder != "Rechercher" || in.Description != "3 résultats" {
		t.Errorf("field: ok=%v role=%v placeholder=%q description=%q", ok, in.Role, in.Placeholder, in.Description)
	}
}

func TestSearchFieldInBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		h, tt := newSearchHarness(t, SearchFieldProps{Placeholder: "Rechercher"}, kittest.Options{Dark: dark})
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		// The fill is the muted surface of the search variant, away from the icon and the text.
		if got := kittest.Pixel(tt, h.res.Rect.X+h.res.Rect.W-3, h.res.Rect.Y+h.res.Rect.H/2); !kittest.Near(got, pal.SurfaceMuted, 4) {
			t.Errorf("dark=%v: fill %+v, want %+v", dark, got, pal.SurfaceMuted)
		}
	}
}
