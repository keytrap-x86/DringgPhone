// Package tray shows the tray icon and menu (ported from Rust `tray/{mod,icons,tray_icon_backend,ksni_backend}.rs`)
// over MyGo `NewTray`. The model is the core's: present.ComputeTrayState (icon, tooltip) and present.MenuItems (menu
// entries); this package maps it to a View, diffs views, and delivers clicks as Command VALUES to a sink (it never
// calls the engine).
//
// Goroutines: Update never blocks (latest view wins; one worker goroutine applies it, creating the tray on first use,
// which waits for the MyGo app to be ready). MyGo menu clicks arrive on the MyGo main thread and are handed to the
// sink on a fresh goroutine.
//
// MyGo v0.10.0 differences from Rust (see the report): a tray with a menu opens the menu on left click on every OS
// (Rust Windows/macOS: left click showed the window, right click the menu; MyGo's OnClick fires only without a menu);
// no StatusNotifierItem "NeedsAttention" status for an incoming call; no way to learn that Linux has no tray host
// (GNOME without the AppIndicator extension: MyGo falls back silently), so HostAvailable is an injectable hook.
package tray

import (
	"strconv"
	"strings"
	"sync"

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

// Options configures a Controller.
type Options struct {
	Surface Surface
	// Sink receives commands, each on its own goroutine.
	Sink func(Command)
	// Template: monochrome template icons (macOS; Windows/Linux follow the bar when the OS tints them).
	Template bool
	// IconSize in pixels (default 32: 16 points at Retina).
	IconSize int
	// HostAvailable (optional) reports whether something hosts a tray (a native D-Bus check on Linux).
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
	if o.IconSize <= 0 {
		o.IconSize = 32
	}
	c := &Controller{opts: o, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go c.run()
	return c
}

// Update records the view to show; never blocks. Views equal to the shown one cause no MyGo call.
func (c *Controller) Update(v View) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.pending = &v
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Close removes the icon.
func (c *Controller) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	<-c.done
}

// Flush blocks until every Update made before it was applied (tests).
func (c *Controller) Flush() {
	ch := make(chan struct{})
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.syncs = append(c.syncs, ch)
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	select {
	case <-ch:
	case <-c.done:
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
