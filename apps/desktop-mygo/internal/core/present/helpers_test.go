package present

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/state"
)

var (
	en = i18n.Localizer{}
	fr = i18n.NewLocalizer(i18n.LanguageFor("fr"))
)

var (
	t0   = domain.TimestampFromSecs(1_000)
	accT = domain.AccountID(1)
)

// eq fails the test when got != want (comparable values).
func eq[T comparable](t *testing.T, got, want T, msg ...any) {
	t.Helper()
	if got != want {
		t.Errorf("got %#v, want %#v %v", got, want, msg)
	}
}

func isTrue(t *testing.T, cond bool, msg ...any) {
	t.Helper()
	if !cond {
		t.Errorf("assertion failed %v", msg)
	}
}

func eqSlice[T comparable](t *testing.T, got, want []T, msg ...any) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("got %v, want %v %v", got, want, msg)
		return
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("got %v, want %v %v", got, want, msg)
			return
		}
	}
}

func optStr(o domain.Option[string]) string {
	if v, ok := o.Get(); ok {
		return "Some(" + v + ")"
	}
	return "None"
}

func hasAnyRune(s string, pred func(rune) bool) bool {
	return strings.IndexFunc(s, pred) >= 0
}

// ---- call-state fixtures shared by several test files ----

// call is the fixture of Rust call_card::tests::call.
func call(st domain.CallState) domain.CallInfo {
	return domain.CallInfo{
		ID:        1,
		Account:   domain.Some(domain.AccountID(1)),
		Direction: domain.DirectionOutgoing,
		RemoteURI: "sip:600@pbx",
		State:     st,
		Media:     domain.MediaInactive,
	}
}

func with(c domain.CallInfo, f func(*domain.CallInfo)) domain.CallInfo {
	f(&c)
	return c
}

func csEvent(id domain.CallID, st domain.CallState, dir domain.CallDirection, uri string, status int32, reason string) domain.Event {
	return domain.CallStateEvent{Call: id, Account: accT, State: st, Direction: dir, RemoteURI: uri, SipStatus: status, Reason: reason}
}

func mediaEvent(id domain.CallID, m domain.MediaState) domain.Event {
	return domain.CallMediaEvent{Call: id, State: m, SrtpActive: true, Codec: "opus"}
}

func foldEvents(events ...domain.Event) *state.AppState {
	s := state.NewAppState()
	for _, e := range events {
		s = state.Reduce(s, e, t0)
	}
	return s
}
