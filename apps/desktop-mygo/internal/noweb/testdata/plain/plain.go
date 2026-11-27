// Package plain uses the web view function of ui under its own name, on the host platform.
package plain

import "github.com/egoist/mygo/ui"

func View(c *ui.Context, v ui.NativeWebView) { ui.WebView(c, v).Grow(1) }
