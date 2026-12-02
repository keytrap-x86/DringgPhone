package app

import (
	"fmt"
	"strings"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// logTransitions writes what changed between two states to the journal: the engine, the network, the registration of each saved
// account and the life of each call. It runs on the publisher goroutine, in the order of the changes.
//
// What a line may say: an account is named by its position in the list ("account 1"), a call by its number in this run; the
// SIP status and the reason a server gave (sanitised, bounded). Never an address, a name, a number or a password.
func (c *Core) logTransitions(old, cur *state.AppState) {
	if old == nil || cur == nil {
		return
	}
	if old.Engine.Kind != cur.Engine.Kind {
		switch cur.Engine.Kind {
		case state.EngineStarting:
			c.log.printf("engine: starting")
		case state.EngineRunning:
			c.log.printf("engine: running")
		case state.EngineStopped:
			c.log.printf("engine: stopped")
		case state.EngineFailed:
			c.log.printf("engine: failed%s", logDetail(cur.Engine.Err.Title, cur.Engine.Err.Detail))
		}
	}
	if old.Network != cur.Network {
		if cur.Network == platform.NetworkOffline {
			c.log.printf("network: offline")
		} else {
			c.log.printf("network: online")
		}
	}
	if len(old.Profiles) != len(cur.Profiles) {
		c.log.printf("accounts: %d saved", len(cur.Profiles))
	}
	before := map[domain.UUID]string{}
	for _, p := range old.Profiles {
		before[p.ID()] = registrationLine(old, p)
	}
	for i, p := range cur.Profiles {
		if line := registrationLine(cur, p); line != before[p.ID()] {
			c.log.printf("account %d: %s", i+1, line)
		}
	}
	for _, call := range cur.CallList() {
		was, known := old.Calls[call.ID]
		if known && was.State == call.State {
			continue
		}
		c.log.printf("call %d: %s", call.Sequence, callLine(call, known))
	}
}

// registrationLine says where the registration of a saved account stands.
func registrationLine(s *state.AppState, p state.AccountProfile) string {
	switch {
	case !p.Settings.Enabled:
		return "disabled"
	case p.PasswordRequired:
		return "the saved password is missing"
	case p.EngineError.IsSome():
		return "not accepted by the engine"
	}
	a, ok := s.RegistrationOf(p).Get()
	if !ok {
		return "not started"
	}
	switch a.Registration {
	case domain.RegistrationRegistered:
		return "registered"
	case domain.RegistrationInProgress:
		return "registering"
	case domain.RegistrationFailed:
		return "registration failed" + sipDetail(a.LastSipStatus, a.LastReason)
	case domain.RegistrationUnregistered:
		return "not registered" + sipDetail(a.LastSipStatus, a.LastReason)
	}
	return "registration " + a.Registration.String()
}

// callLine says what a call became. started is false for the first line of a call, which also says its direction.
func callLine(call domain.CallInfo, started bool) string {
	var b strings.Builder
	if !started {
		switch call.Direction {
		case domain.DirectionIncoming:
			b.WriteString("incoming, ")
		case domain.DirectionOutgoing:
			b.WriteString("outgoing, ")
		}
	}
	switch call.State {
	case domain.CallDialing:
		b.WriteString("dialing")
	case domain.CallIncoming:
		b.WriteString("ringing here")
	case domain.CallRinging:
		b.WriteString("ringing at the other end")
	case domain.CallConnecting:
		b.WriteString("connecting")
	case domain.CallActive:
		b.WriteString("answered")
		if call.SrtpActive {
			b.WriteString(" (SRTP)")
		}
	case domain.CallEnded:
		b.WriteString("ended" + sipDetail(call.SipStatus, call.Reason))
	default:
		b.WriteString(call.State.String())
	}
	return b.String()
}

// sipDetail is " (486 Busy Here)": the status and the server's reason, either may be missing.
func sipDetail(status int32, reason string) string {
	reason = present.Sanitize(reason, 80)
	switch {
	case status > 0 && reason != "":
		return fmt.Sprintf(" (%d %s)", status, reason)
	case status > 0:
		return fmt.Sprintf(" (%d)", status)
	case reason != "":
		return " (" + reason + ")"
	}
	return ""
}

// logDetail is ": title: detail" of a presentable error, sanitised and bounded.
func logDetail(title, detail string) string {
	title, detail = present.Sanitize(title, 120), present.Sanitize(detail, 200)
	switch {
	case title != "" && detail != "":
		return ": " + title + ": " + detail
	case title+detail != "":
		return ": " + title + detail
	}
	return ""
}

// Logf adds a line to the journal (and to stderr) on behalf of a part of the app that lives outside the core, such as the update
// flow. The line must hold no secret, no caller data and no account address. Safe from any goroutine; never blocks.
func (c *Core) Logf(format string, a ...any) { c.log.printf(format, a...) }

// LogLines are the newest lines of the journal, oldest first, and the revision they belong to. Cheap; safe from any goroutine.
func (c *Core) LogLines() ([]LogLine, uint64) { return c.log.j.snapshot() }

// LogRevision moves with every line added. Cheap.
func (c *Core) LogRevision() uint64 { return c.log.j.rev.Load() }

// LogFile is the path of the journal's file, "" when the journal is kept in memory only.
func (c *Core) LogFile() string {
	if c.log.j.file.Load() == nil {
		return ""
	}
	return c.deps.LogFile
}
