package urlhandler

import (
	"fmt"

	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/links"
	"dringgphone/desktop/internal/platform/urlhandler/winreg"
)

// windows is the Windows registrar over a winreg.Registry. The logic is executed in the unit tests against
// winreg.Memory; the real registry (winreg.NewSystem) is COMPILE-CHECKED ONLY.
type windows struct {
	id  platform.AppIdentity
	exe string
	reg winreg.Registry
}

func (w *windows) Status() Status {
	if w.reg == nil {
		return Status{Kind: Unsupported}
	}
	pid, cmd := winreg.ProgID(w.id), winreg.OpenCommand(w.exe)
	owners := make([]SchemeOwner, 0, 3)
	for _, s := range links.AllSchemes {
		choice, _ := w.reg.ReadString(winreg.UserChoiceKey(s), "ProgId")
		class, _ := w.reg.ReadString(winreg.SchemeCommandKey(s), "")
		o := OwnerNobody
		switch winreg.OwnerOf(choice, class, pid, cmd) {
		case winreg.OwnerUs:
			o = OwnerUs
		case winreg.OwnerOtherApp:
			o = OwnerOtherApp
		}
		owners = append(owners, SchemeOwner{s, o})
	}
	return StatusFromOwners(owners)
}

// Register writes the identity-derived ProgID, Capabilities and RegisteredApplications values (10), which list the app in
// Settings > Default apps. The app never writes UserChoice (PLAT-065): when another app is the user's choice, the user
// picks Dringg Phone in Settings (SystemSettingsURI).
//
// DEVIATION (PLAT-062, PLAT-059, Rust "open question" 16): Rust also wrote the bare scheme classes
// `Software\Classes\sip|sips|tel` unconditionally. Those names are the same for every identity and every other app, so a
// development build would overwrite the production app's (or anybody's) handler. Here they are written ONLY by the
// production identity, per scheme, and ONLY when the existing command is absent or already ours; another app's command is
// never replaced.
func (w *windows) Register() (Status, error) {
	if w.reg == nil {
		return Status{Kind: Unsupported}, ErrUnsupported
	}
	for _, v := range winreg.ProgIDValues(w.id, w.exe) {
		if err := w.reg.WriteString(v.Key, v.Name, v.Data); err != nil {
			return w.Status(), fmt.Errorf("cannot write %s: %w", v.Key, err)
		}
	}
	if w.id.IsProduction() {
		cmd := winreg.OpenCommand(w.exe)
		all := winreg.SchemeKeyValues(w.exe)
		for i, s := range links.AllSchemes {
			cur, _ := w.reg.ReadString(winreg.SchemeCommandKey(s), "")
			if cur != "" && cur != cmd {
				continue // another application's: left as it is
			}
			for _, v := range all[i*4 : i*4+4] {
				if err := w.reg.WriteString(v.Key, v.Name, v.Data); err != nil {
					return w.Status(), fmt.Errorf("cannot write %s: %w", v.Key, err)
				}
			}
		}
	}
	return w.Status(), nil
}

func (w *windows) Unregister() error         { return ErrUnsupported }
func (w *windows) SystemSettingsURI() string { return "ms-settings:defaultapps" }
