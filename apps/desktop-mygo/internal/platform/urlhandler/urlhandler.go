// Package urlhandler registers the app as the handler of `sip:`, `sips:` and `tel:` links, reads back whether it is,
// and offers the "Make default" action. It runs ONLY on explicit user action (Settings > General), never at startup;
// the status is read from the system each time the pane renders. Port of `url_handler.rs`.
//
// Mechanism per OS (decided from the MyGo v0.10.0 source, see the report):
//
//	Linux    native (package desktopfile): `<data>/applications/<id>.desktop` with the three MimeType entries + the defaults in
//	         `<config>/mimeapps.list`. MyGo's RegisterURLScheme writes `<id>.url-handler.desktop` without an owner marker,
//	         one scheme at a time, always overwriting, no Icon/StartupWMClass.
//	Windows  native over winreg.Registry: ProgID + Capabilities + RegisteredApplications under identity-derived names, status
//	         from UserChoice. MyGo writes only the identity-independent `Software\Classes\<scheme>` (a development build
//	         would overwrite the production app's handler) and ignores UserChoice (the real owner on Windows 8+).
//	macOS    MyGo: RegisterURLScheme / IsURLSchemeRegistered (Launch Services default handler of the bundle). The scheme
//	         must be declared in the bundle (`urlSchemes` in mygo.json / mygo.config.ts): MyGo returns an error otherwise. ONLY
//	         for the production identity unless AllowDevelopmentDefault is set (see macos.go for what MyGo does).
//
// Registered commands (F9, a security deviation from the Rust app): Windows `"<exe>" --open-link "%1"`, Linux
// `Exec=<exe> --open-link %u`; everything after `--open-link` is data (links.ParseInvocation).
package urlhandler

import (
	"errors"
	"strings"
	"sync"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/desktopfile"
	"dringgphone/desktop/internal/platform/links"
	"dringgphone/desktop/internal/platform/urlhandler/winreg"
)

// ErrUnsupported: this OS has no call-link registration here.
var ErrUnsupported = errors.New("registering call links is not supported on this operating system")

// Kind is the overall state of the three schemes.
type Kind int

const (
	// Registered: every scheme opens this app.
	Registered Kind = iota + 1
	// Partly: some schemes open another app (or nothing): listed.
	Partly
	NotRegistered
	Unsupported
)

// Status is the state of the registration; compare with Equal (it holds slices).
type Status struct {
	Kind     Kind
	OtherApp []links.Scheme
	Unset    []links.Scheme
}

// Equal compares kind and lists.
func (s Status) Equal(o Status) bool {
	return s.Kind == o.Kind && sameSchemes(s.OtherApp, o.OtherApp) && sameSchemes(s.Unset, o.Unset)
}

func sameSchemes(a, b []links.Scheme) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Owner of one scheme.
type Owner int

const (
	OwnerUs Owner = iota + 1
	OwnerOtherApp
	OwnerNobody
)

// SchemeOwner pairs a scheme with its owner.
type SchemeOwner struct {
	Scheme links.Scheme
	Owner  Owner
}

// StatusFromOwners: all Us -> Registered; all Nobody -> NotRegistered; otherwise Partly (PLAT-056).
func StatusFromOwners(owners []SchemeOwner) Status {
	var other, unset []links.Scheme
	for _, o := range owners {
		switch o.Owner {
		case OwnerOtherApp:
			other = append(other, o.Scheme)
		case OwnerNobody:
			unset = append(unset, o.Scheme)
		}
	}
	switch {
	case len(other) == 0 && len(unset) == 0:
		return Status{Kind: Registered}
	case len(unset) == len(owners):
		return Status{Kind: NotRegistered}
	}
	return Status{Kind: Partly, OtherApp: other, Unset: unset}
}

// Text is the status line of Settings > General; ok is false when there is no row (Unsupported).
func (s Status) Text(loc i18n.Localizer) (string, bool) {
	list := func(v []links.Scheme) string {
		p := make([]string, len(v))
		for i, x := range v {
			p[i] = x.String() + ":"
		}
		return strings.Join(p, ", ")
	}
	switch s.Kind {
	case Registered:
		return loc.T(i18n.LinksOpenHere), true
	case NotRegistered:
		return loc.T(i18n.LinksNotOpenedYet), true
	case Partly:
		switch {
		case len(s.OtherApp) > 0 && len(s.Unset) > 0:
			return loc.Tr(i18n.LinksOtherAppAndNoApp, i18n.A("other", list(s.OtherApp)), i18n.A("unset", list(s.Unset))), true
		case len(s.OtherApp) > 0:
			return loc.Tr(i18n.LinksOtherApp, i18n.A("other", list(s.OtherApp))), true
		}
		return loc.Tr(i18n.LinksNoApp, i18n.A("unset", list(s.Unset))), true
	}
	return "", false
}

// Registrar is what the settings pane uses. Methods read or write the system: call them from a worker goroutine, never
// from the UI thread (file and registry access; on macOS MyGo hops to its main thread itself).
type Registrar interface {
	Status() Status
	// Register writes the registration and returns the status read back afterwards.
	Register() (Status, error)
	// Unregister removes what Register wrote (Linux only; ErrUnsupported elsewhere). NEW, no Rust equivalent.
	Unregister() error
	// SystemSettingsURI is the page where the user confirms the choice when Windows keeps another app (`ms-settings:defaultapps`), else "".
	SystemSettingsURI() string
}

// Fake is an in-memory Registrar for tests and for wiring without effects.
type Fake struct {
	mu            sync.Mutex
	status        Status
	registrations int
	// Err is returned by Register when set.
	Err error
}

func NewFake(s Status) *Fake { return &Fake{status: s} }

func (f *Fake) Status() Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *Fake) Register() (Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registrations++
	if f.Err != nil {
		return f.status, f.Err
	}
	f.status = Status{Kind: Registered}
	return f.status, nil
}

func (f *Fake) Unregister() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = Status{Kind: NotRegistered}
	return nil
}

func (f *Fake) SystemSettingsURI() string { return "" }

// Registrations is how often Register was called.
func (f *Fake) Registrations() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.registrations
}

// MacHost is the part of *mygo.Application the macOS registrar uses (mygo.App satisfies it).
type MacHost interface {
	RegisterURLScheme(scheme string) error
	IsURLSchemeRegistered(scheme string) bool
}

// Config selects and feeds the registrar of one OS.
type Config struct {
	GOOS     string // runtime.GOOS
	Identity platform.AppIdentity
	Exe      string
	// Linux: XDG folders (desktopfile.XDGDataHome / XDGConfigHome; "" = unavailable).
	DataHome, ConfigHome string
	// Windows: the HKCU registry (winreg.NewSystem(); winreg.Memory in tests).
	Registry winreg.Registry
	// macOS: mygo.App (a fake in tests).
	Host MacHost
	// AllowDevelopmentDefault (macOS): let Register change the system-wide default handler for a NON-production identity.
	// Off by default: see macos.
	AllowDevelopmentDefault bool
}

// New returns the registrar of cfg.GOOS; an OS without one gets a registrar reporting Unsupported.
func New(cfg Config) Registrar {
	switch cfg.GOOS {
	case "linux":
		return &linux{h: desktopfile.Handler{Identity: cfg.Identity, Exe: cfg.Exe, DataHome: cfg.DataHome, ConfigHome: cfg.ConfigHome}}
	case "windows":
		return &windows{id: cfg.Identity, exe: cfg.Exe, reg: cfg.Registry}
	case "darwin":
		return &macos{host: cfg.Host, identity: cfg.Identity, allowDev: cfg.AllowDevelopmentDefault}
	}
	return unsupported{}
}

type unsupported struct{}

func (unsupported) Status() Status            { return Status{Kind: Unsupported} }
func (unsupported) Register() (Status, error) { return Status{Kind: Unsupported}, ErrUnsupported }
func (unsupported) Unregister() error         { return ErrUnsupported }
func (unsupported) SystemSettingsURI() string { return "" }
