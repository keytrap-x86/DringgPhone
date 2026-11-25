package shell

import "testing"

func TestExternalURL(t *testing.T) {
	ok := []string{"https://dringg.com/#download", "https://auth.dringg.com/api/auth/login?x=1", "http://localhost:3000/a", "http://127.0.0.1/x", "http://[::1]:8080/", " https://dringg.com "}
	bad := []string{"", "http://dringg.com", "javascript:alert(1)", "file:///etc/passwd", "ms-settings:", "//dringg.com", "dringg.com", "https://user:pw@dringg.com/", "https:dringg.com", "dringg://open", "http://localhost.evil.com/"}
	for _, s := range ok {
		if _, err := ExternalURL(s); err != nil {
			t.Errorf("%q refused: %v", s, err)
		}
	}
	for _, s := range bad {
		if got, err := ExternalURL(s); err == nil {
			t.Errorf("%q accepted as %q", s, got)
		}
	}
}
