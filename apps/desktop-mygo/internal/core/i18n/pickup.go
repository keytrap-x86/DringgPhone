package i18n

// The texts of the directed call pickup ("Pick up": answering a colleague's ringing call from the contact list) and of the two
// presence words that come with it. A table of its own for the same reason as HandoffMsg: Msg mirrors the Rust catalogue one to
// one. English and French, the same {placeholders} in both, French typography.

// PickupMsg is a text of the call pickup.
type PickupMsg int

// PickupMsg values. Keep the tables below complete (TestPickupTablesAreComplete).
const (
	// PickupRinging and PickupInCall are the contact statuses "Ringing" and "On a call".
	PickupRinging PickupMsg = iota
	PickupInCall
	// PickupAction is the label of the contact row's action; PickupActionNamed its accessible name and tip.
	PickupAction
	PickupActionNamed
	// PickupCallFrom is the party shown for the call the pickup placed.
	PickupCallFrom
	// settings
	PickupSettingsLabel
	PickupSettingsHelp
	PickupSettingsInvalid
	// PickupSettingsAlone is the switch "dial the code alone"; PickupSettingsAloneHelp its line of help.
	PickupSettingsAlone
	PickupSettingsAloneHelp

	// PickupMsgCount is the number of texts.
	PickupMsgCount
)

var pickupEn = [PickupMsgCount]string{
	PickupRinging:           "Ringing",
	PickupInCall:            "On a call",
	PickupAction:            "Pick up",
	PickupActionNamed:       "Pick up the call ringing for {name}",
	PickupCallFrom:          "Picked up from {name}",
	PickupSettingsLabel:     "Call pickup code",
	PickupSettingsHelp:      "Provided by your telephony provider. The pick-up action is hidden until it is set.",
	PickupSettingsInvalid:   "Use 1 to 8 characters among 0-9, * and #.",
	PickupSettingsAlone:     "Dial the code alone, without the extension",
	PickupSettingsAloneHelp: "For a group pickup code such as *8: it answers the call ringing in your pickup group, whichever contact you chose.",
}

var pickupFr = [PickupMsgCount]string{
	PickupRinging:           "Sonne",
	PickupInCall:            "En communication",
	PickupAction:            "Intercepter",
	PickupActionNamed:       "Intercepter l’appel qui sonne chez {name}",
	PickupCallFrom:          "Intercepté depuis {name}",
	PickupSettingsLabel:     "Code d’interception d’appel",
	PickupSettingsHelp:      "Fourni par votre opérateur téléphonique. L’action « Intercepter » reste masquée tant qu’il n’est pas renseigné.",
	PickupSettingsInvalid:   "Utilisez de 1 à 8 caractères parmi 0-9, * et #.",
	PickupSettingsAlone:     "Composer le code seul, sans le numéro du poste",
	PickupSettingsAloneHelp: "Pour un code d’interception de groupe comme *8 : il prend l’appel qui sonne dans votre groupe d’interception, quel que soit le contact choisi.",
}

// PickupText is the text of m in lang (English for a language without this table).
func PickupText(lang *Language, m PickupMsg, args ...Arg) string {
	if m < 0 || m >= PickupMsgCount {
		return "PickupMsg(?)"
	}
	t := pickupEn[m]
	if lang != nil && lang.Code == "fr" {
		t = pickupFr[m]
	}
	return substitute(t, args)
}

// P is a text of the call pickup with named arguments, in the bound language.
func (l Localizer) P(m PickupMsg, args ...Arg) string { return PickupText(l.Language(), m, args...) }

// PickupTables returns copies of the English and French tables (tests).
func PickupTables() (en, fr []string) {
	return append([]string(nil), pickupEn[:]...), append([]string(nil), pickupFr[:]...)
}
