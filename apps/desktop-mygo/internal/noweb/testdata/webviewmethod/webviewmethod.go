// Package webviewmethod creates a web view on a window.
package webviewmethod

import "github.com/egoist/mygo"

func Make(w *mygo.Window) {
	_, _ = w.NewWebView(mygo.WebViewOptions{})
}
