package winreg

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/links"
)

func ident(id string) platform.AppIdentity { return platform.NewAppIdentity(domain.Some(id)) }

// Rust: registry_model.rs::quoting_table
// Parity rows: PLAT-066.
func TestQuotingTable(t *testing.T) {
	rows := [][2]string{
		{`C:\Program Files\Dringg\dringg-desktop.exe`, `"C:\Program Files\Dringg\dringg-desktop.exe"`},
		{`C:\x\`, `"C:\x\\"`},
		{`a"b`, `"a\"b"`},
		{`a\"b`, `"a\\\"b"`},
		{"%1", `"%1"`},
	}
	for _, r := range rows {
		if got := QuoteArg(r[0]); got != r[1] {
			t.Errorf("%s: %s", r[0], got)
		}
	}
	if got := CommandLine(`C:\Users\Ann Lee\AppData\Local\Dringg\dringg-desktop.exe`, "--start-in-tray"); got != `"C:\Users\Ann Lee\AppData\Local\Dringg\dringg-desktop.exe" "--start-in-tray"` {
		t.Error(got)
	}
}

// Rust: registry_model.rs::autostart_value_exact
// Parity rows: PLAT-075.
func TestAutostartValueExact(t *testing.T) {
	exe := `C:\Program Files\Dringg Phone\dringg-desktop.exe`
	want := Value{`Software\Microsoft\Windows\CurrentVersion\Run`, "Dringg Phone", `"C:\Program Files\Dringg Phone\dringg-desktop.exe" "--start-in-tray"`}
	if got := AutostartValue(platform.ProductionIdentity(), exe); got != want {
		t.Errorf("%+v", got)
	}
	if got := AutostartValue(ident("org.dringg.phone.desktop.dev"), exe).Name; got != "Dringg Phone (org.dringg.phone.desktop.dev)" {
		t.Error(got)
	}
	for _, c := range []struct {
		d       []byte
		enabled bool
		known   bool
	}{{[]byte{2, 0, 0}, true, true}, {[]byte{3, 0, 0}, false, true}, {[]byte{6}, true, true}, {nil, false, false}} {
		if e, k := StartupApproved(c.d); e != c.enabled || k != c.known {
			t.Errorf("%v: %v %v", c.d, e, k)
		}
	}
}

// Rust: registry_model.rs::url_handler_values_exact
// Parity rows: PLAT-067.
func TestURLHandlerValuesExact(t *testing.T) {
	exe := `C:\Program Files\Dringg Phone\dringg-desktop.exe`
	vals := URLHandlerValues(platform.ProductionIdentity(), exe)
	q := `"C:\Program Files\Dringg Phone\dringg-desktop.exe"`
	cmd := q + ` --open-link "%1"`
	find := func(key, name string) (string, bool) {
		for _, v := range vals {
			if v.Key == key && v.Name == name {
				return v.Data, true
			}
		}
		return "", false
	}
	chk := func(key, name, want string) {
		t.Helper()
		if got, ok := find(key, name); !ok || got != want {
			t.Errorf("%s\\%s: %q %v want %q", key, name, got, ok, want)
		}
	}
	chk(`Software\Classes\DringgPhoneDesktop.CallLink`, "", "Dringg Phone call link")
	chk(`Software\Classes\DringgPhoneDesktop.CallLink`, "URL Protocol", "")
	chk(`Software\Classes\DringgPhoneDesktop.CallLink\shell\open\command`, "", cmd)
	chk(`Software\Classes\DringgPhoneDesktop.CallLink\DefaultIcon`, "", q+",0")
	chk(`Software\DringgPhoneDesktop\Capabilities\URLAssociations`, "tel", "DringgPhoneDesktop.CallLink")
	chk(`Software\RegisteredApplications`, "Dringg Phone", `Software\DringgPhoneDesktop\Capabilities`)
	for _, s := range []string{"sip", "sips", "tel"} {
		chk(`Software\Classes\`+s+`\shell\open\command`, "", cmd)
		chk(`Software\Classes\`+s, "URL Protocol", "")
		chk(`Software\Classes\`+s, OwnerValueName, "org.dringg.phone.desktop")
	}
	if len(vals) != 6+3+1+3*5 || len(ProgIDValues(platform.ProductionIdentity(), exe)) != 10 || len(SchemeKeyValues(platform.ProductionIdentity(), exe)) != 15 {
		t.Errorf("count %d", len(vals))
	}
	for _, v := range vals {
		if strings.HasPrefix(v.Key, "HKEY") || strings.Contains(v.Key, "HKLM") {
			t.Errorf("not per user: %s", v.Key)
		}
	}
	d := ident("org.dringg.phone.desktop.dev")
	if ProgID(d) != "DringgPhoneDesktop.dev.CallLink" || CapabilitiesKey(d) != `Software\DringgPhoneDesktop.dev\Capabilities` {
		t.Error(ProgID(d), CapabilitiesKey(d))
	}
	if UserChoiceKey(links.SchemeTel) != `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\tel\UserChoice` {
		t.Error(UserChoiceKey(links.SchemeTel))
	}
}

// new (F9): the exact registered command strings; `--open-link` is unquoted, the link placeholder quoted.
func TestOpenCommandExact(t *testing.T) {
	if got := OpenCommand(`C:\Program Files\Dringg Phone\dringg-desktop.exe`); got != `"C:\Program Files\Dringg Phone\dringg-desktop.exe" --open-link "%1"` {
		t.Error(got)
	}
	if got := LegacyOpenCommand(`C:\x.exe`); got != `"C:\x.exe" "%1"` {
		t.Error(got)
	}
}

// Rust: registry_model.rs::scheme_owner_table (the signature changed with F10: a marker, not command equality, decides)
func TestSchemeOwnerTable(t *testing.T) {
	ours := Ours{ProgID: "DringgPhoneDesktop.CallLink", AppID: "org.dringg.phone.desktop", Commands: []string{`"C:\x.exe" --open-link "%1"`, `"C:\x.exe" "%1"`}}
	rows := []struct {
		choice, class, marker string
		want                  SchemeOwner
	}{
		{ours.ProgID, "", "", OwnerUs},
		{"dringgphonedesktop.calllink", "", "", OwnerUs},
		{"Skype.tel", ours.Commands[0], "", OwnerOtherApp},
		{"", ours.Commands[0], "", OwnerUs},                                          // no marker, our current command
		{"", ours.Commands[1], "", OwnerUs},                                          // the Rust app's registration
		{"", `"C:\other.exe" "%1"`, "", OwnerOtherApp},                               // foreign
		{"", `"D:\old\x.exe" --open-link "%1"`, "org.dringg.phone.desktop", OwnerUs}, // a previous self-install elsewhere
		{"", `"D:\old\x.exe" --open-link "%1"`, "ORG.DRINGG.PHONE.DESKTOP", OwnerUs},
		{"", ours.Commands[0], "org.dringg.phone.someone-else", OwnerOtherApp}, // another marker wins over the command text
		{"", "", "org.dringg.phone.desktop", OwnerNobody},
		{"", "", "", OwnerNobody},
	}
	for i, r := range rows {
		if got := OwnerOf(r.choice, r.class, r.marker, ours); got != r.want {
			t.Errorf("row %d: %v", i, got)
		}
	}
}

// new (F10): KeyExists means the key, however little is in it.
func TestMemoryKeyExists(t *testing.T) {
	m := &Memory{}
	m.WriteString(`Software\Classes\tel\shell\open\command`, "DelegateExecute", "{x}")
	for _, k := range []string{`Software\Classes\tel\shell\open\command`, `software\classes\TEL`, `Software\Classes\tel\shell`, `Software\Classes`} {
		if !m.KeyExists(k) {
			t.Errorf("%s", k)
		}
	}
	for _, k := range []string{`Software\Classes\te`, `Software\Classes\sip`, `Software\Classes\tel\shell\open\commandx`} {
		if m.KeyExists(k) {
			t.Errorf("%s", k)
		}
	}
}

// new (no Rust test): no registry name of the MyGo development identity equals a production name.
// Parity rows: PLAT-067.
func TestDevNamesNeverEqualProductionNames(t *testing.T) {
	exe := `C:\x.exe`
	mygo := ident(platform.MyGoDevAppID)
	for _, prod := range []platform.AppIdentity{platform.ProductionIdentity(), ident("org.dringg.phone"), ident("org.dringg.phone.desktop.dev")} {
		if ProgID(mygo) == ProgID(prod) || CapabilitiesKey(mygo) == CapabilitiesKey(prod) || RunValueName(mygo) == RunValueName(prod) {
			t.Errorf("collision with %s", prod.AppID())
		}
		pv := map[string]bool{}
		for _, v := range ProgIDValues(prod, exe) {
			pv[strings.ToLower(v.Key+"\x00"+v.Name)] = true
		}
		for _, v := range ProgIDValues(mygo, exe) {
			if v.Key == RegisteredApplications && v.Name == RunValueName(prod) {
				t.Errorf("registered-applications name")
			}
			if k := strings.ToLower(v.Key + "\x00" + v.Name); pv[k] && !strings.HasPrefix(v.Key, URLAssociations) {
				// the shared per-scheme names inside OUR OWN capabilities key differ by key, so any equal pair is a collision
				t.Errorf("value %s equals one of %s", k, prod.AppID())
			}
		}
	}
	if ProgID(mygo) != "DringgPhoneDesktop.org.dringg.phone.mygo.dev.CallLink" || RunValueName(mygo) != "Dringg Phone (org.dringg.phone.mygo.dev)" {
		t.Error(ProgID(mygo), RunValueName(mygo))
	}
}

// new (no Rust test): Memory behaves like the registry (case-insensitive, missing delete is success).
func TestMemoryRegistry(t *testing.T) {
	var r Registry = &Memory{}
	if err := r.WriteString(`Software\A`, "N", "v"); err != nil {
		t.Fatal(err)
	}
	if v, ok := r.ReadString(`SOFTWARE\a`, "n"); !ok || v != "v" {
		t.Error(v, ok)
	}
	if err := r.DeleteValue(`Software\A`, "missing"); err != nil {
		t.Error(err)
	}
	if err := r.DeleteValue(`Software\A`, "n"); err != nil {
		t.Error(err)
	}
	if _, ok := r.ReadString(`Software\A`, "N"); ok {
		t.Error("still there")
	}
}
