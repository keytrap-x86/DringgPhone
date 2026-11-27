package netstate

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"dringgphone/desktop/internal/core/platform"
)

// Linux interface facts from sysfs and procfs (no netlink). Parsers are pure and tested on every OS; LinuxProbe reads
// the files.

const (
	iffUp         = 0x1
	arphrdEther   = 1
	arphrdLoopbck = 772
)

func parseHex(s string) (uint64, bool) {
	v, err := strconv.ParseUint(s, 16, 32)
	return v, err == nil
}

func lowest(m map[string]uint32, name string, metric uint32) {
	if cur, ok := m[name]; !ok || metric < cur {
		m[name] = metric
	}
}

// ParseProcRoute: IPv4 default routes, interface -> lowest metric. Columns: Iface Destination Gateway Flags RefCnt
// Use Metric Mask ... (Rust parse_proc_route).
func ParseProcRoute(text string) map[string]uint32 {
	out := map[string]uint32{}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if i == 0 {
			continue
		}
		c := strings.Fields(line)
		if len(c) < 8 {
			continue
		}
		flags, _ := parseHex(c[3])
		if c[1] == "00000000" && c[7] == "00000000" && flags&0x1 != 0 {
			m, err := strconv.ParseUint(c[6], 10, 32)
			metric := uint32(m)
			if err != nil {
				metric = ^uint32(0)
			}
			lowest(out, c[0], metric)
		}
	}
	return out
}

// ParseIPv6Route: IPv6 default routes, interface -> lowest metric. Columns: dest plen src splen nexthop metric refcnt
// use flags iface. Reject routes (RTF_REJECT 0x200, the kernel's unreachable default on lo) are skipped.
func ParseIPv6Route(text string) map[string]uint32 {
	out := map[string]uint32{}
	for _, line := range strings.Split(text, "\n") {
		c := strings.Fields(line)
		if len(c) < 10 {
			continue
		}
		flags, _ := parseHex(c[8])
		if strings.Trim(c[0], "0") == "" && c[1] == "00" && flags&0x1 != 0 && flags&0x200 == 0 && c[9] != "lo" {
			m, ok := parseHex(c[5])
			metric := uint32(m)
			if !ok {
				metric = ^uint32(0)
			}
			lowest(out, c[9], metric)
		}
	}
	return out
}

// InterfaceFrom classifies one interface from its sysfs values ("" = file missing).
func InterfaceFrom(name string, flags, operstate, arpType *string, wireless bool) (platform.InterfaceKind, bool) {
	var fl uint64
	if flags != nil {
		fl, _ = strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(*flags), "0x"), 16, 32)
	}
	oper := "unknown"
	if operstate != nil {
		oper = strings.TrimSpace(*operstate)
	}
	up := fl&iffUp != 0 && (oper == "up" || oper == "unknown")
	var t uint64
	if arpType != nil {
		t, _ = strconv.ParseUint(strings.TrimSpace(*arpType), 10, 32)
	}
	switch {
	case t == arphrdLoopbck || name == "lo":
		return platform.InterfaceLoopback, up
	case wireless:
		return platform.InterfaceWifi, up
	case strings.HasPrefix(name, "wwan"):
		return platform.InterfaceCellular, up
	case t == arphrdEther:
		return platform.InterfaceWired, up
	}
	return platform.InterfaceOther, up
}

func readOpt(p string) *string {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	s := string(b)
	return &s
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// LinuxFacts reads the facts of every interface (empty off Linux).
func LinuxFacts() []InterfaceFacts {
	return linuxFacts("/sys/class/net", "/proc/net/route", "/proc/net/ipv6_route")
}

// linuxFacts reads the same kernel-file format from explicit paths, so missing
// or unreadable files and route combinations can be exercised on temp fixtures.
func linuxFacts(sysfs, procV4, procV6 string) []InterfaceFacts {
	var v4, v6 map[string]uint32
	if s := readOpt(procV4); s != nil {
		v4 = ParseProcRoute(*s)
	}
	if s := readOpt(procV6); s != nil {
		v6 = ParseIPv6Route(*s)
	}
	entries, err := os.ReadDir(sysfs)
	if err != nil {
		return nil
	}
	var out []InterfaceFacts
	for _, e := range entries {
		name := e.Name()
		base := filepath.Join(sysfs, name)
		kind, up := InterfaceFrom(name, readOpt(filepath.Join(base, "flags")), readOpt(filepath.Join(base, "operstate")),
			readOpt(filepath.Join(base, "type")), exists(filepath.Join(base, "wireless")) || exists(filepath.Join(base, "phy80211")))
		metric := ^uint32(0)
		m4, ok4 := v4[name]
		m6, ok6 := v6[name]
		if ok4 {
			metric = min(metric, m4)
		}
		if ok6 {
			metric = min(metric, m6)
		}
		out = append(out, InterfaceFacts{Name: name, Kind: kind, Up: up, DefaultV4: ok4, DefaultV6: ok6, Metric: metric})
	}
	return out
}

// LinuxProbe is the Linux snapshot.
func LinuxProbe() platform.NetworkPathSnapshot { return SnapshotFrom(LinuxFacts()) }
