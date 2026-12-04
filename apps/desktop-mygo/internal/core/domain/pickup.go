package domain

import "strings"

// Directed call pickup: the user sees that a colleague's phone rings and dials the provider's pickup code followed by the
// colleague's extension. The code is a per-account setting of the app (a preference, like ParkSettings); empty (the default)
// means the feature is off for the account. Neither the code nor an extension is a secret, but the dial string made of both
// stays out of logs beyond what an ordinary call logs.

// PickupCodeMaxLen is the longest pickup code.
const PickupCodeMaxLen = 8

// PickupProblem is why a pickup code is not usable.
type PickupProblem int

// PickupProblem values.
const (
	// PickupOK: valid.
	PickupOK PickupProblem = iota
	// PickupNotConfigured: empty (the feature is off for the account).
	PickupNotConfigured
	// PickupInvalid: longer than PickupCodeMaxLen or a character other than 0-9 * #.
	PickupInvalid
)

// CheckPickupCode validates what the user typed (spaces around it are ignored) and returns the code to keep.
func CheckPickupCode(s string) (string, PickupProblem) {
	t := strings.TrimSpace(s)
	if t == "" {
		return "", PickupNotConfigured
	}
	if len(t) > PickupCodeMaxLen {
		return "", PickupInvalid
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if !(c >= '0' && c <= '9' || c == '*' || c == '#') {
			return "", PickupInvalid
		}
	}
	return t, PickupOK
}

// PickupExtension is the extension of a contact address: the user part of "1001", "1001@host", "sip:1001@host",
// "Name <sips:1001@host;transport=tls>" or "tel:+331234". False when there is none or when it holds anything but 0-9 * # +.
func PickupExtension(address string) (string, bool) {
	a := strings.TrimSpace(address)
	if i := strings.IndexByte(a, '<'); i >= 0 {
		j := strings.IndexByte(a[i:], '>')
		if j < 0 {
			return "", false
		}
		a = a[i+1 : i+j]
	}
	for _, scheme := range []string{"sips:", "sip:", "tel:"} {
		if len(a) >= len(scheme) && strings.EqualFold(a[:len(scheme)], scheme) {
			a = a[len(scheme):]
			break
		}
	}
	user := a
	if i := strings.IndexByte(a, '@'); i >= 0 {
		user = a[:i]
	}
	if i := strings.IndexByte(user, ';'); i >= 0 {
		user = user[:i]
	}
	if user == "" || len(user) > 32 {
		return "", false
	}
	for i := 0; i < len(user); i++ {
		c := user[i]
		if !(c >= '0' && c <= '9' || c == '*' || c == '#' || c == '+') {
			return "", false
		}
	}
	return user, true
}

// PickupDialString is what is dialled to pick up the call that rings at extension: the code, then the extension (a directed
// pickup, such as "**1001"). With alone, the code is all that is dialled (a group pickup, such as Asterisk's "*8": the provider
// answers with whichever call rings in the caller's pickup group, so the extension must not follow).
func PickupDialString(code, extension string, alone bool) string {
	if alone {
		return code
	}
	return code + extension
}
