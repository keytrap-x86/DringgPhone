package app

import "testing"

// The engine is created with the app's own version in the SIP User-Agent (Deps.AppVersion), not a fixed one; without a
// version it gets the engine's default.
func TestEngineUserAgentCarriesTheAppVersion(t *testing.T) {
	for _, tc := range []struct {
		version func() string
		want    string
	}{
		{func() string { return "0.3.0" }, "DringgPhone-desktop/0.3.0"},
		{nil, "DringgPhone-desktop/dev"},
	} {
		h := newHarness(t)
		h.deps.AppVersion = tc.version
		h.up()
		h.waitRunning()
		h.optsMu.Lock()
		n := len(h.opts)
		got := ""
		if n > 0 {
			got = h.opts[0].UserAgent
		}
		h.optsMu.Unlock()
		if n == 0 || got != tc.want {
			t.Errorf("engine created %d times with User-Agent %q, want %q", n, got, tc.want)
		}
	}
}
