package i18n

import (
	"strings"
	"testing"
)

// macOS says "menu bar" / « barre des menus », never the tray of Windows and Linux; every other platform keeps the catalogue's text
// (the Rust one) byte for byte.
func TestMacOSWordingSaysMenuBarEverywhere(t *testing.T) {
	want := map[string]map[Msg]string{
		"en": {Tray: "Menu bar", ShowTrayIcon: "Show menu bar icon",
			KeepRunningInTray: "Keep running in the menu bar when the window is closed",
			NoTrayIconQuits:   "Without the menu bar icon, closing the window quits Dringg Phone."},
		"fr": {Tray: "Barre des menus", ShowTrayIcon: "Afficher l’icône dans la barre des menus",
			KeepRunningInTray: "Continuer à s’exécuter dans la barre des menus à la fermeture de la fenêtre",
			NoTrayIconQuits:   "Sans l’icône de la barre des menus, fermer la fenêtre quitte Dringg Phone."},
	}
	for code, msgs := range want {
		loc := NewLocalizer(LanguageFor(code))
		for m, s := range msgs {
			if got := loc.TOn(PlatformMacOS, m); got != s {
				t.Errorf("%s %v on macOS = %q, want %q", code, m, got, s)
			}
			for _, p := range []Platform{"windows", "linux", ""} {
				if got := loc.TOn(p, m); got != loc.T(m) {
					t.Errorf("%s %v on %q = %q, want the catalogue's %q", code, m, p, got, loc.T(m))
				}
			}
		}
	}
	for _, code := range []string{"en", "fr"} {
		loc := NewLocalizer(LanguageFor(code))
		for _, m := range MacVariantMsgs() {
			for _, s := range []string{loc.TOn(PlatformMacOS, m), loc.TrOn(PlatformMacOS, m, A("why", "x"))} {
				low := strings.ToLower(s)
				for _, bad := range []string{"zone de notification", "notification area", "tray", "systray"} {
					if strings.Contains(low, bad) {
						t.Errorf("%s %v on macOS says %q: %q", code, m, bad, s)
					}
				}
				for _, p := range []string{" :", " ?", " !", " ;"} {
					if strings.Contains(s, p) {
						t.Errorf("%s %v: use U+00A0 before the punctuation in %q", code, m, s)
					}
				}
			}
		}
	}
	// the variants add to the catalogue: the same placeholders as the message they replace, in both languages
	for _, m := range MacVariantMsgs() {
		for _, code := range []string{"en", "fr"} {
			loc := NewLocalizer(LanguageFor(code))
			v, _ := loc.MacVariant(m)
			orig := loc.Language().Lookup(m).Text
			if strings.Join(Placeholders(v), ",") != strings.Join(Placeholders(orig), ",") {
				t.Errorf("%s %v: placeholders %v vs the catalogue's %v", code, m, Placeholders(v), Placeholders(orig))
			}
		}
	}
	if len(MacVariantMsgs()) != len(macVariants["en"]) || len(macVariants["en"]) != len(macVariants["fr"]) {
		t.Errorf("the English and French macOS tables differ in size")
	}
}
