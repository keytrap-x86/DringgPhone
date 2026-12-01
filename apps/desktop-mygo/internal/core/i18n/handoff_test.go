package i18n

import (
	"reflect"
	"strings"
	"testing"
)

// The "Move to device" table is complete in both languages, with the same placeholders, French typography, and the
// feature is never called a transfer.
func TestHandoffTablesAreComplete(t *testing.T) {
	en, fr := HandoffTables()
	if len(en) != int(HandoffMsgCount) || len(fr) != int(HandoffMsgCount) {
		t.Fatal("table size")
	}
	seen := map[string]int{}
	for i := range en {
		if en[i] == "" || fr[i] == "" {
			t.Errorf("text %d is empty", i)
		}
		if !reflect.DeepEqual(Placeholders(en[i]), Placeholders(fr[i])) {
			t.Errorf("text %d: placeholders differ: %q / %q", i, en[i], fr[i])
		}
		if p, dup := seen[en[i]]; dup && en[i] != "Cancel" {
			t.Errorf("texts %d and %d are the same: %q", p, i, en[i])
		}
		seen[en[i]] = i
		for _, p := range []string{" :", " ?", " !", " ;", "« ", " »"} {
			if strings.Contains(fr[i], p) {
				t.Errorf("text %d: use U+00A0 in %q", i, fr[i])
			}
		}
		if strings.Contains(fr[i], "'") || strings.Contains(en[i], "...") || strings.Contains(fr[i], "...") {
			t.Errorf("text %d: typography: %q / %q", i, en[i], fr[i])
		}
	}
	// The feature's own names never say "transfer" (the reason "wait for the transfer in progress" is about a SIP transfer).
	for _, m := range []HandoffMsg{MoveToDevice, MoveToDeviceShort, MoveToDeviceCallWith, MovePanelTitle, MoveRing, MoveSettingsTitle, TakeOver, TakeOverFrom} {
		for _, s := range []string{en[m], fr[m]} {
			if strings.Contains(strings.ToLower(s), "transf") {
				t.Errorf("%d is called a transfer: %q", m, s)
			}
		}
	}
	if got := NewLocalizer(LanguageFor("fr")).H(MoveStatusTaken, A("device", "Phone")); got != "Appel déplacé vers Phone" {
		t.Errorf("fr: %q", got)
	}
	if got := NewLocalizer(nil).H(MoveToDevice); got != "Move to device" {
		t.Errorf("en: %q", got)
	}
	if got := NewLocalizer(nil).H(HandoffMsgCount); got != "HandoffMsg(?)" {
		t.Errorf("out of range: %q", got)
	}
}
