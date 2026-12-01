package app

import (
	"errors"
	"path/filepath"

	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/platform/ringtone"
	"dringgphone/desktop/internal/platform/ringtonestore"
)

// RingtoneStatus is which incoming-call ringtone is in use, as the screens read it (Snapshot.Ringtone).
type RingtoneStatus struct {
	// Custom: a file the user chose is the ringtone that plays. False: the built-in ringtone plays.
	Custom bool
	// Name is the display name of the user's file (the sanitized base name of the file they chose, never a path). "" when
	// no custom ringtone is configured. It is kept while Fallback is true, so the screen can name the file that failed.
	Name string
	// Fallback: a custom ringtone is configured but its stored copy is missing or cannot be decoded; the built-in
	// ringtone plays instead (Custom is then false).
	Fallback bool
}

// RingtoneResult is the outcome of ImportRingtone.
type RingtoneResult int

const (
	// RingtoneOK: the file was copied into the app's storage and is the ringtone now.
	RingtoneOK RingtoneResult = iota
	// RingtoneUnreadable: the chosen file cannot be read (missing, no permission, not a regular file, empty).
	RingtoneUnreadable
	// RingtoneTooLarge: the file is larger, or its sound longer, than the app accepts.
	RingtoneTooLarge
	// RingtoneUnsupported: the file is not audio of a supported format, or is damaged.
	RingtoneUnsupported
	// RingtoneSaveFailed: the copy into the app's storage failed (or the app is shutting down). The previous ringtone stays.
	RingtoneSaveFailed
)

// RingtoneExtensions are the file extensions (lower case, no dot) of the audio formats a custom ringtone may have. The
// decoder recognises a file by its content, not its name; the list feeds the file dialog's filter and the help text.
var RingtoneExtensions = []string{"wav", "mp3"}

// ImportRingtone copies the audio file at path into the app's own storage and makes it the incoming-call ringtone. It
// returns at once; the file is read, checked and decoded on the slow lane, and done (may be nil) runs on the UI goroutine.
// On any result other than RingtoneOK nothing changed: the ringtone in use before stays.
func (c *Core) ImportRingtone(path string, done func(RingtoneResult)) {
	Run(c, func(e *Env) (RingtoneResult, error) { return c.importRingtone(path), nil },
		func(r RingtoneResult, err error) {
			if err != nil {
				r = RingtoneSaveFailed
			}
			if done != nil {
				done(r)
			}
		})
}

// ResetRingtone goes back to the built-in ringtone and deletes the stored copy of the custom one. It returns at once; done
// (may be nil) runs on the UI goroutine.
func (c *Core) ResetRingtone(done func()) {
	Run(c, func(e *Env) (struct{}, error) { c.resetRingtone(); return struct{}{}, nil },
		func(struct{}, error) {
			if done != nil {
				done()
			}
		})
}

// ringtoneStatus is Snapshot.Ringtone.
func (c *Core) ringtoneStatus() RingtoneStatus {
	if s := c.ringtone.Load(); s != nil {
		return *s
	}
	return RingtoneStatus{}
}

// setRingtoneStatus publishes a new Snapshot.Ringtone.
func (c *Core) setRingtoneStatus(s RingtoneStatus) {
	c.ringtone.Store(&s)
	c.signalUI()
}

// ---- implementation (slow lane only) ----
//
// Everything below runs on the SLOW lane (osState.start is a job of it, and so are the two intents), so the ringtone
// folder, the two preferences and the library are never touched by two goroutines at once. The incoming-call path is not
// here at all: a call that rings only makes the ringtone controller call Backend.Start, which plays a sound that is
// already decoded in memory (ringtone.Library). No file is read and nothing is decoded when a call arrives.

// ringtoneDirName is the folder of the stored custom ringtone, inside the identity's data folder.
const ringtoneDirName = "ringtones"

// ringtoneStore is the app's ringtone folder; without a data folder it is a store whose every call fails, so that the
// built-in ringtone stays (hasRingtoneDir tells the two apart where a failure would only be noise in the log).
func (c *Core) ringtoneStore() *ringtonestore.Store {
	if !c.hasRingtoneDir() {
		return ringtonestore.New("")
	}
	return ringtonestore.New(filepath.Join(c.loc.DataDirectory, ringtoneDirName))
}

func (c *Core) hasRingtoneDir() bool { return c.loc.HasData && c.loc.DataDirectory != "" }

// loadRingtone prepares the ringtone at start-up: the built-in sound is decoded now, and the stored custom one, if any, is
// read, decoded and handed to the library. A custom ringtone that is missing, damaged or named by a tampered preference
// is reported (Snapshot.Ringtone.Fallback) and the built-in ringtone plays; the preference is kept so that the Settings
// pane can say which file failed. Files the preference does not name (an interrupted import, an older ringtone) are removed.
func (c *Core) loadRingtone(lib ringtone.Library) {
	if err := lib.Preload(); err != nil {
		c.log.printf("ringtone: built-in sound not decoded: %v", err)
	}
	file, name := c.appPrefs.Ringtone()
	st := c.ringtoneStore()
	keep := ""
	if file != "" {
		status := RingtoneStatus{Name: name, Fallback: true}
		data, err := st.Load(file)
		if err == nil {
			var d *ringtone.Decoded
			if d, err = ringtone.DecodeCustom(data); err == nil {
				lib.SetCustom(d)
				status = RingtoneStatus{Custom: true, Name: name}
			}
		}
		if err != nil {
			c.log.printf("ringtone: the custom ringtone is not usable, the built-in one plays: %v", err)
		}
		if ringtonestore.ValidName(file) {
			keep = file // also when it failed to decode: only the user's reset or a new choice deletes it
		}
		c.setRingtoneStatus(status)
	}
	if !c.hasRingtoneDir() {
		return
	}
	if err := st.Sweep(keep); err != nil {
		c.log.printf("ringtone: clean-up: %v", err)
	}
}

func (c *Core) importRingtone(path string) RingtoneResult {
	lib := c.os.ringtoneLibrary()
	if lib == nil {
		return RingtoneSaveFailed
	}
	st := c.ringtoneStore()
	var decoded *ringtone.Decoded
	file, _, err := st.Import(path, func(data []byte) error {
		d, err := ringtone.DecodeCustom(data)
		decoded = d
		return err
	})
	switch {
	case err == nil:
	case errors.Is(err, ringtonestore.ErrTooLarge), errors.Is(err, ringtone.ErrTooLarge):
		return RingtoneTooLarge
	case errors.Is(err, ringtonestore.ErrUnreadable):
		return RingtoneUnreadable
	case errors.Is(err, ringtone.ErrUnsupported):
		return RingtoneUnsupported
	default:
		c.log.printf("ringtone: not stored: %v", err)
		return RingtoneSaveFailed
	}
	name := present.Sanitize(filepath.Base(path), present.RingtoneNameMax)
	oldFile, oldName := c.appPrefs.Ringtone()
	if err := c.appPrefs.SetRingtone(file, name); err != nil {
		// the choice would not survive a restart: undo the copy and keep what was in force (the name may have been
		// written before the failure: put the old one back, as far as the store lets us)
		c.log.printf("ringtone: preference not saved: %v", err)
		_ = c.appPrefs.SetRingtone(oldFile, oldName)
		_ = st.Remove(file)
		return RingtoneSaveFailed
	}
	lib.SetCustom(decoded) // the next ring plays it; the previous sound is released
	c.setRingtoneStatus(RingtoneStatus{Custom: true, Name: name})
	if err := st.Sweep(file); err != nil { // the previous copy
		c.log.printf("ringtone: clean-up: %v", err)
	}
	return RingtoneOK
}

func (c *Core) resetRingtone() {
	if err := c.appPrefs.SetRingtone("", ""); err != nil {
		c.log.printf("ringtone: preference not saved: %v", err)
		return // the stored file stays: the preference still names it
	}
	if lib := c.os.ringtoneLibrary(); lib != nil {
		lib.SetCustom(nil)
	}
	c.setRingtoneStatus(RingtoneStatus{})
	if !c.hasRingtoneDir() {
		return
	}
	if err := c.ringtoneStore().Sweep(""); err != nil {
		c.log.printf("ringtone: clean-up: %v", err)
	}
}
