package secrets

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func TestRealStoreGuardDecisionTable(t *testing.T) {
	for _, c := range []struct {
		testing bool
		env     string
		refused bool
	}{
		{true, "", true},
		{true, "0", true},
		{true, "true", true},
		{true, "1", false}, // the human-run compatibility test
		{false, "", false}, // the shipped app
		{false, "1", false},
	} {
		be := guardDecision(c.testing, c.env)
		if (be != nil) != c.refused {
			t.Errorf("%+v: %v", c, be)
		}
		if be != nil && (be.Kind != KindUnavailable || !strings.Contains(be.Message, "real credential store disabled under go test")) {
			t.Errorf("message %q", be.Message)
		}
	}
	if RealCredentialTestEnv != "DRINGG_REAL_CREDENTIAL_TEST" {
		t.Fatal("documented variable name")
	}
}

func TestGuardIsActiveInThisTestBinary(t *testing.T) {
	if os.Getenv(RealCredentialTestEnv) == "1" {
		t.Skip("the human switch is set")
	}
	if be := realStoreGuard(); be == nil {
		t.Fatal("the guard is not active under go test")
	}
}

// TestGuardIsTheFirstStatementOfEveryFunctionThatReachesTheOS parses the sources (any OS builds this test) and checks
// that every function that calls SecItem* (rt.secAdd/secUpdate/secCopy/secDelete) or a Cred* procedure
// (procCred*.Call) starts with `if realStoreGuard() ...`, so no code path of a test can reach the real store.
func TestGuardIsTheFirstStatementOfEveryFunctionThatReachesTheOS(t *testing.T) {
	osCalls := map[string]bool{
		"secAdd": true, "secUpdate": true, "secCopy": true, "secDelete": true,
		"procCredRead": true, "procCredWrite": true, "procCredDelete": true, "procCredFree": true,
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	reaching := map[string]bool{}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			reaches := false
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if osCalls[sel.Sel.Name] { // rt.secAdd(...)
					reaches = true
				}
				if x, ok := sel.X.(*ast.Ident); ok && osCalls[x.Name] { // procCredRead.Call(...)
					reaches = true
				}
				return true
			})
			if !reaches {
				continue
			}
			label := name + ":" + fd.Name.Name
			reaching[label] = true
			if len(fd.Body.List) == 0 || !isGuardStatement(fd.Body.List[0]) {
				t.Errorf("%s calls the OS credential store but does not start with the realStoreGuard check", label)
			}
		}
	}
	for _, want := range []string{
		"keychain_darwin.go:Add", "keychain_darwin.go:Update", "keychain_darwin.go:Delete", "keychain_darwin.go:CopyData",
		"credman_windows.go:Read", "credman_windows.go:Write", "credman_windows.go:Delete",
	} {
		if !reaching[want] {
			t.Errorf("the checker did not find %s (renamed? the guard test must be kept in step)", want)
		}
	}
	if len(reaching) != 7 {
		t.Errorf("unexpected functions reach the OS: %v", reaching)
	}
}

// isGuardStatement: `if ...realStoreGuard()... { return ... }` as the statement itself.
func isGuardStatement(s ast.Stmt) bool {
	ifs, ok := s.(*ast.IfStmt)
	if !ok {
		return false
	}
	found := false
	check := func(n ast.Node) {
		if n == nil {
			return
		}
		ast.Inspect(n, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "realStoreGuard" {
					found = true
				}
			}
			return true
		})
	}
	if ifs.Init != nil {
		check(ifs.Init)
	}
	check(ifs.Cond)
	if len(ifs.Body.List) != 1 {
		return false
	}
	_, isReturn := ifs.Body.List[0].(*ast.ReturnStmt)
	return found && isReturn && ifs.Else == nil
}

// The status of the real macOS binding's refusal becomes the documented backend error, through the real Store.
func TestRefusedStatusBecomesAClearBackendError(t *testing.T) {
	for name, force := range map[string]string{"read": "copy", "write": "update", "delete": "delete"} {
		kc := newFakeKeychain()
		kc.force[force] = statusRealStoreDisabled
		s := newTestStore(newKeychainBackend(kc), Options{})
		var err error
		switch name {
		case "read":
			_, err = s.Password(acct1)
		case "write":
			err = s.SetPassword(domain.NewSecret("x"), acct1)
		default:
			err = s.DeletePassword(acct1)
		}
		s.Close()
		se, ok := platform.AsSecretStoreError(err)
		if !ok || se.Operation != "open" || !strings.Contains(se.Message, "real credential store disabled under go test") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The Windows refusal is a BackendError raised by the binding itself: credError keeps it whole.
	api := newFakeCred()
	api.fail["write"] = newBackendError(KindUnavailable, realStoreDisabledMessage)
	err := newCredManBackend(api).Set("u", "n", []byte("x"))
	be, ok := err.(*BackendError)
	if !ok || be.Message != realStoreDisabledMessage || be.Kind != KindUnavailable {
		t.Fatalf("%v", err)
	}
	api.fail["read"] = newBackendError(KindUnavailable, realStoreDisabledMessage)
	api.fail["delete"] = api.fail["read"]
	if _, _, err := newCredManBackend(api).Get("u", "n"); err == nil || !strings.Contains(err.Error(), "disabled under go test") {
		t.Fatal(err)
	}
	if err := newCredManBackend(api).Delete("u", "n"); err == nil || !strings.Contains(err.Error(), "disabled under go test") {
		t.Fatal(err)
	}
}
