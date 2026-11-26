package links

import (
	"strings"
	"testing"
)

// Parity tests for the PLAT rows: host, port and user edge cases of sip: and sips: links.
// Parity rows: PLAT-037, PLAT-040, PLAT-041.
func TestSipHostAndUserEdgeCases(t *testing.T) {
	// the host part is what follows the LAST '@'; an '@' left in the user part is not a user character
	if got := bad(t, "sip:a@b@example.com"); got != malformed(ReasonUser) {
		t.Errorf("two @: %+v", got)
	}
	for _, raw := range []string{"sip:a@-example.com", "sip:a@exa_mple.com", "sip:a@b:5x", "sip:a@b:123456", "sip:a@b:-1"} {
		if got := bad(t, raw); got != malformed(ReasonHost) {
			t.Errorf("%q: %+v", raw, got)
		}
	}
	// a long host is accepted while the whole destination stays within the dial limit (the 254-byte host side is in
	// TestLimitsBoundaries; a 253-byte host plus a scheme exceeds the 256-byte dial limit)
	ok(t, "sip:"+strings.Repeat("a", 250))
	ok(t, "sips:a@example.com:1")
	ok(t, "sip:a@[2001:db8::1]:65535")
}
