package contacts

import (
	"testing"

	"dringgphone/desktop/internal/core/i18n"
)

func TestTrHandlesZeroLocalizerAndPlaceholders(t *testing.T) {
	var zero i18n.Localizer
	if got := tr(zero, strBack); got != "Back to contacts" {
		t.Errorf("zero localizer: got %q, want %q", got, "Back to contacts")
	}
	if got := tr(zero, strRequiredMark, i18n.A("label", "Name")); got != "Name *" {
		t.Errorf("zero localizer with arg: got %q, want %q", got, "Name *")
	}

	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	if got := tr(fr, strBack); got != "Retour aux contacts" {
		t.Errorf("fr localizer: got %q, want %q", got, "Retour aux contacts")
	}
}
