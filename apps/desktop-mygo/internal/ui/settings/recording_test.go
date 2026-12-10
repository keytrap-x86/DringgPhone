package settings_test

import (
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/uitest"
)

func TestAudioRecordingSettings(t *testing.T) {
	for _, tc := range []struct {
		lang       string
		w          int
		section    string
		toggleName string
	}{
		{"en", 960, "Call recording", "Record calls automatically when answered"},
		{"en", 320, "Call recording", "Record calls automatically when answered"},
		{"fr", 960, "Enregistrement des appels", "Enregistrer automatiquement les appels dès la réponse"},
	} {
		t.Run(tc.lang+"-"+string(rune('0'+tc.w/100)), func(t *testing.T) {
			h := newHarness(t, uitest.Options{Lang: tc.lang, W: tc.w, H: 800})
			h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
			h.Settle()

			screen := h.screen()
			if !strings.Contains(screen, tc.section) {
				t.Fatalf("expected section %q in %s", tc.section, screen)
			}
			h.press(tc.toggleName)
			h.Settle()

			if !slices.Contains(h.asked(), "auto-record true") {
				t.Fatalf("expected auto-record true in %v", h.asked())
			}
			if !h.Core.Snapshot().AutoRecord {
				t.Fatal("expected Snapshot.AutoRecord to be true")
			}

			if tc.lang == "en" && tc.w == 960 && os.Getenv("DRINGG_SAVE_SCREENSHOTS") == "1" {
				f, err := os.Create("/tmp/desktop_audio_settings.png")
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, kittest.ImageOf(h.TT)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
