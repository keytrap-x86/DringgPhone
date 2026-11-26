package settings_test

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/ui/settings"
)

// Every text of the local table has both languages, differs between them, and keeps the same placeholders.
func TestEveryKeyHasBothLanguages(t *testing.T) {
	keys := settings.Keys()
	if len(keys) == 0 {
		t.Fatal("no texts")
	}
	for k, v := range keys {
		en, fr := v[0], v[1]
		if en == "" || fr == "" {
			t.Errorf("key %d has a missing language: %q / %q", k, en, fr)
		}
		if en == fr {
			t.Errorf("key %d is the same in both languages: %q", k, en)
		}
		if strings.Count(en, "{") != strings.Count(fr, "{") {
			t.Errorf("key %d: placeholders differ: %q / %q", k, en, fr)
		}
	}
}
