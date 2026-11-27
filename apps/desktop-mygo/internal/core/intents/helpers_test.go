package intents_test

// Shared fixtures of the intents tests. They run against the REAL presentation rules and account storage through
// package wiring (no stand-ins).

import (
	"slices"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	. "dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/wiring"
)

// ---- rigs and fixtures ----

func newRig() *Rig          { return wiring.NewRig() }
func newUnstartedRig() *Rig { return wiring.NewUnstartedRig() }

func uuid(n uint64) domain.UUID { return domain.UUIDFromUint64(n) }

func storedAcc(n uint64, user string) domain.StoredAccount {
	return domain.NewStoredAccount(uuid(n), user, "pbx")
}

func assertEq[T comparable](t *testing.T, got, want T, what string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
}

func assertTrue(t *testing.T, cond bool, what string) {
	t.Helper()
	if !cond {
		t.Fatalf("expected: %s", what)
	}
}

func assertStrings(t *testing.T, got, want []string, what string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %q, want %q", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: got %q, want %q", what, got, want)
		}
	}
}

func assertNoErr(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: unexpected error %v", what, err)
	}
}

func assertErr(t *testing.T, err error, what string) domain.PresentableError {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected an error", what)
	}
	p, ok := Presentable(err)
	if !ok {
		t.Fatalf("%s: error %v is not an intents.Error", what, err)
	}
	return p
}

// assertSecretOpt compares optional secrets by content (== on a Secret compares identity).
func assertSecretOpt(t *testing.T, got, want domain.Option[domain.Secret], what string) {
	t.Helper()
	if !domain.SecretOptionEqual(got, want) {
		t.Fatalf("%s: got %v, want %v (compared by content)", what, got, want)
	}
}

// passwordsEqual compares the passwords the engine received with want, by content.
func passwordsEqual(got, want []domain.Option[domain.Secret]) bool {
	return slices.EqualFunc(got, want, domain.SecretOptionEqual)
}
