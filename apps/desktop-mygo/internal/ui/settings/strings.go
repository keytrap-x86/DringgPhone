package settings

import (
	"fmt"
	"strings"

	"dringgphone/desktop/internal/core/i18n"
)

// The texts of the Settings screens that internal/core/i18n does not have a key for (the old apps did not show them or showed them
// without a visible text). Each one is a message to add to internal/core/i18n when that catalogue is next extended; the table is
// this package's own so that neither internal/ui/strings_todo.go nor the catalogue is touched. French and English only: the
// language is the one of the Localizer the application chose at launch. Placeholders are {name}.

type key int

const (
	// kEnabled labels the enable switch of an account row.
	kEnabled key = iota
	// kBack names the back button of the compact layout.
	kBack
	// kSections names the list of panes.
	kSections
	// kDiscardTitle, kDiscardBody, kDiscardConfirm and kDiscardKeep are the guard of a form with unsaved changes.
	kDiscardTitle
	kDiscardBody
	kDiscardConfirm
	kDiscardKeep
	// kSavingSlow is the calm hint while saving takes long (the credential store may wait for a system dialog).
	kSavingSlow
	// kPasswordCleared tells that a failed save emptied the password field.
	kPasswordCleared
	// kRingtoneNote says where the ringtone plays.
	kRingtoneNote
	// kSaveHint is the line under a disabled Save: why it is disabled.
	kSaveHint
	// kDevices names the group of the two audio pickers.
	kDevices
	numKeys
)

type entry struct{ en, fr string }

var table = map[key]entry{
	kEnabled:         {"Enabled", "Activé"},
	kBack:            {"Back to settings", "Retour aux paramètres"},
	kSections:        {"Settings sections", "Sections des paramètres"},
	kDiscardTitle:    {"Discard your changes?", "Abandonner les modifications ?"},
	kDiscardBody:     {"The account has not been saved. What you typed will be lost.", "Le compte n’a pas été enregistré. Ce que vous avez saisi sera perdu."},
	kDiscardConfirm:  {"Discard", "Abandonner"},
	kDiscardKeep:     {"Keep editing", "Continuer la saisie"},
	kSavingSlow:      {"Still saving. The system may be asking for access to its keychain: answer its dialog if one appeared.", "Enregistrement en cours. Le système demande peut-être l’accès à son trousseau : répondez à sa fenêtre si elle est apparue."},
	kPasswordCleared: {"For your security the password field was emptied: enter it again to retry.", "Par sécurité, le champ du mot de passe a été vidé : saisissez-le à nouveau pour réessayer."},
	kRingtoneNote:    {"The ringtone uses the system default output.", "La sonnerie utilise la sortie système par défaut."},
	kSaveHint:        {"Complete the form to save: {reason}", "Complétez le formulaire pour enregistrer : {reason}"},
	kDevices:         {"Audio devices", "Périphériques audio"},
}

func isFrench(loc i18n.Localizer) bool {
	lang := loc.Language()
	return lang != nil && strings.HasPrefix(strings.ToLower(lang.Code), "fr")
}

// tr returns the text of k in the language of loc, with {name} placeholders filled from args.
func tr(loc i18n.Localizer, k key, args ...i18n.Arg) string {
	e, ok := table[k]
	if !ok {
		return "?"
	}
	s := e.en
	if isFrench(loc) {
		s = e.fr
	}
	for _, a := range args {
		s = strings.ReplaceAll(s, "{"+a.Key+"}", fmt.Sprint(a.Value))
	}
	return s
}

// Keys lists every text of the table with both languages, for the report and the tests.
func Keys() map[int][2]string {
	out := make(map[int][2]string, len(table))
	for k, e := range table {
		out[int(k)] = [2]string{e.en, e.fr}
	}
	return out
}
