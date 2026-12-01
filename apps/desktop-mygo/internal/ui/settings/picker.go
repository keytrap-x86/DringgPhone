package settings

import (
	"errors"

	"github.com/egoist/mygo"

	"dringgphone/desktop/internal/ui/shell"
)

// Picker is the file chooser of the custom ringtone. Open returns at once; done runs on the UI goroutine, later, with the chosen
// path, "" when the user cancelled, or an error. A test injects a fake (see export_test.go): the native dialog needs the running
// application.
type Picker interface {
	// Open asks for one existing audio file. title is the translated name of the action, filterName the translated name of the
	// audio filter, extensions its extensions (lower case, no dot).
	Open(title, filterName string, extensions []string, done func(path string, err error))
}

// nativePicker is the system's own file dialog (mygo.Dialog). It blocks until the user answers (and on the main thread pumps the
// events of a nested loop), so it runs on a goroutine of its own, never on the UI goroutine and never on a lane of the core, and
// its answer comes back through Services.Post.
type nativePicker struct{ svc shell.Services }

func (p nativePicker) Open(title, filterName string, extensions []string, done func(string, error)) {
	exts := append([]string(nil), extensions...)
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: title, ButtonLabel: title,
			Filters: []mygo.FileFilter{{Name: filterName, Extensions: exts}, {Name: "*", Extensions: []string{"*"}}}})
		path := ""
		if len(paths) > 0 {
			path = paths[0]
		}
		if errors.Is(err, mygo.ErrCanceled) {
			err = nil
		}
		p.svc.Post(func() { done(path, err) })
	}()
}
