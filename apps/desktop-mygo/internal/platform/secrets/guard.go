package secrets

import (
	"os"
	"testing"
)

// RealCredentialTestEnv is the environment variable that lifts the test guard. It exists ONLY for the human-run
// compatibility test against a real credential store with a THROWAWAY identity (see doc.go). No script, Makefile,
// CI job or test of this repository sets it.
const RealCredentialTestEnv = "DRINGG_REAL_CREDENTIAL_TEST"

// realStoreDisabledMessage is the text of the refusal. It contains no secret.
const realStoreDisabledMessage = "real credential store disabled under go test (set " + RealCredentialTestEnv + "=1 for the human-run compatibility test only)"

// guardDecision is the whole decision as a pure function, so that a test can tabulate it without any seam in the
// production path: refuse when running inside a Go test binary unless the human switch is exactly "1".
func guardDecision(underTest bool, env string) *BackendError {
	if underTest && env != "1" {
		return newBackendError(KindUnavailable, realStoreDisabledMessage)
	}
	return nil
}

// realStoreGuard is the FIRST statement of every method of the real OS bindings (macOS SecItem*, Windows Cred*). It
// returns a backend error when the process is a Go test binary and the explicit human switch is not set, so no test
// can ever read, list, add, modify or delete a real credential. It reads testing.Testing() and the environment
// directly: there is no variable a test could flip to switch it off. A source-level test (guard_test.go) checks that
// the guard really is the first statement of every method that reaches the OS.
func realStoreGuard() *BackendError {
	return guardDecision(testing.Testing(), os.Getenv(RealCredentialTestEnv))
}
