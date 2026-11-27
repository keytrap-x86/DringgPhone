package desktopfile

import (
	"fmt"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/links"
)

// StartInTrayFlag is passed by the autostart entry: start without a window when a tray exists.
const StartInTrayFlag = "--start-in-tray"

// OwnerKey marks files this app wrote (removal and overwriting only touch files carrying our id).
const OwnerKey = "X-Dringg-AppId"

// DesktopFileName is `<app id>.desktop`: `org.dringg.phone.mygo.dev.desktop` for the MyGo development identity,
// `org.dringg.phone.desktop.desktop` for the production Rust app.
func DesktopFileName(id platform.AppIdentity) string { return id.AppID() + ".desktop" }

// DisplayName is "Dringg Phone" for either release app, or "Dringg Phone (<id>)" for development/custom ids.
func DisplayName(id platform.AppIdentity) string {
	if id.IsProduction() || strings.EqualFold(id.AppID(), platform.MyGoReleaseAppID) {
		return "Dringg Phone"
	}
	return "Dringg Phone (" + id.AppID() + ")"
}

func needsQuotes(arg string) bool {
	if arg == "" {
		return true
	}
	for _, c := range arg {
		if unicode.IsSpace(c) || strings.ContainsRune("\"'\\><~|&;$*?#()`", c) {
			return true
		}
	}
	return false
}

// ExecArg is one Exec argument before the string-value escaping (Desktop Entry Specification 1.5, "The Exec key"): `%`
// is doubled; an argument with a reserved character is double-quoted with `"`, “ ` “, `$` and `\` escaped.
func ExecArg(arg string) string {
	arg = strings.ReplaceAll(arg, "%", "%%")
	if !needsQuotes(arg) {
		return arg
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range arg {
		if c == '"' || c == '`' || c == '$' || c == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	b.WriteByte('"')
	return b.String()
}

// ExecValue is the `Exec=` value as it appears in the file: quoted arguments, then string-value escaping (`\` -> `\\`),
// then extra (field codes such as `%u`, which are not escaped).
func ExecValue(program string, args []string, extra string) string {
	parts := []string{ExecArg(program)}
	for _, a := range args {
		parts = append(parts, ExecArg(a))
	}
	line := strings.ReplaceAll(strings.Join(parts, " "), `\`, `\\`)
	if extra != "" {
		line += " " + extra
	}
	return line
}

// isLineBreak is a control character or a Unicode line/paragraph separator (U+2028, U+2029; U+0085 is a control).
func isLineBreak(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) }

func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if isLineBreak(r) {
			return ' '
		}
		return r
	}, s)
}

// SchemeMimes are the MIME types of the call-link schemes (PLAT-047).
func SchemeMimes() []string {
	out := make([]string, 0, len(links.AllSchemes))
	for _, s := range links.AllSchemes {
		out = append(out, "x-scheme-handler/"+s.String())
	}
	return out
}

// HandlerEntry is the launcher and call-link handler entry. Registering supported schemes here does not change their
// defaults. exe must have passed ValidateExe (no control characters).
//
// SECURITY DEVIATION (F9, differs from the Rust app, which registered `Exec=<exe> %u`): the command is
// `Exec=<exe> --open-link %u`. Everything after `--open-link` is data: the app reads its command line only through
// links.ParseInvocation, which honours no flag in a link launch. Affected inventory rows: the desktop-entry Exec line of the
// launcher / call-link handler (PLAT-047/048 and the exact-text rows that quote it).
//
// StartupWMClass is the executable's file name, not the app id (DEVIATION from the Rust app, which set the GTK/winit app id to
// the id and wrote `StartupWMClass=<id>`): MyGo's GTK window takes its WM_CLASS and Wayland app id from the executable's base
// name (g_set_prgname(Base(exe))), and the class must equal that for the launcher entry to group the window.
func HandlerEntry(id platform.AppIdentity, exe string) string {
	var mimes strings.Builder
	for _, m := range SchemeMimes() {
		mimes.WriteString(m + ";")
	}
	return fmt.Sprintf("[Desktop Entry]\nType=Application\nVersion=1.5\nName=%s\nComment=Open sip:, sips: and tel: links in Dringg Phone\nExec=%s\nIcon=%s\nTerminal=false\nCategories=Network;Telephony;\nStartupWMClass=%s\nMimeType=%s\n%s=%s\n",
		oneLine(DisplayName(id)), ExecValue(exe, []string{links.OpenLinkFlag}, "%u"), id.AppID(), oneLine(path.Base(exe)), mimes.String(), OwnerKey, id.AppID())
}

// AutostartEntry is the autostart entry (XDG Autostart Specification).
func AutostartEntry(id platform.AppIdentity, exe string) string {
	return fmt.Sprintf("[Desktop Entry]\nType=Application\nVersion=1.5\nName=%s\nComment=Start Dringg Phone in the tray when you sign in\nExec=%s\nIcon=%s\nTerminal=false\nNoDisplay=true\nX-GNOME-Autostart-enabled=true\n%s=%s\n",
		oneLine(DisplayName(id)), ExecValue(exe, []string{StartInTrayFlag}, ""), id.AppID(), OwnerKey, id.AppID())
}

// ValidateExe refuses what must never reach an Exec line: an empty or non-absolute path (Linux paths start with `/`)
// and control characters or Unicode line / paragraph separators (U+2028, U+2029: a newline would inject extra keys into the
// file; some readers treat the separators as line ends), and invalid UTF-8. DEVIATION: Rust did not check (PLAT-050).
func ValidateExe(exe string) error {
	if exe == "" || !strings.HasPrefix(exe, "/") {
		return fmt.Errorf("executable path %q is not absolute", exe)
	}
	if !utf8.ValidString(exe) {
		return fmt.Errorf("executable path is not valid UTF-8")
	}
	for _, c := range exe {
		if isLineBreak(c) {
			return fmt.Errorf("executable path contains a control character or a line separator")
		}
	}
	return nil
}

// splitLines is Rust str::lines: split at "\n", a trailing "\r" removed from each line, no empty last element.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

// EntryValue is the value of key in the `[Desktop Entry]` group (first occurrence).
func EntryValue(text, key string) (string, bool) {
	in := false
	for _, line := range splitLines(text) {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "[") {
			in = l == "[Desktop Entry]"
			continue
		}
		if in {
			if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == key {
				return strings.TrimSpace(v), true
			}
		}
	}
	return "", false
}

// Owned reports whether text carries our owner marker.
func Owned(text string, id platform.AppIdentity) bool {
	v, ok := EntryValue(text, OwnerKey)
	return ok && v == id.AppID()
}

// AutostartActive: an autostart file as found on disk is active when it is not `Hidden=true` and not
// `X-GNOME-Autostart-enabled=false`.
func AutostartActive(text string) bool {
	h, _ := EntryValue(text, "Hidden")
	g, _ := EntryValue(text, "X-GNOME-Autostart-enabled")
	return h != "true" && g != "false"
}

// MimeappsDefault is the first non-empty desktop id `[Default Applications]` lists for mime (PLAT-054).
func MimeappsDefault(text, mime string) (string, bool) {
	in := false
	for _, line := range splitLines(text) {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "[") {
			in = l == "[Default Applications]"
			continue
		}
		if in {
			if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == mime {
				for _, p := range strings.Split(v, ";") {
					if p = strings.TrimSpace(p); p != "" {
						return p, true
					}
				}
				return "", false
			}
		}
	}
	return "", false
}

// MimeappsWithDefaults is mimeapps.list text with desktopID as the default for every mime: other lines and groups kept as
// they were (comments, order), the first occurrence of a key rewritten, duplicates dropped, missing keys added at the end
// of the group, the `[Default Applications]` group created when missing (PLAT-053).
func MimeappsWithDefaults(text string, mimes []string, desktopID string) string {
	var out []string
	in, found := false, false
	done := make([]bool, len(mimes))
	flush := func() {
		for i, m := range mimes {
			if !done[i] {
				out = append(out, m+"="+desktopID+";")
				done[i] = true
			}
		}
	}
	for _, line := range splitLines(text) {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "[") {
			if in {
				flush()
			}
			in = l == "[Default Applications]"
			found = found || in
			out = append(out, line)
			continue
		}
		if in {
			if k, _, ok := strings.Cut(l, "="); ok {
				k = strings.TrimSpace(k)
				idx := -1
				for i, m := range mimes {
					if m == k {
						idx = i
						break
					}
				}
				if idx >= 0 {
					if !done[idx] {
						out = append(out, mimes[idx]+"="+desktopID+";")
						done[idx] = true
					}
					continue
				}
			}
		}
		out = append(out, line)
	}
	if in {
		flush()
	}
	if !found {
		if n := len(out); n > 0 && strings.TrimSpace(out[n-1]) != "" {
			out = append(out, "")
		}
		out = append(out, "[Default Applications]")
		flush()
	}
	return strings.Join(out, "\n") + "\n"
}

// MimeappsWithoutDefaults removes desktopID from the `[Default Applications]` values of mimes (NEW, no Rust equivalent):
// a line whose only entry is desktopID disappears, other entries of the line stay, other keys, groups and comments are kept.
func MimeappsWithoutDefaults(text string, mimes []string, desktopID string) string {
	var out []string
	in := false
	for _, line := range splitLines(text) {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "[") {
			in = l == "[Default Applications]"
			out = append(out, line)
			continue
		}
		if in {
			if k, v, ok := strings.Cut(l, "="); ok {
				k = strings.TrimSpace(k)
				for _, m := range mimes {
					if m != k {
						continue
					}
					var keep []string
					for _, p := range strings.Split(v, ";") {
						if p = strings.TrimSpace(p); p != "" && p != desktopID {
							keep = append(keep, p)
						}
					}
					if len(keep) > 0 {
						out = append(out, k+"="+strings.Join(keep, ";")+";")
					}
					goto next
				}
			}
		}
		out = append(out, line)
	next:
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}
