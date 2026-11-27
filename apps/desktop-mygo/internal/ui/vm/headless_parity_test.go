package vm_test

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/ui/uitest"
	"dringgphone/desktop/internal/ui/vm"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// Network-supplied account and codec captions remove bidi/control characters
// and enforce separate limits. Missing captions never leave a separator.
// Parity rows: UI-098, UI-099; UI-234 (these two fields only).
func TestCaptionSanitizesAccountAndCodecIndependently(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		l := i18n.NewLocalizer(i18n.LanguageFor(lang))
		account := strings.Repeat("é", 130) + "\u202e\a"
		codec := strings.Repeat("x", 48) + "\u202e\a"
		want := l.Tr(i18n.ToAccount, i18n.A("account", strings.Repeat("é", 120)+"…")) + " · " + strings.Repeat("x", 40) + "…"
		if got := vm.Caption(l, domain.Some(account), domain.Some(codec)); got != want {
			t.Fatalf("%s caption %q want%q", lang, got, want)
		}
		if got := vm.Caption(l, domain.None[string](), domain.Some("PCMU/8000")); got != "PCMU/8000" {
			t.Fatal(got)
		}
		if got := vm.Caption(l, domain.None[string](), domain.None[string]()); got != "" {
			t.Fatal(got)
		}
	}
}

// A consultation source cannot be switched, held or transferred; the row's
// Hang up remains available, with the call's own accessible name.
// Parity rows: UI-116, UI-117, UI-118 (disabled source), UI-119 (semantic styles only).
func TestEveryConsultationSourceRowActionIsGuarded(t *testing.T) {
	f, a := fake(t, "en")
	f.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	f.Connect(21, a, uitest.Bob, domain.DirectionOutgoing)
	f.Media(20, domain.MediaActive)
	s := f.Snapshot().State
	var source present.CallRowPresentation
	for _, r := range present.Rows(f.Localizer(), s) {
		if r.ID == 20 {
			source = r
		}
	}
	row := vm.RowProps(vm.RowInput{Loc: f.Localizer(), State: s, Row: source, Now: f.Now(), ConsultSource: domain.Some(domain.CallID(20))})
	for _, act := range []present.CallRowAction{present.RowSwitchTo, present.RowHold, present.RowTransfer} {
		i := slices.Index(row.Actions, act)
		if i < 0 || !row.Props.Actions[i].Disabled || row.Props.Actions[i].Reason != "Complete or cancel the current supervised transfer first." {
			t.Fatalf("unguarded source action %v: %+v", act, row)
		}
	}
	i := slices.Index(row.Actions, present.RowHangUp)
	if i < 0 || row.Props.Actions[i].Disabled || row.Props.Actions[i].Kind != kit.RowActionDanger {
		t.Fatal("source hangup missing/differently styled")
	}
	f.Incoming(22, a, uitest.Carl)
	s = f.Snapshot().State
	for _, r := range present.Rows(f.Localizer(), s) {
		if r.ID == 22 {
			row = vm.RowProps(vm.RowInput{Loc: f.Localizer(), State: s, Row: r, Now: f.Now()})
		}
	}
	for i, a := range row.Actions {
		if a == present.RowAnswer && row.Props.Actions[i].Kind != kit.RowActionSuccess {
			t.Fatal("answer lost success style")
		}
		if a == present.RowDecline && row.Props.Actions[i].Kind != kit.RowActionDanger {
			t.Fatal("decline lost danger style")
		}
	}
}

// Props retain a full sanitized caller heading/access name even when the
// visual kit later ellipsizes it to fit the available width.
// Parity rows: UI-097, UI-234 (remote name only).
func TestRemoteNameAndAccessLabelUseTheSanitizedLimit(t *testing.T) {
	f, a := fake(t, "en")
	name := strings.Repeat("N", 130) + "\u202e\a"
	f.Connect(20, a, `"`+name+`" <sip:602@sip.example.org>`, domain.DirectionOutgoing)
	s := f.Snapshot().State
	c := vm.CardProps(vm.CardInput{Loc: f.Localizer(), State: s, Call: s.Calls[20], Now: f.Now()})
	if utf8.RuneCountInString(c.Props.Name) != 121 || strings.ContainsAny(c.Props.Name, "\u202e\a") || !strings.Contains(c.Props.AccessLabel, c.Props.Name) {
		t.Fatalf("unsafe/unlabelled name %+v", c.Props)
	}
}
