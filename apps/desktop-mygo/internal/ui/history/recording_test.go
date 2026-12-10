package history_test

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/kit/kittest"
)

func TestHistoryDetailRecordingStates(t *testing.T) {
	dir := t.TempDir()
	wavPath := filepath.Join(dir, "2026-12-10_14-20-00_alice_20.wav")
	if err := os.WriteFile(wavPath, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o600); err != nil {
		t.Fatal(err)
	}

	okEntry := entry(101, domain.DirectionOutgoing, true, false, "sip:602@sip.example.org", "Alice Martin", noon-3600)
	okEntry.RecordingPath = wavPath
	okEntry.RecordingDurationMs = 84000
	okEntry.RecordingStatus = domain.RecordingStopped

	missingEntry := entry(102, domain.DirectionIncoming, true, false, "sip:710@sip.example.org", "Carl Dupont", noon-7200)
	missingEntry.RecordingPath = filepath.Join(dir, "deleted.wav")
	missingEntry.RecordingDurationMs = 45000
	missingEntry.RecordingStatus = domain.RecordingStopped

	failedEntry := entry(103, domain.DirectionOutgoing, true, false, "sip:999@sip.example.org", "Dave Noel", noon-10800)
	failedEntry.RecordingStatus = domain.RecordingFailed

	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			e := open(t, lang, 960, 800, false, []domain.HistoryEntry{okEntry, missingEntry, failedEntry})
			e.h.Click("Alice Martin")
			e.h.Settle()

			screen := strings.Join(e.h.TT.Texts(), " | ")
			if lang == "en" {
				if !strings.Contains(screen, "Recording") || !strings.Contains(screen, "Play") || !strings.Contains(screen, "Show in folder") || !strings.Contains(screen, "01:24") {
					t.Fatalf("expected recording controls in EN detail: %s", screen)
				}
				if os.Getenv("DRINGG_SAVE_SCREENSHOTS") == "1" {
					f, err := os.Create("/tmp/desktop_history_recording.png")
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if err := png.Encode(f, kittest.ImageOf(e.h.TT)); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				if !strings.Contains(screen, "Enregistrement") || !strings.Contains(screen, "Lire") || !strings.Contains(screen, "Afficher dans le dossier") {
					t.Fatalf("expected recording controls in FR detail: %s", screen)
				}
			}

			// Verify missing file state renders graceful message.
			eMissing := open(t, lang, 960, 800, false, []domain.HistoryEntry{missingEntry})
			eMissing.h.Click("Carl Dupont")
			eMissing.h.Settle()
			sMissing := strings.Join(eMissing.h.TT.Texts(), " | ")
			if lang == "en" && !strings.Contains(sMissing, "no longer on disk") {
				t.Fatalf("expected missing notice: %s", sMissing)
			}

			// Verify failed state renders graceful message.
			eFailed := open(t, lang, 960, 800, false, []domain.HistoryEntry{failedEntry})
			eFailed.h.Click("Dave Noel")
			eFailed.h.Settle()
			sFailed := strings.Join(eFailed.h.TT.Texts(), " | ")
			if lang == "en" && !strings.Contains(sFailed, "Recording failed.") {
				t.Fatalf("expected failed notice: %s", sFailed)
			}
		})
	}
}
