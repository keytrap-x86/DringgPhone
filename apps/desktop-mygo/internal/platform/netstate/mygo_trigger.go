package netstate

import "github.com/egoist/mygo"

// MyGoTrigger subscribes nudge to mygo.Network.OnChanged (callback on the MyGo main thread; nudge only does a
// non-blocking send). COMPILE-CHECKED ONLY.
func MyGoTrigger(nudge func()) (off func()) {
	return mygo.Network.OnChanged(func(mygo.NetworkStatus) { nudge() })
}
