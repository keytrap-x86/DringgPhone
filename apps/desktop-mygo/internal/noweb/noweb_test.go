package noweb

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// shared type-checks MyGo once for the whole test binary.
var shared = New(Options{})

func run(t *testing.T, dir string, o Options) Result {
	t.Helper()
	c := shared.With(o)
	if err := c.CheckDir(filepath.Join("testdata", dir)); err != nil {
		t.Fatal(err)
	}
	return c.Result()
}

func kinds(r Result) []string {
	set := map[string]bool{}
	for _, f := range r.Findings {
		set[f.Layer+"/"+f.Rule] = true
	}
	var out []string
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func has(r Result, kind string) bool {
	for _, k := range kinds(r) {
		if k == kind {
			return true
		}
	}
	return false
}

// A native-only file is clean, and the type layer really loaded MyGo for it.
func TestCleanFixture(t *testing.T) {
	r := run(t, "clean", Options{})
	if len(r.Findings) != 0 {
		t.Errorf("findings in the clean fixture: %v", r.Findings)
	}
	if len(r.TypeErrors) != 0 {
		t.Errorf("the clean fixture must type-check, errors: %v", r.TypeErrors)
	}
	if r.TypedPackages != 1 || r.MyGoFiles != 1 {
		t.Errorf("type layer coverage: %d packages, %d MyGo files", r.TypedPackages, r.MyGoFiles)
	}
}

// Each bypass is caught, and by which layers.
func TestBypassesAreCaught(t *testing.T) {
	cases := []struct {
		dir   string
		why   string
		both  []string // found by the layer pair
		syn   []string // found by the syntax layer alone
		types []string // found by the type layer alone
	}{
		{"plain", "the web view function of ui, plainly, on the host platform", []string{"syntax/ident", "syntax/api", "types/api"}, []string{"syntax/api"}, []string{"types/api"}},
		{"alias", "the web view function of ui through a renamed import (u)", []string{"syntax/ident", "syntax/api", "types/api"}, []string{"syntax/api"}, []string{"types/api"}},
		{"dot", "WebView through a dot import", nil, []string{"syntax/api", "syntax/ident"}, []string{"types/api"}},
		{"urlfield", "WindowOptions{URL: ...} through `import m .../mygo`", nil, []string{"syntax/options", "syntax/no-content"}, []string{"types/member", "types/no-content"}},
		{"pagefield", "WindowOptions{Page: PageOptions{...}} with a Content", nil, []string{"syntax/options", "syntax/api"}, []string{"types/member", "types/api"}},
		{"pageload", "Window.Page().LoadHTML", nil, []string{"syntax/member"}, []string{"types/member"}},
		{"assign", "opts.URL = ...; NewWindow(opts)", nil, []string{"syntax/options", "syntax/no-content"}, []string{"types/member", "types/no-content"}},
		{"nocontent", "NewWindow(WindowOptions{Title: ...}) loads a page", nil, []string{"syntax/no-content"}, []string{"types/no-content"}},
		{"webviewmethod", "Window.NewWebView(WebViewOptions{})", nil, []string{"syntax/ident", "syntax/api"}, []string{"types/member", "types/api"}},
		{"plugin", "import of the maps plugin", nil, []string{"syntax/import"}, nil},
		{"intest", "a violation in a _test.go file", nil, []string{"syntax/options"}, []string{"types/member"}},
		{"linkname", "//go:linkname", nil, []string{"syntax/linkname"}, nil},
	}
	for _, c := range cases {
		t.Run(c.dir, func(t *testing.T) {
			all := run(t, c.dir, Options{})
			if len(all.Findings) == 0 {
				t.Fatalf("%s: not caught", c.why)
			}
			for _, k := range c.both {
				if !has(all, k) {
					t.Errorf("%s: expected %s in %v", c.why, k, kinds(all))
				}
			}
			syn := run(t, c.dir, Options{SyntaxOnly: true})
			for _, k := range c.syn {
				if !has(syn, k) {
					t.Errorf("%s: the syntax layer alone should report %s, has %v", c.why, k, kinds(syn))
				}
			}
			ty := run(t, c.dir, Options{TypesOnly: true})
			for _, k := range c.types {
				if !has(ty, k) {
					t.Errorf("%s: the type layer alone should report %s, has %v", c.why, k, kinds(ty))
				}
			}
			for _, f := range all.Findings {
				t.Logf("caught: %s", f)
			}
			if len(c.types) > 0 && ty.MyGoFiles == 0 {
				t.Errorf("the type layer did not load MyGo for %s", c.dir)
			}
		})
	}
}

// A helper that hands out a *mygo.Window lets a file without any MyGo import
// drive its page: only the type layer sees it.
func TestTypeLayerSeesThroughHelpers(t *testing.T) {
	if r := run(t, "hidden", Options{SyntaxOnly: true}); len(r.Findings) != 0 {
		t.Errorf("the syntax layer should not see it (nothing in the files names MyGo's page API): %v", r.Findings)
	}
	r := run(t, "hidden", Options{TypesOnly: true})
	if !has(r, "types/member") {
		t.Errorf("the type layer missed Win().Page(): %v %v", r.Findings, r.TypeErrors)
	}
}

// A file of another operating system is not type-checked on this one, but the
// syntax layer reads it.
func TestOtherOperatingSystemFileIsRead(t *testing.T) {
	r := run(t, "osonly", Options{SyntaxOnly: true})
	if !has(r, "syntax/api") || !has(r, "syntax/ident") {
		t.Errorf("osonly_windows.go not caught: %v", r.Findings)
	}
	if !strings.HasSuffix(r.Findings[0].Pos.Filename, "osonly_windows.go") {
		t.Errorf("unexpected finding %v", r.Findings[0])
	}
}

// The whole module (every package, test and platform files included) uses no
// web surface. This is the guard `make check` runs next to scripts/check-no-web.sh.
func TestModuleHasNoWebSurface(t *testing.T) {
	root := moduleRoot(t)
	c := shared.With(Options{})
	if err := c.CheckTree(root); err != nil {
		t.Fatal(err)
	}
	r := c.Result()
	for _, f := range r.Findings {
		rel, _ := filepath.Rel(root, f.Pos.Filename)
		f.Pos.Filename = rel
		t.Error(f)
	}
	t.Logf("syntax layer: %d files; type layer: %d packages, %d files that import MyGo", r.Files, r.TypedPackages, r.MyGoFiles)
	if r.Files < 50 || r.TypedPackages < 10 {
		t.Errorf("the guard read only %d files and type-checked %d packages: the walk is broken", r.Files, r.TypedPackages)
	}
	for _, e := range r.TypeErrors {
		// Not a failure (a package being written by someone else may not compile yet),
		// but visible: the syntax layer still covered those files.
		t.Logf("type layer coverage reduced: %s", e)
		if strings.Contains(e, mygoPath) {
			t.Errorf("MyGo itself could not be loaded by the type layer: %s", e)
		}
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above " + dir)
		}
		dir = parent
	}
}

// candidate matches the names of the MyGo API that may belong to the web.
var candidate = regexp.MustCompile(`(?i)webview|page|frontend|cookie|contentrule|devtools|useragent|^url$|navigat|download|browsing|protocol|^bind|^eval|session|trusted|preload|loadhtml`)

// reviewed lists names that match candidate and are NOT web: allowed on purpose.
var reviewed = setOf(
	// printing and paper sizes
	"PageSize", "PageLetter", "PageLegal", "PageTabloid", "PageA3", "PageA4", "PageA5", "PDFOptions.PageSize",
	// native paths, share sheets, window chrome
	"PathDownloads", "ShareOptions.URL", "VibrancyUnderPage", "QuitEvent.SessionEnding", "RoleToggleDevTools",
	"ContextMenuDownloadImage", "ContextMenuDownloadLink", "ContextMenuDownloadMedia", "SiteDataCookies",
	// native window: capture of its content, the ui kit
	"Window.CapturePage", "Element.Bind", "Element.FocusBind", "CurrentPage", "Route.Page",
	"CodePageDown", "CodePageUp", "KeyPageDown", "KeyPageUp", "RoleNavigation",
	// shell and deep-link names
	"Shell.OpenURL", "Shell.OpenExternal",
	// error and request types that carry a URL but belong to forbidden APIs
	"LoadError.URL", "NavigateEvent.URL", "WindowOpenRequest.URL", "CertificateError.URL", "CookieFilter.URL",
	"Download.URL", "DownloadEvent.URL", "WebViewOptions.URL", "Session.Cookies",
)

// Every exported name of MyGo that looks web-related is either in the table of
// forbidden names or reviewed here. An upgrade of MyGo that adds one fails this
// test until it is classified, so the table cannot silently fall behind.
func TestAPIIsClassified(t *testing.T) {
	var unclassified []string
	for _, pkgPath := range []string{mygoPath, uiPath} {
		for _, name := range exportedNames(t, pkgPath) {
			short := name
			member := short
			if i := strings.Index(short, "."); i >= 0 {
				member = short[i+1:]
			}
			if !candidate.MatchString(member) {
				continue
			}
			forbidden := memberForbidden[short] || (pkgPath == mygoPath && rootForbidden[short]) || (pkgPath == uiPath && uiForbidden[short])
			// Members of a forbidden type are covered by the type.
			if i := strings.Index(short, "."); i >= 0 {
				owner := short[:i]
				forbidden = forbidden || (pkgPath == mygoPath && rootForbidden[owner]) || (pkgPath == uiPath && uiForbidden[owner])
			}
			if !forbidden && !reviewed[short] {
				unclassified = append(unclassified, pkgPath+"."+short)
			}
		}
	}
	if len(unclassified) > 0 {
		t.Errorf("MyGo names that look web-related and are neither forbidden (api.go) nor reviewed (this file):\n%s", strings.Join(unclassified, "\n"))
	}
	// The table itself names only things that exist.
	root := map[string]bool{}
	for _, n := range exportedNames(t, mygoPath) {
		root[n] = true
	}
	for n := range rootForbidden {
		if !root[n] {
			t.Errorf("api.go forbids %s, which MyGo no longer exports: remove it", n)
		}
	}
	for n := range memberForbidden {
		if !root[n] && !strings.HasPrefix(n, "Tester.") {
			t.Errorf("api.go forbids %s, which MyGo no longer exports: remove it", n)
		}
	}
}

// build, docs, vendor and node_modules are skipped only directly under the root: a
// package that is merely CALLED docs or build deeper in the tree is compiled by Go
// and so is checked. testdata and hidden folders are skipped everywhere, as Go does.
func TestWalkSkipsOnlyWhatGoDoesNotCompile(t *testing.T) {
	root := t.TempDir()
	bad := "package x\n\nimport u \"github.com/egoist/mygo/ui\"\n\nvar _ = u.WebView\n"
	for dir, flagged := range map[string]bool{
		"docs": false, "build": false, "vendor": false, "node_modules": false, "testdata": false, ".local": false, "_old": false,
		"internal/x/docs": true, "internal/x/build": true, "pkg/vendor": true, "pkg/node_modules": true,
		"internal/x/testdata": false, "internal/x/.hidden": false,
		"build/out/y": false, "docs/z": false, "cmd/tool": true,
	} {
		path := filepath.Join(root, filepath.FromSlash(dir))
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "x.go"), []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = flagged
	}
	c := shared.With(Options{SyntaxOnly: true})
	if err := c.CheckTree(root); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, f := range c.Result().Findings {
		rel, _ := filepath.Rel(root, filepath.Dir(f.Pos.Filename))
		found[filepath.ToSlash(rel)] = true
	}
	for _, d := range []string{"internal/x/docs", "internal/x/build", "pkg/vendor", "pkg/node_modules", "cmd/tool"} {
		if !found[d] {
			t.Errorf("%s is compiled by Go but was skipped", d)
		}
	}
	for _, d := range []string{"docs", "build", "vendor", "node_modules", "testdata", ".local", "_old", "internal/x/testdata", "internal/x/.hidden", "build/out/y", "docs/z"} {
		if found[d] {
			t.Errorf("%s was checked, but Go does not compile it (or it is not source)", d)
		}
	}
}
