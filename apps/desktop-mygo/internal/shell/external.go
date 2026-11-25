package shell

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// ErrExternalURL is returned for a link that must not be opened.
var ErrExternalURL = errors.New("unsupported link")

// ExternalURL validates a link before it is handed to the system browser
// (account sign-in verification URL, announcements, the download page;
// desktop.md section 8). Only absolute https links are allowed, and plain
// http only for a loopback host (development servers). Anything else (file:,
// custom schemes, relative or credential-bearing links) is refused, so a
// server answer can never launch another program.
func ExternalURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Opaque != "" {
		return "", ErrExternalURL
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return u.String(), nil
	case "http":
		host := strings.ToLower(u.Hostname())
		if host == "localhost" || strings.HasSuffix(host, ".localhost") {
			return u.String(), nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return u.String(), nil
		}
	}
	return "", ErrExternalURL
}
