package realtime

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"slices"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

// A request that starts failing, fails differently or works again is reported once; a repeat and a first success are not.
func TestDiagnosticsReportChangesOnly(t *testing.T) {
	e := newEnv(t)
	var lines []string
	e.d.diag = newDiagnostics(func(l string) { lines = append(lines, l) })
	post := func(status int) {
		e.svc.reply(pathSync, status, `{}`)
		_, _ = e.d.newHTTP().postBearer(pathSync, domain.Some(domain.NewSecret("secret-bearer")), nil, []byte(`{}`))
	}
	for _, status := range []int{200, 200, 503, 503, 401, 200, 200} {
		post(status)
	}
	want := []string{pathSync + ": http 503", pathSync + ": http 401", pathSync + ": ok"}
	if !slices.Equal(lines, want) {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
}

func TestDiagnosticsCauses(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.Canceled, ""},
		{fmt.Errorf("post: %w", context.DeadlineExceeded), "timeout"},
		{fmt.Errorf("post: %w", &net.DNSError{Err: "no such host", Name: "h", IsNotFound: true}), "name resolution failed"},
		{fmt.Errorf("post: %w", x509.UnknownAuthorityError{}), "TLS certificate rejected"},
		{fmt.Errorf("post: %w", &net.OpError{Op: "dial", Err: errors.New("refused")}), "connection failed"},
		{errors.New("other"), "transport error"},
	} {
		if got := transportCause(tc.err); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.err, got, tc.want)
		}
	}
	if got := statusCause(pathRoute, 404); got != causeOK {
		t.Errorf("route 404: %q", got)
	}
	var lines []string
	d := newDiagnostics(func(l string) { lines = append(lines, l) })
	d.note(pathHandoffBase+"hof_0123/claim", "timeout")
	if want := []string{pathHandoffBase + "…: timeout"}; !slices.Equal(lines, want) {
		t.Errorf("handoff path: %q, want %q", lines, want)
	}
	var none *diagnostics
	none.note(pathSync, "timeout") // nobody listens: no panic
}
