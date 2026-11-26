package micaccess

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/i18n"
)

type fakeReg struct {
	vals  map[string]string
	reads []string
}

func (f *fakeReg) ReadString(h Hive, key, name string) (string, bool) {
	k := map[Hive]string{LocalMachine: "HKLM", CurrentUser: "HKCU"}[h] + `\` + key + `\` + name
	f.reads = append(f.reads, k)
	v, ok := f.vals[k]
	return v, ok
}

func reg(device, user, desktop string) *fakeReg {
	f := &fakeReg{vals: map[string]string{}}
	if device != "" {
		f.vals[`HKLM\`+ConsentKey+`\Value`] = device
	}
	if user != "" {
		f.vals[`HKCU\`+ConsentKey+`\Value`] = user
	}
	if desktop != "" {
		f.vals[`HKCU\`+ConsentNonPackagedKey+`\Value`] = desktop
	}
	return f
}

// Rust: audio.rs::windows_microphone_decision_table
// Parity rows: PLAT-158, PLAT-160.
func TestWindowsDecisionTable(t *testing.T) {
	cases := []struct {
		name                  string
		device, user, desktop string
		want                  Status
	}{
		{"nothing set: allowed", "", "", "", Status{State: Granted}},
		{"all allow", "Allow", "Allow", "Allow", Status{State: Granted}},
		{"device denies", "Deny", "Allow", "", Status{State: Denied, Reason: ReasonDevice, SettingsURI: SettingsURIWindows}},
		{"user denies, any case", "Allow", "deny", "", Status{State: Denied, Reason: ReasonAccount, SettingsURI: SettingsURIWindows}},
		{"desktop apps deny", "", "", "Deny", Status{State: Denied, Reason: ReasonDesktopApps, SettingsURI: SettingsURIWindows}},
		{"padding is trimmed", " Deny\t", "", "", Status{State: Denied, Reason: ReasonDevice, SettingsURI: SettingsURIWindows}},
		{"device wins over user and apps", "Deny", "Deny", "Deny", Status{State: Denied, Reason: ReasonDevice, SettingsURI: SettingsURIWindows}},
		{"user wins over apps", "Allow", "Deny", "Deny", Status{State: Denied, Reason: ReasonAccount, SettingsURI: SettingsURIWindows}},
		{"an unknown word is not a denial", "Prompt", "Maybe", "", Status{State: Granted}},
	}
	for _, c := range cases {
		if got := Check("windows", reg(c.device, c.user, c.desktop)); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// The three reads are exactly the Rust ones, and the probe only reads.
// Parity rows: PLAT-157.
func TestWindowsReadsTheThreeValues(t *testing.T) {
	f := reg("", "", "")
	Check("windows", f)
	want := []string{`HKLM\` + ConsentKey + `\Value`, `HKCU\` + ConsentKey + `\Value`, `HKCU\` + ConsentNonPackagedKey + `\Value`}
	if strings.Join(f.reads, "|") != strings.Join(want, "|") {
		t.Fatalf("reads %v, want %v", f.reads, want)
	}
	if !strings.HasSuffix(ConsentKey, `ConsentStore\microphone`) || !strings.HasSuffix(ConsentNonPackagedKey, `microphone\NonPackaged`) {
		t.Fatal("registry keys changed")
	}
}

// macOS and Linux: Rust reports NotApplicable; the registry is never touched, even when a reader is given.
// Parity rows: PLAT-161.
func TestOtherOSesAreUnknownAndNeverRead(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "freebsd", ""} {
		f := reg("Deny", "Deny", "Deny")
		if got := Check(goos, f); got != (Status{}) || got.Denied() {
			t.Errorf("%s: %+v", goos, got)
		}
		if len(f.reads) != 0 {
			t.Errorf("%s read the registry: %v", goos, f.reads)
		}
	}
	if got := Check("windows", nil); got != (Status{}) {
		t.Errorf("windows without a reader: %+v", got)
	}
}

// Parity rows: PLAT-159.
func TestTextsFollowTheReason(t *testing.T) {
	loc := i18n.NewLocalizer(i18n.ChooseLanguage("en", nil))
	st := Check("windows", reg("", "Deny", ""))
	if st.Title(loc) != "Microphone access is off in Windows settings" || !strings.Contains(st.Detail(loc), "your account") {
		t.Fatalf("%q / %q", st.Title(loc), st.Detail(loc))
	}
	if st.SettingsURI != "ms-settings:privacy-microphone" {
		t.Fatal(st.SettingsURI)
	}
	ok := Status{State: Granted}
	if ok.Title(loc) != "" || ok.Detail(loc) != "" || ok.Denied() {
		t.Fatal("a granted status has no notice")
	}
	for _, r := range []Reason{ReasonDevice, ReasonAccount, ReasonDesktopApps} {
		if (Status{State: Denied, Reason: r}).Detail(loc) == "" {
			t.Errorf("reason %d has no detail", r)
		}
	}
}

// Parity rows: PLAT-161.
func TestSystemProbeOnThisOS(t *testing.T) {
	p := System("darwin")
	if p() != (Status{}) {
		t.Fatal("a non-Windows probe is Unknown")
	}
}
