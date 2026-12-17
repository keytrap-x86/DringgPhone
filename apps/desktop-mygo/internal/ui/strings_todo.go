// Package uistr holds the texts the screens need that internal/core/i18n does not have yet (a local, small table with
// French and English). It is the "strings TODO" of the screens lot: each Key here is a message to add to
// internal/core/i18n (messages.go, table_en.go, table_fr.go); when that is done the key moves there and its entry is
// deleted from this file. Nothing else in the screens carries a literal user-visible string.
//
// The language is the one of the Localizer the application chose at launch (French or English; there is no runtime
// selector). Placeholders are {name} as in the core catalogue.
package uistr

import (
	"strconv"
	"strings"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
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
	ShortcutFind
	ShortcutNew
	KeyCapEnter
	KeyCapDelete
	KeyCapEscape
	KeyCapShift
	KeyCapCmd
	KeyCapCtrl
	KeyCapJoin
	NavLabel
	NavPhone
	NavCallsIncoming
	NavCallsLive
	NavHistoryMissed
	ChipReady
	ChipRingsHere
	ChipRingsOn
	ChipNoAccount
	ChipDetailAccount
	ChipOpenLabel
	StatusTitle
	StatusEngine
	EngineStateReady
	EngineStateStarting
	EngineStateFailed
	EngineStateStopped
	StatusIssues
	ChipAccessLabel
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
	IncomingOthers
	IncomingOthersOpen
	RecentsTitle
	RecentsYesterday
	RecentsMonths
	RecentsDate
	RecentsDateYear
	DateMonths
	DateLongAt
	RecentsEmpty
	RecentsCall
	DialPlaceholderShort
	ToneSent
	ShortcutsGroupCalls
	TransferNumbers
	MoveHeldCall
	ShortcutTones
	MoveQuit
	ActionRecord
	ActionStop
	RecordCallWith
	StopRecordingCallWith
	RecordingBadge
	RecordingElapsed
	SavingWavTo
	ProviderConnecting
	ProviderFailed
	ProviderStale
	ProviderDisabled
	BandProviderFailed
	BandProviderStale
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
	ShortcutsGroupCalls:      {"Calls", "Appels", "", ""},
	ShortcutSettings:         {"Open settings", "Ouvrir les paramètres", "", ""},
	ShortcutFocusDial:        {"Go to the number field", "Aller au champ du numéro", "", ""},
	ShortcutQuit:             {"Quit", "Quitter", "", ""},
	ShortcutSheet:            {"Show this list", "Afficher cette liste", "", ""},
	ShortcutStatus:           {"Open the account status", "Ouvrir l’état des comptes", "", ""},
	ShortcutEscape:           {"Close the open panel, list or dialog", "Fermer le panneau, la liste ou la boîte de dialogue ouverte", "", ""},
	ShortcutType:             {"Digits and letters you type go to the number field", "Les chiffres et lettres tapés vont dans le champ du numéro", "", ""},
	ShortcutEnterCall:        {"Call the typed number", "Appeler le numéro saisi", "", ""},
	ShortcutMute:             {"Mute or unmute the current call", "Couper ou réactiver le micro de l’appel en cours", "", ""},
	ShortcutHold:             {"Hold or resume the current call", "Mettre en attente ou reprendre l’appel en cours", "", ""},
	ShortcutKeypad:           {"Show or hide the in-call keypad", "Afficher ou masquer le clavier en appel", "", ""},
	ShortcutTransfer:         {"Transfer the current call", "Transférer l’appel en cours", "", ""},
	ShortcutNextCall:         {"Next call", "Appel suivant", "", ""},
	ShortcutPreviousCall:     {"Previous call", "Appel précédent", "", ""},
	ShortcutTab:              {"Move between controls", "Passer d’un contrôle à l’autre", "", ""},
	ShortcutFind:             {"Search in the current screen", "Chercher dans l’écran courant", "", ""},
	ShortcutNew:              {"New item in the current screen", "Nouvel élément dans l’écran courant", "", ""},
	KeyCapEnter:              {"Enter", "Entrée", "", ""},
	KeyCapDelete:             {"Delete", "Suppr", "", ""},
	KeyCapEscape:             {"Esc", "Échap", "", ""},
	KeyCapShift:              {"Shift", "Maj", "", ""},
	KeyCapCmd:                {"Cmd", "Cmd", "", ""},
	KeyCapCtrl:               {"Ctrl", "Ctrl", "", ""},
	KeyCapJoin:               {"+", "+", "", ""},
	NavLabel:                 {"Main navigation", "Navigation principale", "", ""},
	NavPhone:                 {"Phone", "Téléphone", "", ""},
	NavCallsIncoming:         {"{title}, incoming call", "{title}, appel entrant", "", ""},
	NavCallsLive:             {"{title}, in progress", "{title}, en cours", "", ""},
	NavHistoryMissed:         {"{title}, {n} missed", "{title}, {n} appels manqués", "{title}, {n} missed", "{title}, {n} appel manqué"},
	ChipReady:                {"Ready", "Prêt", "", ""},
	ChipRingsHere:            {"Ready · rings here", "Prêt · sonne ici", "", ""},
	ChipRingsOn:              {"Rings on {name}", "Sonne sur {name}", "", ""},
	ChipNoAccount:            {"No account", "Aucun compte", "", ""},
	ChipDetailAccount:        {"{account}: {status}", "{account}\u00a0: {status}", "", ""},
	ChipOpenLabel:            {"Account status", "État des comptes", "", ""},
	ChipAccessLabel:          {"Account status: {state}", "État des comptes\u00a0: {state}", "", ""},
	StatusTitle:              {"Accounts and call reception", "Comptes et réception des appels", "", ""},
	StatusEngine:             {"Phone engine: {state}", "Moteur téléphonique\u00a0: {state}", "", ""},
	EngineStateReady:         {"ready", "prêt", "", ""},
	EngineStateStarting:      {"starting…", "démarrage…", "", ""},
	EngineStateFailed:        {"failed", "en échec", "", ""},
	EngineStateStopped:       {"stopped", "arrêté", "", ""},
	StatusIssues:             {"Problems", "Problèmes", "", ""},
	BandDetails:              {"Details", "Détails", "", ""},
	BandMore:                 {"{n} more", "{n} autres", "{n} more", "{n} autre"},
	BandStorageIssue:         {"Storage: {title}", "Stockage\u00a0: {title}", "", ""},
	BandRegistrationFailed:   {"{account}: {text}", "{account}\u00a0: {text}", "", ""},
	ErrorTitleFallback:       {"Something went wrong", "Un problème est survenu", "", ""},
	QuitCancelHint:           {"Cancel keeps the calls running.", "Annuler laisse les appels en cours.", "", ""},
	UnverifiedTitle:          {"This call may no longer be accurate", "Cet appel n’est peut-être plus à jour", "", ""},
	UnverifiedDetail:         {"Its state could not be confirmed after a gap in the phone engine's events. You can still hang up.", "Son état n’a pas pu être confirmé après une interruption des événements du moteur. Vous pouvez toujours raccrocher.", "", ""},
	DialPlaceholder:          {"Number, SIP address or name", "Numéro, adresse SIP ou nom", "", ""},
	DialPlaceholderShort:     {"Number or name", "Numéro ou nom", "", ""},
	DialSuggestionsLabel:     {"Suggestions", "Suggestions", "", ""},
	DialSuggestCall:          {"Call “{text}”", "Appeler «\u00a0{text}\u00a0»", "", ""},
	DialSuggestRecent:        {"Recent", "Récents", "", ""},
	RecentsTitle:             {"Recent calls", "Appels récents", "", ""},
	RecentsYesterday:         {"Yesterday", "Hier", "", ""},
	RecentsMonths:            {"Jan,Feb,Mar,Apr,May,Jun,Jul,Aug,Sep,Oct,Nov,Dec", "janv.,févr.,mars,avr.,mai,juin,juil.,août,sept.,oct.,nov.,déc.", "", ""},
	RecentsDate:              {"{month} {day}", "{day} {month}", "", ""},
	RecentsDateYear:          {"{month} {day}, {year}", "{day} {month} {year}", "", ""},
	DateMonths:               {"January,February,March,April,May,June,July,August,September,October,November,December", "janvier,février,mars,avril,mai,juin,juillet,août,septembre,octobre,novembre,décembre", "", ""},
	DateLongAt:               {"{date} at {time}", "{date} à {time}", "", ""},
	RecentsEmpty:             {"No recent calls", "Aucun appel récent", "", ""},
	RecentsCall:              {"Call {name}", "Appeler {name}", "", ""},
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
	PlaceholderBody:          {"This screen is not available yet.", "Cet écran n’est pas encore disponible.", "", ""},
	CallsSelect:              {"Select a call to see its controls", "Choisissez un appel pour voir ses commandes", "", ""},
	IncomingOthers:           {"{n} other incoming calls", "{n} autres appels entrants", "1 other incoming call", "1 autre appel entrant"},
	IncomingOthersOpen:       {"Show the incoming calls", "Afficher les appels entrants", "", ""},
	TransferNumbers:          {"{n} numbers", "{n} numéros", "{n} number", "{n} numéro"},
	ShortcutTones:            {"Digits, * and # you type outside a text field are sent as tones to the current call", "Les chiffres, * et # tapés hors d’un champ de texte sont envoyés comme tonalités à l’appel en cours", "", ""},
	MoveHeldCall:             {"Finish or decline the call first.", "Terminez ou refusez d’abord l’appel.", "", ""},
	MoveQuit:                 {"quit", "quitter", "", ""},
	ToneSent:                 {"Tone sent: {tone}", "Tonalité envoyée\u00a0: {tone}", "", ""},
	ActionRecord:             {"Record", "Enregistrer", "", ""},
	ActionStop:               {"Stop", "Arrêter", "", ""},
	RecordCallWith:           {"Record call with {name}", "Enregistrer l’appel avec {name}", "", ""},
	StopRecordingCallWith:    {"Stop recording call with {name}", "Arrêter l’enregistrement avec {name}", "", ""},
	RecordingBadge:           {"REC", "REC", "", ""},
	RecordingElapsed:         {"Recording {duration}", "Enregistrement {duration}", "", ""},
	SavingWavTo:              {"Saving WAV to {path}", "Enregistrement WAV dans {path}", "", ""},
	ProviderConnecting:       {"Provider connecting…", "Connexion au fournisseur…", "", ""},
	ProviderFailed:           {"Provider unreachable", "Fournisseur injoignable", "", ""},
	ProviderStale:            {"Provider unverified", "Fournisseur non vérifié", "", ""},
	ProviderDisabled:         {"Provider paused", "Fournisseur en pause", "", ""},
	BandProviderFailed:       {"{account}: provider registration failed", "{account}\u00a0: échec d’enregistrement fournisseur", "", ""},
	BandProviderStale:        {"{account}: provider status unverified", "{account}\u00a0: état du fournisseur non vérifié", "", ""},
}

// Entry is a bilingual text (English and French) for a screen package's local string table.
type Entry struct{ En, Fr string }

// Tn is the text of a plural key for n: the singular form for 1 (and, in French, for 0), the other form otherwise.
func Tn(loc i18n.Localizer, k Key, n int, args ...i18n.Arg) string {
	e, ok := table[k]
	if !ok {
		return "?"
	}
	fr := IsFrench(loc)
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

// IsFrench reports whether loc is configured for French. A zero Localizer (nil language) is treated as English.
func IsFrench(loc i18n.Localizer) bool {
	lang := loc.Language()
	return lang != nil && strings.HasPrefix(strings.ToLower(lang.Code), "fr")
}

func fill(s string, args []i18n.Arg) string {
	if len(args) == 0 {
		return s
	}
	pairs := make([]string, 0, len(args)*2)
	for _, a := range args {
		pairs = append(pairs, "{"+a.Key+"}", format(a.Value))
	}
	return strings.NewReplacer(pairs...).Replace(s)
}

// Lookup returns e.Fr when loc is French and e.En otherwise, replacing {name} placeholders from args.
func Lookup(loc i18n.Localizer, e Entry, args ...i18n.Arg) string {
	s := e.En
	if IsFrench(loc) {
		s = e.Fr
	}
	return fill(s, args)
}

// T is the text of k in the language of loc, with the {name} placeholders replaced by args. An unknown key is shown as
// its number (never empty, never a panic).
func T(loc i18n.Localizer, k Key, args ...i18n.Arg) string {
	e, ok := table[k]
	if !ok {
		return "?"
	}
	return Lookup(loc, Entry{En: e.en, Fr: e.fr}, args...)
}

func format(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	}
	return "?"
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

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

// SliceTable converts a slice of entries into [English, French] pairs for completeness and typography tests.
func SliceTable(entries []Entry) [][2]string {
	out := make([][2]string, len(entries))
	for i, e := range entries {
		out[i] = [2]string{e.En, e.Fr}
	}
	return out
}

// MapTable converts a keyed map of entries into map[int][2]string for completeness and typography tests.
func MapTable[K ~int](entries map[K]Entry) map[int][2]string {
	out := make(map[int][2]string, len(entries))
	for k, e := range entries {
		out[int(k)] = [2]string{e.En, e.Fr}
	}
	return out
}

// FrenchTexts lists every French text of the table, the singular forms of the plural messages included (the typography test
// reads them: a non-breaking space before ":", ";", "!", "?" and inside « », the curly apostrophe).
func FrenchTexts() []string {
	var out []string
	for _, e := range table {
		out = append(out, e.fr)
		if e.frOne != "" {
			out = append(out, e.frOne)
		}
	}
	return out
}

// ShortTime writes a present.ShortTime in the language of loc: "14:32" today, "Yesterday" / "Hier", otherwise the date
// with the month's short name in the language's order ("Sep 12" / "12 sept."), and the year when it is not the current
// one ("Sep 12, 2019" / "12 sept. 2019"). The first of a French month is "1er".
func ShortTime(loc i18n.Localizer, st present.ShortTime) string {
	switch st.Kind {
	case present.ShortUnknown:
		return loc.T(i18n.UnknownTime)
	case present.ShortToday:
		return st.Clock
	case present.ShortYesterday:
		return T(loc, RecentsYesterday)
	}
	months := strings.Split(T(loc, RecentsMonths), ",")
	month := "?"
	if st.Month >= 1 && st.Month <= len(months) {
		month = months[st.Month-1]
	}
	day := itoa(int64(st.Day))
	if st.Day == 1 && IsFrench(loc) {
		day = "1er"
	}
	if st.ThisYear {
		return T(loc, RecentsDate, i18n.A("month", month), i18n.A("day", day))
	}
	return T(loc, RecentsDateYear, i18n.A("month", month), i18n.A("day", day), i18n.A("year", itoa(st.Year)))
}

// LongDate writes a whole date in the language of loc: "March 5, 2025" / "5 mars 2025" (the first of a French month is
// "1er"). A month outside 1 to 12 is "?".
func LongDate(loc i18n.Localizer, year int64, month, day int) string {
	months := strings.Split(T(loc, DateMonths), ",")
	name := "?"
	if month >= 1 && month <= len(months) {
		name = months[month-1]
	}
	d := itoa(int64(day))
	if day == 1 && IsFrench(loc) {
		d = "1er"
	}
	return T(loc, RecentsDateYear, i18n.A("month", name), i18n.A("day", d), i18n.A("year", itoa(year)))
}

// LongDateAt is LongDate with the clock: "March 5, 2025 at 14:02" / "5 mars 2025 à 14:02".
func LongDateAt(loc i18n.Localizer, year int64, month, day int, clock string) string {
	return T(loc, DateLongAt, i18n.A("date", LongDate(loc, year, month, day)), i18n.A("time", clock))
}
