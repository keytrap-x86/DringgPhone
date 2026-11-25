package kit

import (
	"fmt"

	"github.com/egoist/mygo"

	"dringgphone/desktop/internal/tokens"
)

// TitleBarWindowOptions applies the window chrome the integrated TitleBar
// needs to o and returns it; o keeps everything else, including its Content:
// the helper never creates a window (docs/ui-spec.md 2.1).
//
//   - macOS: TitleBarHiddenInset keeps the native traffic lights, moved to
//     tokens.TrafficLightX, TrafficLightY so they sit in the 32 DIP bar. The
//     position is a guess carried from the sibling product and is not verified
//     on a device; the bar reads the real room from ui.Context.TitleBar.
//   - Windows and Linux: TitleBarHidden with HideWindowButtons. The system
//     buttons go, the bar draws its own, and the window keeps its resize edges
//     (the top one included), its shadow and its rounded corners, which a
//     Frameless window lacks on Windows.
//
// An empty os is the host system.
func TitleBarWindowOptions(os OS, o mygo.WindowOptions) mygo.WindowOptions {
	switch os.orCurrent() {
	case Darwin:
		o.TitleBarStyle = mygo.TitleBarHiddenInset
		o.TrafficLightPosition = &mygo.Point{X: tokens.TrafficLightX, Y: tokens.TrafficLightY}
		o.HideWindowButtons = false
	default:
		o.TitleBarStyle = mygo.TitleBarHidden
		o.TrafficLightPosition = nil
		o.HideWindowButtons = true
	}
	return o
}

// NativeChrome adapts a *mygo.Window to Chrome. MyGo's window calls return no
// error, so a panic of the platform layer becomes the error that the bar
// reports through OnError. The window's methods must be called on the UI
// thread, as the bar does.
func NativeChrome(win *mygo.Window) Chrome { return nativeChrome{win} }

type nativeChrome struct{ win *mygo.Window }

// guard runs fn and turns a panic into an error.
func guard(fn func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	fn()
	return nil
}

func (n nativeChrome) Minimize() error         { return guard(n.win.Minimize) }
func (n nativeChrome) ToggleMaximize() error   { return guard(n.win.ToggleMaximize) }
func (n nativeChrome) ToggleFullScreen() error { return guard(n.win.ToggleFullScreen) }
func (n nativeChrome) Close() error            { return guard(n.win.Close) }
func (n nativeChrome) IsMaximized() bool       { return n.win.IsMaximized() }
func (n nativeChrome) IsFullScreen() bool      { return n.win.IsFullScreen() }
