package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func rowWithActions() CallRowProps {
	return CallRowProps{Name: "Carl Dupont", AccessLabel: "Carl Dupont, Appel entrant", OverflowLabel: "Plus d'actions",
		Status: CallStatus{Tone: ToneRinging, Glyph: GlyphRinging, Icon: IconPhoneIncoming, Text: "Appel entrant", Detail: "Le correspondant sonne"},
		Actions: []RowAction{
			{Label: "Basculer", AccessLabel: "Basculer vers Carl", Icon: IconArrowRightLeft},
			{Icon: IconPause, AccessLabel: "Mettre Carl en attente"},
			{Label: "Transférer…", Icon: IconArrowRightLeft, AccessLabel: "Transférer Carl"},
			{Icon: IconPhone, AccessLabel: "Répondre à Carl", Kind: RowActionSuccess, Prominent: true},
			{Icon: IconPhoneOff, AccessLabel: "Refuser Carl", Kind: RowActionDanger},
		}}
}

func TestCallRowActionsProminentFirstTwoInlineRestInOverflow(t *testing.T) {
	var got = -1
	open := false
	var res CallRowResult
	tt := stretchView(t, kittest.Options{W: 560, H: 500}, func(c *ui.Context, env theme.Env) {
		p := rowWithActions()
		p.OverflowOpen = &open
		res = CallRow(c, p)
		if res.ActionPressed {
			got = res.Action
		}
	})
	// Inline: the prominent Answer first, then the first of the others (Switch).
	a, ok := tt.Access("Répondre à Carl")
	b, ok2 := tt.Access("Basculer vers Carl")
	if !ok || !ok2 {
		t.Fatalf("inline actions missing: answer=%v switch=%v", ok, ok2)
	}
	if !(a.Bounds.X < b.Bounds.X) {
		t.Errorf("the prominent action must come first: %+v then %+v", a.Bounds, b.Bounds)
	}
	for _, n := range []string{"Mettre Carl en attente", "Transférer Carl", "Refuser Carl"} {
		if _, in := tt.Access(n); in {
			t.Errorf("%q should be in the overflow menu, not inline", n)
		}
	}
	m, ok := tt.Access("Plus d'actions")
	if !ok {
		t.Fatal("no overflow trigger")
	}
	clickRect(tt, m.Bounds)
	for _, want := range []string{"Mettre Carl en attente", "Transférer Carl", "Refuser Carl"} {
		if _, ok := tt.Access(want); !ok {
			t.Errorf("overflow menu lacks %q", want)
		}
	}
	it, _ := tt.Access("Refuser Carl")
	clickRect(tt, it.Bounds)
	if got != 4 {
		t.Errorf("the overflow entry reported action %d, want 4 (index in Actions)", got)
	}
	// An action without label and icon is absent.
	p := rowWithActions()
	p.Actions = append([]RowAction{{}}, p.Actions...)
	var pl rowPlan
	var buf [2]RowAction
	pl = planRow(&p, &buf)
	if pl.nQuick != 2 || pl.acts[pl.quick[0]].AccessLabel != "Répondre à Carl" || len(pl.overflow) != 3 {
		t.Errorf("plan with an empty action: %+v", pl)
	}
}

func TestCallRowOnSpeakerIsDistinctFromSelected(t *testing.T) {
	p := rowWithActions()
	p.OnSpeaker, p.OnSpeakerLabel = true, "Sur haut-parleur"
	_, tt := newRowHarness(t, p, kittest.Options{W: 560, H: 300})
	row, _ := tt.Access("Carl Dupont, Appel entrant")
	if row.Description != "Sur haut-parleur" {
		t.Errorf("the speaker cue is not in the row's description: %q", row.Description)
	}
	if row.Selected || row.Checked {
		t.Error("OnSpeaker must not announce the row as selected")
	}
	sel := rowWithActions()
	sel.Selected = true
	_, tt2 := newRowHarness(t, sel, kittest.Options{W: 560, H: 300})
	row2, _ := tt2.Access("Carl Dupont, Appel entrant")
	if row2.Description != "" {
		t.Errorf("a selected row without OnSpeaker has the description %q", row2.Description)
	}
}

func TestCallRowNoticeKeepsToneIconAlertAndDismissInAllLayouts(t *testing.T) {
	for _, w := range []float32{560, 340, 300} {
		p := rowWithActions()
		p.Status = CallStatus{Tone: ToneLive, Icon: IconPhoneCall, Text: "Connecté"}
		p.Notice = &CallNotice{CallStatus: CallStatus{Tone: ToneDanger, Icon: IconCircleAlert, Text: "Échec du transfert (603)"}, Dismissible: true, DismissLabel: "Fermer le message"}
		h, tt := newRowHarness(t, p, kittest.Options{W: int(w) + 32, H: 400})
		if !tt.HasText("Échec du transfert (603)") {
			t.Fatalf("w=%v: notice text missing", w)
		}
		alert := false
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleAlert {
				alert = true
			}
		}
		if !alert {
			t.Errorf("w=%v: a failed transfer is not an alert", w)
		}
		d, ok := tt.Access("Fermer le message")
		if !ok {
			t.Fatalf("w=%v: no dismiss button", w)
		}
		// The line has the danger soft fill, not the grey caption it used to be.
		x := d.Bounds.X - 40
		if got := kittest.Pixel(tt, x, d.Bounds.Y+d.Bounds.H/2); !kittest.Near(got, tokens.Light.DangerSoft, 3) && !kittest.Near(got, tokens.Light.DangerBorder, 40) {
			// the pixel may fall on the text; check the row corner instead
			if got2 := kittest.Pixel(tt, d.Bounds.X+d.Bounds.W+2, d.Bounds.Y+2); !kittest.Near(got2, tokens.Light.DangerSoft, 3) {
				t.Errorf("w=%v: notice fill %+v / %+v, want the danger tint %+v", w, got, got2, tokens.Light.DangerSoft)
			}
		}
		if row := h.res.Rect; d.Bounds.X+d.Bounds.W > row.X+row.W+0.5 || d.Bounds.X < row.X {
			t.Errorf("w=%v: dismiss %+v outside the row %+v", w, d.Bounds, row)
		}
		clickRect(tt, d.Bounds)
		if h.seen["dismissnotice"] != 1 || h.seen["select"] != 0 {
			t.Errorf("w=%v: dismiss reported %v", w, h.seen)
		}
	}
}

func TestCallStatusDetailIsATooltip(t *testing.T) {
	p := rowWithActions()
	_, tt := newRowHarness(t, p, kittest.Options{W: 560, H: 300})
	r, ok := tt.Find("Appel entrant")
	if !ok {
		t.Fatal("no state text")
	}
	x, y := centre(r)
	tt.Move(x, y)
	tt.Frame()
	tt.Advance(900 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Le correspondant sonne") {
		t.Error("hovering the state shows no tooltip with its detail")
	}
}

func TestStatusLineKeepsASipCodeOnItsLine(t *testing.T) {
	p := CallCardProps{Name: "Alice Martin", Ended: false,
		Status: CallStatus{Tone: ToneDanger, Icon: IconCircleAlert, Text: "Échec : 503 Service Unavailable"}}
	_, tt := newCardHarness(t, p, kittest.Options{W: 320, H: 500})
	r, ok := tt.Find("Échec : 503 Service Unavailable")
	if !ok {
		t.Fatal("no status text")
	}
	// Two lines at most, never an ellipsis cutting the code: the text box holds the whole string.
	if r.H > 40 {
		t.Errorf("status text is %v high", r.H)
	}
}
