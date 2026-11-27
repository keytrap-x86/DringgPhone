package netstate

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/platform"
)

func fixtureWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

// PLAT-174, PLAT-178: run the actual filesystem reader against synthetic sysfs/procfs
// roots, never this machine's interfaces. Cover missing files, read errors,
// interface flags/operstate, per-family defaults and the lower route metric.
func TestLinuxFactsReadFixtureFilesAndChooseLowestFamilyMetric(t *testing.T) {
	root := t.TempDir()
	sys := filepath.Join(root, "net")
	v4 := filepath.Join(root, "route")
	v6 := filepath.Join(root, "ipv6_route")
	for _, name := range []string{"dual", "v4", "v6", "none", "down", "unknown"} {
		fixtureWrite(t, filepath.Join(sys, name, "flags"), "0x1\n")
		fixtureWrite(t, filepath.Join(sys, name, "operstate"), "up\n")
		fixtureWrite(t, filepath.Join(sys, name, "type"), "1\n")
	}
	fixtureWrite(t, filepath.Join(sys, "down", "operstate"), "down")
	if err := os.Remove(filepath.Join(sys, "unknown", "operstate")); err != nil {
		t.Fatal(err)
	}
	fixtureWrite(t, v4, "Iface Destination Gateway Flags RefCnt Use Metric Mask\ndual 00000000 00000000 0001 0 0 40 00000000\nv4 00000000 00000000 0001 0 0 12 00000000\n")
	fixtureWrite(t, v6, "00000000000000000000000000000000 00 00000000000000000000000000000000 00 00000000000000000000000000000000 00000007 00000000 00000000 00000001 dual\n00000000000000000000000000000000 00 00000000000000000000000000000000 00 00000000000000000000000000000000 0000000a 00000000 00000000 00000001 v6\n")
	got := linuxFacts(sys, v4, v6)
	byName := map[string]InterfaceFacts{}
	for _, f := range got {
		byName[f.Name] = f
	}
	if len(byName) != 6 {
		t.Fatalf("interfaces: %v", got)
	}
	if f := byName["dual"]; f.Metric != 7 || !f.DefaultV4 || !f.DefaultV6 || !f.Up || f.Kind != platform.InterfaceWired {
		t.Fatalf("dual: %+v", f)
	}
	if f := byName["v4"]; f.Metric != 12 || !f.DefaultV4 || f.DefaultV6 {
		t.Fatalf("v4: %+v", f)
	}
	if f := byName["v6"]; f.Metric != 10 || f.DefaultV4 || !f.DefaultV6 {
		t.Fatalf("v6: %+v", f)
	}
	if byName["none"].Metric != ^uint32(0) || byName["down"].Up || !byName["unknown"].Up {
		t.Fatal("missing metric, down state or missing operstate mapping changed")
	}
	// A directory is an EISDIR read failure even when tests run as an owner
	// who could ignore permission bits; both proc failures remain empty.
	unreadable := filepath.Join(root, "directory")
	if err := os.Mkdir(unreadable, 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range linuxFacts(sys, unreadable, filepath.Join(root, "missing")) {
		if f.DefaultV4 || f.DefaultV6 || f.Metric != ^uint32(0) {
			t.Fatal("unreadable routes invented a default")
		}
	}
	if got := linuxFacts(filepath.Join(root, "missing-net"), v4, v6); len(got) != 0 {
		t.Fatal("missing sysfs did not become empty")
	}
	fixtureWrite(t, filepath.Join(root, "not-directory"), "x")
	if got := linuxFacts(filepath.Join(root, "not-directory"), v4, v6); len(got) != 0 {
		t.Fatal("unreadable sysfs did not become empty")
	}
}

// PLAT-173, PLAT-180: inspect source configuration without starting a system probe.
// The generic Source's polling tests exercise the worker separately.
func TestSystemPathSourcePollIntervalsAndProbeSelection(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		s := systemSourceForOS(goos, nil, nil)
		if s.opts.Debounce != 500*time.Millisecond {
			t.Fatal("trigger debounce changed")
		}
		if goos == "linux" {
			if s.opts.Interval != 3*time.Second || s.opts.Probe == nil || s.opts.ProbeE != nil || reflect.ValueOf(s.opts.Probe).Pointer() != reflect.ValueOf(LinuxProbe).Pointer() {
				t.Fatal("Linux source no longer polls LinuxProbe every3s")
			}
		} else if s.opts.Interval != 5*time.Second || s.opts.Probe != nil || s.opts.ProbeE == nil || reflect.ValueOf(s.opts.ProbeE).Pointer() != reflect.ValueOf(RouteProbe).Pointer() {
			t.Fatal("route source no longer polls RouteProbe every5s")
		}
	}
}
