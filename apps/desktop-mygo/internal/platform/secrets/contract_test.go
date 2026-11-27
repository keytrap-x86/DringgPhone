package secrets

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func devStore(h harness) *Store {
	return NewStore(platform.DevAppIdentity(), h.backend, Options{})
}

func mustPassword(t *testing.T, s *Store, id domain.UUID) (string, bool) {
	t.Helper()
	p, err := s.Password(id)
	if err != nil {
		t.Fatalf("Password: %v", err)
	}
	sec, ok := p.Get()
	if !ok {
		return "", false
	}
	return sec.Reveal(), true
}

func TestContract(t *testing.T) {
	acct := domain.UUIDFromUint64(0xabc)
	for _, h := range harnesses() {
		t.Run(h.name, func(t *testing.T) {
			s := devStore(h)
			defer s.Close()

			t.Run("missing read is none", func(t *testing.T) {
				if _, ok := mustPassword(t, s, acct); ok {
					t.Fatal("present")
				}
			})
			t.Run("round trip and overwrite", func(t *testing.T) {
				if err := s.SetPassword(domain.NewSecret("one"), acct); err != nil {
					t.Fatal(err)
				}
				if v, ok := mustPassword(t, s, acct); !ok || v != "one" {
					t.Fatalf("got %q %v", v, ok)
				}
				if err := s.SetPassword(domain.NewSecret("two"), acct); err != nil {
					t.Fatal(err)
				}
				if v, _ := mustPassword(t, s, acct); v != "two" {
					t.Fatalf("overwrite: %q", v)
				}
			})
			t.Run("delete and delete missing", func(t *testing.T) {
				if err := s.DeletePassword(acct); err != nil {
					t.Fatal(err)
				}
				if _, ok := mustPassword(t, s, acct); ok {
					t.Fatal("still present")
				}
				if err := s.DeletePassword(acct); err != nil {
					t.Fatalf("delete missing must succeed: %v", err)
				}
			})
			t.Run("empty password is present and empty", func(t *testing.T) {
				if err := s.SetPassword(domain.NewSecret(""), acct); err != nil {
					t.Fatal(err)
				}
				v, ok := mustPassword(t, s, acct)
				if !ok || v != "" {
					t.Fatalf("got %q %v", v, ok)
				}
				_ = s.DeletePassword(acct)
			})
			t.Run("unicode", func(t *testing.T) {
				const pw = "pässwörd-日本語-🔑-\u0000nul-\r\n"
				if err := s.SetPassword(domain.NewSecret(pw), acct); err != nil {
					t.Fatal(err)
				}
				if v, _ := mustPassword(t, s, acct); v != pw {
					t.Fatalf("got %q", v)
				}
				_ = s.DeletePassword(acct)
			})
			t.Run("long password", func(t *testing.T) {
				n := 100 << 10
				if h.limit > 0 {
					n = h.limit
				}
				pw := strings.Repeat("x", n)
				if err := s.SetPassword(domain.NewSecret(pw), acct); err != nil {
					t.Fatalf("at the limit (%d): %v", n, err)
				}
				if v, _ := mustPassword(t, s, acct); v != pw {
					t.Fatal("long value changed")
				}
				if h.limit > 0 {
					err := s.SetPassword(domain.NewSecret(pw+"y"), acct)
					se, ok := platform.AsSecretStoreError(err)
					if !ok || se.Operation != "write" || !strings.Contains(se.Message, fmt.Sprint(h.limit+1)) {
						t.Fatalf("over the limit: %v", err)
					}
					if v, _ := mustPassword(t, s, acct); v != pw {
						t.Fatal("a refused write changed the item")
					}
				}
				_ = s.DeletePassword(acct)
			})
			t.Run("non-UTF-8 value is an error", func(t *testing.T) {
				h.plant(s.URL(acct), acct.String(), []byte{0xff, 0xfe, 'a'})
				p, err := s.Password(acct)
				se, ok := platform.AsSecretStoreError(err)
				if !ok || se.Operation != "read" || se.Message != "the saved password is not valid text" {
					t.Fatalf("got %v %v", p, err)
				}
				if p.IsSome() {
					t.Fatal("a value came back")
				}
				_ = s.DeletePassword(acct)
			})
			t.Run("two identities never see each other", func(t *testing.T) {
				a := NewStore(platform.DevAppIdentity(), h.backend, Options{})
				b := NewStore(platform.MyGoDevIdentity(), h.backend, Options{})
				defer a.Close()
				defer b.Close()
				if err := a.SetPassword(domain.NewSecret("A"), acct); err != nil {
					t.Fatal(err)
				}
				if _, ok := mustPassword(t, b, acct); ok {
					t.Fatal("identity B read A's item")
				}
				if err := b.SetPassword(domain.NewSecret("B"), acct); err != nil {
					t.Fatal(err)
				}
				if v, _ := mustPassword(t, a, acct); v != "A" {
					t.Fatalf("A's item changed to %q", v)
				}
				if err := b.DeletePassword(acct); err != nil {
					t.Fatal(err)
				}
				if v, ok := mustPassword(t, a, acct); !ok || v != "A" {
					t.Fatal("B's delete removed A's item")
				}
				_ = a.DeletePassword(acct)
			})
			t.Run("concurrent use", func(t *testing.T) {
				var wg sync.WaitGroup
				for i := range 16 {
					wg.Add(1)
					go func() {
						defer wg.Done()
						id := domain.UUIDFromUint64(uint64(0x1000 + i))
						pw := fmt.Sprintf("pw-%d", i)
						for range 20 {
							if err := s.SetPassword(domain.NewSecret(pw), id); err != nil {
								t.Error(err)
								return
							}
							p, err := s.Password(id)
							if v, ok := p.Get(); err != nil || !ok || v.Reveal() != pw {
								t.Errorf("worker %d: %v %v", i, p, err)
								return
							}
						}
						if err := s.DeletePassword(id); err != nil {
							t.Error(err)
						}
					}()
				}
				wg.Wait()
			})
		})
	}
}
