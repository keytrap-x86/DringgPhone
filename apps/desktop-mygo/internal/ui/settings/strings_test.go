package settings_test

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/i18n"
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

func TestZeroLocalizerFallsBackToEnglish(t *testing.T) {
	var zero i18n.Localizer
	if got := settings.BackLabel(zero); got != "Back to settings" {
		t.Errorf("BackLabel(zero): got %q", got)
	}
	if got := settings.UpdatesDownloading(zero, "1.2.3", 45); got != "Downloading version 1.2.3… 45\u00a0%" {
		t.Errorf("UpdatesDownloading(zero): got %q", got)
	}
	if got := settings.ReasonLine(zero, "Server required."); got != "Server required." {
		t.Errorf("ReasonLine(zero): got %q", got)
	}
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	if got := settings.ReasonLine(fr, "Serveur requis."); got != "serveur requis." {
		t.Errorf("ReasonLine(fr): got %q", got)
	}
}
