package kit

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

type transferHarness struct {
	props TransferPanelProps
	res   TransferPanelResult
	seen  map[string]int
	seg   int
	dest  string
	query string
	sel   int
}

func newTransferHarness(t testing.TB, p TransferPanelProps, o kittest.Options) (*transferHarness, *ui.Tester) {
	h := &transferHarness{props: p, seen: map[string]int{}}
	tt := stretchView(t, o, func(c *ui.Context, env theme.Env) {
		pp := h.props
		pp.Mode = func() {
			Segmented(c, SegmentedProps{Key: "mode", Selected: &h.seg, AccessLabel: "Mode de transfert", Options: []SegmentedOption{{Label: "À l'aveugle"}, {Label: "Supervisé"}}})
		}
		pp.Search = func() {
			SearchField(c, SearchFieldProps{Key: "q", Value: &h.query, Placeholder: "Rechercher un contact", AccessLabel: "Rechercher un contact", ClearLabel: "Effacer"})
		}
		pp.Results = func() {
			for i, n := range []string{"Carl Dupont", "Caroline de la Fontaine"} {
				if TransferResultRow(c, TransferResultProps{Key: i, Name: n, Detail: "71" + string(rune('0'+i)), Selected: h.sel == i}) {
					h.sel = i
					h.seen["result"]++
				}
			}
		}
		var destInput ui.Element
		pp.DestinationInput = &destInput
		pp.Destination = func() {
			r := DialField(c, DialFieldProps{Key: "dest", Value: &h.dest, Placeholder: "Transférer vers", AccessLabel: "Transférer vers", BackspaceLabel: "Effacer", Invalid: pp.Error != ""})
			destInput = r.Input
		}
		h.res = TransferPanel(c, pp)
		for n, on := range map[string]bool{"close": h.res.Close, "cancel": h.res.Cancel, "confirm": h.res.Confirm} {
			if on {
				h.seen[n]++
			}
		}
	})
	return h, tt
}

func blindPanel() TransferPanelProps {
	return TransferPanelProps{Title: "Transférer Alice Martin", CloseLabel: "Fermer le panneau", CancelLabel: "Annuler", ConfirmLabel: "Appeler pour consulter"}
}

func TestTransferPanelPartsAndFooterAtEveryWidth(t *testing.T) {
	for _, w := range []int{320, 360, 480, 760} {
		h, tt := newTransferHarness(t, blindPanel(), kittest.Options{W: w, H: 700})
		for _, n := range []string{"Mode de transfert", "Rechercher un contact", "Transférer vers", "Annuler", "Appeler pour consulter", "Fermer le panneau"} {
			a, ok := tt.Access(n)
			if !ok {
				t.Errorf("w=%d: %q missing", w, n)
				continue
			}
			if a.Bounds.X < 0 || a.Bounds.X+a.Bounds.W > float32(w)+0.5 {
				t.Errorf("w=%d: %q overflows: %+v", w, n, a.Bounds)
			}
		}
		if cf, ok := tt.Access("Appeler pour consulter"); ok && cf.Bounds.W < 150 {
			t.Errorf("w=%d: the long confirm label is squeezed to %v", w, cf.Bounds.W)
		}
		if h.res.Rect.W > float32(w) {
			t.Errorf("w=%d: panel %v", w, h.res.Rect.W)
		}
	}
}

func TestTransferPanelActions(t *testing.T) {
	h, tt := newTransferHarness(t, blindPanel(), kittest.Options{W: 480, H: 700})
	click := func(name string) {
		a, ok := tt.Access(name)
		if !ok {
			t.Fatalf("no %q", name)
		}
		clickRect(tt, a.Bounds)
	}
	click("Fermer le panneau")
	click("Annuler")
	click("Appeler pour consulter")
	if h.seen["close"] != 1 || h.seen["cancel"] != 1 || h.seen["confirm"] != 1 {
		t.Errorf("%v", h.seen)
	}
	click("Caroline de la Fontaine")
	if h.sel != 1 || h.seen["result"] != 1 {
		t.Errorf("result row: sel=%d %v", h.sel, h.seen)
	}
	r, _ := tt.Access("Caroline de la Fontaine")
	if !r.Selected && !r.Checked {
		t.Error("the chosen result is not announced as selected")
	}
}

func TestTransferPanelDisabledConfirmShowsItsReasonAndErrorIsAnAlert(t *testing.T) {
	p := blindPanel()
	p.ConfirmDisabled, p.DisabledReason, p.Error = true, "Terminez d'abord la consultation", "Saisissez un numéro ou une adresse SIP"
	h, tt := newTransferHarness(t, p, kittest.Options{W: 480, H: 700})
	cf, _ := tt.Access("Appeler pour consulter")
	if !cf.Disabled || cf.Description != "Terminez d'abord la consultation" {
		t.Errorf("confirm: disabled=%v description=%q", cf.Disabled, cf.Description)
	}
	clickRect(tt, cf.Bounds)
	if h.seen["confirm"] != 0 {
		t.Error("a disabled confirm reported")
	}
	if !tt.HasText("Terminez d'abord la consultation") {
		t.Error("the disabled reason is not visible as text")
	}
	alert, ok := tt.AccessByRole(ui.RoleAlert, "Saisissez un numéro ou une adresse SIP")
	if !ok {
		t.Fatal("the inline error is not an alert")
	}
	dest, _ := tt.Access("Transférer vers")
	if alert.Bounds.Y < dest.Bounds.Y+dest.Bounds.H || !dest.Invalid {
		t.Errorf("error %+v must sit under the invalid destination %+v", alert.Bounds, dest.Bounds)
	}
	if !slices.Contains(dest.ErrorMessage, p.Error) {
		t.Errorf("destination ErrorMessage = %v, want %q", dest.ErrorMessage, p.Error)
	}
}

func TestConsultPanel(t *testing.T) {
	var res ConsultPanelResult
	seen := map[string]int{}
	p := ConsultPanelProps{Title: "Consultation avec Carl Dupont (710)", Subtitle: "Alice Martin en attente", Duration: "02:03", DurationLabel: "Durée 02:03",
		Status: CallStatus{Tone: ToneLive, Icon: IconCircleCheck, Text: "Prêt"}, CompleteLabel: "Terminer le transfert", ReturnLabel: "Revenir à Alice Martin"}
	tt := stretchView(t, kittest.Options{W: 360, H: 500}, func(c *ui.Context, env theme.Env) {
		pp := p
		pp.Controls = func() {
			CallControlRow(c, CallControlRowProps{HangUp: ActionProps{Label: "Raccrocher Carl"}, Size: 36})
		}
		res = ConsultPanel(c, pp)
		if res.Complete {
			seen["complete"]++
		}
		if res.Return {
			seen["return"]++
		}
	})
	for _, n := range []string{"Terminer le transfert", "Revenir à Alice Martin", "Raccrocher Carl"} {
		a, ok := tt.Access(n)
		if !ok {
			t.Fatalf("no %q", n)
		}
		clickRect(tt, a.Bounds)
	}
	if seen["complete"] != 1 || seen["return"] != 1 {
		t.Errorf("%v", seen)
	}
	if !tt.HasText("Prêt") || !tt.HasText("Alice Martin en attente") {
		t.Error("status or subtitle missing")
	}
	// Disabled while not ready.
	p.CompleteDisabled = true
	seen = map[string]int{}
	tt = stretchView(t, kittest.Options{W: 360, H: 500}, func(c *ui.Context, env theme.Env) {
		res = ConsultPanel(c, p)
		if res.Complete {
			seen["complete"]++
		}
	})
	a, _ := tt.Access("Terminer le transfert")
	clickRect(tt, a.Bounds)
	if seen["complete"] != 0 || !a.Disabled {
		t.Error("a disabled Complete reported")
	}
}

func TestShortcutSheet(t *testing.T) {
	groups := []ShortcutGroup{
		{Title: "Appels", Items: []Shortcut{
			{Keys: []string{"Ctrl", "Entrée"}, Label: "Répondre à l'appel entrant"},
			{Keys: []string{"Ctrl", "Maj", "M"}, Label: "Couper ou réactiver le micro", New: true}}},
		{Title: "Navigation", Items: []Shortcut{{Keys: []string{"Ctrl", "1"}, Label: "Aller au clavier"}}},
	}
	for _, w := range []int{320, 480} {
		tt := stretchView(t, kittest.Options{W: w, H: 500}, func(c *ui.Context, env theme.Env) {
			ShortcutSheet(c, ShortcutSheetProps{Groups: groups, NewLabel: "Nouveau"})
		})
		if _, ok := tt.Access("Ctrl+Maj+M"); !ok {
			t.Fatalf("w=%d: a row has no accessible key text", w)
		}
		for _, a := range tt.AccessAll() {
			if a.Bounds.X < 0 || a.Bounds.X+a.Bounds.W > float32(w)+0.5 {
				t.Errorf("w=%d: %q overflows %+v", w, a.Name, a.Bounds)
			}
		}
		if !tt.HasText("Nouveau") || !tt.HasText("Appels") || !tt.HasText("Navigation") {
			t.Errorf("w=%d: tag or headings missing", w)
		}
	}
	// A key cap is mono and has the muted look in both themes.
	env := theme.ForPalette(true, false)
	bg, fg, _ := KeyCapLook(env)
	if bg != env.P.SurfaceMuted || fg != env.P.TextSecondary {
		t.Error("key cap look")
	}
	if !tokensKeyCapMono() {
		t.Error("key caps must be Geist Mono")
	}
}

// The sheet is the body of a Dialog: at 320 wide nothing is cut and the dialog opens.
func TestShortcutSheetInsideADialog(t *testing.T) {
	open := true
	groups := []ShortcutGroup{{Title: "Appels", Items: []Shortcut{{Keys: []string{"Ctrl", "Maj", "T"}, Label: "Transférer l'appel", New: true}}}}
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
			Dialog(c, DialogProps{Open: &open, Key: "sheet", Title: "Raccourcis clavier", CloseLabel: "Fermer",
				Body: func() { ShortcutSheet(c, ShortcutSheetProps{Groups: groups, NewLabel: "Nouveau"}) }})
		})
	}, kittest.Options{W: 320, H: 480})
	kittest.Settle(tt)
	if !tt.HasText("Transférer l'appel") || !tt.HasText("Raccourcis clavier") {
		t.Error("the sheet does not show in the dialog")
	}
	if _, ok := tt.Access("Ctrl+Maj+T"); !ok {
		t.Error("key caps not exposed in the dialog")
	}
}
