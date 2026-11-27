// Package dot reaches the web view through a dot import.
package dot

import . "github.com/egoist/mygo/ui"

func View(c *Context, v NativeWebView) { WebView(c, v) }
