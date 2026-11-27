package calls

import (
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/ui/shell"
)

type transferAnchor struct {
	call domain.CallID
	kind uint8
}

const (
	anchorCard uint8 = iota
	anchorCompact
	anchorRow
)

const (
	transferRestoreFrames = 8
	transferRestoreWindow = 500 * time.Millisecond
)

func (d *Dest) transferOpener(call domain.CallID, kind uint8) *ui.Handle {
	if d.transferOpeners == nil {
		d.transferOpeners = map[transferAnchor]*ui.Handle{}
	}
	k := transferAnchor{call, kind}
	if d.transferOpeners[k] == nil {
		d.transferOpeners[k] = new(ui.Handle)
	}
	return d.transferOpeners[k]
}

type transferFocus struct {
	call                     domain.CallID
	opener, panel, requested *ui.Handle
	frames                   int
	until                    time.Time
}

// cancelTransferFocus also disarms MyGo's persistent requests: a hidden opener
// must never take focus when it is rebuilt in a later window or layout.
func (d *Dest) cancelTransferFocus() {
	if r := d.transferRestore; r != nil && r.requested != nil {
		r.requested.CancelFocus()
	}
	d.transferRestore = nil
}

// restoreTransferFocus follows the bounded Dialog.Opener convention (eight
// frames / 500ms). It waits only for the closing panel to leave the focus tree,
// then asks once for its opener, or a current call control/Calls container if
// that opener disappeared. Any focus chosen outside the panel cancels the watch.
func (d *Dest) restoreTransferFocus(c *ui.Context, f shell.Frame) {
	r := d.transferRestore
	if r == nil {
		return
	}
	if r.until.IsZero() {
		r.until = c.Now().Add(transferRestoreWindow)
	}
	r.frames--
	if r.frames <= 0 || c.Now().After(r.until) {
		d.cancelTransferFocus()
		return
	}
	if r.requested != nil && r.requested.Focused(c) {
		d.cancelTransferFocus()
		return
	}
	if c.Root().FocusWithin() {
		if !r.panel.FocusWithin(c) {
			// MyGo's native overlay restoration remembers an identity, including
			// a Transfer button that became disabled when its request was accepted.
			// Correct that known unusable identity; keep every unrelated user focus.
			if d.unavailableTransferFocused(c, f, r.call) {
				d.focusFallback.Focus(c)
				r.requested = &d.focusFallback
				c.AnimationFrame()
				return
			}
			d.cancelTransferFocus()
			return
		}
		c.AnimationFrame()
		return
	}
	if r.requested == nil {
		var target *ui.Handle
		call, live := f.Snap.State.Calls[r.call]
		if live && !call.IsEnded() {
			canTransfer := present.CanStartTransfer(call.Transfer) && d.svc.Consultation().IsNone()
			rowOpener := d.transferOpeners[transferAnchor{r.call, anchorRow}]
			if r.opener != nil && r.opener.Bounds(c).W > 0 && (r.opener == rowOpener || canTransfer) {
				target = r.opener
			}
			for _, kind := range []uint8{anchorCard, anchorCompact, anchorRow} {
				h := d.transferOpeners[transferAnchor{r.call, kind}]
				if target == nil && h != nil && h.Bounds(c).W > 0 && (kind == anchorRow || canTransfer) {
					target = h
				}
			}
		}
		if target == nil {
			target = &d.focusFallback
		}
		target.Focus(c)
		r.requested = target
	}
	c.AnimationFrame()
}

func (d *Dest) unavailableTransferFocused(c *ui.Context, f shell.Frame, id domain.CallID) bool {
	call, exists := f.Snap.State.Calls[id]
	if exists && !call.IsEnded() && present.CanStartTransfer(call.Transfer) && d.svc.Consultation().IsNone() {
		return false
	}
	for _, kind := range []uint8{anchorCard, anchorCompact} {
		if h := d.transferOpeners[transferAnchor{id, kind}]; h != nil && h.Focused(c) {
			return true
		}
	}
	return false
}
