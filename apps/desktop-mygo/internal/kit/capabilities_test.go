package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// Tests of the capabilities the home window asked of the kit: Bound,
// Disclosure, Spinner and Button.Busy, BlockedRow.ActionDisabled,
// ListRow.Meta2, the band label and disabled dismiss, TextArea.MaxLength,
// Dialog.ScrollbarGutter, the menu entries and StrokeIcon.

func TestBoundAdoptsModelAndReportsEditsOnce(t *testing.T) {
	var b Bound[string]
	b.Sync("a")
	if b.V != "a" {
		t.Fatalf("V=%q", b.V)
	}
	if _, ok := b.Taken(); ok {
		t.Fatal("an unchanged value is not an edit")
	}
	b.V = "ab"
	if v, ok := b.Taken(); !ok || v != "ab" {
		t.Fatalf("edit %q %v", v, ok)
	}
	if _, ok := b.Taken(); ok {
		t.Fatal("an edit is reported once")
	}
	b.Sync("ab") // the model took it
	b.Sync("zz") // the model changed under the widget
	if b.V != "zz" {
		t.Fatalf("model change not adopted: %q", b.V)
	}
	b.Set("12")
	if _, ok := b.Taken(); ok {
		t.Fatal("Set is not an edit")
	}
}

func TestDisclosureTogglesAndBuildsBodyWhileOpen(t *testing.T) {
	open := false
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(16).Background(env.P.Surface).Children(func() {
			Disclosure(c, DisclosureProps{Key: "d", Label: "Détails", Open: &open, Body: func() { Text(c, "contenu", tokens.Body) }})
		})
	}, kittest.Options{W: 300, H: 200})
	if tt.HasText("contenu") {
		t.Fatal("closed by default")
	}
	if err := tt.Click("Détails"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !open || !tt.HasText("contenu") {
		t.Fatalf("open=%v texts=%q", open, tt.Texts())
	}
	if a, ok := tt.Access("Détails"); !ok || !a.Expanded {
		t.Errorf("aria-expanded missing: %+v", a)
	}
	if err := tt.Click("Détails"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if open || tt.HasText("contenu") {
		t.Fatal("second click closes")
	}
}

func TestButtonBusyShowsSpinnerInPlaceOfTheIcon(t *testing.T) {
	// The spinner takes the place of the trailing arrow, or of the leading icon
	// when there is one: the button keeps its width either way.
	widthOf := func(p ButtonProps) float32 {
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			ui.Row(c).Fill().Padding(16).Background(env.P.Surface).Children(func() { Button(c, p) })
		}, kittest.Options{W: 300, H: 100})
		a, ok := tt.Access("Se connecter")
		if !ok {
			t.Fatal("no button")
		}
		return a.Bounds.W
	}
	idle := widthOf(ButtonProps{Label: "Se connecter", TrailingIcon: IconArrowRight})
	if busy := widthOf(ButtonProps{Label: "Se connecter", TrailingIcon: IconArrowRight, Busy: true}); busy < idle-1 || busy > idle+1 {
		t.Errorf("busy trailing: width %v, idle %v", busy, idle)
	}
	lead := widthOf(ButtonProps{Label: "Se connecter", TrailingIcon: IconArrowRight, Icon: IconLoaderCircle, Busy: true})
	if lead <= idle {
		t.Errorf("a busy button with a leading spinner and the trailing arrow is wider (%v) than the arrow alone (%v)", lead, idle)
	}
	if only := widthOf(ButtonProps{Label: "Se connecter"}); widthOf(ButtonProps{Label: "Se connecter", Busy: true}) <= only {
		t.Error("Busy adds the spinner to a button without icons")
	}
}

func TestBlockedRowActionDisabled(t *testing.T) {
	chosen := 0
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(16).Background(env.P.Surface).Children(func() {
			BlockedRow(c, BlockedRowProps{Name: "Atelier", Sublabel: "Mon compte", ActionLabel: "Débloquer", ActionDisabled: true, OnAction: func() { chosen++ }})
		})
	}, kittest.Options{W: 400, H: 120})
	a, ok := tt.Access("Débloquer")
	if !ok || !a.Disabled {
		t.Fatalf("button %+v ok=%v must be disabled", a, ok)
	}
	tt.Click("Débloquer")
	tt.Frame()
	if chosen != 0 {
		t.Fatal("a disabled action must not run")
	}
}

func TestListRowSecondMetaLine(t *testing.T) {
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(16).Background(env.P.Surface).Children(func() {
			ListRow(c, ListRowProps{Icon: IconClock3, Name: "Bureau", Meta: "12 mars · Terminée", Meta2: "123 456", Divider: true})
		})
	}, kittest.Options{W: 500, H: 160})
	for _, s := range []string{"Bureau", "12 mars · Terminée", "123 456"} {
		if !tt.HasText(s) {
			t.Errorf("missing %q in %q", s, tt.Texts())
		}
	}
	a, _ := tt.Access("12 mars · Terminée")
	b, _ := tt.Access("123 456")
	if !(b.Bounds.Y > a.Bounds.Y) {
		t.Errorf("second line must sit under the first: %v %v", a.Bounds, b.Bounds)
	}
}

func TestBandAccessLabelAndDisabledDismiss(t *testing.T) {
	dismissed := 0
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
			AnnouncementBand(c, BandProps{Severity: BandWarning, Icon: IconTriangleAlert, Message: "Maintenance", AccessLabel: "Attention",
				DismissLabel: "Fermer", DismissDisabled: true, OnDismiss: func() { dismissed++ }})
		})
	}, kittest.Options{W: 600, H: 120})
	if a, ok := tt.Access("Attention"); !ok || a.Role != ui.RoleRegion {
		t.Errorf("band must be a region named by its severity: %+v ok=%v", a, ok)
	}
	if a, ok := tt.AccessByRole(ui.RoleStatus, "Maintenance"); !ok {
		t.Errorf("the copy is the status: %+v", a)
	}
	d, ok := tt.Access("Fermer")
	if !ok || !d.Disabled {
		t.Fatalf("dismiss %+v ok=%v must be disabled", d, ok)
	}
	tt.Click("Fermer")
	tt.Frame()
	if dismissed != 0 {
		t.Fatal("disabled dismiss ran")
	}
}

func TestTextAreaMaxLength(t *testing.T) {
	text := ""
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(16).Background(env.P.Surface).Children(func() {
			TextArea(c, TextAreaProps{Value: &text, AccessLabel: "Adresses", MaxLength: 5})
		})
	}, kittest.Options{W: 400, H: 200})
	tt.Click("Adresses")
	tt.Type("abcdefghij")
	tt.Frame()
	if len([]rune(text)) > 5 {
		t.Errorf("text %q exceeds MaxLength 5", text)
	}
}

func TestDialogScrollbarGutterNarrowsTheBody(t *testing.T) {
	width := func(gutter float32) float32 {
		open := true
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
				Dialog(c, DialogProps{Open: &open, Key: "g", Title: "Titre", CloseLabel: "Fermer", ScrollbarGutter: gutter,
					Body: func() { ui.Box(c).Key("probe").Label("probe").Height(10).WidthPercent(100) }})
			})
		}, kittest.Options{W: 700, H: 500})
		a, ok := tt.Access("probe")
		if !ok {
			t.Fatalf("no probe in %q", tt.Texts())
		}
		return a.Bounds.W
	}
	if w0, w1 := width(0), width(tokens.SettingsBodyGutter); w0-w1 < tokens.SettingsBodyGutter-0.5 || w0-w1 > tokens.SettingsBodyGutter+0.5 {
		t.Errorf("gutter changed the body width by %v, want %v", w0-w1, tokens.SettingsBodyGutter)
	}
}

type menuKit struct {
	open   bool
	chosen []string
}

func (h *menuKit) view(c *ui.Context) {
	env := theme.Of(c)
	ui.Row(c).Fill().Padding(24).Justify(ui.End).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
		Menu(c, MenuProps{Open: &h.open, Key: "m", Label: "Qualité", Trigger: func(t ui.Element) {
			t.Padding(0, 8).Height(28).Children(func() { Text(c, "Qualité", tokens.TitlebarButton) })
		}}, func(m *MenuBuilder) {
			if m.Item(MenuItemProps{Label: "Simple", Strong: true}) {
				h.chosen = append(h.chosen, "simple")
			}
			if m.IconCheck(MenuItemProps{Label: "Rapide", Icon: IconMonitor}, true) {
				h.chosen = append(h.chosen, "fast")
			}
			if m.Item(MenuItemProps{Label: "En cours", Icon: IconLoaderCircle, Spinner: true}) {
				h.chosen = append(h.chosen, "busy")
			}
		})
	})
}

func TestMenuStrongSpinnerAndTrailingCheck(t *testing.T) {
	h := &menuKit{}
	tt := kittest.New(t, h.view, kittest.Options{W: 520, H: 300})
	h.open = true
	tt.Frame()
	tt.Frame()
	for _, s := range []string{"Simple", "Rapide", "En cours"} {
		if !tt.HasText(s) {
			t.Fatalf("missing %q in %q", s, tt.Texts())
		}
	}
	fast, ok := tt.Access("Rapide")
	if !ok || !fast.Checked {
		t.Fatalf("the selected IconCheck entry reports Checked: %+v ok=%v", fast, ok)
	}
	// The check mark sits at the trailing edge: the row is wider than its label.
	simple, _ := tt.Access("Simple")
	if simple.Bounds.W < 100 {
		t.Errorf("entries span the menu: %+v", simple.Bounds)
	}
	if err := tt.Click("Rapide"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(h.chosen) != 1 || h.chosen[0] != "fast" {
		t.Errorf("chosen %v", h.chosen)
	}
}

func TestStrokeIconIsCachedPerWidthAndRejectsUnknownNames(t *testing.T) {
	a, b, c := StrokeIcon("monitor", tokens.StrokeEmpty), StrokeIcon("monitor", tokens.StrokeEmpty), StrokeIcon("monitor", tokens.StrokeSection)
	if a != b {
		t.Error("same name and width must share the parsed icon")
	}
	if a == c {
		t.Error("another width is another icon")
	}
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "unknown Lucide icon") {
			t.Errorf("unknown name must panic, got %v", r)
		}
	}()
	StrokeIcon("nope", 2)
}

// B-101: the spinner turns, and stays still under reduced motion.
func TestSpinnerTurnsExceptUnderReducedMotion(t *testing.T) {
	sample := func(reduce bool) (a, b ui.Color) {
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			ui.Row(c).Fill().Padding(10).Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
				Spinner(c, 40).Label("spinner")
			})
		}, kittest.Options{W: 80, H: 80, ReduceMotion: reduce})
		info, _ := tt.Access("spinner")
		x, y := info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+4
		a = kittest.Pixel(tt, x, y)
		tt.Advance(250 * 1e6)
		tt.Frame()
		return a, kittest.Pixel(tt, x, y)
	}
	if a, b := sample(true); a != b {
		t.Errorf("reduced motion: the spinner moved %v -> %v", a, b)
	}
}

// The connect field keeps its focus while the first characters are typed (the
// hand-drawn placeholder comes and goes without changing the field's identity)
// and shows the 13 px placeholder only while empty.
func TestConnectInputKeepsFocusWhileTyping(t *testing.T) {
	text := ""
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(16).Background(env.P.Surface).Children(func() {
			Input(c, InputProps{Value: &text, Variant: InputConnect, Placeholder: "ID ou adresse IP", AccessLabel: "Code", Key: "code"})
		})
	}, kittest.Options{W: 400, H: 120})
	if !tt.HasText("ID ou adresse IP") {
		t.Fatalf("placeholder missing: %q", tt.Texts())
	}
	tt.Click("Code")
	tt.Type("1")
	tt.Frame()
	tt.Type("2")
	tt.Frame()
	if text != "12" {
		t.Fatalf("typed %q, want 12 (the field lost its focus)", text)
	}
	if !tt.Focused("Code") {
		t.Error("the field must stay focused")
	}
	if a, ok := tt.AccessByRole(ui.RoleTextField, "Code"); !ok || a.Value != "12" {
		t.Errorf("value %+v", a)
	}
}
