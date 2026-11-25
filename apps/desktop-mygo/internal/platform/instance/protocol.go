// Package instance is the single-instance guard and the forwarding of call links from a second launch to the running
// instance. Port of `instance/{mod,unix,windows}.rs`.
//
// DECISION (MyGo v0.10.0 `RequestSingleInstanceLock` / `OnSecondInstance` read from its source, not used here):
//
//   - its lock key is `<bundle identifier>\n<app name>` (the executable name when unpackaged), computed inside MyGo; it is
//     not derived from our AppIdentity, so two unpackaged builds of different identities would share one lock and the
//     endpoint cannot be tested against the identity;
//   - a launch is "handed over" as soon as the socket accepts the connection: there is no acknowledgement, a message the
//     first instance drops is lost without a trace (`forwardToFirstInstance`);
//   - a launch that finds the lock held but nobody answering waits FOREVER, and when locking fails it returns "primary";
//   - arguments up to 1 MiB are accepted unparsed, with no link count or length bound.
//
// So the Rust protocol is ported on every OS: a Unix-domain socket on Linux and macOS (executed in the tests here), a
// session-local named mutex + a named pipe on Windows (compile-checked only). The endpoint names derive from the identity.
// On macOS, links that arrive as Apple Events (the bundle declares the schemes) are fed into the same sink through MyGo's
// OnOpenURL (WatchOpenURLs).
//
// The wire protocol is self-delimiting (`END` line), bounded (MaxMessage bytes, MaxLinks links) and acknowledged (`OK\n`);
// a garbage or oversized message is dropped without effect. The primary never trusts a forwarded link: it goes through
// links.ParseCallLink and only pre-fills the dial field.
package instance

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"dringgphone/desktop/internal/platform/links"
)

// Magic is the first line of every message.
const Magic = "DRINGG-INSTANCE/1"

const (
	// MaxMessage is the largest accepted message (bytes).
	MaxMessage = 8 * 1024
	// MaxLinks is the most links forwarded by one launch.
	MaxLinks = 8
)

// Forwarded is what a second launch hands to the primary: always "activate"; plus its call links (raw, untrusted).
type Forwarded struct {
	Links []string
}

// ForwardedFromArgs picks the call links of a command line (at most MaxLinks, raw).
func ForwardedFromArgs(args []string) Forwarded {
	return Forwarded{Links: links.CallLinksIn(args, MaxLinks)}
}

// ProtocolError is a rejected message.
type ProtocolError string

func (e ProtocolError) Error() string { return "instance protocol: " + string(e) }

// The rejection reasons.
const (
	ErrTooLarge     ProtocolError = "too large"
	ErrNotASCII     ProtocolError = "not ASCII"
	ErrBadMagic     ProtocolError = "bad magic"
	ErrIncomplete   ProtocolError = "incomplete"
	ErrBadLine      ProtocolError = "bad line"
	ErrTooManyLinks ProtocolError = "too many links"
	ErrBadEncoding  ProtocolError = "bad encoding"
)

const hexDigits = "0123456789ABCDEF"

func pctEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x21 && c < 0x7F && c != '%' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&15])
		}
	}
	return b.String()
}

func unhex(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func pctDecode(s string) (string, error) {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		if s[i] != '%' {
			out = append(out, s[i])
			i++
			continue
		}
		if i+3 > len(s) {
			return "", ErrBadEncoding
		}
		hi, ok1 := unhex(s[i+1])
		lo, ok2 := unhex(s[i+2])
		if !ok1 || !ok2 {
			return "", ErrBadEncoding
		}
		out = append(out, hi<<4|lo)
		i += 3
	}
	if !utf8.Valid(out) {
		return "", ErrBadEncoding
	}
	return string(out), nil
}

// Encode is `DRINGG-INSTANCE/1\nACTIVATE\nLINK <pct-encoded>\n...END\n`. Links beyond MaxLinks or longer than
// links.MaxLinkLen are not sent (PLAT-027).
func Encode(m Forwarded) []byte {
	var b strings.Builder
	b.WriteString(Magic + "\nACTIVATE\n")
	n := 0
	for _, l := range m.Links {
		if len(l) > links.MaxLinkLen {
			continue
		}
		if n == MaxLinks {
			break
		}
		b.WriteString("LINK " + pctEncode(l) + "\n")
		n++
	}
	b.WriteString("END\n")
	return []byte(b.String())
}

// IsComplete is true once buf holds a complete message (the transports stop reading there).
func IsComplete(buf []byte) bool {
	return len(buf) >= 5 && string(buf[len(buf)-5:]) == "\nEND\n"
}

// Decode is the strict parser: anything unexpected is an error and the message is dropped.
func Decode(b []byte) (Forwarded, error) {
	if len(b) > MaxMessage {
		return Forwarded{}, ErrTooLarge
	}
	for _, c := range b {
		if c >= 0x80 {
			return Forwarded{}, ErrNotASCII
		}
	}
	text := string(b)
	if !strings.HasSuffix(text, "\nEND\n") {
		return Forwarded{}, ErrIncomplete
	}
	lines := strings.Split(text[:len(text)-1], "\n")
	if lines[0] != Magic {
		return Forwarded{}, ErrBadMagic
	}
	var out Forwarded
	ended := false
	for _, line := range lines[1:] {
		if ended {
			return Forwarded{}, ErrBadLine
		}
		switch line {
		case "ACTIVATE":
		case "END":
			ended = true
		default:
			enc, ok := strings.CutPrefix(line, "LINK ")
			if !ok {
				return Forwarded{}, ErrBadLine
			}
			if len(out.Links) == MaxLinks {
				return Forwarded{}, ErrTooManyLinks
			}
			l, err := pctDecode(enc)
			if err != nil {
				return Forwarded{}, err
			}
			if len(l) > links.MaxLinkLen {
				return Forwarded{}, ErrTooLarge
			}
			out.Links = append(out.Links, l)
		}
	}
	if !ended {
		return Forwarded{}, ErrIncomplete
	}
	return out, nil
}

// ---- errors of Acquire ----

// ErrSetupFailed: the single instance could not be set up (reason in the error). The app may run anyway, without single
// instance (Rust `Unavailable`).
var ErrSetupFailed = errors.New("single instance could not be set up")

// ErrPrimaryUnresponsive: another instance holds the endpoint but did not acknowledge the message. This process must NOT
// run (two instances would share one database) and must not drop its links silently: show or log the error, then exit.
//
// DEVIATION (PLAT-021, asymmetry 3): Rust's Windows client returned "forwarded" after 20 failed retries and the links were
// lost silently, while Unix returned Unavailable. Both now return this error.
var ErrPrimaryUnresponsive = errors.New("another instance is running but did not answer")

// Error is the error of Acquire; errors.Is matches ErrSetupFailed / ErrPrimaryUnresponsive.
type Error struct {
	Kind   error // ErrSetupFailed or ErrPrimaryUnresponsive
	Reason string
	Err    error
}

func (e *Error) Error() string {
	s := e.Kind.Error() + ": " + e.Reason
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}
func (e *Error) Is(target error) bool { return target == e.Kind }
func (e *Error) Unwrap() error        { return e.Err }

func setupError(err error, format string, a ...any) error {
	return &Error{Kind: ErrSetupFailed, Reason: fmt.Sprintf(format, a...), Err: err}
}

func unresponsive(err error, format string, a ...any) error {
	return &Error{Kind: ErrPrimaryUnresponsive, Reason: fmt.Sprintf(format, a...), Err: err}
}
