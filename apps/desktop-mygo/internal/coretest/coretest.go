// Package coretest is the one place that decides what a test does when the core library is
// missing: skip (quick local runs) or fail (DRINGG_REQUIRE_CORE=1, set by make test/check).
package coretest

import (
	"os"
	"testing"
)

// EnvRequire makes a missing or unloadable core library a test failure instead of a skip.
const EnvRequire = "DRINGG_REQUIRE_CORE"

// Required reports whether the core library is mandatory for this test run.
func Required() bool { v := os.Getenv(EnvRequire); return v != "" && v != "0" }

// Require loads the core library for a test. Missing library: t.Fatal when Required(), else
// t.Skip. A library that exists but does not load is always a failure.
//
// It takes dgcore.DefaultPath and dgcore.Load as arguments so that dgcore's own (internal)
// tests can use it without an import cycle.
func Require(t testing.TB, defaultPath func() (string, error), load func(string) error) {
	t.Helper()
	p, err := defaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		msg := "core library not found at " + p + " (" + err.Error() + "): run `make core` in apps/desktop-mygo; DRINGG_CORE_LIB overrides the path"
		if Required() {
			t.Fatal(msg + " [" + EnvRequire + " is set]")
		}
		t.Skip(msg)
	}
	if err := load(p); err != nil {
		t.Fatalf("Load(%s): %v", p, err)
	}
}
