package settings

import (
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/ui/shell"
)

// BackLabel is the name of the Back button of the compact layout.
func BackLabel(loc i18n.Localizer) string { return tr(loc, kBack) }

// DiscardTitle is the question of the unsaved-changes guard.
func DiscardTitle(loc i18n.Localizer) string { return tr(loc, kDiscardTitle) }

// DiscardKeep and DiscardConfirm are the two buttons of the guard.
func DiscardKeep(loc i18n.Localizer) string    { return tr(loc, kDiscardKeep) }
func DiscardConfirm(loc i18n.Localizer) string { return tr(loc, kDiscardConfirm) }

// RequiredName is the accessible name of a required field.
func RequiredName(loc i18n.Localizer, label string) string { return requiredName(loc, label) }

// AdvancedLabel is the summary of the Advanced SIP & security disclosure.
func AdvancedLabel(loc i18n.Localizer) string { return tr(loc, kAdvanced) }

// PbxHandoffLabel is the summary of the PBX & call handoff disclosure.
func PbxHandoffLabel(loc i18n.Localizer) string { return tr(loc, kPbxHandoff) }

// EnableName is the accessible name of the enable switch of an account.
func EnableName(loc i18n.Localizer, title string) string {
	return tr(loc, kEnableNamed, i18n.A("title", title))
}

// RetypeMessage is the problem shown on the password field; RetypeReason the one shown under Save; KeepSaved and NoPassword the
// two actions that end the state without typing.
func RetypeMessage(loc i18n.Localizer) string { return tr(loc, kRetype) }
func RetypeReason(loc i18n.Localizer) string  { return tr(loc, kRetypeReason) }
func KeepSaved(loc i18n.Localizer) string     { return tr(loc, kKeepSaved) }
func NoPassword(loc i18n.Localizer) string    { return tr(loc, kNoPassword) }

// Removed is the notice of a form whose account was removed.
func Removed(loc i18n.Localizer, name string) string { return tr(loc, kRemoved, i18n.A("name", name)) }

// SavingSlow is the hint of a save that takes long.
func SavingSlow(loc i18n.Localizer) string { return tr(loc, kSavingSlow) }

// States are the state structs of a destination, for the tests that print them: the destination itself, the form it holds and the
// state of each pane, as values and as pointers.
func States(d shell.Destination) []any {
	x := d.(*Dest)
	out := []any{x, *x, &x.acc, x.acc, &x.gen, x.gen, &x.aud, x.aud}
	if x.acc.form != nil {
		out = append(out, x.acc.form, *x.acc.form)
	}
	return out
}

// SaveHint is the line under a disabled Save for these reasons (the first, then "(+N)").
func SaveHint(loc i18n.Localizer, reasons ...string) string {
	return tr(loc, kSaveHint, i18n.A("reason", reasonLine(loc, reasons)))
}

// ReasonLine is what follows the colon of that line.
func ReasonLine(loc i18n.Localizer, reasons ...string) string { return reasonLine(loc, reasons) }

// AppearanceFailed is the title of the failure of the live appearance switch.
func AppearanceFailed(loc i18n.Localizer) string { return tr(loc, kAppearanceFailed) }

// The texts of the Updates section (updates.go).
func UpdatesTitle(loc i18n.Localizer) string         { return tr(loc, kUpdates) }
func UpdatesUnsupported(loc i18n.Localizer) string   { return tr(loc, kUpdUnsupported) }
func UpdatesAutomatic(loc i18n.Localizer) string     { return tr(loc, kUpdAutomatic) }
func UpdatesCheck(loc i18n.Localizer) string         { return tr(loc, kUpdCheck) }
func UpdatesUpToDate(loc i18n.Localizer) string      { return tr(loc, kUpdUpToDate) }
func UpdatesInstall(loc i18n.Localizer) string       { return tr(loc, kUpdInstall) }
func UpdatesRestart(loc i18n.Localizer) string       { return tr(loc, kUpdRestart) }
func UpdatesRestartCalls(loc i18n.Localizer) string  { return tr(loc, kUpdRestartCalls) }
func UpdatesCheckFailed(loc i18n.Localizer) string   { return tr(loc, kUpdCheckFailed) }
func UpdatesInstallFailed(loc i18n.Localizer) string { return tr(loc, kUpdInstallFailed) }
func UpdatesRetry(loc i18n.Localizer) string         { return tr(loc, kUpdRetry) }
func UpdatesAvailable(loc i18n.Localizer, v string) string {
	return tr(loc, kUpdAvailable, i18n.A("version", v))
}
func UpdatesReady(loc i18n.Localizer, v string) string {
	return tr(loc, kUpdReady, i18n.A("version", v))
}
func UpdatesDownloading(loc i18n.Localizer, v string, pct int) string {
	return tr(loc, kUpdDownloadingPct, i18n.A("version", v), i18n.A("percent", pct))
}

// VoiceTitle is the title of the Voice visualizer section; VoiceLabel the label of one choice.
func CompactModeTitle(loc i18n.Localizer) string { return tr(loc, kCompactMode) }
func CompactModeLabel(loc i18n.Localizer) string { return tr(loc, kCompactModeToggle) }
func KeyTonesLabel(loc i18n.Localizer) string    { return tr(loc, kKeyTonesToggle) }
func VoiceTitle(loc i18n.Localizer) string    { return tr(loc, kVoiceViz) }
func VoiceLabel(loc i18n.Localizer, v present.VoiceVisualizer) string {
	return tr(loc, map[present.VoiceVisualizer]key{present.VoiceVisualizerBlob: kVoiceBlob, present.VoiceVisualizerRipples: kVoiceRipples,
		present.VoiceVisualizerHalo: kVoiceHalo, present.VoiceVisualizerOff: kVoiceOff}[v])
}

// SetPicker replaces the system's file dialog of the ringtone with a fake.
func SetPicker(d shell.Destination, p Picker) { d.(*Dest).filePicker = p }
