package realtime

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
)

// The user only ever sees "Reconnecting…": every transport error is the same ErrFailure. diagnostics tells the
// application log which request fails and why, once per change, so a link that never comes up can be explained. A
// line holds a fixed path and a fixed cause: no host, no header, no body, no identifier.

const causeOK = "ok"

type diagnostics struct {
	sink func(string)
	mu   sync.Mutex
	last map[string]string
}

func newDiagnostics(sink func(string)) *diagnostics {
	if sink == nil {
		return nil
	}
	return &diagnostics{sink: sink, last: map[string]string{}}
}

// note records the outcome of one request. It reports a change of cause; a first success is not news.
func (d *diagnostics) note(path, cause string) {
	if d == nil || cause == "" {
		return
	}
	if strings.HasPrefix(path, pathHandoffBase) && path != pathHandoffOffer && path != pathHandoffList && path != pathHandoffPeers {
		path = pathHandoffBase + "…" // the rest of the path is a handoff identifier
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	prev, seen := d.last[path]
	if prev == cause && seen || !seen && cause == causeOK {
		d.last[path] = cause
		return
	}
	d.last[path] = cause
	d.sink(path + ": " + cause)
}

// statusCause is the cause of an HTTP answer. The route lookup answers 404 (no route) and 409 (paused) in normal use.
func statusCause(path string, status int) string {
	if isSuccess(status) || path == pathRoute && (status == 404 || status == 409) {
		return causeOK
	}
	return "http " + strconv.Itoa(status)
}

// transportCause names the class of a transport error, "" for a request the client cancelled itself.
func transportCause(err error) string {
	var (
		dns      *net.DNSError
		op       *net.OpError
		netErr   net.Error
		unknown  x509.UnknownAuthorityError
		invalid  x509.CertificateInvalidError
		hostname x509.HostnameError
		verify   *tls.CertificateVerificationError
	)
	switch {
	case errors.Is(err, context.Canceled):
		return ""
	case errors.As(err, &dns):
		return "name resolution failed"
	case errors.As(err, &unknown), errors.As(err, &invalid), errors.As(err, &hostname), errors.As(err, &verify):
		return "TLS certificate rejected"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.As(err, &op) && op.Op == "dial":
		return "connection failed"
	}
	return "transport error"
}
