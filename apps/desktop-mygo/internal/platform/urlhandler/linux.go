package urlhandler

import (
	"dringgphone/desktop/internal/platform/desktopfile"
	"dringgphone/desktop/internal/platform/links"
)

type linux struct{ h desktopfile.Handler }

// Status: per scheme, default equals our id AND our desktop file exists -> Us; default is a different id -> OtherApp;
// otherwise Nobody (PLAT-055).
func (l *linux) Status() Status {
	ours := desktopfile.DesktopFileName(l.h.Identity)
	installed := l.h.Installed()
	owners := make([]SchemeOwner, 0, len(links.AllSchemes))
	for _, s := range links.AllSchemes {
		def := l.h.Default("x-scheme-handler/" + s.String())
		o := OwnerNobody
		switch {
		case def == ours && installed:
			o = OwnerUs
		case def != "" && def != ours:
			o = OwnerOtherApp
		}
		owners = append(owners, SchemeOwner{s, o})
	}
	return StatusFromOwners(owners)
}

func (l *linux) Register() (Status, error) {
	if err := l.h.Register(); err != nil {
		return l.Status(), err
	}
	return l.Status(), nil
}

func (l *linux) Unregister() error         { return l.h.Unregister() }
func (l *linux) SystemSettingsURI() string { return "" }
