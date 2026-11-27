// Package pagefield sets the Page options of a window that has Content.
package pagefield

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func Open() *mygo.Window {
	return mygo.NewWindow(mygo.WindowOptions{Content: ui.View(func(c *ui.Context) {}), Page: mygo.PageOptions{ZoomFactor: 1}})
}
