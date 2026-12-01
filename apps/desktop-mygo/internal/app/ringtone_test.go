package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dringgphone/desktop/internal/platform/ringtonestore"
	"dringgphone/desktop/resources"
)

// ringtoneDir is the folder the custom ringtone is stored in, for a harness.
func ringtoneDir(h *harness) string {
	return filepath.Join(h.core.Locations().DataDirectory, ringtoneDirName)
}

// storedRingtones lists the files of the ringtone folder (nil when it does not exist).
func storedRingtones(t *testing.T, h *harness) []string {
	t.Helper()
	entries, err := os.ReadDir(ringtoneDir(h))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// importRingtone runs the intent and waits for its answer.
func importRingtone(t *testing.T, c *Core, path string) RingtoneResult {
	t.Helper()
	got := make(chan RingtoneResult, 1)
	c.ImportRingtone(path, func(r RingtoneResult) { got <- r })
	select {
	case r := <-got:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("ImportRingtone did not answer")
		return RingtoneSaveFailed
	}
}

func resetRingtone(t *testing.T, c *Core) {
	t.Helper()
	done := make(chan struct{}, 1)
	c.ResetRingtone(func() { done <- struct{}{} })
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("ResetRingtone did not answer")
	}
}

// userFile writes a file the "user" picks, outside the app's folders.
func userFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// restarted is a second run of the app over a copy of the first run's folders.
func restarted(t *testing.T, from *harness) *harness {
	t.Helper()
	h := newHarness(t)
	must(t, os.CopyFS(h.tmp, os.DirFS(from.tmp)))
	h.up()
	h.waitRunning()
	return h
}

// Without any configuration the built-in ringtone is in use: it is decoded once at start-up (before a call can ring), no
// custom sound is set, nothing is written, and a ringing call starts the sound without another preload.
func TestRingtoneDefaultIsPreloadedAndRings(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	if got := c.Snapshot().Ringtone; got != (RingtoneStatus{}) {
		t.Fatalf("default status %+v", got)
	}
	if n := h.os.ring.Preloads(); n != 1 {
		t.Fatalf("preloads at start-up = %d, want 1", n)
	}
	if len(h.os.ring.Customs()) != 0 || storedRingtones(t, h) != nil {
		t.Fatal("a default start set a custom sound or created the folder")
	}
	h.incoming(11, h.registered("ringer"))
	waitFor(t, "ring start", time.Second, h.os.ring.Active)
	if n := h.os.ring.Preloads(); n != 1 || len(h.os.ring.Customs()) != 0 {
		t.Fatalf("a ringing call touched the sound library (preloads %d)", n)
	}
	h.quit()
}

// Choosing a file copies it into the app's folder under a generated name, publishes and saves the choice and hands the
// decoded sound to the player at once (no restart); the user's file can then disappear. A second choice replaces the
// first and deletes its copy. A reset returns to the built-in ringtone and leaves no file. The choice survives a restart.
func TestRingtoneImportReplaceResetAndRestart(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	src := userFile(t, "My tune.wav", resources.RingtoneWAV)
	if r := importRingtone(t, c, src); r != RingtoneOK {
		t.Fatalf("import = %v", r)
	}
	if got := c.Snapshot().Ringtone; got != (RingtoneStatus{Custom: true, Name: "My tune.wav"}) {
		t.Fatalf("status %+v", got)
	}
	first := h.os.ring.Custom()
	if first == nil || first.Duration() <= 0 {
		t.Fatal("the decoded sound was not handed to the player")
	}
	files := storedRingtones(t, h)
	if len(files) != 1 || !ringtonestore.ValidName(files[0]) {
		t.Fatalf("stored files %v", files)
	}
	if data, err := os.ReadFile(filepath.Join(ringtoneDir(h), files[0])); err != nil || !bytes.Equal(data, resources.RingtoneWAV) {
		t.Fatalf("the copy differs from the chosen file (%v)", err)
	}
	if file, name := c.appPrefs.Ringtone(); file != files[0] || name != "My tune.wav" {
		t.Fatalf("saved %q %q", file, name)
	}
	if err := os.Remove(src); err != nil { // the original goes away: the app does not depend on it
		t.Fatal(err)
	}

	// a ringing call plays without reading the folder: make it unreadable-by-absence first
	hidden := ringtoneDir(h) + ".hidden"
	if err := os.Rename(ringtoneDir(h), hidden); err != nil {
		t.Fatal(err)
	}
	acc := h.registered("ringer")
	h.incoming(21, acc)
	waitFor(t, "ring start", time.Second, h.os.ring.Active)
	if n := h.os.ring.Preloads(); n != 1 || len(h.os.ring.Customs()) != 1 {
		t.Fatalf("a ringing call touched the sound library (preloads %d, customs %d)", n, len(h.os.ring.Customs()))
	}
	if err := os.Rename(hidden, ringtoneDir(h)); err != nil {
		t.Fatal(err)
	}

	// a second choice, made while the call still rings, replaces the first without stopping the ring
	if r := importRingtone(t, c, userFile(t, "other.wav", resources.RingtoneWAV)); r != RingtoneOK {
		t.Fatalf("second import = %v", r)
	}
	if !h.os.ring.Active() {
		t.Fatal("changing the ringtone stopped the ringing call")
	}
	second := storedRingtones(t, h)
	if len(second) != 1 || second[0] == files[0] {
		t.Fatalf("after a second choice the folder holds %v (first was %v)", second, files)
	}
	if h.os.ring.Custom() == first || c.Snapshot().Ringtone.Name != "other.wav" {
		t.Fatal("the second choice was not applied")
	}

	// the choice survives a restart: read, decoded and set before a call can ring
	h2 := restarted(t, h)
	if got := h2.core.Snapshot().Ringtone; got != (RingtoneStatus{Custom: true, Name: "other.wav"}) {
		t.Fatalf("after a restart: %+v", got)
	}
	if h2.os.ring.Custom() == nil || h2.os.ring.Preloads() != 1 {
		t.Fatal("after a restart the custom sound was not preloaded")
	}
	h2.quit()

	resetRingtone(t, c)
	if got := c.Snapshot().Ringtone; got != (RingtoneStatus{}) {
		t.Fatalf("after a reset: %+v", got)
	}
	if h.os.ring.Custom() != nil || len(storedRingtones(t, h)) != 0 {
		t.Fatalf("a reset left the sound or a file: %v", storedRingtones(t, h))
	}
	if file, name := c.appPrefs.Ringtone(); file != "" || name != "" {
		t.Fatalf("a reset left the preference %q %q", file, name)
	}
	h.quit()
}

// A file that cannot be used changes nothing: the ringtone in force stays, nothing is stored, and each cause has its result.
func TestRingtoneImportFailuresKeepTheCurrentRingtone(t *testing.T) {
	h := newHarness(t)
	c := h.up()
	h.waitRunning()
	if r := importRingtone(t, c, userFile(t, "good.wav", resources.RingtoneWAV)); r != RingtoneOK {
		t.Fatalf("import = %v", r)
	}
	before, sound, files := c.Snapshot().Ringtone, h.os.ring.Custom(), storedRingtones(t, h)
	long := bytes.Repeat([]byte{0}, ringtonestore.MaxFileBytes+1)
	for _, tc := range []struct {
		name string
		path string
		want RingtoneResult
	}{
		{"missing", filepath.Join(t.TempDir(), "gone.wav"), RingtoneUnreadable},
		{"folder", t.TempDir(), RingtoneUnreadable},
		{"empty", userFile(t, "empty.wav", nil), RingtoneUnreadable},
		{"text", userFile(t, "notes.wav", []byte("this is not audio at all, only text")), RingtoneUnsupported},
		{"truncated", userFile(t, "cut.wav", resources.RingtoneWAV[:20]), RingtoneUnsupported},
		{"too large", userFile(t, "huge.wav", long), RingtoneTooLarge},
	} {
		if got := importRingtone(t, c, tc.path); got != tc.want {
			t.Errorf("%s: result %v, want %v", tc.name, got, tc.want)
		}
		if c.Snapshot().Ringtone != before || h.os.ring.Custom() != sound {
			t.Errorf("%s: a failed import changed the ringtone", tc.name)
		}
		if now := storedRingtones(t, h); len(now) != 1 || now[0] != files[0] {
			t.Errorf("%s: a failed import changed the folder: %v", tc.name, now)
		}
	}
	h.quit()
}

// A configured ringtone that cannot be loaded at start-up (deleted, damaged, or a preference that was tampered with) never
// stops the app or a call: the built-in ringtone plays, the screen is told which file failed, and leftovers of an
// interrupted copy are removed. Nothing outside the folder is read or deleted.
func TestRingtoneStartupFallsBackToBuiltIn(t *testing.T) {
	seed := newHarness(t)
	c := seed.up()
	seed.waitRunning()
	if r := importRingtone(t, c, userFile(t, "tune.wav", resources.RingtoneWAV)); r != RingtoneOK {
		t.Fatalf("import = %v", r)
	}
	stored := storedRingtones(t, seed)[0]
	seed.quit()

	for _, tc := range []struct {
		name string
		edit func(t *testing.T, h *harness, dir string)
		// kept: the stored file is still there afterwards (only the user's reset or a new choice deletes it)
		kept bool
	}{
		{"missing", func(t *testing.T, h *harness, dir string) { must(t, os.Remove(filepath.Join(dir, stored))) }, false},
		{"damaged", func(t *testing.T, h *harness, dir string) {
			must(t, os.WriteFile(filepath.Join(dir, stored), []byte("RIFF....WAVEgarbage"), 0o600))
		}, true},
		{"empty", func(t *testing.T, h *harness, dir string) {
			must(t, os.WriteFile(filepath.Join(dir, stored), nil, 0o600))
		}, true},
		{"tampered preference", func(t *testing.T, h *harness, dir string) {
			must(t, os.WriteFile(filepath.Join(h.tmp, "outside.wav"), resources.RingtoneWAV, 0o600))
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			must(t, os.CopyFS(h.tmp, os.DirFS(seed.tmp)))
			dir := filepath.Join(h.tmp, seed.core.Locations().DataDirectory[len(seed.tmp):], ringtoneDirName)
			tc.edit(t, h, dir)
			// leftovers of an interrupted copy, and a file that is not ours
			must(t, os.WriteFile(filepath.Join(dir, ".ringtone-123.tmp"), []byte("half"), 0o600))
			must(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o600))
			h.up()
			h.waitRunning()
			if tc.name == "tampered preference" {
				// the preference now names a path outside the folder: write it through the app's own store and start again
				must(t, h.core.appPrefs.SetRingtone("../../outside.wav", "evil"))
				h.quit()
				h = restarted(t, h)
			}
			got := h.core.Snapshot().Ringtone
			if got.Custom || !got.Fallback || got.Name == "" {
				t.Fatalf("status %+v, want the fallback with the file's name", got)
			}
			if h.os.ring.Custom() != nil || h.os.ring.Preloads() != 1 {
				t.Fatal("the built-in ringtone is not the one in use")
			}
			names := storedRingtones(t, h)
			var hasTmp, hasNotes, hasStored bool
			for _, n := range names {
				hasTmp = hasTmp || n == ".ringtone-123.tmp"
				hasNotes = hasNotes || n == "notes.txt"
				hasStored = hasStored || n == stored
			}
			if tc.name != "tampered preference" && (hasTmp || !hasNotes || hasStored != tc.kept) {
				t.Fatalf("folder after start-up: %v", names)
			}
			if tc.name == "tampered preference" {
				if _, err := os.Stat(filepath.Join(h.tmp, "outside.wav")); err != nil {
					t.Fatalf("a file outside the folder was touched: %v", err)
				}
			}
			// the call is received and rings all the same
			h.incoming(31, h.registered("ringer"))
			waitFor(t, "ring start", time.Second, h.os.ring.Active)
			// and the user can repair it: a reset clears the warning
			resetRingtone(t, h.core)
			if got := h.core.Snapshot().Ringtone; got != (RingtoneStatus{}) {
				t.Fatalf("after a reset: %+v", got)
			}
			h.quit()
		})
	}
}

// Without a ringtone player (null audio) there is nothing to configure: the intent answers, stores nothing and nothing breaks.
func TestRingtoneImportWithoutPlayer(t *testing.T) {
	h := newHarness(t)
	c := h.up("--null-audio")
	h.waitRunning()
	if r := importRingtone(t, c, userFile(t, "tune.wav", resources.RingtoneWAV)); r != RingtoneSaveFailed {
		t.Fatalf("import without a player = %v", r)
	}
	resetRingtone(t, c)
	if storedRingtones(t, h) != nil || c.Snapshot().Ringtone != (RingtoneStatus{}) {
		t.Fatal("something was stored without a ringtone player")
	}
	h.quit()
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
