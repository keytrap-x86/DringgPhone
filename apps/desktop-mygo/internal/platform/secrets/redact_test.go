package secrets

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

// renderings returns every textual form of v the package or a logger could produce.
func renderings(v any) []string {
	out := []string{}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		out = append(out, fmt.Sprintf(verb, v))
	}
	out = append(out, fmt.Sprint(v), fmt.Sprintln(v))
	if b, err := json.Marshal(v); err == nil {
		out = append(out, string(b))
	}
	if b, err := json.MarshalIndent(v, "", " "); err == nil {
		out = append(out, string(b))
	}
	for _, mk := range []func(*bytes.Buffer) *slog.Logger{
		func(b *bytes.Buffer) *slog.Logger { return slog.New(slog.NewTextHandler(b, nil)) },
		func(b *bytes.Buffer) *slog.Logger { return slog.New(slog.NewJSONHandler(b, nil)) },
	} {
		var buf bytes.Buffer
		l := mk(&buf)
		l.Info("subject", "v", v)
		l.Info("subject", slog.Any("v", v), slog.Group("g", slog.Any("w", v)))
		out = append(out, buf.String())
	}
	if tm, ok := v.(interface{ MarshalText() ([]byte, error) }); ok {
		if b, err := tm.MarshalText(); err == nil {
			out = append(out, string(b))
		}
	}
	return out
}

// leaks reports where the secret (literal, decimal byte list, hex, base64, quoted) appears in text.
func leaks(text, secret string) bool {
	b := []byte(secret)
	needles := []string{
		secret,
		fmt.Sprint(b),
		strings.Trim(fmt.Sprint(b), "[]"),
		hex.EncodeToString(b),
		strings.ToUpper(hex.EncodeToString(b)),
		base64.StdEncoding.EncodeToString(b),
		base64.RawURLEncoding.EncodeToString(b),
		fmt.Sprintf("%q", secret),
	}
	for _, n := range needles {
		if strings.Contains(text, n) {
			return true
		}
	}
	return false
}

// outer models "someone else's struct that holds one of our values in an UNEXPORTED field": fmt cannot call methods
// on such a field, so only the pointer indirection of the secret bytes protects them.
type outer struct {
	label string
	v     any
}

// byValue returns a copy of *ptr as an interface, without `v := *ptr` (vet's copylocks rightly forbids copying a
// Store or a MemoryBackend; this test copies them on purpose).
func byValue(ptr any) any { return reflect.ValueOf(ptr).Elem().Interface() }

func TestNoSecretInAnyRendering(t *testing.T) {
	const secret = "Zq9-DISTINCT-secret-ünï-4417"
	pw := domain.NewSecret(secret)

	mem := NewMemoryBackend()
	kc := newFakeKeychain()
	cr := newFakeCred()
	backends := map[string]Backend{"memory": mem, "keychain": newKeychainBackend(kc), "credman": newCredManBackend(cr)}

	// Pointers to everything that can hold the secret; each is also presented by value and nested.
	var ptrs []any
	var plain []any
	var errs []error
	for name, b := range backends {
		s := NewStore(platform.DevAppIdentity(), b, Options{})
		if err := s.SetPassword(pw, acct1); err != nil {
			t.Fatal(name, err)
		}
		p, err := s.Password(acct1)
		if err != nil {
			t.Fatal(name, err)
		}
		plain = append(plain, p)
		ptrs = append(ptrs, s, b)
		s.Close()
	}
	ptrs = append(ptrs,
		&request{op: opWrite, value: newSecretBytes([]byte(secret))},
		&reply{value: newSecretBytes([]byte(secret))},
		&memoryItem{username: "u", value: newSecretBytes([]byte(secret))},
		newSecretBytes([]byte(secret)),
	)
	sd := newSecData([]byte(secret))
	cw := newCredWrite("t", "u", []byte(secret), credTypeGeneric, credPersistLocalMachine, 0)
	plain = append(plain, sd, &sd, cw, &cw,
		secAttr{keyValueData, sd}, &secAttr{keyValueData, sd}, []secAttr{{keyValueData, sd}},
		kc, cr, kc.callsCopy(), []kcCall{{Op: "add", Query: []secAttr{{keyValueData, sd}}}})
	for _, w := range cr.writes {
		plain = append(plain, w, &w)
	}
	subjects := append([]any{}, plain...)
	for _, p := range ptrs {
		subjects = append(subjects, p, byValue(p))
	}
	// Nested in an unexported field of an outer struct, by value and by pointer.
	for _, v := range append([]any{}, subjects...) {
		subjects = append(subjects, outer{"o", v}, &outer{"o", v}, []outer{{"o", v}}, map[string]outer{"k": {"o", v}})
	}

	// Errors of every failing path, with a backend that fails after seeing the value.
	for _, f := range []error{newBackendError(KindFailed, "x"), newCodedError(KindDenied, 1, "y"), errors.New(secret)} {
		m := NewMemoryBackend()
		m.SetFailure(f)
		s := NewStore(platform.DevAppIdentity(), m, Options{})
		errs = append(errs, s.SetPassword(pw, acct1))
		_, e := s.Password(acct1)
		errs = append(errs, e, s.DeletePassword(acct1))
		s.Close()
	}
	kc2 := newFakeKeychain()
	kc2.force["update"] = errSecAuthFailed
	errs = append(errs, newKeychainBackend(kc2).Set("a", "b", []byte(secret)))
	cr2 := newFakeCred()
	errs = append(errs, newCredManBackend(cr2).Set("a", "b", []byte(strings.Repeat(secret, 200))))
	for _, e := range errs {
		subjects = append(subjects, e)
		if se, ok := platform.AsSecretStoreError(e); ok {
			subjects = append(subjects, se, &se, se.Localize(i18n.Localizer{}))
		}
	}

	for i, v := range subjects {
		for _, r := range renderings(v) {
			if leaks(r, secret) {
				t.Errorf("subject %d (%T) leaks in %.100q", i, v, r)
			}
		}
		if l, ok := v.(slog.LogValuer); ok && leaks(l.LogValue().String(), secret) {
			t.Errorf("subject %d (%T) leaks in LogValue", i, v)
		}
	}

	// The detector itself works, also through the nested/by-value machinery: a type that does NOT hide its bytes
	// leaks in exactly these shapes.
	type naked struct{ b []byte }
	bad := naked{[]byte(secret)}
	if !leaks(fmt.Sprint([]byte(secret)), secret) || !leaks(secret, secret) {
		t.Fatal("scanner is blind")
	}
	for _, v := range []any{bad, outer{"o", bad}} {
		found := false
		for _, r := range renderings(v) {
			found = found || leaks(r, secret)
		}
		if !found {
			t.Fatalf("scanner does not see a naked slice in %T", v)
		}
	}
	// Unknown-type backend errors must not forward their text.
	if _, ok := platform.AsSecretStoreError(errs[2]); !ok || strings.Contains(errs[2].Error(), secret) {
		t.Fatalf("unknown error leaked: %v", errs[2])
	}
}

func TestRedactingTypesSayRedacted(t *testing.T) {
	sd := newSecData([]byte("s3cret"))
	cw := newCredWrite("t", "u", []byte("s3cret"), 1, 2, 0)
	for name, v := range map[string]any{
		"secData": sd, "&secData": &sd, "credWrite": cw, "&credWrite": &cw,
		"request": request{value: newSecretBytes([]byte("s3cret"))}, "reply": reply{value: newSecretBytes([]byte("s3cret"))},
		"memoryItem": memoryItem{value: newSecretBytes([]byte("s3cret"))},
		"store":      byValue(NewStore(platform.DevAppIdentity(), NewMemoryBackend(), Options{})),
		"memory":     byValue(NewMemoryBackend()),
	} {
		if got := fmt.Sprintf("%v", v); got != domain.RedactedText {
			t.Errorf("%s: %q", name, got)
		}
		var decoded string
		if b, err := json.Marshal(v); err != nil || json.Unmarshal(b, &decoded) != nil || decoded != domain.RedactedText {
			t.Errorf("%s json: %q %v", name, b, err)
		}
	}
	a := secAttr{keyValueData, sd}
	if strings.Contains(fmt.Sprintf("%#v", a), "s3cret") || !strings.Contains(fmt.Sprint(a), domain.RedactedText) {
		t.Fatalf("secAttr: %v", a)
	}
	if got := fmt.Sprint(secAttr{keyServer, "srv"}); !strings.Contains(got, "srv") {
		t.Fatalf("a non-data attribute must stay readable: %q", got)
	}
}
