// Package alias reaches the web view through a renamed import.
package alias

import u "github.com/egoist/mygo/ui"

func View(c *u.Context, v u.NativeWebView) { u.WebView(c, v).Grow(1) }
