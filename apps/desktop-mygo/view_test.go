package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// *app.Core is what the shell runs on: this is the compile-time proof that the narrow interface is satisfied by the real core.
var _ shell.Core = (*app.Core)(nil)

// The root view mounts through mount (as main.go does), shows the app name, paints the theme surface in both appearances and
// names every control. No window is opened.
func TestMountedRoot(t *testing.T) {
	for _, dark := range []bool{false, true} {
		fake := uitest.NewFake(t, "en")
		a, _ := fake.AddAccount("Office", "alice", "sip.example.org")
		fake.Register(a)
		w := mount(fake, theme.NewManager(&prefs.Memory{}, devIdentity().PrefKey("appearance"), nil), kit.Darwin)
		w.Bind(fake.Window())
		tt := kittest.New(t, w.View, kittest.Options{W: 960, H: 640, Dark: dark})
		tt.SetTitleBar(ui.TitleBar{Height: 32, Left: 70})
		fake.PumpUI()
		tt.Frame()
		if !tt.HasText(appName) {
			t.Fatalf("dark=%v: texts %v", dark, tt.Texts())
		}
		want := tokens.Light.Surface
		if dark {
			want = tokens.Dark.Surface
		}
		if got := kittest.Pixel(tt, 940, 600); got != want {
			t.Errorf("dark=%v: surface %+v, want %+v", dark, got, want)
		}
		kittest.AssertAllNamed(t, tt)
	}
}
