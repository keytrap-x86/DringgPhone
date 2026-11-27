// Package nocontent opens a window without Content: MyGo then loads a page.
package nocontent

import "github.com/egoist/mygo"

func Open() *mygo.Window { return mygo.NewWindow(mygo.WindowOptions{Title: "x"}) }

func Nil() *mygo.Window { return mygo.NewWindow(mygo.WindowOptions{Title: "x", Content: nil}) }
