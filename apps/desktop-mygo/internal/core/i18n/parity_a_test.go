package i18n

import (
	"strings"
	"testing"
	"unicode"
)

// CORE-135, CORE-644: exactly three messages are plural (QuitConfirmation, TransferContactNumbers, ContactsCount),
// in English and in French, and all others are plain texts.
func TestParityAPluralMessagesAreTheThreeKnownOnes(t *testing.T) {
	want := map[Msg]bool{QuitConfirmation: true, TransferContactNumbers: true, ContactsCount: true}
	for _, lang := range Languages() {
		n := 0
		for _, m := range AllMessages() {
			if lang.Lookup(m).IsPlural {
				n++
				if !want[m] {
					t.Errorf("%s: unexpected plural message %v", lang.Code, m)
				}
			}
		}
		if n != len(want) {
			t.Errorf("%s: %d plural messages, want %d", lang.Code, n, len(want))
		}
	}
}

// CORE-593: the English texts of the messages the history, network and call-back intents use.
func TestParityAIntentActionTexts(t *testing.T) {
	for m, want := range map[Msg]string{
		ActionLoadHistory:         "Load call history",
		ActionDeleteHistoryEntry:  "Delete call history entry",
		ActionClearHistory:        "Clear call history",
		ActionHandleNetworkChange: "Handle network change",
		ActionReadStatistics:      "Read call statistics",
		ActionCallBack:            "Call back",
		ActionTransfer:            "Transfer",
		ActionFailed:              "{action} failed",
	} {
		if got := TrIn(English(), m); got != want {
			t.Errorf("%v: %q, want %q", m, got, want)
		}
	}
}

// CORE-647: French never uses the ASCII apostrophe (U+2019 is used throughout).
func TestParityAFrenchUsesTheCurlyApostrophe(t *testing.T) {
	curly := 0
	for _, m := range AllMessages() {
		for _, s := range forms(fr().Lookup(m)) {
			if strings.Contains(s, "'") {
				t.Errorf("%v: ASCII apostrophe in %q", m, s)
			}
			curly += strings.Count(s, "’")
		}
	}
	if curly == 0 {
		t.Error("no curly apostrophe at all")
	}
}

// CORE-648: the French wording choices that are not literal translations.
func TestParityAFrenchMeaningShifts(t *testing.T) {
	f := fr()
	for m, want := range map[Msg]string{
		ActionRegister:   "Activer le compte",
		ActionUnregister: "Désactiver le compte",
		TabDial:          "Clavier",
		KeyStar:          "étoile",
		KeyPound:         "dièse",
		ToAccount:        "via {account}",
	} {
		if got := TrIn(f, m); got != want {
			t.Errorf("%v: %q, want %q", m, got, want)
		}
	}
}

// CORE-649: the two TLS fragments that continue a sentence start in lower case in both languages (they mirror English).
func TestParityALowercaseFragmentsMirrorEnglish(t *testing.T) {
	for _, lang := range Languages() {
		for _, m := range []Msg{TlsEngineNotStarted, TlsEngineCouldNotEnable} {
			s := TrIn(lang, m)
			if r := []rune(s); !unicode.IsLower(r[0]) {
				t.Errorf("%s %v: %q should start in lower case", lang.Code, m, s)
			}
		}
	}
}
