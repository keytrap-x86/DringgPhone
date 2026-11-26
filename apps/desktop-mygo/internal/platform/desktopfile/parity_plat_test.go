package desktopfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Parity tests for the PLAT rows: Exec quoting of every reserved character, a failed atomic rename, and Install not
// rewriting an unchanged launcher.
// Parity rows: PLAT-051.
func TestExecArgQuotesEverySpecialCharacter(t *testing.T) {
	for _, c := range "\"'\\><~|&;$*?#()` \t" {
		if got := ExecArg("a" + string(c) + "b"); !strings.HasPrefix(got, "\"") || !strings.HasSuffix(got, "\"") {
			t.Errorf("%q is not quoted: %q", c, got)
		}
	}
	if got := ExecArg("a-b_c.d/e:f=g@h+i,j"); got != "a-b_c.d/e:f=g@h+i,j" {
		t.Errorf("plain argument quoted: %q", got)
	}
	if got, want := ExecArg("a b\"c`d$e\\f%g"), "\"a b\\\"c\\`d\\$e\\\\f%%g\""; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

// Parity rows: PLAT-204.
func TestAtomicWriteFailedRenameLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.MkdirAll(filepath.Join(target, "inner"), 0o755); err != nil { // a non-empty folder cannot be replaced by a file
		t.Fatal(err)
	}
	if err := WriteAtomic(target, []byte("x"), 0o644); err == nil {
		t.Fatal("rename over a folder succeeded")
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 || ents[0].Name() != "target" {
		t.Errorf("temp file left behind: %v", ents)
	}
}

// Parity rows: PLAT-207.
func TestInstallLeavesAnUnchangedDesktopFileAlone(t *testing.T) {
	dir := t.TempDir()
	id := ident("org.dringg.phone.desktop.icon-test")
	h := Handler{Identity: id, Exe: "/opt/dringg/dringg-desktop", DataHome: dir, ConfigHome: dir}
	if err := h.Install(iconBytes); err != nil {
		t.Fatal(err)
	}
	desktop := filepath.Join(dir, "applications", DesktopFileName(id))
	old := time.Unix(1_000_000, 0)
	if err := os.Chtimes(desktop, old, old); err != nil {
		t.Fatal(err)
	}
	if err := h.Install(iconBytes); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(desktop); !st.ModTime().Equal(old) {
		t.Error("an unchanged launcher was rewritten")
	}
	h.Exe = "/opt/other/dringg-desktop"
	if err := h.Install(iconBytes); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(desktop); st.ModTime().Equal(old) {
		t.Error("a changed launcher was not rewritten")
	}
}
