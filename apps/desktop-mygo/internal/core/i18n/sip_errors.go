package i18n

// Semantic plain-language SIP error copy and the "Technical details" disclosure label. Kept in its own table so Msg
// remains pinned to the Rust catalogue size (TestTablesAreCompleteAndConsistent). Same rules as handoff.go: English
// and French, identical placeholders, French typography (U+00A0 before : ? ! ;, U+2019, U+2026).

// SipErrorMsg is a plain-language SIP error or technical-details UI string.
type SipErrorMsg int

// SipErrorMsg values. Keep the tables below complete (TestSipErrorTablesAreComplete).
const (
	SipErrSignInFailed SipErrorMsg = iota
	SipErrNumberUnreachable
	SipErrTimedOut
	SipErrTemporarilyUnavailable
	SipErrProviderUnavailable
	SipErrCallFailed
	SipErrConnectionFailed
	TechnicalDetails
	SipErrorMsgCount
)

var sipErrorEn = [SipErrorMsgCount]string{
	SipErrSignInFailed:           "Sign-in failed",
	SipErrNumberUnreachable:      "Number or address not reachable",
	SipErrTimedOut:               "Request timed out",
	SipErrTemporarilyUnavailable: "Temporarily unavailable",
	SipErrProviderUnavailable:    "Provider temporarily unavailable",
	SipErrCallFailed:             "Call could not be completed",
	SipErrConnectionFailed:       "Connection failed",
	TechnicalDetails:             "Technical details",
}

var sipErrorFr = [SipErrorMsgCount]string{
	SipErrSignInFailed:           "Échec de connexion",
	SipErrNumberUnreachable:      "Numéro ou adresse injoignable",
	SipErrTimedOut:               "Délai d’attente dépassé",
	SipErrTemporarilyUnavailable: "Temporairement indisponible",
	SipErrProviderUnavailable:    "Service de l’opérateur temporairement indisponible",
	SipErrCallFailed:             "L’appel n’a pas pu aboutir",
	SipErrConnectionFailed:       "Échec de connexion au serveur",
	TechnicalDetails:             "Détails techniques",
}

// SipErrorText is the text of m in lang (English for a language without this table).
func SipErrorText(lang *Language, m SipErrorMsg, args ...Arg) string {
	if m < 0 || m >= SipErrorMsgCount {
		return "SipErrorMsg(?)"
	}
	t := sipErrorEn[m]
	if lang != nil && lang.Code == "fr" {
		t = sipErrorFr[m]
	}
	return substitute(t, args)
}

// S is a plain-language SIP error or technical-details string in the bound language.
func (l Localizer) S(m SipErrorMsg, args ...Arg) string { return SipErrorText(l.Language(), m, args...) }

// SipErrorTables returns copies of the English and French tables (tests).
func SipErrorTables() (en, fr []string) {
	return append([]string(nil), sipErrorEn[:]...), append([]string(nil), sipErrorFr[:]...)
}
