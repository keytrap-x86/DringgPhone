package app

import (
	"dringgphone/desktop/internal/platform/instance"
	"dringgphone/desktop/internal/platform/links"
)

// showMain brings the main window forward (or opens it again); before the screens attached it is remembered.
func (c *Core) showMain() {
	c.uiMu.Lock()
	h := c.ui.ShowMain
	if h == nil {
		c.pendingShow = true
	}
	c.uiMu.Unlock()
	if h != nil {
		h()
	}
}

func (c *Core) showCalls() {
	if h := c.uiHooks().ShowCalls; h != nil {
		h()
		return
	}
	c.showMain()
}

// HandleForwarded handles the launch of a second instance or a macOS open-URL event: the window comes forward and the
// FIRST valid link pre-fills the dial field (Rust `open_call_links`). It NEVER dials: a link is untrusted input (any web
// page can open one), the user always presses Call. Invalid links (control characters, percent-encoded CRLF, letters in
// a telephone number, ...) change nothing. Safe from any goroutine.
func (c *Core) HandleForwarded(f instance.Forwarded) {
	if c.quitting.Load() {
		return
	}
	c.openCallLinks(f.Links)
}

// ApplyStartupLinks applies the links of this launch (OS integration only, as Rust). Call it once the screens attached.
func (c *Core) ApplyStartupLinks() {
	if c.opts.NoOSIntegration || len(c.opts.Links) == 0 {
		return
	}
	c.steps.add("startup links")
	c.openCallLinks(c.opts.Links)
}

func (c *Core) openCallLinks(raw []string) {
	c.showMain()
	for _, l := range raw {
		req, err := links.ParseCallLink(l)
		if err != nil {
			continue
		}
		c.log.printf("%s link received: the dial field is pre-filled (nothing is dialled)", req.Scheme)
		c.uiMu.Lock()
		h := c.ui.PrefillDial
		if h == nil {
			c.pendingPrefill = req.Destination
		}
		c.uiMu.Unlock()
		if h != nil {
			h(req.Destination)
		}
		return
	}
}
