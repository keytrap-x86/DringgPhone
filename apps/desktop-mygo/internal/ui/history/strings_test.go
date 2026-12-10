package history

import (
	"testing"

	"dringgphone/desktop/internal/core/i18n"
)

func TestTrHandlesZeroLocalizerAndPlaceholders(t *testing.T) {
	var zero i18n.Localizer
	if got := tr(zero, strBack); got != "Back to history" {
		t.Errorf("zero localizer: got %q, want %q", got, "Back to history")
	}
	if got := tr(zero, strShownOf, i18n.A("shown", 10), i18n.A("total", 25)); got != "10 of 25 calls shown" {
		t.Errorf("zero localizer with args: got %q, want %q", got, "10 of 25 calls shown")
	}

	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	if got := tr(fr, strShownOf, i18n.A("shown", 10), i18n.A("total", 25)); got != "10 sur 25 appels affichés" {
		t.Errorf("fr localizer with args: got %q, want %q", got, "10 sur 25 appels affichés")
	}
}
