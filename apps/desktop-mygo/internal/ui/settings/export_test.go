package settings

import (
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/shell"
)

// BackLabel is the name of the Back button of the compact layout.
func BackLabel(loc i18n.Localizer) string { return tr(loc, kBack) }

// DiscardTitle is the question of the unsaved-changes guard.
func DiscardTitle(loc i18n.Localizer) string { return tr(loc, kDiscardTitle) }

// States are the state structs of a destination, for the tests that print them: the destination itself and the form it holds.
func States(d shell.Destination) []any {
	x := d.(*Dest)
	out := []any{x, *x}
	if x.acc.form != nil {
		out = append(out, x.acc.form, *x.acc.form)
	}
	return out
}

// SaveHint is the line under a disabled Save.
func SaveHint(loc i18n.Localizer, reason string) string {
	return tr(loc, kSaveHint, i18n.A("reason", reason))
}
