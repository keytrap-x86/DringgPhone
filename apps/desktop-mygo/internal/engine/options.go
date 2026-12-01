package engine

import (
	"path/filepath"
	"runtime"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/dgcore"
)

// UserAgentProduct is the product token of the SIP User-Agent header.
const UserAgentProduct = "DringgPhone-desktop"

// Version is the version of the default user agent when the app does not say its own: a build that knows no version
// (a test, a bare `go run`). The app wiring passes the real one (mygo.json's version) through UserAgentFor.
const Version = "dev"

// UserAgentFor is the SIP User-Agent of app version v: "DringgPhone-desktop/<v>". A version that is empty or holds
// anything but the characters of mygo.json's version rule ([0-9A-Za-z.+-]) gives the default (Version), so that nothing
// unexpected reaches a SIP header.
func UserAgentFor(v string) string {
	if v == "" {
		return UserAgentProduct + "/" + Version
	}
	for _, r := range v {
		ok := r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '.' || r == '+' || r == '-'
		if !ok {
			return UserAgentProduct + "/" + Version
		}
	}
	return UserAgentProduct + "/" + v
}

// TrustMode is how the engine verifies TLS servers.
//
//   - TrustSystem (the zero value, the default and the only mode of production): TLS on, the operating system's trust store
//     (macOS: root certificates AND the user's trust settings; Linux: the system bundle; Windows: the ROOT store through a
//     PEM bundle, see trust.go) plus [Options.ExtraCAFile].
//   - TrustFileOnly: TLS on, the certificates of [Options.ExtraCAFile] ONLY (required: Create fails without it). Nothing
//     of the operating system is read. For tests and closed deployments.
//   - TrustOff: TLS OFF. The core then loads no trust anchor at all (core/src/api_engine.cpp load_trust_anchors returns
//     at once when enable_tls is 0), TLSStatus is "unavailable: TLS disabled in the configuration", accounts with the TLS
//     transport cannot connect. For tests that must never read the system trust store. Verification is never switched off
//     (tls_insecure_skip_verify stays 0). A RELEASE build (platform.ReleaseBuild) ignores TrustOff and uses TrustSystem.
type TrustMode int

// TrustMode values.
const (
	TrustSystem TrustMode = iota
	TrustFileOnly
	TrustOff
)

// Effective is the mode that is really used: TrustOff is ignored by a release build, and an unknown value is the system
// trust (never less strict than asked for, never a surprise).
func (m TrustMode) Effective(release bool) TrustMode {
	switch {
	case m == TrustFileOnly:
		return TrustFileOnly
	case m == TrustOff && !release:
		return TrustOff
	}
	return TrustSystem
}

// Options is what the app asks for when it creates the engine (Rust `EngineOptions`).
type Options struct {
	Identity platform.AppIdentity
	// DataBaseDir is the per-user data base directory (the identity's folder is created below it). None = no
	// database.
	DataBaseDir domain.Option[string]
	// NullAudio never opens a sound device (tests, autopilot, CI): no microphone, no OS permission prompt.
	NullAudio bool
	UserAgent string
	LogLevel  dgcore.LogLevel
	// ExtraCAFile is a CA file to trust in addition to the system store (tests), or the only trust with TrustFileOnly.
	// Never a verification bypass.
	ExtraCAFile domain.Option[string]
	// Trust is the TLS trust mode (default TrustSystem). See [TrustMode].
	Trust TrustMode
	// DNSServers are handed to the core as they are (1..4 IP literals). Empty: the core discovers the system
	// resolvers itself (macOS, Linux). ON WINDOWS THE APP WIRING MUST FILL IT (internal/platform/dns provides
	// the discovery, a port of the Rust app's GetAdaptersAddresses code); NewOptions does not, see
	// SystemDNSServers. Left empty on Windows, the core falls back to a blocking getaddrinfo on its engine
	// thread, and SRV lookups do not work.
	DNSServers []string
	// LibraryPath is the core shared library ("" = dgcore.DefaultPath: $DRINGG_CORE_LIB, else next to the executable).
	LibraryPath string
	// Loc localizes the PresentableError of a failed Create and the TLS-disabled reason (zero value: English).
	Loc i18n.Localizer
	// OnLog receives core log lines (any thread order, never secrets). Optional; Rust does not install one.
	OnLog func(dgcore.LogLevel, string)
	// AssertOffUI is a development guard against calling the engine from the UI goroutine. When set, it is
	// called at the entry of every [appengine.EngineClient] method of the real adapter that talks to the core
	// (Shutdown included; PersistenceStatus and TLSStatus never block and are exempt) and is expected to
	// panic or log when it runs on the UI goroutine. The app wiring sets it in development builds; nil
	// (production) costs one comparison per call.
	AssertOffUI func()
	// OnError is told about a panic of a consumer handler (the pump's sink or OnLog). Optional.
	OnError func(error)
}

// NewOptions mirrors `EngineOptions::new`: default user agent, log level Warn, no extra CA, DNS per platform.
func NewOptions(identity platform.AppIdentity, dataBaseDir domain.Option[string]) Options {
	return Options{
		Identity: identity, DataBaseDir: dataBaseDir, UserAgent: UserAgentFor(""),
		LogLevel: dgcore.LogWarn, DNSServers: SystemDNSServers(),
	}
}

// DatabasePath is `<base>/<identity folder>/dringg.sqlite`, or None without a base directory.
func (o Options) DatabasePath() domain.Option[string] {
	b, ok := o.DataBaseDir.Get()
	if !ok {
		return domain.None[string]()
	}
	return domain.Some(o.Identity.DatabasePath(b))
}

// EngineConfig is the binding configuration: TLS per Trust (default: on with the system trust), DNS servers, the
// identity's database. tls_insecure_skip_verify is never set. The callbacks (OnEvent, OnLog) are added by Create.
func (o Options) EngineConfig() dgcore.Config { return o.engineConfigFor(platform.ReleaseBuild) }

// engineConfigFor is EngineConfig for an explicit release flag (the rule of TrustOff is a pure function, tested both ways).
func (o Options) engineConfigFor(release bool) dgcore.Config {
	c := dgcore.Config{
		UserAgent: o.UserAgent, LogLevel: o.LogLevel, EnableTLS: true, TLSTrustMode: dgcore.TLSTrustSystem,
		TLSCAFile: o.ExtraCAFile.UnwrapOr(""), TLSInsecureSkipVerify: false,
		DNSServers: append([]string(nil), o.DNSServers...), DBPath: o.DatabasePath().UnwrapOr(""), NullAudio: o.NullAudio,
	}
	switch o.Trust.Effective(release) {
	case TrustFileOnly:
		c.TLSTrustMode = dgcore.TLSTrustFileOnly
	case TrustOff:
		c.EnableTLS, c.TLSCAFile = false, "" // the core reads no trust anchor with TLS off
	}
	return c
}

// SystemDNSServers are the DNS servers handed to the core by default. macOS and Linux: none, the core reads
// the system resolvers itself. Windows: none either HERE: the discovery (the Rust app's GetAdaptersAddresses
// code, up to 4 servers, filtered) is provided by internal/platform/dns, and the Windows app wiring MUST pass
// its result in Options.DNSServers (this package does not import it, to stay free of platform packages);
// otherwise the core falls back to a BLOCKING getaddrinfo on its engine thread and cannot resolve SRV records
// (header, dns_servers). Known gap: an explicit list is read once and not refreshed on network change.
func SystemDNSServers() []string { return nil }

// prepareDataDir creates the database's folder (mode 0700 outside Windows); errors are ignored. The core
// creates the database file itself (mode 0600).
func prepareDataDir(dbPath string) {
	dir := filepath.Dir(dbPath)
	_ = mkdirAll(dir)
	if runtime.GOOS != "windows" {
		_ = chmod(dir, 0o700)
	}
}
