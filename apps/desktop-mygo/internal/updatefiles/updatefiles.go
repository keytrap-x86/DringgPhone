// Package updatefiles writes the two files an installed copy of the app updates from, for ONE finished app bundle: the archive
// `<slug>-<version>-<target>.tar.gz` and the manifest `update-<target>.json`, in the format of MyGo's updater (mygo.Updater
// reads them: a gzip tar of the bundle, the Ed25519 signature of the archive's SHA-256 digest in base64, a small JSON manifest).
//
// It exists because the production macOS scripts add the core library and sign, notarize and staple the bundle AFTER
// `mygo build`: the update files `mygo build` could write would describe another bundle. This package is given the delivered
// bundle instead. `mygo build` must then NOT be given the update signing key (it would write its own archive of its own bundle).
//
// What it deliberately leaves out: delta updates (the manifest has none, so apps download the archive) and uploading.
// The format was read from github.com/egoist/mygo v0.10.0 (cmd/mygo/updates.go, internal/update); a MyGo upgrade must
// re-check it (docs/packaging.md, "Self-update releases").
//
// The private key is taken as a value by Write and never printed, logged or put in an error.
package updatefiles

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Profile is what Write needs of the release configuration (mygo.release.json).
type Profile struct {
	Name    string   `json:"name"`
	Slug    string   `json:"slug"`
	Version string   `json:"version"`
	Updates *Updates `json:"updates"`
}

// Updates is the `updates` section of the configuration, as MyGo reads it.
type Updates struct {
	PublicKey string `json:"publicKey"`
	GitHub    string `json:"github"`
	TagPrefix string `json:"tagPrefix"`
	URL       string `json:"url"`
}

// Manifest is update-<target>.json. The field names are MyGo's (internal/update.Manifest); deltas and previous archives are
// left out.
type Manifest struct {
	Version   string `json:"version"`
	Notes     string `json:"notes,omitempty"`
	Date      string `json:"date,omitempty"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

var (
	slugRE    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	versionRE = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]*$`)
	targetRE  = regexp.MustCompile(`^(darwin|windows|linux)-(arm64|amd64|universal)$`)
	githubRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// LoadProfile reads and validates the release configuration: it must name a slug, a version and an `updates` section with the
// public key and exactly one of `github` (owner/name) and `url` (an HTTPS directory).
func LoadProfile(path string) (Profile, error) {
	var p Profile
	data, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return p, p.validate()
}

func (p Profile) validate() error {
	switch {
	case !slugRE.MatchString(p.Slug):
		return fmt.Errorf("the profile needs an explicit slug of lower-case letters, digits and single hyphens (got %q)", p.Slug)
	case !versionRE.MatchString(p.Version):
		return fmt.Errorf("the profile's version %q is not a version", p.Version)
	case p.Updates == nil:
		return errors.New("the profile has no updates section: add updates.publicKey and updates.github (or url) first")
	}
	u := p.Updates
	if _, err := parsePublic(u.PublicKey); err != nil {
		return err
	}
	switch {
	case (u.GitHub == "") == (u.URL == ""):
		return errors.New("updates needs either github (owner/name) or url")
	case u.GitHub != "" && !githubRE.MatchString(u.GitHub):
		return fmt.Errorf("updates.github %q is not owner/name", u.GitHub)
	case u.URL != "":
		pu, err := url.Parse(u.URL)
		if err != nil || pu.Scheme != "https" || pu.Host == "" || strings.ContainsAny(u.URL, "?#") {
			return fmt.Errorf("updates.url %q is not the HTTPS URL of a directory", u.URL)
		}
	}
	return nil
}

// ArchiveName is the file name of the archive of target.
func (p Profile) ArchiveName(target string) string {
	return p.Slug + "-" + p.Version + "-" + target + ".tar.gz"
}

// ManifestName is the file name of the manifest of target.
func ManifestName(target string) string { return "update-" + target + ".json" }

// ArchiveURL is where the archive of this version will be published, as MyGo computes it: the release tagged
// <tagPrefix><version> on GitHub (the prefix defaults to "v"), or the file in the url directory.
func (p Profile) ArchiveURL(target string) string {
	u, name := p.Updates, p.ArchiveName(target)
	if u.GitHub == "" {
		return strings.TrimSuffix(u.URL, "/") + "/" + url.PathEscape(name)
	}
	prefix := u.TagPrefix
	if prefix == "" {
		prefix = "v"
	}
	return "https://github.com/" + u.GitHub + "/releases/download/" + url.PathEscape(prefix+p.Version) + "/" + url.PathEscape(name)
}

func parsePublic(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("updates.publicKey is not the public key of mygo keygen")
	}
	return ed25519.PublicKey(b), nil
}

// ParsePrivateKey decodes the contents of mygo-update.key (base64 of the 64-byte Ed25519 private key). The error never
// contains the text.
func ParsePrivateKey(text string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, errors.New("the update signing key is not the private key of mygo keygen")
	}
	return ed25519.PrivateKey(b), nil
}

// Options are the inputs of Write.
type Options struct {
	Profile Profile
	// Target is MyGo's name of the platform, such as darwin-arm64: the app built for it reads update-<target>.json.
	Target string
	// Bundle is the finished app (on macOS the signed, notarized and stapled .app directory). It becomes the single top-level
	// entry of the archive, under its own name.
	Bundle string
	// OutDir receives the two files. Existing files are never replaced.
	OutDir string
	// Key signs the archive; it must be the pair of the profile's public key.
	Key ed25519.PrivateKey
	// Notes are the release notes (Markdown) put in the manifest; empty: none.
	Notes string
	// Now is the build date of the manifest (zero: time.Now).
	Now time.Time
}

// Result names what Write wrote.
type Result struct {
	Archive, Manifest string
	Size              int64
	SHA256            string
	URL               string
}

// Write archives the bundle, signs the archive and writes the manifest. It then reads both back: the signature must verify
// with the PROFILE's public key and the manifest must describe the archive on disk. On any failure the files it created are
// removed.
func Write(o Options) (res Result, err error) {
	if err := o.Profile.validate(); err != nil {
		return res, err
	}
	if !targetRE.MatchString(o.Target) {
		return res, fmt.Errorf("target %q is not <os>-<arch>", o.Target)
	}
	pub, _ := parsePublic(o.Profile.Updates.PublicKey)
	if len(o.Key) != ed25519.PrivateKeySize || !pub.Equal(o.Key.Public()) {
		return res, errors.New("the update signing key does not match updates.publicKey of the profile")
	}
	info, err := os.Lstat(o.Bundle)
	if err != nil {
		return res, err
	}
	if !info.IsDir() {
		return res, fmt.Errorf("%s is not a directory", o.Bundle)
	}
	if strings.HasPrefix(o.Target, "darwin-") && !strings.HasSuffix(o.Bundle, ".app") {
		return res, errors.New("a macOS update holds exactly one .app bundle")
	}
	res.Archive = filepath.Join(o.OutDir, o.Profile.ArchiveName(o.Target))
	res.Manifest = filepath.Join(o.OutDir, ManifestName(o.Target))
	res.URL = o.Profile.ArchiveURL(o.Target)
	var created []string
	defer func() {
		if err != nil {
			for _, p := range created {
				_ = os.Remove(p)
			}
		}
	}()

	f, err := os.OpenFile(res.Archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return res, err
	}
	created = append(created, res.Archive)
	sum := sha256.New()
	err = writeArchive(io.MultiWriter(f, sum), o.Bundle)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return res, err
	}
	st, err := os.Stat(res.Archive)
	if err != nil {
		return res, err
	}
	const maxArchive = 1 << 30 // the updater refuses a larger archive
	if st.Size() <= 0 || st.Size() > maxArchive {
		return res, fmt.Errorf("the archive is %d bytes: the updater accepts at most %d", st.Size(), int64(maxArchive))
	}
	digest := sum.Sum(nil)
	res.Size, res.SHA256 = st.Size(), fmt.Sprintf("%x", digest)

	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	m := Manifest{Version: o.Profile.Version, Notes: strings.TrimSpace(o.Notes), Date: now.UTC().Format(time.RFC3339),
		URL: res.URL, Size: res.Size, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(o.Key, digest))}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return res, err
	}
	mf, err := os.OpenFile(res.Manifest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return res, err
	}
	created = append(created, res.Manifest)
	_, err = mf.Write(append(data, '\n'))
	if cerr := mf.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return res, err
	}
	return res, Verify(o.Profile, o.Target, o.OutDir)
}

// Verify reads the manifest and the archive of target in dir back as an installed app would: the manifest is complete and is
// this version's, the archive has the manifest's size, and its signature verifies with the profile's public key.
func Verify(p Profile, target, dir string) error {
	if err := p.validate(); err != nil {
		return err
	}
	pub, _ := parsePublic(p.Updates.PublicKey)
	data, err := os.ReadFile(filepath.Join(dir, ManifestName(target)))
	if err != nil {
		return err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	if m.Version != p.Version || m.URL != p.ArchiveURL(target) || m.Signature == "" {
		return errors.New("the manifest does not describe this version's archive")
	}
	f, err := os.Open(filepath.Join(dir, p.ArchiveName(target)))
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, f)
	if err != nil {
		return err
	}
	if n != m.Size {
		return fmt.Errorf("the archive is %d bytes, the manifest says %d", n, m.Size)
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil || !ed25519.Verify(pub, sum.Sum(nil), sig) {
		return errors.New("the archive is not signed with the profile's update key")
	}
	return nil
}

// writeArchive writes bundle (a directory) as a gzip tar whose single top-level entry is the bundle's own name: regular files,
// directories and symbolic links with their permissions, no owner. Anything else in the bundle, an absolute link or a link
// that leaves the bundle is refused (the updater refuses them when it extracts).
func writeArchive(w io.Writer, bundle string) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gz)
	root := filepath.Dir(bundle)
	bundleName := filepath.ToSlash(filepath.Base(bundle))
	err = filepath.WalkDir(bundle, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		link := ""
		switch mode := info.Mode(); {
		case mode&fs.ModeSymlink != 0:
			if link, err = os.Readlink(p); err != nil {
				return err
			}
			resolved := filepath.ToSlash(filepath.Join(filepath.Dir(rel), link))
			if filepath.IsAbs(link) || !fs.ValidPath(resolved) || (resolved != bundleName && !strings.HasPrefix(resolved, bundleName+"/")) {
				return fmt.Errorf("the link %s points outside the app", name)
			}
		case mode.IsDir(), mode.IsRegular():
		default:
			return fmt.Errorf("%s is neither a file, a directory nor a symbolic link", name)
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = name
		if d.IsDir() {
			hdr.Name += "/"
		}
		hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "", ""
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		_, err = io.Copy(tw, f)
		f.Close()
		return err
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// ReleaseNotes returns the section of a Markdown changelog under the "## <version>" heading ("## [<version>] - date" as in
// Keep a Changelog too), or "" when there is none. Same rule as MyGo's.
func ReleaseNotes(changelog, version string) string {
	var notes []string
	in := false
	version = strings.TrimPrefix(version, "v")
	for _, line := range strings.Split(strings.ReplaceAll(changelog, "\r\n", "\n"), "\n") {
		if rest, ok := strings.CutPrefix(line, "## "); ok {
			if in {
				break
			}
			fields := strings.Fields(rest)
			in = false
			if len(fields) > 0 {
				h := fields[0]
				if r, ok := strings.CutPrefix(h, "["); ok {
					h, _, _ = strings.Cut(r, "]")
				}
				in = strings.TrimPrefix(h, "v") == version
			}
			continue
		}
		if in {
			notes = append(notes, line)
		}
	}
	return strings.TrimSpace(strings.Join(notes, "\n"))
}
