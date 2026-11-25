// Package urlfield opens a window on a URL through a renamed import.
package urlfield

import m "github.com/egoist/mygo"

func Open() *m.Window { return m.NewWindow(m.WindowOptions{Title: "x", URL: "/"}) }
