#!/bin/sh
# Proves that the update files internal/updatefiles writes are accepted by the reader of the PINNED MyGo release: the code an
# installed app runs (internal/update: manifest decoding, public key, signature check, archive extraction).
#
#   scripts/check-update-files.sh
#
# How: internal/updatefiles writes the update files of a small fake bundle with a throwaway key made for the run
# (TestWriteCompatFixture). MyGo's internal/update package cannot be imported from this module and Go refuses a test overlay
# inside the module cache, so the package's own source files (standard library only) are COPIED unchanged from the module
# cache into a throwaway module, with one test added, and that test reads the files with MyGo's functions. Nothing in the
# module cache changes. Run it after every MyGo upgrade. No real key, no network, no app.
set -eu
. "$(dirname "$0")/lib.sh"
cd "$APP_DIR"
work=$(mktemp -d "${TMPDIR:-/tmp}/dringg-update-files.XXXXXX")
trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
mkdir "$work/fixture"

DRINGG_UPDATEFILES_FIXTURE="$work/fixture" ./scripts/env.sh env CGO_ENABLED=0 \
  go test -count=1 -run '^TestWriteCompatFixture$' ./internal/updatefiles >/dev/null

mod=$(./scripts/env.sh go list -m -f '{{.Dir}}' github.com/egoist/mygo)
ver=$(./scripts/env.sh go list -m -f '{{.Version}}' github.com/egoist/mygo)
cat > "$work/compat_test.go" <<'GO'
package update

import (
	"crypto/sha256"
	"encoding/json/v2"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// TestDringgUpdateFilesAreAccepted reads the files of internal/updatefiles as an installed app does.
func TestDringgUpdateFilesAreAccepted(t *testing.T) {
	dir := os.Getenv("DRINGG_UPDATEFILES_FIXTURE")
	if dir == "" {
		t.Fatal("no fixture")
	}
	keyText, err := os.ReadFile(filepath.Join(dir, "public.key"))
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ParsePublicKey(string(keyText))
	if err != nil {
		t.Fatal(err)
	}
	mf, err := os.Open(filepath.Join(dir, "out", ManifestName("darwin-arm64")))
	if err != nil {
		t.Fatal(err)
	}
	var m Manifest
	err = json.UnmarshalRead(io.LimitReader(mf, MaxManifestSize), &m) // as mygo's checkUpdate
	mf.Close()
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.2.3" || m.URL == "" || m.Signature == "" || m.Notes != "- fixture" || len(m.Deltas) != 0 {
		t.Fatalf("manifest %+v", m)
	}
	if Compare(m.Version, "1.2.2") <= 0 {
		t.Fatal("the version does not compare as newer")
	}
	archive := filepath.Join(dir, "out", filepath.Base(m.URL))
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, f)
	if err != nil || n != m.Size || n > MaxArchiveSize {
		t.Fatalf("size %d, manifest %d, err %v", n, m.Size, err)
	}
	if err := Verify(pub, sum.Sum(nil), m.Signature); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := ExtractArchive(f, out); err != nil {
		t.Fatal(err)
	}
	// what mygo's stageBundle requires: exactly one entry, an app bundle
	list, err := os.ReadDir(out)
	if err != nil || len(list) != 1 || filepath.Ext(list[0].Name()) != ".app" || !list[0].IsDir() {
		t.Fatalf("extracted %v, err %v", list, err)
	}
	src := filepath.Join(dir, "source")
	seen := 0
	err = filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil || p == src {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		got, err := os.Lstat(filepath.Join(out, rel))
		if err != nil {
			return err
		}
		seen++
		if got.Mode().Type() != info.Mode().Type() {
			t.Errorf("%s: type %v, want %v", rel, got.Mode().Type(), info.Mode().Type())
		}
		switch {
		case info.Mode().IsRegular():
			a, _ := os.ReadFile(p)
			b, _ := os.ReadFile(filepath.Join(out, rel))
			if string(a) != string(b) || got.Mode().Perm() != info.Mode().Perm() {
				t.Errorf("%s: content or mode differs (%v, want %v)", rel, got.Mode().Perm(), info.Mode().Perm())
			}
		case info.Mode()&os.ModeSymlink != 0:
			a, _ := os.Readlink(p)
			b, _ := os.Readlink(filepath.Join(out, rel))
			if a != b {
				t.Errorf("%s: link %q, want %q", rel, b, a)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen != 13 {
		t.Fatalf("%d entries compared, want 13", seen)
	}
}
GO
mkdir "$work/module"
for f in "$mod"/internal/update/*.go; do
  case "$f" in *_test.go) ;; *) cp "$f" "$work/module/" ;; esac
done
chmod u+w "$work/module"/*.go
cp "$work/compat_test.go" "$work/module/zz_dringg_compat_test.go"
gover=$(sed -n 's/^go //p' go.mod | head -1)
printf 'module dringg.invalid/updatecompat\n\ngo %s\n' "$gover" > "$work/module/go.mod"
# the copy must be exactly the pinned source
for f in "$work/module"/*.go; do
  case "$f" in *zz_dringg_compat_test.go) continue ;; esac
  cmp -s "$f" "$mod/internal/update/$(basename "$f")" || die "the copy of $(basename "$f") differs from MyGo $ver"
done

DRINGG_UPDATEFILES_FIXTURE="$work/fixture" ./scripts/env.sh env CGO_ENABLED=0 GOWORK=off GOFLAGS=-mod=mod \
  go -C "$work/module" test -count=1 -run '^TestDringgUpdateFilesAreAccepted$' -v . \
  | grep -E '^(--- |PASS|FAIL|ok|\?)' | tee "$work/result.txt"
grep -q '^--- PASS: TestDringgUpdateFilesAreAccepted' "$work/result.txt" || { echo "check-update-files: MyGo $ver does not accept the update files" >&2; exit 1; }
echo "check-update-files: OK (read by the updater of MyGo $ver)"
