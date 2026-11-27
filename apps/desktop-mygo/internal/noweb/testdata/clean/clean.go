// Package clean is a native-only use of MyGo: no finding expected.
package clean

import (
	"net/url"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func view(c *ui.Context) { ui.Text(c, "hello") }

func Open() *mygo.Window {
	u := &url.URL{Scheme: "https", Host: "example.org"}
	_ = u.String()
	return mygo.NewWindow(mygo.WindowOptions{Title: "x", Width: 300, Height: 200, Content: ui.View(view)})
}

func Flyout() *mygo.Window {
	return mygo.NewFlyout(mygo.FlyoutOptions{Content: ui.View(view)})
}
