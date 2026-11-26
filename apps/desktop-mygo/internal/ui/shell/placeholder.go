package shell

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	uistr "dringgphone/desktop/internal/ui"
)

// placeholder is the destination of a screen that a later lot implements (History, Contacts, Settings): an EmptyState behind
// the same Destination interface, so that the navigation, the shortcuts and the layout modes already work with it.
type placeholder struct {
	id DestID
}

func newPlaceholder(id DestID) *placeholder { return &placeholder{id: id} }

func (p *placeholder) ID() DestID { return p.id }

func (p *placeholder) Title(loc i18n.Localizer) string {
	switch p.id {
	case DestDial:
		return loc.T(i18n.TabDial)
	case DestCalls:
		return loc.T(i18n.TabCalls)
	case DestHistory:
		return loc.T(i18n.TabHistory)
	case DestContacts:
		return loc.T(i18n.TabContacts)
	}
	return loc.T(i18n.Settings)
}

func (p *placeholder) Entered(Frame)     {}
func (p *placeholder) Left()             {}
func (p *placeholder) Observe(Frame)     {}
func (p *placeholder) ShowsDetail() bool { return false }
func (p *placeholder) Back() bool        { return false }
func (p *placeholder) Escape() bool      { return false }

// Typed: Settings and Contacts swallow typed keys (a form is not a dial pad, and Contacts never sends tones, UI-080);
// the others let the window route digits to the call on the speaker.
func (p *placeholder) Typed(Frame, rune) bool { return p.id == DestSettings || p.id == DestContacts }

func (p *placeholder) Shortcuts(kit.OS, i18n.Localizer) []Shortcut { return nil }

func (p *placeholder) icon() *ui.SVG {
	switch p.id {
	case DestHistory:
		return kit.IconHistory
	case DestContacts:
		return kit.IconUsers
	case DestSettings:
		return kit.IconSettings
	case DestCalls:
		return kit.IconPhone
	}
	return kit.IconGrid3x3
}

func (p *placeholder) List(c *ui.Context, env theme.Env, loc i18n.Localizer, f Frame) {
	kit.EmptyState(c, kit.EmptyStateProps{Key: "placeholder-" + p.Title(loc), Icon: p.icon(), Title: p.Title(loc), Body: uistr.T(loc, uistr.PlaceholderBody), Fill: true})
}

func (p *placeholder) Detail(c *ui.Context, env theme.Env, loc i18n.Localizer, f Frame) {}
