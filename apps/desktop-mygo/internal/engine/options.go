package engine

import (
	"path/filepath"
	"runtime"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/dgcore"
)

// Version is the version put into the default user agent (Rust: CARGO_PKG_VERSION of the workspace, 0.1.0).
// The app wiring can overwrite Options.UserAgent with its own.
const Version = "0.1.0"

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
	// ExtraCAFile is a CA file to trust in addition to the system store (tests). Never a verification bypass.
	ExtraCAFile domain.Option[string]
	// DNSServers are handed to the core as they are (1..4 IP literals). Empty: the core discovers the system
	// resolvers itself (macOS, Linux). Windows has no discovery in this port: see SystemDNSServers.
	DNSServers []string
	// LibraryPath is the core shared library ("" = dgcore.DefaultPath: $DRINGG_CORE_LIB, else next to the executable).
	LibraryPath string
	// Loc localizes the PresentableError of a failed Create and the TLS-disabled reason (zero value: English).
	Loc i18n.Localizer
	// OnLog receives core log lines (any thread order, never secrets). Optional; Rust does not install one.
	OnLog func(dgcore.LogLevel, string)
	// OnError is told about a panic of a consumer handler (the pump's sink or OnLog). Optional.
	OnError func(error)
}

// NewOptions mirrors `EngineOptions::new`: default user agent, log level Warn, no extra CA, DNS per platform.
func NewOptions(identity platform.AppIdentity, dataBaseDir domain.Option[string]) Options {
	return Options{
		Identity: identity, DataBaseDir: dataBaseDir, UserAgent: "DringgPhone-desktop/" + Version,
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

// EngineConfig is the binding configuration: TLS on with the system trust, DNS servers, the identity's
// database. tls_insecure_skip_verify is never set. The callbacks (OnEvent, OnLog) are added by Create.
func (o Options) EngineConfig() dgcore.Config {
	c := dgcore.Config{
		UserAgent: o.UserAgent, LogLevel: o.LogLevel, EnableTLS: true, TLSTrustMode: dgcore.TLSTrustSystem,
		TLSCAFile: o.ExtraCAFile.UnwrapOr(""), TLSInsecureSkipVerify: false,
		DNSServers: append([]string(nil), o.DNSServers...), DBPath: o.DatabasePath().UnwrapOr(""), NullAudio: o.NullAudio,
	}
	return c
}

// SystemDNSServers are the DNS servers handed to the core by default. macOS and Linux: none, the core reads
// the system resolvers itself. Windows: none either in this port. The Rust app asks
// dringg_app_platform::dns (GetAdaptersAddresses, up to 4 servers, filtered) there; the Go port of that
// platform function does not exist yet and the standard library has no GetAdaptersAddresses, so the Windows
// app wiring must pass Options.DNSServers itself, otherwise the core falls back to a BLOCKING getaddrinfo on
// its engine thread (header, dns_servers). Known gap: an explicit list is read once and not refreshed on
// network change.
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
