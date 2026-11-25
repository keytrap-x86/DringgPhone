// Package pageload drives the page of a window.
package pageload

import "github.com/egoist/mygo"

func Load(w *mygo.Window) { w.Page().LoadHTML("<p>x</p>", "") }
