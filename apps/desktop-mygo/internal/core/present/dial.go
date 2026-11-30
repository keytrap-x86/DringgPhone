package present

import (
	"strings"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/textutil"
)

// Pure input handling for the dial field and pad. Ported from `DialInput.swift` through Rust
// `presentation/dial.rs`.

// Key is one key of the dial pad.
type Key struct {
	Digit   rune
	Letters string
}

// Keys are the 12 keys in spec order with their letters (ITU E.161).
var Keys = [12]Key{
	{'1', ""}, {'2', "ABC"}, {'3', "DEF"}, {'4', "GHI"}, {'5', "JKL"}, {'6', "MNO"},
	{'7', "PQRS"}, {'8', "TUV"}, {'9', "WXYZ"}, {'*', ""}, {'0', "+"}, {'#', ""},
}

// IsDTMFCharacter: DTMF-capable characters.
func IsDTMFCharacter(c rune) bool {
	return ('0' <= c && c <= '9') || c == '*' || c == '#'
}

// AccessibilityLabel is the accessible name of a key: digit plus letters ("2, A B C").
func AccessibilityLabel(loc i18n.Localizer, digit rune, letters string) string {
	var name string
	switch digit {
	case '*':
		name = loc.T(i18n.KeyStar)
	case '#':
		name = loc.T(i18n.KeyPound)
	default:
		name = string(digit)
	}
	if letters == "" || digit == '0' {
		return name
	}
	spaced := make([]string, 0, len(letters))
	for _, c := range letters {
		spaced = append(spaced, string(c))
	}
	return name + ", " + strings.Join(spaced, " ")
}

// Destination is the destination handed to the core: whitespace trimmed, nothing else changed (the core validates).
func Destination(text string) string { return strings.TrimSpace(text) }

// HasSipScheme reports whether a destination starts with "sip:" or "sips:" (any case).
func HasSipScheme(text string) bool {
	t := strings.ToLower(strings.TrimSpace(text))
	return strings.HasPrefix(t, "sip:") || strings.HasPrefix(t, "sips:")
}

// DialURI is the destination a dial surface hands to the core. The core takes a sip:/sips: URI or a bare user part; an
// address written "user@host" (typed, or the address a history row or a contact shows) is neither, and was refused. It
// becomes "sip:user@host". Everything else is Destination(text), unchanged: the core still validates.
func DialURI(text string) string {
	d := Destination(text)
	if d == "" || HasSipScheme(d) || !strings.Contains(d, "@") {
		return d
	}
	return "sip:" + d
}

// SanitisePaste sanitises PASTED text: removes control characters (CR/LF/tab), trims, and strips visual separators
// from telephone-style numbers ("(555) 123-4567" -> "5551234567"). SIP URIs and anything else are kept as typed. The
// implementation is shared with package contacts (textutil.SanitisePaste).
func SanitisePaste(s string) string { return textutil.SanitisePaste(s) }

// SanitiseChange: a text change that inserts several characters at once is a paste (typing adds one at a time).
func SanitiseChange(old, new string) string {
	if utf8.RuneCountInString(new) > utf8.RuneCountInString(old)+1 {
		return SanitisePaste(new)
	}
	return new
}

// DTMFTarget is the call that pad keys should send DTMF to, if any: the audio-focus call, connected, media ACTIVE (the
// core refuses tones otherwise), not on hold. Callers pass state.AppState.AudioFocusCall, never another call.
func DTMFTarget(focused domain.Option[domain.CallInfo]) domain.Option[domain.CallID] {
	c, ok := focused.Get()
	if ok && c.State == domain.CallActive && c.Media == domain.MediaActive && !c.IsLocallyHeld() {
		return domain.Some(c.ID)
	}
	return domain.None[domain.CallID]()
}

// CallDisabledReason says why the Call button is disabled; absent when a call can be placed.
func CallDisabledReason(
	loc i18n.Localizer,
	engineStatus state.EngineStatus,
	hasAccounts, hasRegistered bool,
	text string,
	placing bool,
	liveCalls int,
) domain.Option[string] {
	switch engineStatus.Kind {
	case state.EngineStarting:
		return domain.Some(loc.T(i18n.EngineIsStarting))
	case state.EngineFailed:
		return domain.Some(loc.T(i18n.EngineFailedToStart))
	case state.EngineStopped:
		return domain.Some(loc.T(i18n.EngineIsStopped))
	}
	if !hasAccounts {
		return domain.Some(loc.T(i18n.AddAccountFirst))
	}
	if !hasRegistered {
		return domain.Some(loc.T(i18n.NoAccountRegistered))
	}
	if liveCalls >= engine.MaxCalls {
		return domain.Some(loc.Tr(i18n.MaxCallsReached, i18n.A("max", engine.MaxCalls)))
	}
	if Destination(text) == "" {
		return domain.Some(loc.T(i18n.EnterNumberOrAddress))
	}
	if placing {
		return domain.Some(loc.T(i18n.CallCalling))
	}
	return domain.None[string]()
}
