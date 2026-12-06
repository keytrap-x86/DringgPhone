// Package tray shows the tray icon and menu (ported from Rust `tray/{mod,icons,tray_icon_backend,ksni_backend}.rs`)
// over MyGo `NewTray`. The model is the core's: present.ComputeTrayState (icon, tooltip) and present.MenuItems (menu
// entries); this package maps it to a View, diffs views, and delivers clicks as Command VALUES to a sink (it never
// calls the engine).
//
// Goroutines: Update never blocks (latest view wins; one worker goroutine applies it, creating the tray on first use,
// which waits for the MyGo app to be ready). MyGo menu clicks arrive on the MyGo main thread and are handed to the
// sink on a fresh goroutine.
//
// Clicks per OS, read from the MyGo v0.10.0 source (internal/{windows,darwin,linux} tray code and the Tray docs in
// modules.go), see ClickBehaviorFor:
//
//	windows  trayMessage: left-up calls Clicked() whether or not a menu is set, so OnClick -> Show reproduces the old
//	         app (left click = window); right-up calls RightClicked() and pops the menu up.
//	darwin   the status item's button action (mygoTrayClicked:) is the only source of both Clicked (left) and
//	         RightClicked (right or Control click). While a menu is set AppKit tracks the click as a menu and does not
//	         send the action (AppKit behaviour; MyGo only wires setAction/setMenu, the unit test covers just the
//	         right-click classification), so NEITHER OnClick NOR OnRightClick fires: the menu opens on any click, and
//	         "Show" is the first actionable item of the core's idle menu.
//	linux    AppIndicator / StatusNotifierItem: the menu opens on a single click. MyGo's Tray.OnClick doc: it fires on
//	         the panel's Activate, which GNOME's AppIndicator extension sends for a double click (and then opens the
//	         menu for a single click only after the double-click time, because a listener is registered); other panel
//	         hosts send Activate when they decide to: NOT verified here (the Rust app showed the window on Activate).
//
// macOS option NOT implemented (needs a human test on a Mac): keep the menu unset (SetMenu(nil)) so that a left
// click reaches OnClick (-> Show) and call Tray.PopUpMenu from OnRightClick to open the menu on right/Control click,
// which would reproduce the Windows behaviour. MyGo documents SetMenu(nil) ("removes it so clicks reach OnClick") and
// PopUpMenu, but their combination on a status item (highlight, the menu swap in PopUpMenu) is unverified here.
//
// Other MyGo v0.10.0 differences from Rust: no StatusNotifierItem "NeedsAttention" status for an incoming call. On
// Linux without a StatusNotifierWatcher (GNOME without the AppIndicator extension) MyGo falls back silently, so the
// default HostAvailable asks the session bus for the watcher (see DefaultHostAvailable) and the app can keep its
// window instead of hiding to a tray that does not exist.
//
// Shutdown (M3): Close/Flush wait for the worker, whose MyGo calls are marshalled to the MyGo main thread (and
// NewTray waits for app readiness). Every wait is bounded by CloseTimeout and returns an error/false afterwards; do
// not call them from the MyGo main thread (if you must, they return after the bound and the worker is abandoned; an
// icon created after the abandonment is destroyed by the abandoned worker).
package tray

import (
	"errors"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// Menu ids (Rust ID_SHOW, ID_SETTINGS, ID_QUIT; calls are "call:<n>:end").
const (
	IDShow     = "show"
	IDSettings = "settings"
	IDQuit     = "quit"
)

// CommandKind is what a click asks the app to do.
type CommandKind int

// CommandKind values.
const (
	CommandShowWindow CommandKind = iota
	CommandSettings
	CommandQuit
	// CommandEndCall hangs up an active call or declines a ringing one.
	CommandEndCall
)

// Command is a tray click as a value. Call is only meaningful for CommandEndCall. Comparable.
type Command struct {
	Kind CommandKind
	Call domain.CallID
}

// Entry is one menu entry. ID "" = informational (disabled).
type Entry struct {
	ID        string
	Label     string
	Separator bool
}

// View is everything the tray shows. Comparable fields only through Equal.
type View struct {
	State   present.TrayState
	Tooltip string
	Entries []Entry
}

// Equal compares two views.
func (v View) Equal(o View) bool {
	if v.State != o.State || v.Tooltip != o.Tooltip || len(v.Entries) != len(o.Entries) {
		return false
	}
	for i := range v.Entries {
		if v.Entries[i] != o.Entries[i] {
			return false
		}
	}
	return true
}

func (v View) entriesEqual(o View) bool {
	v.State, o.State, v.Tooltip, o.Tooltip = 0, 0, "", ""
	return v.Equal(o)
}

const dash = " — " // Rust: "{title} — {status}"

// EndCallID is the menu id of a call's action.
func EndCallID(call domain.CallID) string { return "call:" + strconv.Itoa(int(call)) + ":end" }

// ViewOf is the tray view of a state (Rust `tray_view`): texts from present (already sanitised and localised).
func ViewOf(loc i18n.Localizer, s *state.AppState) View {
	var entries []Entry
	info := func(label string) { entries = append(entries, Entry{Label: label}) }
	for _, item := range present.MenuItems(loc, s) {
		switch item.Kind {
		case present.MenuHeader, present.MenuInfo:
			info(item.Text)
		case present.MenuAccount:
			info(item.Title + dash + item.Status)
		case present.MenuCall:
			info(item.Title + dash + item.Status)
			entries = append(entries, Entry{ID: EndCallID(item.Call),
				Label: loc.Tr(i18n.TrayCallAction, i18n.A("action", item.ActionTitle), i18n.A("title", item.Title))})
		case present.MenuSeparator:
			entries = append(entries, Entry{Separator: true})
		case present.MenuShowWindow:
			entries = append(entries, Entry{ID: IDShow, Label: loc.T(i18n.TrayShowWindow)})
		case present.MenuSettings:
			entries = append(entries, Entry{ID: IDSettings, Label: loc.T(i18n.TraySettings)})
		case present.MenuQuit:
			entries = append(entries, Entry{ID: IDQuit, Label: loc.T(i18n.TrayQuit)})
		}
	}
	st := present.ComputeTrayState(s)
	return View{State: st, Tooltip: st.AccessibilityDescription(loc), Entries: entries}
}

// CommandFor maps a menu id to its command; anything unknown is ignored (ok=false).
func CommandFor(id string) (Command, bool) {
	switch id {
	case IDShow:
		return Command{Kind: CommandShowWindow}, true
	case IDSettings:
		return Command{Kind: CommandSettings}, true
	case IDQuit:
		return Command{Kind: CommandQuit}, true
	}
	rest, ok := strings.CutPrefix(id, "call:")
	if !ok {
		return Command{}, false
	}
	num, ok := strings.CutSuffix(rest, ":end")
	if !ok {
		return Command{}, false
	}
	n, err := strconv.ParseInt(num, 10, 32)
	if err != nil {
		return Command{}, false
	}
	return Command{Kind: CommandEndCall, Call: domain.CallID(n)}, true
}

// Handle is a live tray icon (real: MyGo; tests: FakeSurface).
type Handle interface {
	SetIcon(png []byte, template bool)
	SetToolTip(string)
	SetMenu([]Entry)
	Destroy()
}

// Surface creates the tray. Create may block until the MyGo app is ready.
type Surface interface {
	// Create adds the icon; onSelect receives menu ids (any goroutine, must not block).
	Create(icon []byte, template bool, tooltip string, entries []Entry, onSelect func(id string)) (Handle, error)
}

// CloseTimeout bounds every wait for the worker (Close, Flush). See the package doc.
const CloseTimeout = 2 * time.Second

// closeTimeout is the value in force (a variable only so that tests can shorten it).
var closeTimeout = CloseTimeout

// ErrCloseTimeout is returned by Close when the worker did not end within CloseTimeout and was abandoned.
var ErrCloseTimeout = errors.New("tray: worker did not stop in time; abandoned")

// Icon sizes in pixels per OS (named table, see IconSizeFor).
const (
	// IconSizeDarwin: MyGo's macOS backend scales the image to 18 points high (internal/darwin/menu.go SetImage), so
	// a 36 px image is shown 1:1 on a Retina display (18 pt @2x) and downsampled on a 1x display.
	IconSizeDarwin = 36
	// IconSizeWindows: MyGo builds the icon at the PNG's own width (iconFromPNG size 0) and Windows scales it to the
	// small-icon metric (16 px at 100% up to 32 px at 200%), so 32 px is crisp up to 200%.
	IconSizeWindows = 32
	// IconSizeLinux: the PNG goes to the SNI host by file path and the panel scales it (the Rust app offered 22,
	// 32 and 48 px pixmaps); the largest of them is chosen. Needs a human look on a HiDPI panel.
	IconSizeLinux = 48
)

// IconSizeFor is the pixel size of the tray glyph MyGo will display for the OS name (default 32).
func IconSizeFor(os string) int {
	switch os {
	case "darwin":
		return IconSizeDarwin
	case "windows":
		return IconSizeWindows
	case "linux":
		return IconSizeLinux
	}
	return 32
}

// ClickResult is what a click does.
type ClickResult int

// ClickResult values.
const (
	// ClickOpensMenu: the OS or MyGo opens the tray menu.
	ClickOpensMenu ClickResult = iota
	// ClickShowsWindow: MyGo calls OnClick and this package shows the window.
	ClickShowsWindow
	// ClickOnActivateOnly: the click opens the menu; OnClick (-> Show) fires only on the panel's Activate.
	ClickOnActivateOnly
)

// ClickBehavior is the per-OS click model (see the package doc for the sources). On macOS, with a menu set, neither
// OnClick nor OnRightClick fires.
type ClickBehavior struct {
	Left, Right ClickResult
	// RegisterOnClick: MyGo's OnClick is listened to (and maps to Show). False where it can never fire with a menu
	// set (macOS): nothing listens.
	RegisterOnClick bool
}

// ClickBehaviorFor is the click model of an OS name ("windows", "darwin", "linux"; anything else behaves as
// Linux, the menu-on-click model).
func ClickBehaviorFor(os string) ClickBehavior {
	switch os {
	case "windows":
		return ClickBehavior{Left: ClickShowsWindow, Right: ClickOpensMenu, RegisterOnClick: true}
	case "darwin":
		return ClickBehavior{Left: ClickOpensMenu, Right: ClickOpensMenu, RegisterOnClick: false}
	}
	return ClickBehavior{Left: ClickOnActivateOnly, Right: ClickOpensMenu, RegisterOnClick: true}
}

// LabelFor makes a menu label safe for the OS: on Windows MyGo treats '&' as the mnemonic marker ("&Open" shows
// "Open", "&&" shows "&"), so a caller called "AT&T" would be mangled; every '&' is doubled there. Other OSes show
// labels verbatim (GTK items are made with plain labels, AppKit has no mnemonics).
func LabelFor(os, label string) string {
	if os == "windows" {
		return strings.ReplaceAll(label, "&", "&&")
	}
	return label
}

// Options configures a Controller.
type Options struct {
	Surface Surface
	// Sink receives commands, each on its own goroutine.
	Sink func(Command)
	// OS is the GOOS name that selects icon size and templating (empty: runtime.GOOS).
	OS string
	// Template: monochrome template icons (macOS; Windows/Linux follow the bar when the OS tints them).
	Template bool
	// IconSize in pixels (default IconSizeFor(OS)).
	IconSize int
	// HostAvailable (optional) reports whether something hosts a tray; default DefaultHostAvailable(OS) (Linux: the
	// StatusNotifierWatcher check). Called on the worker goroutine, may block for a short time.
	HostAvailable func() bool
	// OnAvailability (optional) is told once after the first attempt whether the tray exists (false: the app should
	// quit when its window closes, as the Rust app did). Called on the worker goroutine.
	OnAvailability func(available bool, err error)
}

// Controller owns the tray.
type Controller struct {
	opts Options

	mu      sync.Mutex
	pending *View
	syncs   []chan struct{}
	closed  bool
	wake    chan struct{}
	done    chan struct{}

	// worker-owned
	handle Handle
	last   *View
	failed bool
	tried  bool
}

// New starts the worker goroutine; nothing is shown until the first Update.
func New(o Options) *Controller {
	if o.OS == "" {
		o.OS = runtime.GOOS
	}
	if o.IconSize <= 0 {
		o.IconSize = IconSizeFor(o.OS)
	}
	if o.HostAvailable == nil {
		o.HostAvailable = DefaultHostAvailable(o.OS)
	}
	c := &Controller{opts: o, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go c.run()
	return c
}

// Update records the view to show (the entries are copied); never blocks. Views equal to the shown one cause no MyGo
// call.
func (c *Controller) Update(v View) {
	v.Entries = slices.Clone(v.Entries)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.pending = &v
	c.mu.Unlock()
	c.poke()
}

func (c *Controller) poke() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Close removes the icon. It waits for the worker at most CloseTimeout and then returns ErrCloseTimeout, abandoning
// the worker (typically stuck in NewTray waiting for app readiness, or in a MyGo call marshalled to a main thread
// that is itself waiting here). An icon the abandoned worker creates later is destroyed by it. A second Close returns
// nil at once. Not for the MyGo main thread.
func (c *Controller) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	c.poke()
	t := time.NewTimer(closeTimeout)
	defer t.Stop()
	select {
	case <-c.done:
		return nil
	case <-t.C:
		return ErrCloseTimeout
	}
}

// Flush waits until every Update made before it was applied (tests), at most CloseTimeout; false when that did not
// happen (timeout or closed).
func (c *Controller) Flush() bool {
	ch := make(chan struct{})
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	c.syncs = append(c.syncs, ch)
	c.mu.Unlock()
	c.poke()
	t := time.NewTimer(closeTimeout)
	defer t.Stop()
	select {
	case <-ch:
		return true
	case <-c.done:
		return false
	case <-t.C:
		return false
	}
}

func (c *Controller) run() {
	defer close(c.done)
	for {
		<-c.wake
		c.mu.Lock()
		v, closed, syncs := c.pending, c.closed, c.syncs
		c.pending, c.syncs = nil, nil
		c.mu.Unlock()
		if closed {
			if c.handle != nil {
				c.handle.Destroy()
			}
			return
		}
		if v != nil {
			c.apply(*v)
		}
		for _, s := range syncs {
			close(s)
		}
	}
}

func (c *Controller) apply(v View) {
	if c.failed {
		return
	}
	if c.handle == nil {
		if c.tried {
			return
		}
		c.tried = true
		if c.opts.HostAvailable != nil && !c.opts.HostAvailable() {
			c.failed = true
			c.report(false, nil)
			return
		}
		h, err := c.opts.Surface.Create(Icon(v.State, c.opts.IconSize, c.opts.Template), c.opts.Template, v.Tooltip, v.Entries, c.select_)
		if err != nil {
			c.failed = true
			c.report(false, err)
			return
		}
		c.mu.Lock()
		closed := c.closed
		c.mu.Unlock()
		if closed {
			h.Destroy()
			return
		}
		c.handle, c.last = h, &v
		c.report(true, nil)
		return
	}
	prev := *c.last
	if v.Equal(prev) {
		return
	}
	if v.State != prev.State {
		c.handle.SetIcon(Icon(v.State, c.opts.IconSize, c.opts.Template), c.opts.Template)
	}
	if v.State != prev.State || v.Tooltip != prev.Tooltip {
		c.handle.SetToolTip(v.Tooltip)
	}
	if !v.entriesEqual(prev) {
		c.handle.SetMenu(v.Entries)
	}
	c.last = &v
}

func (c *Controller) report(ok bool, err error) {
	if c.opts.OnAvailability != nil {
		c.opts.OnAvailability(ok, err)
	}
}

func (c *Controller) select_(id string) {
	if cmd, ok := CommandFor(id); ok && c.opts.Sink != nil {
		go c.opts.Sink(cmd)
	}
}
