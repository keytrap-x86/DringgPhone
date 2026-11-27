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
//
// ELECTION (Unix, F1/F2; details in unix.go): the primary is whoever holds an exclusive flock on a sidecar lock file next
// to the socket, inside a private (0700, owner- and mode-verified) folder. Only the holder unlinks a stale socket and binds;
// every other launch is a secondary that forwards, retrying while the primary is still binding, for at most AcquireTimeout.
// The Rust app has the bind/listen race this fixes; the Go port does not.
//
// BLOCKING (final numbers): Acquire at most AcquireTimeout (4 s) on every OS, normally a few milliseconds; Server.Serve does not
// block; Server.Close at most CloseTimeout (2 s), normally microseconds; one connection's I/O at most 2 s (ioTimeout); at most 8
// connections are served at once, 16 acknowledged messages wait for the sink. EndpointFor / EnvFromProcess / Encode / Decode do
// no I/O and do not block (on Windows EnvFromProcess makes one cheap system call for the session id).
//
// RELAUNCH / UPDATE: the wiring must Close the server BEFORE it spawns a replacement process (see Server.Close).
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
	// MaxLinks is the most links in one message. (A command line yields at most one link, links.ParseInvocation; the Apple
	// Event path forwards one link per event; the protocol and its limits keep room for more.)
	MaxLinks = 8

	// maxEncodedLink is the longest `LINK <pct-encoded>\n` line: a raw link of links.MaxLinkLen bytes, every byte encoded
	// as %XX (3 bytes).
	maxEncodedLink = len("LINK ") + 3*links.MaxLinkLen + len("\n")

	// MaxMessage is the largest message (bytes) both Encode produces and the primary accepts: the header, MaxLinks of the
	// longest legal link lines (all bytes percent-encoded) and the END line, so a legal message ALWAYS fits (F3: it was
	// 8 KiB while 8 links of 512 bytes can encode to 12367 bytes, which a healthy primary dropped without a reply).
	MaxMessage = len(Magic) + len("\nACTIVATE\n") + MaxLinks*maxEncodedLink + len("END\n")
)

// Forwarded is what a second launch hands to the primary: always "activate"; plus its call links (raw, untrusted).
type Forwarded struct {
	Links []string
}

// ForwardedFromArgs picks the call link of a command line (raw; links.ParseInvocation decides: at most ONE link, and a link
// launch honours no flag). The app interprets its command line through links.ParseInvocation first and forwards only
// what it returns.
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

// ErrLinksDropped: Encode could not carry every link. The returned bytes are still a valid message with the links that fit.
var ErrLinksDropped = errors.New("some links were not encoded")

// DroppedError is the error of Encode when links were left out; errors.Is(err, ErrLinksDropped) matches.
type DroppedError struct {
	Dropped int // how many links were left out
	Kept    int
}

func (e *DroppedError) Error() string {
	return fmt.Sprintf("%d of %d links not encoded (more than %d, longer than %d bytes, or over the %d byte message limit)",
		e.Dropped, e.Dropped+e.Kept, MaxLinks, links.MaxLinkLen, MaxMessage)
}
func (e *DroppedError) Is(target error) bool { return target == ErrLinksDropped }

// Encode is `DRINGG-INSTANCE/1\nACTIVATE\nLINK <pct-encoded>\n...END\n`. The ENCODED size is bounded here (F3): the
// result never exceeds MaxMessage. The FIRST links that fit are kept, in order: a link longer than links.MaxLinkLen (PLAT-027)
// is skipped; links beyond MaxLinks, or ones that would push the message over the limit, end the list. When anything was left
// out the message is still returned, together with a *DroppedError that carries the count (errors.Is ErrLinksDropped).
func Encode(m Forwarded) ([]byte, error) { return encodeLimited(m, MaxMessage) }

func encodeLimited(m Forwarded, limit int) ([]byte, error) {
	const head = Magic + "\nACTIVATE\n"
	const tail = "END\n"
	var b strings.Builder
	b.WriteString(head)
	size := len(head) + len(tail)
	kept := 0
	for _, l := range m.Links {
		if len(l) > links.MaxLinkLen {
			continue
		}
		if kept == MaxLinks {
			break
		}
		line := "LINK " + pctEncode(l) + "\n"
		if size+len(line) > limit {
			break
		}
		b.WriteString(line)
		size += len(line)
		kept++
	}
	b.WriteString(tail)
	if kept != len(m.Links) {
		return []byte(b.String()), &DroppedError{Dropped: len(m.Links) - kept, Kept: kept}
	}
	return []byte(b.String()), nil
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

// droppedOf is the number of links an Encode error says were left out.
func droppedOf(err error) int {
	var d *DroppedError
	if errors.As(err, &d) {
		return d.Dropped
	}
	return 0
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
