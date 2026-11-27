// Package assign sets the URL of options after the literal.
package assign

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func Open() *mygo.Window {
	var o mygo.WindowOptions
	o.URL = "/"
	o.Content = ui.View(func(c *ui.Context) {})
	return mygo.NewWindow(o)
}
