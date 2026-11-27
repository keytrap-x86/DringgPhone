package attention

import "github.com/egoist/mygo"

// MyGoWindow adapts *mygo.Window. COMPILE-CHECKED ONLY (it would move a real window).
type MyGoWindow struct{ W *mygo.Window }

var _ Window = MyGoWindow{}

// Restore, Show, SetAlwaysOnTop, FlashFrame, IsVisible, IsFocused, IsMinimized forward to the MyGo window.
func (m MyGoWindow) Restore()              { m.W.Restore() }
func (m MyGoWindow) Show()                 { m.W.Show() }
func (m MyGoWindow) IsVisible() bool       { return m.W.IsVisible() }
func (m MyGoWindow) SetAlwaysOnTop(v bool) { m.W.SetAlwaysOnTop(v) }
func (m MyGoWindow) FlashFrame(v bool)     { m.W.FlashFrame(v) }
func (m MyGoWindow) IsFocused() bool       { return m.W.IsFocused() }
func (m MyGoWindow) IsMinimized() bool     { return m.W.IsMinimized() }
