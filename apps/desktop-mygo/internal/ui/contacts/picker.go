package contacts

import (
	"errors"

	"github.com/egoist/mygo"

	"dringgphone/desktop/internal/ui/shell"
)

// Picker is the file chooser of the import and the export. Both calls return at once; done runs on the UI goroutine, later,
// with the chosen path, "" when the user cancelled, or an error. A test injects a fake: the native dialogs need the running
// application.
type Picker interface {
	// Open asks for one existing file (the CSV to import). title is the translated name of the action.
	Open(title, filterName string, done func(path string, err error))
	// Save asks where to write a file, proposing defaultName.
	Save(title, defaultName, filterName string, done func(path string, err error))
}

// nativePicker is the system's own file dialogs (mygo.Dialog). They block until the user answers (and on the main thread pump
// the events of a nested loop), so each runs on a goroutine of its own, never on the UI goroutine and never on a lane of the
// core, and its answer comes back through Services.Post.
type nativePicker struct{ svc shell.Services }

func (p nativePicker) Open(title, filterName string, done func(string, error)) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: title, ButtonLabel: title,
			Filters: []mygo.FileFilter{{Name: filterName, Extensions: []string{"csv"}}, {Name: "*", Extensions: []string{"*"}}}})
		path := ""
		if len(paths) > 0 {
			path = paths[0]
		}
		p.svc.Post(func() { done(path, cancelled(err)) })
	}()
}

func (p nativePicker) Save(title, defaultName, filterName string, done func(string, error)) {
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: title, DefaultPath: defaultName,
			Filters: []mygo.FileFilter{{Name: filterName, Extensions: []string{"csv"}}}})
		p.svc.Post(func() { done(path, cancelled(err)) })
	}()
}

// cancelled: a dialog the user closed is not an error.
func cancelled(err error) error {
	if errors.Is(err, mygo.ErrCanceled) {
		return nil
	}
	return err
}
