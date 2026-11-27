package power

import "github.com/egoist/mygo"

// MyGoHooks is Hooks over mygo.Power. COMPILE-CHECKED ONLY.
type MyGoHooks struct{}

var _ Hooks = MyGoHooks{}

// OnResume is mygo.Power.OnResume (callback on the MyGo main thread).
func (MyGoHooks) OnResume(fn func()) (off func()) { return mygo.Power.OnResume(fn) }
