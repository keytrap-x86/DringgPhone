package updatefiles

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testKey is a throwaway key pair made for the test; no real key is ever read.
func testKey(t *testing.T) (pub string, key ed25519.PrivateKey) {
	t.Helper()
	p, k, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(p), k
}

// fakeBundle makes a small app bundle: an executable, a nested resource, a relative link and an empty directory.
func fakeBundle(t *testing.T, dir string) string {
	t.Helper()
	app := filepath.Join(dir, "Dringg Phone.app")
	for path, mode := range map[string]os.FileMode{
		"Contents/MacOS/DringgPhone":          0o755,
		"Contents/Frameworks/libdringg.dylib": 0o755,
		"Contents/Info.plist":                 0o644,
		"Contents/Resources/fr.lproj/a.txt":   0o600,
		"Contents/CodeResources":              0o644,
	} {
		p := filepath.Join(app, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("content of "+path), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../Info.plist", filepath.Join(app, "Contents/Resources/link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(app, "Contents/Empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	return app
}

func profile(pub string) Profile {
	return Profile{Name: "DringgPhone", Slug: "dringgphone-mygo", Version: "1.2.3", Updates: &Updates{PublicKey: pub, GitHub: "example/releases"}}
}

// entries reads the archive back: name -> "dir", "link:<target>" or "file:<mode>:<content>".
func entries(t *testing.T, archive string) (map[string]string, []string) {
	t.Helper()
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]string{}
	var order []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out, order
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" {
			t.Fatalf("%s carries an owner", h.Name)
		}
		order = append(order, h.Name)
		switch h.Typeflag {
		case tar.TypeDir:
			out[h.Name] = "dir"
		case tar.TypeSymlink:
			out[h.Name] = "link:" + h.Linkname
		case tar.TypeReg:
			b, _ := io.ReadAll(tr)
			out[h.Name] = "file:" + os.FileMode(h.Mode).Perm().String() + ":" + string(b)
		default:
			t.Fatalf("unexpected entry %s", h.Name)
		}
	}
}

// The archive holds the bundle as its single top-level entry with modes and links kept; the manifest describes it and its
// signature verifies with the profile's key only.
func TestWriteArchivesTheBundleAndSignsIt(t *testing.T) {
	pub, key := testKey(t)
	dir, out := t.TempDir(), t.TempDir()
	app := fakeBundle(t, dir)
	res, err := Write(Options{Profile: profile(pub), Target: "darwin-arm64", Bundle: app, OutDir: out, Key: key, Notes: " notes\n", Now: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(res.Archive) != "dringgphone-mygo-1.2.3-darwin-arm64.tar.gz" || filepath.Base(res.Manifest) != "update-darwin-arm64.json" {
		t.Fatalf("names %s, %s", res.Archive, res.Manifest)
	}
	got, order := entries(t, res.Archive)
	for _, name := range order {
		if !strings.HasPrefix(name, "Dringg Phone.app/") {
			t.Fatalf("%q is outside the single bundle entry", name)
		}
	}
	for name, want := range map[string]string{
		"Dringg Phone.app/":                                    "dir",
		"Dringg Phone.app/Contents/Empty/":                     "dir",
		"Dringg Phone.app/Contents/MacOS/DringgPhone":          "file:-rwxr-xr-x:content of Contents/MacOS/DringgPhone",
		"Dringg Phone.app/Contents/Resources/fr.lproj/a.txt":   "file:-rw-------:content of Contents/Resources/fr.lproj/a.txt",
		"Dringg Phone.app/Contents/Resources/link":             "link:../Info.plist",
		"Dringg Phone.app/Contents/Frameworks/libdringg.dylib": "file:-rwxr-xr-x:content of Contents/Frameworks/libdringg.dylib",
	} {
		if got[name] != want {
			t.Fatalf("%s is %q, want %q", name, got[name], want)
		}
	}
	if len(got) != 13 {
		t.Fatalf("%d entries: %v", len(got), order)
	}

	data, err := os.ReadFile(res.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(res.Archive)
	if m["version"] != "1.2.3" || m["notes"] != "notes" || m["date"] != "2026-11-30T12:00:00Z" || int64(m["size"].(float64)) != st.Size() ||
		m["url"] != "https://github.com/example/releases/releases/download/v1.2.3/dringgphone-mygo-1.2.3-darwin-arm64.tar.gz" {
		t.Fatalf("manifest %v", m)
	}
	if len(m) != 6 {
		t.Fatalf("unexpected manifest fields: %v", m)
	}
	if strings.Contains(string(data), base64.StdEncoding.EncodeToString(key)) {
		t.Fatal("the manifest holds the private key")
	}
	if err := Verify(profile(pub), "darwin-arm64", out); err != nil {
		t.Fatal(err)
	}
	// another key does not verify it
	other, _ := testKey(t)
	if err := Verify(profile(other), "darwin-arm64", out); err == nil {
		t.Fatal("verified with another public key")
	}
	// a changed archive does not verify
	f, _ := os.OpenFile(res.Archive, os.O_WRONLY, 0)
	_, _ = f.WriteAt([]byte{0xff}, st.Size()/2)
	f.Close()
	if err := Verify(profile(pub), "darwin-arm64", out); err == nil {
		t.Fatal("a changed archive verified")
	}
}

// Write refuses what would make a wrong or unsafe update, leaves nothing behind, and never replaces a file.
func TestWriteRefusals(t *testing.T) {
	pub, key := testKey(t)
	_, otherKey := testKey(t)
	dir := t.TempDir()
	app := fakeBundle(t, dir)
	base := func() Options {
		return Options{Profile: profile(pub), Target: "darwin-arm64", Bundle: app, OutDir: t.TempDir(), Key: key}
	}
	empty := func(o Options) {
		t.Helper()
		if list, _ := os.ReadDir(o.OutDir); len(list) != 0 {
			t.Fatalf("files left behind: %v", list)
		}
	}
	for name, edit := range map[string]func(*Options){
		"key of another pair": func(o *Options) { o.Key = otherKey },
		"no key":              func(o *Options) { o.Key = nil },
		"bad target":          func(o *Options) { o.Target = "darwin/arm64" },
		"not a bundle":        func(o *Options) { o.Bundle = filepath.Join(app, "Contents") },
		"a file":              func(o *Options) { o.Bundle = filepath.Join(app, "Contents/Info.plist") },
		"no updates section":  func(o *Options) { o.Profile.Updates = nil },
		"placeholder key":     func(o *Options) { o.Profile.Updates = &Updates{PublicKey: "TODO", GitHub: "a/b"} },
		"github and url": func(o *Options) {
			o.Profile.Updates = &Updates{PublicKey: pub, GitHub: "a/b", URL: "https://x.example/d"}
		},
		"http url":          func(o *Options) { o.Profile.Updates = &Updates{PublicKey: pub, URL: "http://x.example/d"} },
		"github not a repo": func(o *Options) { o.Profile.Updates = &Updates{PublicKey: pub, GitHub: "https://github.com/a/b"} },
		"no slug":           func(o *Options) { o.Profile.Slug = "" },
		"path in version":   func(o *Options) { o.Profile.Version = "../1.0" },
	} {
		t.Run(name, func(t *testing.T) {
			o := base()
			edit(&o)
			_, err := Write(o)
			if err == nil {
				t.Fatal("accepted")
			}
			if strings.Contains(err.Error(), base64.StdEncoding.EncodeToString(key)) || strings.Contains(err.Error(), base64.StdEncoding.EncodeToString(otherKey)) {
				t.Fatal("the error holds a key")
			}
			empty(o)
		})
	}
	t.Run("link out of the bundle", func(t *testing.T) {
		d := t.TempDir()
		bad := fakeBundle(t, d)
		if err := os.Symlink("../../../outside", filepath.Join(bad, "Contents/escape")); err != nil {
			t.Fatal(err)
		}
		o := base()
		o.Bundle = bad
		if _, err := Write(o); err == nil {
			t.Fatal("accepted")
		}
		empty(o)
		_ = os.Remove(filepath.Join(bad, "Contents/escape"))
		if err := os.Symlink("/etc/hosts", filepath.Join(bad, "Contents/abs")); err != nil {
			t.Fatal(err)
		}
		if _, err := Write(o); err == nil {
			t.Fatal("an absolute link was accepted")
		}
		empty(o)
	})
	t.Run("existing files are kept", func(t *testing.T) {
		o := base()
		if _, err := Write(o); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(filepath.Join(o.OutDir, "update-darwin-arm64.json"))
		if _, err := Write(o); err == nil {
			t.Fatal("replaced an existing archive")
		}
		after, _ := os.ReadFile(filepath.Join(o.OutDir, "update-darwin-arm64.json"))
		if string(before) != string(after) {
			t.Fatal("the existing manifest changed")
		}
	})
}

// The archive URL is the one MyGo computes from the same section.
func TestArchiveURL(t *testing.T) {
	p := Profile{Slug: "dringgphone-mygo", Version: "1.2.3"}
	for _, tc := range []struct {
		u    Updates
		want string
	}{
		{Updates{GitHub: "o/r"}, "https://github.com/o/r/releases/download/v1.2.3/dringgphone-mygo-1.2.3-darwin-arm64.tar.gz"},
		{Updates{GitHub: "o/r", TagPrefix: "desktop-v"}, "https://github.com/o/r/releases/download/desktop-v1.2.3/dringgphone-mygo-1.2.3-darwin-arm64.tar.gz"},
		{Updates{URL: "https://dl.example.org/app/"}, "https://dl.example.org/app/dringgphone-mygo-1.2.3-darwin-arm64.tar.gz"},
	} {
		p.Updates = &tc.u
		if got := p.ArchiveURL("darwin-arm64"); got != tc.want {
			t.Fatalf("%+v: %s", tc.u, got)
		}
	}
}

func TestReleaseNotes(t *testing.T) {
	log := "# Changelog\r\n\r\n## [1.2.3] - 2026-11-30\r\n\r\n- one\r\n- two\r\n\r\n## 1.2.2\n- old\n"
	if got := ReleaseNotes(log, "1.2.3"); got != "- one\n- two" {
		t.Fatalf("%q", got)
	}
	if got := ReleaseNotes(log, "v1.2.2"); got != "- old" {
		t.Fatalf("%q", got)
	}
	if got := ReleaseNotes(log, "9.9.9"); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestParsePrivateKeyNeverEchoesTheText(t *testing.T) {
	if _, err := ParsePrivateKey("not-a-key-SECRET"); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("err %v", err)
	}
	_, key := testKey(t)
	got, err := ParsePrivateKey(" " + base64.StdEncoding.EncodeToString(key) + "\n")
	if err != nil || !got.Equal(key) {
		t.Fatalf("round trip failed: %v", err)
	}
}

// TestWriteCompatFixture writes update files of the fake bundle for scripts/check-update-files.sh, which gives them to MyGo's
// own reader. It does nothing without DRINGG_UPDATEFILES_FIXTURE (a folder).
func TestWriteCompatFixture(t *testing.T) {
	dir := os.Getenv("DRINGG_UPDATEFILES_FIXTURE")
	if dir == "" {
		t.Skip("DRINGG_UPDATEFILES_FIXTURE is not set")
	}
	pub, key := testKey(t)
	src, out := filepath.Join(dir, "source"), filepath.Join(dir, "out")
	for _, d := range []string{src, out} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	app := fakeBundle(t, src)
	if _, err := Write(Options{Profile: profile(pub), Target: "darwin-arm64", Bundle: app, OutDir: out, Key: key, Notes: "- fixture"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "public.key"), []byte(pub), 0o644); err != nil {
		t.Fatal(err)
	}
}
