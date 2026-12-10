package i18n

import (
	"reflect"
	"strings"
	"testing"
)

func TestSipErrorTablesAreComplete(t *testing.T) {
	en, fr := SipErrorTables()
	if len(en) != int(SipErrorMsgCount) || len(fr) != int(SipErrorMsgCount) {
		t.Fatalf("table sizes %d / %d, want %d", len(en), len(fr), SipErrorMsgCount)
	}
	for i := range en {
		if strings.TrimSpace(en[i]) == "" {
			t.Errorf("en[%d] is empty", i)
		}
		if strings.TrimSpace(fr[i]) == "" {
			t.Errorf("fr[%d] is empty", i)
		}
		if !reflect.DeepEqual(Placeholders(en[i]), Placeholders(fr[i])) {
			t.Errorf("placeholders differ at %d: %v vs %v", i, Placeholders(en[i]), Placeholders(fr[i]))
		}
		if strings.Contains(fr[i], "'") {
			t.Errorf("fr[%d]: ASCII apostrophe in %q", i, fr[i])
		}
		for _, p := range []string{" :", " ?", " !", " ;"} {
			if strings.Contains(fr[i], p) {
				t.Errorf("fr[%d]: use U+00A0 before punctuation in %q", i, fr[i])
			}
		}
		if strings.Contains(fr[i], "...") {
			t.Errorf("fr[%d]: use U+2026 in %q", i, fr[i])
		}
	}
}
