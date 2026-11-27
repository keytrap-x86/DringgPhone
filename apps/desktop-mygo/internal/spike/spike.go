// Package spike is the UI update proof of ADR 0016: a MyGo view whose state is changed by
// core events, through dgcore's delivery goroutine and the Window.Update pattern.
// State is read and written on the UI thread only.
package spike

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/async"
	"dringgphone/desktop/internal/dgcore"
)

// Model is the view state. Only the UI thread touches it.
type Model struct {
	Events   int
	LastReg  dgcore.RegState
	LastText string
	sink     *async.Sink[dgcore.Event]
}

// Attach returns the OnEvent handler for dgcore.Config: it runs on the engine's delivery
// goroutine and forwards through u (a *mygo.Window in the app). Call Detach when the window
// closes.
func (m *Model) Attach(u async.Updater) func(dgcore.Event) {
	m.sink = async.NewSink(u, m.apply)
	return m.sink.Send
}

// Detach cuts the model off from the engine's events.
func (m *Model) Detach() {
	if m.sink != nil {
		m.sink.Close()
	}
}

func (m *Model) apply(ev dgcore.Event) {
	m.Events++
	if ev.Type == dgcore.EventRegState {
		m.LastReg = ev.RegState
		m.LastText = fmt.Sprintf("registration %s", RegName(ev.RegState))
		if ev.Reason != "" {
			m.LastText += " (" + ev.Reason + ")"
		}
	}
}

// RegName names a registration state.
func RegName(s dgcore.RegState) string {
	switch s {
	case dgcore.RegNone:
		return "none"
	case dgcore.RegInProgress:
		return "in progress"
	case dgcore.RegRegistered:
		return "registered"
	case dgcore.RegFailed:
		return "failed"
	}
	return fmt.Sprintf("unknown(%d)", int32(s))
}

// View builds the UI from the model.
func (m *Model) View(c *ui.Context) {
	ui.Column(c).Children(func() {
		ui.Text(c, "Core events: "+fmt.Sprint(m.Events))
		if m.LastText == "" {
			ui.Text(c, "No registration yet")
		} else {
			ui.Text(c, m.LastText)
		}
	})
}
