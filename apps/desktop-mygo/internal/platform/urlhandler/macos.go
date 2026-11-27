package urlhandler

import (
	"errors"
	"fmt"

	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/links"
)

// ErrDevelopmentIdentity: macOS Register refuses a non-production identity (see macos).
var ErrDevelopmentIdentity = errors.New("registering call links on macOS is refused for a development identity: it would change the system-wide default handler; set AllowDevelopmentDefault to do it anyway")

// macos asks Launch Services through MyGo (`RegisterURLScheme`, `IsURLSchemeRegistered`). COMPILE-CHECKED ONLY here: the tests
// use a fake host and nothing in this package ever calls the real one.
//
// WHAT MyGo v0.10.0 DOES (read from its source by the reviewer; every point is a reason for the rules below):
//
//   - Declaring `urlSchemes` in `mygo.json` writes `CFBundleURLTypes` into the bundle's Info.plist. The bundle then becomes a
//     CANDIDATE handler for those schemes without any click (Launch Services lists it in "Open With" and may pick it).
//   - `RegisterURLScheme` calls `LSSetDefaultHandlerForURLScheme` for the main bundle: the SYSTEM-WIDE default handler of
//     that scheme changes AT ONCE (for sip: and tel: that replaces FaceTime / the user's softphone), with no confirmation of
//     our own.
//   - MyGo's NSIS installer (Windows) writes and later DELETES `HKCU\Software\Classes\<scheme>` for every declared scheme
//     with no ownership check: it would take over, and then remove, another application's class.
//
// Consequently: the schemes must be declared in `mygo.json` ONLY for release builds (the production identity), never for
// the development identity; and Register refuses to run for a non-production identity unless Config.AllowDevelopmentDefault
// is set explicitly (ErrDevelopmentIdentity, no host call made). Status never changes anything and is always allowed.
//
// LIMITS (MyGo): the schemes must be declared in the bundle (`urlSchemes`), else MyGo returns an error; `false` does not say
// whether another app or none is the default, so a scheme that is not ours counts as Nobody; there is no unregister (the
// scheme belongs to the bundle). Apple Event links reach the app through OnOpenURL (instance.WatchOpenURLs), not as arguments.
type macos struct {
	host     MacHost
	identity platform.AppIdentity
	allowDev bool
}

func (m *macos) Status() Status {
	if m.host == nil {
		return Status{Kind: Unsupported}
	}
	owners := make([]SchemeOwner, 0, 3)
	for _, s := range links.AllSchemes {
		o := OwnerNobody
		if m.host.IsURLSchemeRegistered(s.String()) {
			o = OwnerUs
		}
		owners = append(owners, SchemeOwner{s, o})
	}
	return StatusFromOwners(owners)
}

func (m *macos) Register() (Status, error) {
	if m.host == nil {
		return Status{Kind: Unsupported}, ErrUnsupported
	}
	if !m.identity.IsProduction() && !m.allowDev {
		return m.Status(), ErrDevelopmentIdentity
	}
	for _, s := range links.AllSchemes {
		if err := m.host.RegisterURLScheme(s.String()); err != nil {
			return m.Status(), fmt.Errorf("%s: %w", s.String(), err)
		}
	}
	return m.Status(), nil
}

func (m *macos) Unregister() error         { return ErrUnsupported }
func (m *macos) SystemSettingsURI() string { return "" }
