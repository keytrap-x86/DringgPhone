package desktopfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func ident(id string) platform.AppIdentity { return platform.NewAppIdentity(domain.Some(id)) }
func dev() platform.AppIdentity            { return ident("org.dringg.phone.desktop.dev") }

var iconBytes = []byte("\x89PNG fake icon bytes")

func eq(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// Rust: fsutil.rs::atomic_write_replaces_and_leaves_no_temp_file
// Parity rows: PLAT-204.
func TestAtomicWriteReplacesAndLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a", "b.txt")
	if err := WriteAtomic(p, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(p, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	eq(t, string(b), "two")
	ents, _ := os.ReadDir(filepath.Join(dir, "a"))
	if len(ents) != 1 {
		t.Errorf("%d entries", len(ents))
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", st.Mode())
	}
}

// Rust: desktop_entry.rs::exec_quoting_table
// Parity rows: PLAT-051.
func TestExecQuotingTable(t *testing.T) {
	rows := [][2]string{
		{"/usr/bin/dringg-desktop", "/usr/bin/dringg-desktop"},
		{"/opt/Dringg Phone/dringg-desktop", "\"/opt/Dringg Phone/dringg-desktop\""},
		{"/opt/a\"b/x", "\"/opt/a\\\"b/x\""},
		{"/opt/$HOME/x", "\"/opt/\\$HOME/x\""},
		{"/opt/100%/x", "/opt/100%%/x"},
		{"", "\"\""},
	}
	for _, r := range rows {
		eq(t, ExecArg(r[0]), r[1])
	}
	eq(t, ExecValue("/opt/a\"b/x", []string{"--start-in-tray"}, ""), "\"/opt/a\\\\\"b/x\" --start-in-tray")
	eq(t, ExecValue("/opt/Dringg Phone/dringg-desktop", nil, "%u"), "\"/opt/Dringg Phone/dringg-desktop\" %u")
}

// Rust: desktop_entry.rs::handler_entry_exact_text
func TestHandlerEntryExactText(t *testing.T) {
	eq(t, HandlerEntry(dev(), "/home/u/My Apps/dringg-desktop"),
		"[Desktop Entry]\nType=Application\nVersion=1.5\nName=Dringg Phone (org.dringg.phone.desktop.dev)\nComment=Open sip:, sips: and tel: links in Dringg Phone\nExec=\"/home/u/My Apps/dringg-desktop\" --open-link %u\nIcon=org.dringg.phone.desktop.dev\nTerminal=false\nCategories=Network;Telephony;\nStartupWMClass=dringg-desktop\nMimeType=x-scheme-handler/sip;x-scheme-handler/sips;x-scheme-handler/tel;\nX-Dringg-AppId=org.dringg.phone.desktop.dev\n")
	eq(t, DesktopFileName(dev()), "org.dringg.phone.desktop.dev.desktop")
	eq(t, DesktopFileName(platform.ProductionIdentity()), "org.dringg.phone.desktop.desktop")
	if !strings.Contains(HandlerEntry(platform.ProductionIdentity(), "/x"), "\nName=Dringg Phone\n") {
		t.Error("production name")
	}
}

// Rust: desktop_entry.rs::autostart_entry_exact_text_and_state
// Parity rows: PLAT-069.
func TestAutostartEntryExactTextAndState(t *testing.T) {
	txt := AutostartEntry(platform.ProductionIdentity(), "/usr/bin/dringg-desktop")
	eq(t, txt, "[Desktop Entry]\nType=Application\nVersion=1.5\nName=Dringg Phone\nComment=Start Dringg Phone in the tray when you sign in\nExec=/usr/bin/dringg-desktop --start-in-tray\nIcon=org.dringg.phone.desktop\nTerminal=false\nNoDisplay=true\nX-GNOME-Autostart-enabled=true\nX-Dringg-AppId=org.dringg.phone.desktop\n")
	if !AutostartActive(txt) {
		t.Error("active")
	}
	if AutostartActive(txt + "Hidden=true\n") {
		t.Error("hidden")
	}
	if AutostartActive(strings.Replace(txt, "X-GNOME-Autostart-enabled=true", "X-GNOME-Autostart-enabled=false", 1)) {
		t.Error("gnome disabled")
	}
	if v, _ := EntryValue(txt, OwnerKey); v != "org.dringg.phone.desktop" {
		t.Error(v)
	}
	if _, ok := EntryValue("[Other]\nHidden=true\n", "Hidden"); ok {
		t.Error("other groups are ignored")
	}
}

// Rust: desktop_entry.rs::mimeapps_editing
// Parity rows: PLAT-047, PLAT-053, PLAT-054.
func TestMimeappsEditing(t *testing.T) {
	mimes := SchemeMimes()
	eq(t, MimeappsWithDefaults("", mimes, "a.desktop"), "[Default Applications]\nx-scheme-handler/sip=a.desktop;\nx-scheme-handler/sips=a.desktop;\nx-scheme-handler/tel=a.desktop;\n")
	existing := "[Added Associations]\ntext/plain=gedit.desktop;\n\n[Default Applications]\nx-scheme-handler/tel=other.desktop;\ntext/html=firefox.desktop;\n[Removed Associations]\nimage/png=x.desktop;\n"
	out := MimeappsWithDefaults(existing, mimes, "a.desktop")
	eq(t, out, "[Added Associations]\ntext/plain=gedit.desktop;\n\n[Default Applications]\nx-scheme-handler/tel=a.desktop;\ntext/html=firefox.desktop;\nx-scheme-handler/sip=a.desktop;\nx-scheme-handler/sips=a.desktop;\n[Removed Associations]\nimage/png=x.desktop;\n")
	if v, _ := MimeappsDefault(out, "x-scheme-handler/tel"); v != "a.desktop" {
		t.Error(v)
	}
	if v, _ := MimeappsDefault(existing, "x-scheme-handler/tel"); v != "other.desktop" {
		t.Error(v)
	}
	if _, ok := MimeappsDefault(existing, "x-scheme-handler/sip"); ok {
		t.Error("sip unset")
	}
	if _, ok := MimeappsDefault("[Added Associations]\nx-scheme-handler/sip=z.desktop;\n", "x-scheme-handler/sip"); ok {
		t.Error("other group")
	}
	eq(t, MimeappsWithDefaults(out, mimes, "a.desktop"), out) // idempotent
}

// Rust: desktop_entry.rs::control_characters_never_reach_the_file
// Parity rows: PLAT-052.
func TestControlCharactersNeverReachTheFile(t *testing.T) {
	evil := ident("x\ny")
	if strings.Contains(HandlerEntry(evil, "/x"), "x\ny") {
		t.Error("newline in file")
	}
	if oneLine("a\nb\rc\x00d") != "a b c d" {
		t.Error("oneLine")
	}
}

// Rust: linux_desktop.rs::installs_matching_launcher_and_icon_without_changing_mime_defaults
// Parity rows: PLAT-203, PLAT-206, PLAT-208, PLAT-209.
func TestInstallsMatchingLauncherAndIconWithoutChangingMimeDefaults(t *testing.T) {
	dir := t.TempDir()
	id := ident("org.dringg.phone.desktop.icon-test")
	h := Handler{Identity: id, Exe: "/opt/Dringg Phone/dringg-desktop", DataHome: dir, ConfigHome: dir}
	desktop := filepath.Join(dir, "applications", DesktopFileName(id))
	theme := filepath.Join(dir, "icons/hicolor")
	icon := filepath.Join(theme, "256x256/apps", id.AppID()+".png")
	os.MkdirAll(filepath.Dir(icon), 0o755)
	old := time.Unix(1_000_000, 0)
	os.Chtimes(theme, old, old)
	defaults := filepath.Join(dir, "mimeapps.list")
	const defText = "[Default Applications]\nx-scheme-handler/tel=other.desktop;\n"
	os.WriteFile(defaults, []byte(defText), 0o644)
	mt := func() time.Time { st, _ := os.Stat(theme); return st.ModTime() }

	if err := h.Install(iconBytes); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(desktop)
	if v, _ := EntryValue(string(b), "Icon"); v != id.AppID() {
		t.Error(v)
	}
	// MyGo's WM class is the executable's base name (see HandlerEntry), not the app id.
	if v, _ := EntryValue(string(b), "StartupWMClass"); v != "dringg-desktop" {
		t.Error(v)
	}
	if got, _ := os.ReadFile(icon); string(got) != string(iconBytes) {
		t.Error("icon")
	}
	if !mt().After(old) {
		t.Error("theme mtime not refreshed")
	}
	if got, _ := os.ReadFile(defaults); string(got) != defText {
		t.Error("mime defaults changed")
	}
	os.Chtimes(theme, old, old)
	if err := h.Install(iconBytes); err != nil {
		t.Fatal(err)
	}
	if !mt().Equal(old) {
		t.Error("unchanged icon must not invalidate the cache")
	}
	os.WriteFile(icon, []byte("old icon"), 0o644)
	if err := h.Install(iconBytes); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(icon); string(got) != string(iconBytes) {
		t.Error("icon not replaced")
	}
	if !mt().After(old) {
		t.Error("replaced icon must invalidate the cache")
	}
	const foreign = "[Desktop Entry]\nName=Someone else's launcher\n"
	os.WriteFile(desktop, []byte(foreign), 0o644)
	h2 := h
	h2.Exe = "/x"
	if err := h2.Install(iconBytes); err == nil {
		t.Error("foreign file accepted")
	}
	if got, _ := os.ReadFile(desktop); string(got) != foreign {
		t.Error("foreign file changed")
	}
}

// new (no Rust test): parity-gaps D7, asymmetry 2: Register has the same owner check as Install.
func TestRegisterNeverOverwritesAForeignDesktopFile(t *testing.T) {
	base := t.TempDir()
	h := Handler{Identity: dev(), Exe: "/usr/bin/dringg", DataHome: filepath.Join(base, "data"), ConfigHome: filepath.Join(base, "config")}
	p, _ := h.DesktopPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	const foreign = "[Desktop Entry]\nName=Foreign\n"
	os.WriteFile(p, []byte(foreign), 0o644)
	err := h.Register()
	if err == nil || !strings.Contains(err.Error(), ErrForeignFile.Error()) {
		t.Fatalf("err %v", err)
	}
	if got, _ := os.ReadFile(p); string(got) != foreign {
		t.Error("overwritten")
	}
	if _, err := os.Stat(filepath.Join(base, "config", "mimeapps.list")); err == nil {
		t.Error("mimeapps written although the desktop file was refused")
	}
	if err := h.Unregister(); err == nil {
		t.Error("foreign file removed")
	}
	if _, err := os.Stat(p); err != nil {
		t.Error("foreign file gone")
	}
}

// Rust: url_handler.rs::linux_registration_round_trip (registration part; the status part is in urlhandler)
// Parity rows: PLAT-048, PLAT-203.
func TestLinuxRegistrationRoundTrip(t *testing.T) {
	base := t.TempDir()
	data, config := filepath.Join(base, "data"), filepath.Join(base, "config")
	os.MkdirAll(config, 0o755)
	os.WriteFile(filepath.Join(config, "mimeapps.list"), []byte("[Default Applications]\nx-scheme-handler/tel=other.desktop;\ntext/html=firefox.desktop;\n"), 0o644)
	h := Handler{Identity: dev(), Exe: "/usr/bin/dringg-desktop", DataHome: data, ConfigHome: config}
	if got := h.Default("x-scheme-handler/tel"); got != "other.desktop" {
		t.Error(got)
	}
	if h.Installed() {
		t.Error("installed before register")
	}
	if err := h.Register(); err != nil {
		t.Fatal(err)
	}
	e, _ := os.ReadFile(filepath.Join(data, "applications/org.dringg.phone.desktop.dev.desktop"))
	if !strings.Contains(string(e), "Exec=/usr/bin/dringg-desktop --open-link %u\n") {
		t.Error(string(e))
	}
	l, _ := os.ReadFile(filepath.Join(config, "mimeapps.list"))
	if !strings.Contains(string(l), "text/html=firefox.desktop;") {
		t.Errorf("other defaults kept: %s", l)
	}
	if got := h.Default("x-scheme-handler/tel"); got != "org.dringg.phone.desktop.dev.desktop" || !h.Installed() {
		t.Error(got)
	}
	// idempotent: a second Register leaves both files byte-identical
	if err := h.Register(); err != nil {
		t.Fatal(err)
	}
	l2, _ := os.ReadFile(filepath.Join(config, "mimeapps.list"))
	if string(l2) != string(l) {
		t.Error("not idempotent")
	}
}

// new (no Rust test): Unregister removes only what is ours; other defaults and other groups stay.
func TestUnregisterRemovesOnlyOurDefaults(t *testing.T) {
	base := t.TempDir()
	h := Handler{Identity: dev(), Exe: "/usr/bin/dringg", DataHome: filepath.Join(base, "d"), ConfigHome: filepath.Join(base, "c")}
	ours := DesktopFileName(h.Identity)
	os.MkdirAll(h.ConfigHome, 0o755)
	list := "# comment\n[Added Associations]\nx-scheme-handler/tel=" + ours + ";\n\n[Default Applications]\nx-scheme-handler/sip=" + ours + ";\nx-scheme-handler/tel=" + ours + ";shared.desktop;\nx-scheme-handler/sips=other.desktop;\ntext/html=firefox.desktop;\n"
	os.WriteFile(filepath.Join(h.ConfigHome, "mimeapps.list"), []byte(list), 0o644)
	if err := h.Register(); err != nil {
		t.Fatal(err)
	}
	if err := h.Unregister(); err != nil {
		t.Fatal(err)
	}
	if h.Installed() {
		t.Error("desktop file left")
	}
	got, _ := os.ReadFile(filepath.Join(h.ConfigHome, "mimeapps.list"))
	for _, mm := range SchemeMimes() {
		if v, _ := MimeappsDefault(string(got), mm); v == ours {
			t.Errorf("our id left as default of %s:\n%s", mm, got)
		}
	}
	for _, want := range []string{"# comment\n", "text/html=firefox.desktop;", "[Added Associations]\nx-scheme-handler/tel=" + ours + ";"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("lost %q:\n%s", want, got)
		}
	}
	if _, ok := MimeappsDefault(string(got), "x-scheme-handler/sip"); ok {
		t.Error("sip default left")
	}
	// idempotent, and fine when nothing exists
	if err := h.Unregister(); err != nil {
		t.Fatal(err)
	}
	h2 := Handler{Identity: dev(), DataHome: filepath.Join(base, "none"), ConfigHome: filepath.Join(base, "none2")}
	if err := h2.Unregister(); err != nil {
		t.Fatal(err)
	}
}

// new (no Rust test): mimeapps.list edge cases: missing file, other default, comments, CRLF, order, duplicates, a
// symlinked file stays a symlink, an unreadable file is an error (Rust: treated as empty).
// Parity rows: PLAT-053, PLAT-054.
func TestMimeappsEdgeCases(t *testing.T) {
	m := SchemeMimes()
	// comments and blank lines and other groups keep their place
	in := "# top\n\n[Default Applications]\n# note\nx-scheme-handler/sip=old.desktop;\nx-scheme-handler/sip=dup.desktop;\n\n[Zeta]\na=b\n[Alpha]\nc=d\n"
	eq(t, MimeappsWithDefaults(in, m, "n.desktop"),
		"# top\n\n[Default Applications]\n# note\nx-scheme-handler/sip=n.desktop;\n\nx-scheme-handler/sips=n.desktop;\nx-scheme-handler/tel=n.desktop;\n[Zeta]\na=b\n[Alpha]\nc=d\n")
	// no trailing newline, CRLF input
	eq(t, MimeappsWithDefaults("[Default Applications]\r\ntext/x=y;", m[:1], "n.desktop"), "[Default Applications]\ntext/x=y;\nx-scheme-handler/sip=n.desktop;\n")
	// only other groups: new group appended after a blank line
	eq(t, MimeappsWithDefaults("[Added Associations]\na=b;\n", m[2:], "n.desktop"), "[Added Associations]\na=b;\n\n[Default Applications]\nx-scheme-handler/tel=n.desktop;\n")
	// a default list with several entries: first non-empty one counts
	if v, _ := MimeappsDefault("[Default Applications]\nx-scheme-handler/tel=;  ;b.desktop;c.desktop;\n", m[2]); v != "b.desktop" {
		t.Error(v)
	}

	base := t.TempDir()
	h := Handler{Identity: dev(), Exe: "/usr/bin/x", DataHome: filepath.Join(base, "d"), ConfigHome: filepath.Join(base, "c")}
	os.MkdirAll(h.ConfigHome, 0o755)
	real := filepath.Join(base, "dotfiles-mimeapps")
	os.WriteFile(real, []byte("[Default Applications]\ntext/html=ff.desktop;\n"), 0o644)
	link := filepath.Join(h.ConfigHome, "mimeapps.list")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks")
	}
	if err := h.Register(); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Error("symlink replaced by a regular file")
	}
	if b, _ := os.ReadFile(real); !strings.Contains(string(b), "x-scheme-handler/tel="+DesktopFileName(h.Identity)) {
		t.Errorf("target not updated: %s", b)
	}
	// unreadable (a directory in place of the file): error, nothing replaced
	h3 := Handler{Identity: dev(), Exe: "/usr/bin/x", DataHome: filepath.Join(base, "d3"), ConfigHome: filepath.Join(base, "c3")}
	os.MkdirAll(filepath.Join(h3.ConfigHome, "mimeapps.list"), 0o755)
	if err := h3.Register(); err == nil {
		t.Error("unreadable mimeapps.list accepted")
	}
}

// new (no Rust test): XDG rules: relative and empty values are rejected (fsutil.rs), HOME fallback, absent HOME.
// Parity rows: PLAT-201, PLAT-202.
func TestXDGFolderRules(t *testing.T) {
	env := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	cases := []struct {
		env    map[string]string
		cfg    string
		cfgOK  bool
		data   string
		dataOK bool
	}{
		{map[string]string{"XDG_CONFIG_HOME": "/x/c", "XDG_DATA_HOME": "/x/d", "HOME": "/h"}, "/x/c", true, "/x/d", true},
		{map[string]string{"HOME": "/h"}, "/h/.config", true, "/h/.local/share", true},
		{map[string]string{"XDG_CONFIG_HOME": "", "XDG_DATA_HOME": "", "HOME": "/h"}, "/h/.config", true, "/h/.local/share", true},
		{map[string]string{"XDG_CONFIG_HOME": "rel/c", "XDG_DATA_HOME": "./d", "HOME": "/h"}, "/h/.config", true, "/h/.local/share", true},
		{map[string]string{"XDG_CONFIG_HOME": "rel", "HOME": "relhome"}, "", false, "", false},
		{map[string]string{}, "", false, "", false},
	}
	for i, c := range cases {
		cfg, ok := XDGConfigHome(env(c.env))
		data, ok2 := XDGDataHome(env(c.env))
		if cfg != c.cfg || ok != c.cfgOK || data != c.data || ok2 != c.dataOK {
			t.Errorf("case %d: %q %v %q %v", i, cfg, ok, data, ok2)
		}
	}
	if _, ok := XDGConfigHome(nil); ok {
		t.Error("nil lookup")
	}
	h := Handler{Identity: dev(), Exe: "/x"}
	if err := h.Register(); err != ErrNoXDGData {
		t.Error(err)
	}
	h.DataHome = t.TempDir()
	if err := h.Register(); err != ErrNoXDGConfig {
		t.Error(err)
	}
}

// new (no Rust test): the Exec path can never inject keys into the file.
func TestValidateExe(t *testing.T) {
	for _, bad := range []string{"", "relative/x", "/x\nX-Evil=1", "/x\rY", "/x\x00", "/x\u2028X-Evil=1", "/x\u2029y", "/x\u0085y", "/x\xffy"} {
		if ValidateExe(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
		h := Handler{Identity: dev(), Exe: bad, DataHome: t.TempDir(), ConfigHome: t.TempDir()}
		if h.Register() == nil || h.Install(nil) == nil {
			t.Errorf("%q registered", bad)
		}
	}
	if ValidateExe("/opt/My App/x") != nil {
		t.Error("valid")
	}
}

// new (no Rust test): no generated name equals a production name; the MyGo development identity is not a production id.
func TestNamesNeverEqualProductionNames(t *testing.T) {
	mygo := ident(platform.MyGoDevAppID)
	for _, prod := range []platform.AppIdentity{platform.ProductionIdentity(), ident("org.dringg.phone")} {
		if DesktopFileName(mygo) == DesktopFileName(prod) || DisplayName(mygo) == DisplayName(prod) {
			t.Errorf("collision with %s", prod.AppID())
		}
		for _, k := range []string{"Icon", OwnerKey} {
			a, _ := EntryValue(HandlerEntry(mygo, "/x"), k)
			b, _ := EntryValue(HandlerEntry(prod, "/x"), k)
			if a == b {
				t.Errorf("%s equal", k)
			}
		}
	}
	if DesktopFileName(mygo) != "org.dringg.phone.mygo.dev.desktop" {
		t.Error(DesktopFileName(mygo))
	}
	// the owner check also protects against a production file: our dev handler never takes over the production launcher
	base := t.TempDir()
	prodH := Handler{Identity: platform.ProductionIdentity(), Exe: "/usr/bin/prod", DataHome: base, ConfigHome: base}
	if err := prodH.Install(nil); err != nil {
		t.Fatal(err)
	}
	pp, _ := prodH.DesktopPath()
	devH := Handler{Identity: mygo, Exe: "/usr/bin/dev", DataHome: base, ConfigHome: base}
	if err := devH.Register(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(pp); !strings.Contains(string(b), "Exec=/usr/bin/prod --open-link %u") {
		t.Error("production launcher changed")
	}
}

func newHandler(t *testing.T) (Handler, string, string) {
	t.Helper()
	base := t.TempDir()
	h := Handler{Identity: dev(), Exe: "/usr/bin/dringg-desktop", DataHome: filepath.Join(base, "data"), ConfigHome: filepath.Join(base, "config")}
	if err := os.MkdirAll(h.ConfigHome, 0o755); err != nil {
		t.Fatal(err)
	}
	d, _ := h.DesktopPath()
	m, _ := h.MimeappsPath()
	return h, d, m
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// new (F7): an unreadable mimeapps.list writes NOTHING (the old code wrote the desktop file first).
func TestRegisterWritesNothingWhenMimeappsIsUnreadable(t *testing.T) {
	h, desktop, mime := newHandler(t)
	if err := os.Mkdir(mime, 0o755); err != nil { // a directory cannot be read as a file, as root too
		t.Fatal(err)
	}
	if err := h.Register(); err == nil {
		t.Fatal("registered")
	}
	if exists(desktop) {
		t.Error("the desktop file was written")
	}
	if exists(filepath.Join(h.DataHome)) {
		t.Error("the data folder was created")
	}
	// the same for a dangling symlink
	os.Remove(mime)
	os.Symlink(filepath.Join(h.ConfigHome, "nowhere"), mime)
	if err := h.Register(); !errors.Is(err, ErrDanglingSymlink) || exists(desktop) {
		t.Errorf("dangling: %v", err)
	}
}

// new (F7): Unregister with an unreadable list keeps our desktop file.
func TestUnregisterKeepsTheDesktopFileWhenMimeappsIsUnreadable(t *testing.T) {
	h, desktop, mime := newHandler(t)
	if err := h.Register(); err != nil {
		t.Fatal(err)
	}
	os.Remove(mime)
	os.Mkdir(mime, 0o755)
	if err := h.Unregister(); err == nil {
		t.Fatal("unregistered")
	}
	if !exists(desktop) {
		t.Error("the desktop file was removed")
	}
}

// new (F7): a failing last step puts the previous state back.
func TestRegisterRollsTheDesktopFileBack(t *testing.T) {
	h, desktop, mime := newHandler(t)
	os.WriteFile(mime, []byte("[Default Applications]\n"), 0o644)
	n := 0
	beforeRenameHook = func(path string) { // only the mimeapps rewrite is disturbed, differently each time
		if path == mime {
			n++
			os.WriteFile(mime, []byte("[Default Applications]\nx=y;\n"+strings.Repeat("z", n)+"\n"), 0o644)
		}
	}
	defer func() { beforeRenameHook = nil }()
	if err := h.Register(); !errors.Is(err, ErrConcurrentModification) {
		t.Fatalf("%v", err)
	}
	if exists(desktop) {
		t.Error("the new desktop file stayed")
	}
}

// new (F8): the file mode and CRLF line ends are preserved.
func TestMimeappsKeepsModeAndLineEnds(t *testing.T) {
	h, _, mime := newHandler(t)
	os.WriteFile(mime, []byte("# c\r\n[Default Applications]\r\ntext/html=firefox.desktop;\r\n"), 0o600)
	os.Chmod(mime, 0o600)
	if err := h.Register(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(mime)
	want := "# c\r\n[Default Applications]\r\ntext/html=firefox.desktop;\r\nx-scheme-handler/sip=" + DesktopFileName(h.Identity) + ";\r\n"
	if !strings.HasPrefix(string(b), want) || strings.Contains(strings.ReplaceAll(string(b), "\r\n", ""), "\n") {
		t.Errorf("%q", b)
	}
	if st, _ := os.Stat(mime); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}
	// unregister keeps both too
	if err := h.Unregister(); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(mime)
	if string(b) != "# c\r\n[Default Applications]\r\ntext/html=firefox.desktop;\r\n" {
		t.Errorf("%q", b)
	}
	if st, _ := os.Stat(mime); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}
	// LF files and a new file: LF, 0644
	os.Remove(mime)
	if err := h.Register(); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(mime)
	if strings.Contains(string(b), "\r") {
		t.Errorf("%q", b)
	}
	if st, _ := os.Stat(mime); st.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", st.Mode())
	}
}

// new (F8): a symlink to a real file is written through; a dangling one is refused and stays a symlink.
func TestMimeappsSymlinks(t *testing.T) {
	h, _, mime := newHandler(t)
	real := filepath.Join(t.TempDir(), "dotfiles-mimeapps.list")
	os.WriteFile(real, []byte("[Default Applications]\ntext/html=a.desktop;\n"), 0o640)
	os.Symlink(real, mime)
	if err := h.Register(); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(mime); st.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced")
	}
	if b, _ := os.ReadFile(real); !strings.Contains(string(b), "x-scheme-handler/tel=") {
		t.Errorf("%q", b)
	}
	if st, _ := os.Stat(real); st.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", st.Mode())
	}
	h2, _, mime2 := newHandler(t)
	target := filepath.Join(h2.ConfigHome, "missing-target")
	os.Symlink(target, mime2)
	if err := h2.Register(); !errors.Is(err, ErrDanglingSymlink) {
		t.Fatalf("%v", err)
	}
	if st, err := os.Lstat(mime2); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Error("dangling symlink replaced")
	}
	if exists(target) {
		t.Error("target created")
	}
}

// new (F8): a change between read and rename is noticed: one retry, then a typed error; the other writer's content survives.
func TestMimeappsConcurrentModification(t *testing.T) {
	h, _, mime := newHandler(t)
	os.WriteFile(mime, []byte("[Default Applications]\ntext/html=a.desktop;\n"), 0o644)
	calls := 0
	beforeRenameHook = func(path string) {
		if path != mime {
			return
		}
		calls++
		if calls == 1 { // somebody else rewrites the list once: the retry reads it and succeeds
			os.WriteFile(mime, []byte("[Default Applications]\ntext/html=a.desktop;\ntext/plain=b.desktop;\n"), 0o644)
		}
	}
	defer func() { beforeRenameHook = nil }()
	if err := h.Register(); err != nil {
		t.Fatalf("one change: %v", err)
	}
	b, _ := os.ReadFile(mime)
	if !strings.Contains(string(b), "text/plain=b.desktop;") || !strings.Contains(string(b), "x-scheme-handler/sip=") || calls != 2 {
		t.Errorf("calls %d: %q", calls, b)
	}
	// changing on both attempts fails and leaves the other writer's file and no temporary file
	n := 0
	beforeRenameHook = func(path string) {
		if path == mime {
			n++
			os.WriteFile(mime, []byte(strings.Repeat("# other writer\n", n)), 0o644)
		}
	}
	os.WriteFile(mime, []byte("[Default Applications]\n"), 0o644)
	h.Unregister() // nothing of ours in it: nothing to rewrite, no hook call
	n = 0
	os.WriteFile(mime, []byte("[Default Applications]\ntext/html=a.desktop;\n"), 0o644)
	if err := h.Register(); !errors.Is(err, ErrConcurrentModification) {
		t.Fatalf("%v", err)
	}
	if got, _ := os.ReadFile(mime); !strings.HasPrefix(string(got), "# other writer\n") || strings.Contains(string(got), "x-scheme-handler") {
		t.Errorf("%q", got)
	}
	ents, _ := os.ReadDir(h.ConfigHome)
	if len(ents) != 1 {
		t.Errorf("leftover files: %v", ents)
	}
}
