package calls_test

import (
	"fmt"
	"image/png"
	"os"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func saveShot(t *testing.T, path string, h *uitest.Harness) {
	t.Helper()
	if os.Getenv("DRINGG_SAVE_SCREENSHOTS") != "1" {
		return
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, kittest.ImageOf(h.TT)); err != nil {
		t.Fatalf("encode %s: %v", path, err)
	}
}

func TestRecordingToggleAndBadges(t *testing.T) {
	for _, tc := range []struct {
		lang string
		w    int
	}{{"en", 1040}, {"en", 320}, {"fr", 1040}} {
		t.Run(fmt.Sprintf("%s-%d", tc.lang, tc.w), func(t *testing.T) {
			h, a := newH(t, tc.lang, tc.w)
			h.Fake.Connect(21, a, uitest.Bob, domain.DirectionIncoming)
			h.Fake.Media(21, domain.MediaLocalHold)
			h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
			h.Win.Go(shell.DestCalls)
			h.Settle()

			loc := h.Fake.Localizer()
			recAccess := uistr.T(loc, uistr.RecordCallWith, i18n.A("name", "Alice Martin"))
			stopAccess := uistr.T(loc, uistr.StopRecordingCallWith, i18n.A("name", "Alice Martin"))

			if _, ok := h.TT.Access(recAccess); !ok {
				t.Fatalf("expected Record button %q in %v", recAccess, h.TT.Texts())
			}

			// Click Record -> CALL lane intent submitted.
			h.Click(recAccess)
			h.Settle()
			if asked(h, "record 20") != 1 {
				t.Fatalf("expected 'record 20' intent, got %v", h.Fake.Asked())
			}

			// Simulate engine recording started event.
			recPath := "/Users/jules/Documents/DringgPhone/Recordings/2026-12-10_14-20-00_alice_20.wav"
			h.Fake.Send(domain.CallRecordingEvent{
				Call:  20,
				State: domain.RecordingActive,
				Path:  recPath,
			})
			h.Fake.Advance(84) // 01:24
			h.Settle()

			if _, ok := h.TT.Access(stopAccess); !ok {
				t.Fatalf("expected Stop button %q while recording, got %v", stopAccess, h.TT.Texts())
			}
			screen := strings.Join(h.TT.Texts(), " | ")
			wantBadge := uistr.T(loc, uistr.RecordingElapsed, i18n.A("duration", "01:24"))
			if !strings.Contains(screen, wantBadge) {
				t.Fatalf("expected %q in screen: %s", wantBadge, screen)
			}
			if tc.w >= 1040 {
				if !strings.Contains(screen, "REC") {
					t.Fatalf("expected REC badge in call list row: %s", screen)
				}
				if !strings.Contains(screen, "2026-12-10_14-20-00_alice_20.wav") {
					t.Fatalf("expected WAV path line beneath card: %s", screen)
				}
				if tc.lang == "en" {
					saveShot(t, "/tmp/desktop_recording_card.png", h)
				}
			}

			// Click Stop -> CALL lane stop intent.
			h.Click(stopAccess)
			h.Settle()
			if asked(h, "record 20") != 2 {
				t.Fatalf("expected second 'record 20' intent to stop, got %v", h.Fake.Asked())
			}
		})
	}
}
