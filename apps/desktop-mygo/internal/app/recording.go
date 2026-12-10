package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// DefaultRecordingsDir returns the default app-private recordings folder (<DataDir>/recordings).
func (c *Core) DefaultRecordingsDir() string {
	base := strings.TrimSpace(c.loc.DataDirectory)
	if base == "" {
		base = filepath.Join(os.TempDir(), "dringgphone")
	}
	return filepath.Join(base, "recordings")
}

// EffectiveRecordingsDir returns the configured recordings folder, or DefaultRecordingsDir when unset.
func (c *Core) EffectiveRecordingsDir() string {
	c.recMu.Lock()
	custom := strings.TrimSpace(c.recordingFolder)
	c.recMu.Unlock()
	if custom != "" {
		return custom
	}
	return c.DefaultRecordingsDir()
}

// sanitizeRecordingSlug converts a remote URI or display name into a safe filename token.
func sanitizeRecordingSlug(remoteURI string) string {
	raw := present.RemotePartyAddress(remoteURI)
	if raw == "" {
		raw = remoteURI
	}
	if at := strings.IndexByte(raw, '@'); at > 0 {
		raw = raw[:at]
	}
	var b strings.Builder
	prevDash := false
	for _, r := range raw {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b.WriteRune(unicode.ToLower(r))
			prevDash = false
		case r == '-' || r == '_' || r == '.':
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		default:
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
		if b.Len() >= 36 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-.")
	if slug == "" {
		return "call"
	}
	return slug
}

// BuildRecordingPath ensures the recordings directory exists (0700) and returns a unique WAV path for call.
func (c *Core) BuildRecordingPath(call domain.CallInfo, now time.Time) (string, error) {
	dir := c.EffectiveRecordingsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create recordings directory: %w", err)
	}
	_ = os.Chmod(dir, 0o700)
	slug := sanitizeRecordingSlug(call.RemoteURI)
	stamp := now.Format("2006-01-02_15-04-05")
	name := fmt.Sprintf("%s_%s_%d.wav", stamp, slug, call.ID)
	return filepath.Join(dir, name), nil
}

// ToggleRecording starts recording if the call is not currently recording, or stops it if it is.
func (c *Core) ToggleRecording(id domain.CallID, done func(error)) {
	c.callOp(func(s *intents.Store) error {
		call, ok := s.State().Calls[id]
		if !ok {
			return nil
		}
		if call.IsRecording() {
			return s.StopRecording(id)
		}
		wavPath, err := c.BuildRecordingPath(call, c.deps.Now())
		if err != nil {
			return err
		}
		return s.StartRecording(id, wavPath)
	}, done)
}

// SetAutoRecord saves the auto-record preference and updates Snapshot.AutoRecord immediately.
func (c *Core) SetAutoRecord(on bool, done func()) {
	if c.autoRecord.Swap(on) != on {
		c.signalUI()
	}
	Run(c, func(e *Env) (struct{}, error) { e.Prefs.SetAutoRecord(on); return struct{}{}, nil },
		func(struct{}, error) {
			if done != nil {
				done()
			}
		})
}

// SetRecordingFolder saves a custom recordings folder (empty resets to default) and updates Snapshot immediately.
func (c *Core) SetRecordingFolder(dir string, done func()) {
	trimmed := strings.TrimSpace(dir)
	c.recMu.Lock()
	changed := c.recordingFolder != trimmed
	c.recordingFolder = trimmed
	c.recMu.Unlock()
	if changed {
		c.signalUI()
	}
	Run(c, func(e *Env) (struct{}, error) { e.Prefs.SetRecordingFolder(trimmed); return struct{}{}, nil },
		func(struct{}, error) {
			if done != nil {
				done()
			}
		})
}

// maybeAutoRecord starts recording automatically when a call becomes active with flowing media and AutoRecord is enabled.
func (c *Core) maybeAutoRecord(old, cur *state.AppState) {
	c.recMu.Lock()
	if c.autoRecorded == nil {
		c.autoRecorded = map[domain.CallID]bool{}
	}
	for id := range c.autoRecorded {
		if _, ok := cur.Calls[id]; !ok {
			delete(c.autoRecorded, id)
		}
	}
	if !c.autoRecord.Load() {
		c.recMu.Unlock()
		return
	}
	var toStart []domain.CallID
	for id, call := range cur.Calls {
		if call.State == domain.CallActive && call.Media == domain.MediaActive &&
			call.Recording == domain.RecordingNone && !c.autoRecorded[id] {
			c.autoRecorded[id] = true
			toStart = append(toStart, id)
		}
	}
	c.recMu.Unlock()
	for _, id := range toStart {
		callID := id
		c.callOp(func(s *intents.Store) error {
			call, ok := s.State().Calls[callID]
			if !ok || call.State != domain.CallActive || call.IsRecording() {
				return nil
			}
			wavPath, err := c.BuildRecordingPath(call, c.deps.Now())
			if err != nil {
				return err
			}
			return s.StartRecording(callID, wavPath)
		}, nil)
	}
}

// PlayRecording opens a local WAV recording in the OS default player.
func PlayRecording(path string) error {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." {
		return errors.New("recording path is empty")
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() {
		return os.ErrNotExist
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", clean)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", clean)
	default:
		cmd = exec.Command("xdg-open", clean)
	}
	return cmd.Start()
}

// RevealRecording reveals a local WAV recording in the OS file manager.
func RevealRecording(path string) error {
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." {
		return errors.New("recording path is empty")
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() {
		return os.ErrNotExist
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "-R", clean)
	case "windows":
		cmd = exec.Command("explorer", "/select,", clean)
	default:
		cmd = exec.Command("xdg-open", filepath.Dir(clean))
	}
	return cmd.Start()
}
