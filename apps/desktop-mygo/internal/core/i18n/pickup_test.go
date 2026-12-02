package i18n

import (
	"reflect"
	"strings"
	"testing"
)

// The pickup table is complete in both languages, with the same placeholders and French typography.
func TestPickupTablesAreComplete(t *testing.T) {
	en, fr := PickupTables()
	if len(en) != int(PickupMsgCount) || len(fr) != int(PickupMsgCount) {
		t.Fatal("table size")
	}
	for i := range en {
		if en[i] == "" || fr[i] == "" {
			t.Errorf("text %d is empty", i)
		}
		if !reflect.DeepEqual(Placeholders(en[i]), Placeholders(fr[i])) {
			t.Errorf("text %d: placeholders differ: %q / %q", i, en[i], fr[i])
		}
		for _, p := range []string{" :", " ?", " !", " ;", "« ", " »"} {
			if strings.Contains(fr[i], p) {
				t.Errorf("text %d: use U+00A0 in %q", i, fr[i])
			}
		}
		if strings.Contains(fr[i], "'") || strings.Contains(en[i], "...") {
			t.Errorf("text %d: typography: %q / %q", i, en[i], fr[i])
		}
	}
	fl, el := NewLocalizer(LanguageFor("fr")), NewLocalizer(nil)
	if fl.P(PickupRinging) != "Sonne" || fl.P(PickupInCall) != "En communication" || fl.P(PickupAction) != "Intercepter" {
		t.Error("fr words")
	}
	if el.P(PickupRinging) != "Ringing" || el.P(PickupInCall) != "On a call" || el.P(PickupAction) != "Pick up" {
		t.Error("en words")
	}
	if got := fl.P(PickupCallFrom, A("name", "Alice")); got != "Intercepté depuis Alice" {
		t.Errorf("fr: %q", got)
	}
	if got := el.P(PickupCallFrom, A("name", "Alice")); got != "Picked up from Alice" {
		t.Errorf("en: %q", got)
	}
	if el.P(PickupMsgCount) != "PickupMsg(?)" {
		t.Error("out of range")
	}
}
