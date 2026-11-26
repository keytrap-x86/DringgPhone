package instance

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/platform"
)

// Parity tests for the PLAT rows (env read and wire encoding rules). The row IDs they check are listed in the doc
// comment block of each test and in docs/parity-status/PLAT.tsv.
// Parity rows: PLAT-002, PLAT-007.
func TestEnvFromProcessLinuxAndMacOS(t *testing.T) {
	id := ident(platform.MyGoDevAppID)
	env := map[string]string{"XDG_RUNTIME_DIR": "", "USER": "joe", "USERNAME": "ann"}
	look := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	for _, goos := range []string{"linux", "darwin"} {
		got := EnvFromProcess(goos, id, "/d", look)
		if got.RuntimeDir != "" || got.User != "ann" {
			t.Errorf("%s: an empty XDG_RUNTIME_DIR is unset and USERNAME comes first: %+v", goos, got)
		}
	}
	delete(env, "USERNAME")
	if got := EnvFromProcess("linux", id, "/d", look); got.User != "joe" {
		t.Errorf("USER is the fallback: %+v", got)
	}
	env["XDG_RUNTIME_DIR"] = "/run/user/7"
	if got := EnvFromProcess("linux", id, "/d", look); got.RuntimeDir != "/run/user/7" {
		t.Errorf("%+v", got)
	}
	// an empty runtime dir never selects the runtime-dir socket
	e, err := EndpointFor(Env{GOOS: "linux", Identity: id, DataDir: "/data", RuntimeDir: "", IsDir: func(string) bool { return true }})
	if err != nil || e.Address != "/data/instance.sock" {
		t.Errorf("%+v %v", e, err)
	}
}

// Parity rows: PLAT-006.
func TestEnvFromProcessUserFallback(t *testing.T) {
	id := ident(platform.MyGoDevAppID)
	only := map[string]string{"USER": "joe"}
	look := func(k string) (string, bool) { v, ok := only[k]; return v, ok }
	if got := EnvFromProcess("windows", id, "", look); got.User != "joe" {
		t.Errorf("USER is the fallback of USERNAME: %+v", got)
	}
	if got := EnvFromProcess("windows", id, "", func(string) (string, bool) { return "", false }); got.User != "" {
		t.Errorf("neither variable: %+v", got)
	}
}

// Parity rows: PLAT-028, PLAT-030.
func TestEncodePercentRulesAndSuffix(t *testing.T) {
	wire, err := Encode(Forwarded{Links: []string{"tel:5%\x7f \xc3\xa9~"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(wire), "DRINGG-INSTANCE/1\nACTIVATE\nLINK tel:5%25%7F%20%C3%A9~\nEND\n"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	for _, c := range []struct {
		in   string
		want bool
	}{{"DRINGG-INSTANCE/1\nEND\n", true}, {"\nEND\n", true}, {"END\n", false}, {"xEND\n", false}, {"a\nEND\nx", false}, {"", false}} {
		if IsComplete([]byte(c.in)) != c.want {
			t.Errorf("IsComplete(%q) != %v", c.in, c.want)
		}
	}
	if !strings.HasSuffix(string(wire), "\nEND\n") {
		t.Error("suffix")
	}
}
