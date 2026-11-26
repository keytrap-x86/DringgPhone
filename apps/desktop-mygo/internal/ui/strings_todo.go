// Package uistr holds the texts the screens need that internal/core/i18n does not have yet (a local, small table with
// French and English). It is the "strings TODO" of the screens lot: each Key here is a message to add to
// internal/core/i18n (messages.go, table_en.go, table_fr.go); when that is done the key moves there and its entry is
// deleted from this file. Nothing else in the screens carries a literal user-visible string.
//
// The language is the one of the Localizer the application chose at launch (French or English; there is no runtime
// selector). Placeholders are {name} as in the core catalogue.
package uistr

import (
	"strings"

	"dringgphone/desktop/internal/core/i18n"
)

// Key is a text of this table.
type Key int

// Keys. Keep the table below in the same order; TestEveryKeyHasBothLanguages fails on a gap.
const (
	WindowMinimize Key = iota
	WindowMaximize
	WindowRestore
	WindowClose
	ShortcutsOpen
	ShortcutsTitle
	ShortcutsNew
	ShortcutsGroupNavigation
	ShortcutsGroupDial
	ShortcutSettings
	ShortcutFocusDial
	ShortcutQuit
	ShortcutSheet
	ShortcutStatus
	ShortcutEscape
	ShortcutType
	ShortcutEnterCall
	ShortcutMute
	ShortcutHold
	ShortcutKeypad
	ShortcutTransfer
	ShortcutNextCall
	ShortcutPreviousCall
	ShortcutTab
	KeyCapEnter
	KeyCapEscape
	KeyCapShift
	NavLabel
	NavCallsIncoming
	NavHistoryMissed
	ChipReady
	ChipRingsHere
	ChipRingsOn
	ChipNoAccount
	ChipDetailAccount
	ChipOpenLabel
	StatusTitle
	StatusEngine
	BandDetails
	BandMore
	BandStorageIssue
	BandRegistrationFailed
	ErrorTitleFallback
	QuitCancelHint
	UnverifiedTitle
	UnverifiedDetail
	DialPlaceholder
	DialSuggestionsLabel
	DialSuggestCall
	DialSuggestRecent
	CallsNew
	CallsMoreActions
	CallsOnSpeaker
	ActionMuteShort
	ActionHoldShort
	ActionKeypadShort
	ActionTransferShort
	TransferClearSearch
	TransferNoResults
	ConsultTitle
	ConsultSubtitle
	ConsultReturnTo
	DTMFHeading
	CallStateAndName
	PlaceholderBody
	CallsSelect
	numKeys
)

// entry is a text in both languages; a plural message has the singular forms too (enOne, frOne), chosen by Tn.
type entry struct{ en, fr, enOne, frOne string }

var table = map[Key]entry{
	WindowMinimize:           {"Minimize window", "Réduire la fenêtre", "", ""},
	WindowMaximize:           {"Maximize window", "Agrandir la fenêtre", "", ""},
	WindowRestore:            {"Restore window", "Restaurer la fenêtre", "", ""},
	WindowClose:              {"Close window", "Fermer la fenêtre", "", ""},
	ShortcutsOpen:            {"Keyboard shortcuts ({shortcut})", "Raccourcis clavier ({shortcut})", "", ""},
	ShortcutsTitle:           {"Keyboard shortcuts", "Raccourcis clavier", "", ""},
	ShortcutsNew:             {"New", "Nouveau", "", ""},
	ShortcutsGroupNavigation: {"Navigation", "Navigation", "", ""},
	ShortcutsGroupDial:       {"Dial", "Composer", "", ""},
	ShortcutSettings:         {"Open settings", "Ouvrir les paramètres", "", ""},
	ShortcutFocusDial:        {"Dial: focus the number field", "Composer : aller au champ du numéro", "", ""},
	ShortcutQuit:             {"Quit", "Quitter", "", ""},
	ShortcutSheet:            {"Show this list", "Afficher cette liste", "", ""},
	ShortcutStatus:           {"Open the account status", "Ouvrir l’état des comptes", "", ""},
	ShortcutEscape:           {"Close the open panel, list or dialog", "Fermer le panneau, la liste ou la boîte ouverte", "", ""},
	ShortcutType:             {"Type a digit or a letter: it goes to the number field", "Taper un chiffre ou une lettre : elle va dans le champ du numéro", "", ""},
	ShortcutEnterCall:        {"Call the typed number", "Appeler le numéro saisi", "", ""},
	ShortcutMute:             {"Mute or unmute the current call", "Couper ou réactiver le micro de l’appel en cours", "", ""},
	ShortcutHold:             {"Hold or resume the current call", "Mettre en attente ou reprendre l’appel en cours", "", ""},
	ShortcutKeypad:           {"Show or hide the in-call keypad", "Afficher ou masquer le clavier en appel", "", ""},
	ShortcutTransfer:         {"Transfer the current call", "Transférer l’appel en cours", "", ""},
	ShortcutNextCall:         {"Next call", "Appel suivant", "", ""},
	ShortcutPreviousCall:     {"Previous call", "Appel précédent", "", ""},
	ShortcutTab:              {"Move between controls", "Passer d’un contrôle à l’autre", "", ""},
	KeyCapEnter:              {"Enter", "Entrée", "", ""},
	KeyCapEscape:             {"Esc", "Échap", "", ""},
	KeyCapShift:              {"Shift", "Maj", "", ""},
	NavLabel:                 {"Main navigation", "Navigation principale", "", ""},
	NavCallsIncoming:         {"{title}, incoming call", "{title}, appel entrant", "", ""},
	NavHistoryMissed:         {"{title}, {n} missed", "{title}, {n} manqués", "{title}, {n} missed", "{title}, {n} manqué"},
	ChipReady:                {"Ready", "Prêt", "", ""},
	ChipRingsHere:            {"Ready · rings here", "Prêt · sonne ici", "", ""},
	ChipRingsOn:              {"Rings on {name}", "Sonne sur {name}", "", ""},
	ChipNoAccount:            {"No account", "Aucun compte", "", ""},
	ChipDetailAccount:        {"{account}: {status}", "{account} : {status}", "", ""},
	ChipOpenLabel:            {"Account status", "État des comptes", "", ""},
	StatusTitle:              {"Accounts and call reception", "Comptes et réception des appels", "", ""},
	StatusEngine:             {"Engine: {state}", "Moteur : {state}", "", ""},
	BandDetails:              {"Details", "Détails", "", ""},
	BandMore:                 {"{n} more", "{n} autres", "{n} more", "{n} autre"},
	BandStorageIssue:         {"Storage: {title}", "Stockage : {title}", "", ""},
	BandRegistrationFailed:   {"{account}: {text}", "{account} : {text}", "", ""},
	ErrorTitleFallback:       {"Something went wrong", "Un problème est survenu", "", ""},
	QuitCancelHint:           {"Cancel keeps the calls running.", "Annuler laisse les appels en cours.", "", ""},
	UnverifiedTitle:          {"This call may no longer be accurate", "Cet appel n’est peut-être plus à jour", "", ""},
	UnverifiedDetail:         {"Its state could not be confirmed after a gap in the phone engine's events. You can still hang up.", "Son état n’a pas pu être confirmé après une interruption des événements du moteur. Vous pouvez toujours raccrocher.", "", ""},
	DialPlaceholder:          {"Number, SIP address or name", "Numéro, adresse SIP ou nom", "", ""},
	DialSuggestionsLabel:     {"Suggestions", "Suggestions", "", ""},
	DialSuggestCall:          {"Call “{text}”", "Appeler « {text} »", "", ""},
	DialSuggestRecent:        {"Recent", "Récents", "", ""},
	CallsNew:                 {"New call", "Nouvel appel", "", ""},
	CallsMoreActions:         {"More actions", "Plus d’actions", "", ""},
	CallsOnSpeaker:           {"On speaker", "Sur le haut-parleur", "", ""},
	ActionMuteShort:          {"Mute", "Micro", "", ""},
	ActionHoldShort:          {"Hold", "Attente", "", ""},
	ActionKeypadShort:        {"Keypad", "Clavier", "", ""},
	ActionTransferShort:      {"Transfer", "Transfert", "", ""},
	TransferClearSearch:      {"Clear search", "Effacer la recherche", "", ""},
	TransferNoResults:        {"No contact found", "Aucun contact trouvé", "", ""},
	ConsultTitle:             {"Consultation with {name}", "Consultation avec {name}", "", ""},
	ConsultSubtitle:          {"{name} is on hold", "{name} est en attente", "", ""},
	ConsultReturnTo:          {"Return to {name}", "Revenir à {name}", "", ""},
	DTMFHeading:              {"Keypad for {name}", "Clavier pour {name}", "", ""},
	CallStateAndName:         {"{name}, {state}", "{name}, {state}", "", ""},
	CallsSelect:              {"Select a call to see its controls", "Choisissez un appel pour voir ses commandes", "", ""},
	PlaceholderBody:          {"This screen is not available yet.", "Cet écran n’est pas encore disponible.", "", ""},
}

// Tn is the text of a plural key for n: the singular form for 1 (and, in French, for 0), the other form otherwise.
func Tn(loc i18n.Localizer, k Key, n int, args ...i18n.Arg) string {
	e, ok := table[k]
	if !ok {
		return "?"
	}
	fr := isFrench(loc)
	one := n == 1 || (fr && n == 0)
	s := e.en
	switch {
	case fr && one && e.frOne != "":
		s = e.frOne
	case fr:
		s = e.fr
	case one && e.enOne != "":
		s = e.enOne
	}
	args = append(args[:len(args):len(args)], i18n.A("n", n))
	return fill(s, args)
}

func isFrench(loc i18n.Localizer) bool {
	lang := loc.Language()
	return lang != nil && strings.HasPrefix(strings.ToLower(lang.Code), "fr")
}

func fill(s string, args []i18n.Arg) string {
	for _, a := range args {
		s = strings.ReplaceAll(s, "{"+a.Key+"}", format(a.Value))
	}
	return s
}

// T is the text of k in the language of loc, with the {name} placeholders replaced by args. An unknown key is shown as
// its number (never empty, never a panic).
func T(loc i18n.Localizer, k Key, args ...i18n.Arg) string {
	e, ok := table[k]
	if !ok {
		return "?"
	}
	s := e.en
	if isFrench(loc) {
		s = e.fr
	}
	return fill(s, args)
}

func format(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return itoa(int64(x))
	case int64:
		return itoa(x)
	case uint64:
		return itoa(int64(x))
	}
	return "?"
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// Count is the number of keys (the test compares it with the table).
func Count() int { return int(numKeys) }

// Has reports whether k has both languages.
func Has(k Key) bool {
	e, ok := table[k]
	return ok && e.en != "" && e.fr != ""
}

// Table lists the whole table for the report and the test: key name is not kept, the English text identifies it.
func Table() map[Key][2]string {
	out := make(map[Key][2]string, len(table))
	for k, e := range table {
		out[k] = [2]string{e.en, e.fr}
	}
	return out
}
