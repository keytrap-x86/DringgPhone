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

// ours is what identifies our registrations. An earlier registration of THIS identity, from any executable path, is recognised
// by (1) the owner marker on the scheme class, or, for classes without a marker (everything the Rust app ever wrote), (2) the
// open command of our own ProgID as it is NOW in the registry (the same earlier install wrote both with the same command), or
// (3) the exact command for the executable now running.
func (w *windows) ours() winreg.Ours {
	cmds := []string{winreg.OpenCommand(w.exe), winreg.LegacyOpenCommand(w.exe)}
	if prev, ok := w.reg.ReadString(winreg.ProgIDCommandKey(w.id), ""); ok && prev != "" {
		cmds = append(cmds, prev)
	}
	return winreg.Ours{ProgID: winreg.ProgID(w.id), AppID: w.id.AppID(), Commands: cmds}
}

func (w *windows) Status() Status {
	if w.reg == nil {
		return Status{Kind: Unsupported}
	}
	ours := w.ours()
	owners := make([]SchemeOwner, 0, 3)
	for _, s := range links.AllSchemes {
		choice, _ := w.reg.ReadString(winreg.UserChoiceKey(s), "ProgId")
		class, _ := w.reg.ReadString(winreg.SchemeCommandKey(s), "")
		marker, _ := w.reg.ReadString(winreg.SchemeClassKey(s), winreg.OwnerValueName)
		o := OwnerNobody
		switch winreg.OwnerOf(choice, class, marker, ours) {
		case winreg.OwnerUs:
			o = OwnerUs
		case winreg.OwnerOtherApp:
			o = OwnerOtherApp
		}
		owners = append(owners, SchemeOwner{s, o})
	}
	return StatusFromOwners(owners)
}

// classIsOurs reports whether the class key of s may be (re)written by this identity (see ours).
func (w *windows) classIsOurs(ours winreg.Ours, s links.Scheme) bool {
	cmd, _ := w.reg.ReadString(winreg.SchemeCommandKey(s), "")
	marker, _ := w.reg.ReadString(winreg.SchemeClassKey(s), winreg.OwnerValueName)
	return winreg.OwnerOf("", cmd, marker, ours) == winreg.OwnerUs
}

// Register writes the identity-derived ProgID, Capabilities and RegisteredApplications values (10), which list the app in
// Settings > Default apps. The app never writes UserChoice (PLAT-065): when another app is the user's choice, the user
// picks Dringg Phone in Settings (SystemSettingsURI).
//
// The registered command is `"<exe>" --open-link "%1"` (see winreg.OpenCommand: a security deviation from Rust, F9).
//
// DEVIATION (PLAT-062, PLAT-059, Rust "open question" 16): Rust also wrote the bare scheme classes
// `Software\Classes\sip|sips|tel` unconditionally. Those names are the same for every identity and every other app, so a
// development build would overwrite the production app's (or anybody's) handler. Here they are written ONLY by the
// production identity, per scheme, and ONLY when the class KEY does not exist (a class that uses only a key default or
// DelegateExecute is still another app's) or is already ours: it carries our owner marker (a self-install at another
// executable path is updated) or, without a marker (the Rust app's registrations), its command equals the open command of our
// own ProgID as read BEFORE this call writes it, or the command of the executable now running. Another app's class is never
// replaced.
//
// Blocking: a few registry writes; call from a worker.
func (w *windows) Register() (Status, error) {
	if w.reg == nil {
		return Status{Kind: Unsupported}, ErrUnsupported
	}
	// Decide FIRST, from what is in the registry now: the ProgID write below replaces the very command that identifies an
	// earlier install of ours at another path.
	ours := w.ours()
	var write [3]bool
	for i, s := range links.AllSchemes {
		write[i] = !w.reg.KeyExists(winreg.SchemeClassKey(s)) || w.classIsOurs(ours, s)
	}
	for _, v := range winreg.ProgIDValues(w.id, w.exe) {
		if err := w.reg.WriteString(v.Key, v.Name, v.Data); err != nil {
			return w.Status(), fmt.Errorf("cannot write %s: %w", v.Key, err)
		}
	}
	if w.id.IsProduction() {
		all := winreg.SchemeKeyValues(w.id, w.exe)
		const perScheme = 5
		for i := range links.AllSchemes {
			if !write[i] {
				continue // another application's: left as it is
			}
			for _, v := range all[i*perScheme : i*perScheme+perScheme] {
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
