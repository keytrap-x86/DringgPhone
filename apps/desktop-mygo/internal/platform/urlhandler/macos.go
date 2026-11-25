package urlhandler

import (
	"fmt"

	"dringgphone/desktop/internal/platform/links"
)

// macos asks Launch Services through MyGo (`RegisterURLScheme` = LSSetDefaultHandlerForURLScheme for the main bundle,
// `IsURLSchemeRegistered` = the default handler is this bundle). COMPILE-CHECKED ONLY here: the tests use a fake host and
// nothing in this package ever calls the real one.
//
// LIMITS (MyGo): the schemes must be declared in the bundle (CFBundleURLTypes: `urlSchemes` in mygo.json), else MyGo returns
// an error; `false` does not say whether another app or none is the default, so a scheme that is not ours counts as
// Nobody; there is no unregister (the scheme belongs to the bundle).
type macos struct{ host MacHost }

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
	for _, s := range links.AllSchemes {
		if err := m.host.RegisterURLScheme(s.String()); err != nil {
			return m.Status(), fmt.Errorf("%s: %w", s.String(), err)
		}
	}
	return m.Status(), nil
}

func (m *macos) Unregister() error         { return ErrUnsupported }
func (m *macos) SystemSettingsURI() string { return "" }
