package main

import (
	"testing"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// The placeholder shows the app name, reacts to a click on its kit button and
// paints the theme surface in both appearances. No window is opened.
func TestPlaceholderView(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &placeholder{themes: theme.NewManager(&prefs.Memory{}, devIdentity().PrefKey("appearance"), nil)}
		tt := kittest.New(t, p.view, kittest.Options{W: 480, H: 360, Dark: dark})
		if !tt.HasText(appName) || !tt.HasText("Placeholder") {
			t.Fatalf("dark=%v: texts %v", dark, tt.Texts())
		}
		want := tokens.Light.Surface
		if dark {
			want = tokens.Dark.Surface
		}
		if got := kittest.Pixel(tt, 4, 4); got != want {
			t.Errorf("dark=%v: surface %+v, want %+v", dark, got, want)
		}
		if err := tt.Click("Placeholder"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if p.clicks != 1 || !tt.HasText("Clicked 1") {
			t.Errorf("dark=%v: clicks %d, texts %v", dark, p.clicks, tt.Texts())
		}
		kittest.Snapshot(t, tt, map[bool]string{false: "placeholder-light", true: "placeholder-dark"}[dark])
	}
}
