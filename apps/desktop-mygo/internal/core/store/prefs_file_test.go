package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"dringgphone/desktop/internal/core/platform"
)

var _ platform.Preferences = (*FilePreferences)(nil)

func readSample(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func prefsFileBytes(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, PreferencesFileName))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func get(p platform.Preferences, k string) (string, bool) { return p.GetString(k).Get() }

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("temp file left: %s", e.Name())
		}
	}
}

// Rust: prefs_file.rs::round_trips_escaped_values_and_survives_reopen
func TestRoundTripsEscapedValuesAndSurvivesReopen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "prefs-rt")
	p := OpenFilePreferences(dir)
	p.SetString("org.dringg.phone.desktop.dev.pref.appearance", "dark")
	p.SetString("weird=key", "a=b\\c\nd\re")
	platform.SetBool(p, "flag", true)
	q := OpenFilePreferences(dir)
	if v, _ := get(q, "org.dringg.phone.desktop.dev.pref.appearance"); v != "dark" {
		t.Fatalf("appearance = %q", v)
	}
	if v, _ := get(q, "weird=key"); v != "a=b\\c\nd\re" {
		t.Fatalf("weird=key = %q", v)
	}
	if b, ok := platform.GetBool(q, "flag").Get(); !ok || !b {
		t.Fatal("flag")
	}
	q.Remove("flag")
	if platform.GetBool(OpenFilePreferences(dir), "flag").IsSome() {
		t.Fatal("flag still present after Remove")
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(filepath.Join(dir, PreferencesFileName))
		if err != nil {
			t.Fatal(err)
		}
		if mode := st.Mode().Perm(); mode != 0o600 {
			t.Fatalf("mode = %o", mode)
		}
	}
	assertNoTempFiles(t, dir)
}

// Rust: prefs_file.rs::unknown_version_or_garbage_reads_as_empty
func TestUnknownVersionOrGarbageReadsAsEmpty(t *testing.T) {
	if _, ok := ParsePreferences("# dringg-preferences 2\na=b\n"); ok {
		t.Fatal("v2 parsed")
	}
	if _, ok := ParsePreferences(""); ok {
		t.Fatal("empty parsed")
	}
	m, ok := ParsePreferences("# dringg-preferences 1\n\n# comment\nnoequals\nk=v\n")
	if !ok || len(m) != 1 || m["k"] != "v" {
		t.Fatalf("m = %v ok=%v", m, ok)
	}
	dir := filepath.Join(t.TempDir(), "prefs-garbage")
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, PreferencesFileName), []byte("\xff\xfe binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	if OpenFilePreferences(dir).GetString("k").IsSome() {
		t.Fatal("garbage file produced a value")
	}
}

// new (no Rust test)
func TestSampleFilesAreByteExactAndRoundTrip(t *testing.T) {
	for _, name := range []string{"preferences_basic.txt", "preferences_escapes.txt"} {
		raw := readSample(t, name)
		m, ok := ParsePreferences(string(raw))
		if !ok {
			t.Fatalf("%s: not parsed", name)
		}
		if got := SerializePreferences(m); got != string(raw) {
			t.Fatalf("%s: serialize(parse(file)) differs:\n%q\n%q", name, got, raw)
		}
		// Through the real store: open the sample, force a rewrite, the bytes are identical.
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, PreferencesFileName), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		p := OpenFilePreferences(dir)
		p.SetString("zz.extra", "1")
		p.Remove("zz.extra")
		if got := prefsFileBytes(t, dir); !bytes.Equal(got, raw) {
			t.Fatalf("%s: rewritten bytes differ:\n%q\n%q", name, got, raw)
		}
	}
}

// new (no Rust test)
func TestSampleBasicValues(t *testing.T) {
	m, _ := ParsePreferences(string(readSample(t, "preferences_basic.txt")))
	want := map[string]string{
		"org.dringg.phone.desktop.pref.appearance":                                       "dark",
		"org.dringg.phone.desktop.pref.audioInput":                                       "coreaudio\x1fMacBook Microphone",
		"org.dringg.phone.desktop.pref.hasPassword.00000000-0000-0000-0000-000000000001": "true",
		"org.dringg.phone.desktop.pref.hasPassword.0f8fad5b-d9cb-469f-a165-70867728950e": "true",
		"org.dringg.phone.desktop.pref.hostedProfileIDs":                                 `["00000000-0000-0000-0000-000000000001","0f8fad5b-d9cb-469f-a165-70867728950e"]`,
	}
	if len(m) != len(want) {
		t.Fatalf("len = %d", len(m))
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%q = %q, want %q", k, m[k], v)
		}
	}
}

// new (no Rust test)
func TestSampleEscapesBuiltInCodeEqualsFile(t *testing.T) {
	m := map[string]string{
		"weird=key":   "a=b\\c\nd\re",
		"empty":       "",
		"multi\nline": "l1\nl2\r\nl3",
		"unicode.é":   "日本語 ✓ ünï",
		"back\\slash": `C:\dir\file`,
	}
	if got := SerializePreferences(m); got != string(readSample(t, "preferences_escapes.txt")) {
		t.Fatalf("got %q", got)
	}
}

// new (no Rust test)
func TestSampleCRLFAndVersion2(t *testing.T) {
	m, ok := ParsePreferences(string(readSample(t, "preferences_crlf.txt")))
	if !ok || len(m) != 2 || m["k"] != "v" || m["z"] != "last" {
		t.Fatalf("crlf: %v %v", m, ok)
	}
	if _, ok := ParsePreferences(string(readSample(t, "preferences_v2.txt"))); ok {
		t.Fatal("v2 accepted")
	}
	// A file of an unknown version is replaced on the next write.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, PreferencesFileName), readSample(t, "preferences_v2.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := OpenFilePreferences(dir)
	if p.GetString("k").IsSome() {
		t.Fatal("v2 value visible")
	}
	p.SetString("a", "b")
	if got := string(prefsFileBytes(t, dir)); got != "# dringg-preferences 1\na=b\n" {
		t.Fatalf("got %q", got)
	}
}

// new (no Rust test)
func TestEscapingEdgeCases(t *testing.T) {
	long := strings.Repeat("ab=c\\d\ne\rf é日本", 100_000)
	cases := map[string]string{
		"separator":           "a=b=c",
		"only separator":      "=",
		"newline":             "l1\nl2\n",
		"cr":                  "x\ry\r",
		"crlf":                "x\r\ny",
		"backslash":           `\`,
		"backslash n text":    `\n literal`,
		"double backslash":    `\\`,
		"backslash e text":    `\e`,
		"unicode":             "héllo 日本語 \U0001F600 ✓",
		"empty":               "",
		"leading hash":        "#not a comment",
		"spaces kept":         "  padded  ",
		"tab and control":     "a\tb\x1fc\x00d",
		"very long":           long,
		"backslash multibyte": `\é`,
	}
	for name, v := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := OpenFilePreferences(dir)
			p.SetString("k", v)
			p.SetString("p."+v+"key", "val") // also as (part of) a key
			q := OpenFilePreferences(dir)
			if got, ok := get(q, "k"); !ok || got != v {
				t.Fatalf("value did not round trip (len %d vs %d)", len(got), len(v))
			}
			if got, ok := get(q, "p."+v+"key"); !ok || got != "val" {
				t.Fatal("key did not round trip")
			}
			if strings.Count(string(prefsFileBytes(t, dir)), "\n") != 3 {
				t.Fatal("each entry must be exactly one physical line (header + 2)")
			}
		})
	}
}

// new (no Rust test)
func TestUnescapeLeniency(t *testing.T) {
	cases := []struct{ in, want string }{
		{`a\nb`, "a\nb"}, {`a\rb`, "a\rb"}, {`a\eb`, "a=b"}, {`a\\b`, `a\b`},
		{`a\xb`, "axb"}, {`a\é`, "aé"}, {`trailing\`, "trailing"}, {`\`, ""}, {`\\\`, `\`}, {`a\=b`, "a=b"},
	}
	for _, c := range cases {
		if got := unescapePref(c.in); got != c.want {
			t.Errorf("unescape(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// new (no Rust test)
func TestParseGrammarDetails(t *testing.T) {
	type tc struct {
		name, text string
		ok         bool
		want       map[string]string
	}
	for _, c := range []tc{
		{"no trailing newline", "# dringg-preferences 1\nk=v", true, map[string]string{"k": "v"}},
		{"header only", "# dringg-preferences 1", true, map[string]string{}},
		{"header with trailing space", "# dringg-preferences 1 \nk=v\n", false, nil},
		{"header with BOM", "\ufeff# dringg-preferences 1\nk=v\n", false, nil},
		{"leading blank line", "\n# dringg-preferences 1\nk=v\n", false, nil},
		{"crlf header", "# dringg-preferences 1\r\nk=v\r\n", true, map[string]string{"k": "v"}},
		{"bare CR at the end is kept", "# dringg-preferences 1\nk=v\r", true, map[string]string{"k": "v\r"}},
		{"bare CR inside a line is kept", "# dringg-preferences 1\nk=a\rb\n", true, map[string]string{"k": "a\rb"}},
		{"split at first equals", "# dringg-preferences 1\nk=a=b\n", true, map[string]string{"k": "a=b"}},
		{"duplicate key last wins", "# dringg-preferences 1\nk=1\nk=2\n", true, map[string]string{"k": "2"}},
		{"duplicate through escapes", "# dringg-preferences 1\na\\eb=1\na\\x\\eb=2\n", true, map[string]string{"a=b": "1", "ax=b": "2"}},
		{"no trim", "# dringg-preferences 1\n k = v \n", true, map[string]string{" k ": " v "}},
		{"whitespace-only line has no equals", "# dringg-preferences 1\n   \nk=v\n", true, map[string]string{"k": "v"}},
		{"indented comment is a key-less line", "# dringg-preferences 1\n #x\nk=v\n", true, map[string]string{"k": "v"}},
		{"indented comment with equals is an entry", "# dringg-preferences 1\n #x=1\n", true, map[string]string{" #x": "1"}},
		{"empty key", "# dringg-preferences 1\n=v\n", true, map[string]string{"": "v"}},
		{"empty key and value", "# dringg-preferences 1\n=\n", true, map[string]string{"": ""}},
		{"comment with equals skipped", "# dringg-preferences 1\n#k=v\n", true, map[string]string{}},
		{"header again later is a comment", "# dringg-preferences 1\n# dringg-preferences 1\nk=v\n", true, map[string]string{"k": "v"}},
	} {
		m, ok := ParsePreferences(c.text)
		if ok != c.ok {
			t.Errorf("%s: ok = %v", c.name, ok)
			continue
		}
		if !ok {
			continue
		}
		if len(m) != len(c.want) {
			t.Errorf("%s: %v, want %v", c.name, m, c.want)
			continue
		}
		for k, v := range c.want {
			if got, found := m[k]; !found || got != v {
				t.Errorf("%s: %q = %q (%v), want %q", c.name, k, got, found, v)
			}
		}
	}
}

// new (no Rust test)
func TestSerializeOrderIsByteOrderOfUnescapedKey(t *testing.T) {
	m := map[string]string{"b": "2", "a": "1", "B": "0", "é": "9", "a=": "x", "a\n": "y", "": "e"}
	// byte order: "" < "B" < "a" < "a\n" < "a=" < "b" < "é"
	want := "# dringg-preferences 1\n=e\nB=0\na=1\na\\n=y\na\\e=x\nb=2\né=9\n"
	if got := SerializePreferences(m); got != want {
		t.Fatalf("got %q", got)
	}
	if SerializePreferences(nil) != "# dringg-preferences 1\n" {
		t.Fatal("empty map")
	}
}

// new (no Rust test)
func TestKeyBeginningWithHashIsLostOnReload(t *testing.T) {
	dir := t.TempDir()
	p := OpenFilePreferences(dir)
	p.SetString("#key", "v") // port as is: written as a comment line...
	p.SetString("kept", "1")
	if v, _ := get(p, "#key"); v != "v" {
		t.Fatal("in memory the value is visible")
	}
	if !strings.Contains(string(prefsFileBytes(t, dir)), "\n#key=v\n") {
		t.Fatal("written as a line starting with '#'")
	}
	q := OpenFilePreferences(dir)
	if q.GetString("#key").IsSome() {
		t.Fatal("a '#' key must be lost on reload")
	}
	if v, _ := get(q, "kept"); v != "1" {
		t.Fatal("other keys survive")
	}
	// ... and it disappears from the file at the next write of the reloaded store.
	q.SetString("more", "2")
	if strings.Contains(string(prefsFileBytes(t, dir)), "#key") {
		t.Fatal("lost key still in the file")
	}
}

// new (no Rust test)
func TestMissingFileIsEmptyAndFirstWriteCreatesFolders(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "a", "b", "DringgPhoneDesktop")
	p := OpenFilePreferences(dir)
	if p.GetString("x").IsSome() {
		t.Fatal("value from nowhere")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("Open must not create the folder")
	}
	if p.Path() != filepath.Join(dir, "preferences.txt") {
		t.Fatalf("path = %s", p.Path())
	}
	p.SetString("x", "1")
	if got := string(prefsFileBytes(t, dir)); got != "# dringg-preferences 1\nx=1\n" {
		t.Fatalf("got %q", got)
	}
}

// new (no Rust test)
func TestUnchangedSetAndMissingRemoveDoNotWrite(t *testing.T) {
	dir := t.TempDir()
	p := OpenFilePreferences(dir)
	p.Remove("absent")
	if _, err := os.Stat(p.Path()); !os.IsNotExist(err) {
		t.Fatal("Remove of an absent key wrote the file")
	}
	p.SetString("k", "v")
	if err := os.Remove(p.Path()); err != nil {
		t.Fatal(err)
	}
	p.SetString("k", "v") // unchanged: no write
	if _, err := os.Stat(p.Path()); !os.IsNotExist(err) {
		t.Fatal("unchanged SetString wrote the file")
	}
	p.SetString("k", "w")
	if _, err := os.Stat(p.Path()); err != nil {
		t.Fatal("changed SetString did not write")
	}
}

// new (no Rust test)
func TestUnknownKeysArePreserved(t *testing.T) {
	dir := t.TempDir()
	text := "# dringg-preferences 1\nfuture.key=1\norg.dringg.phone.desktop.pref.appearance=dark\n"
	if err := os.WriteFile(filepath.Join(dir, PreferencesFileName), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	p := OpenFilePreferences(dir)
	p.SetString("org.dringg.phone.desktop.pref.appearance", "light")
	want := "# dringg-preferences 1\nfuture.key=1\norg.dringg.phone.desktop.pref.appearance=light\n"
	if got := string(prefsFileBytes(t, dir)); got != want {
		t.Fatalf("got %q", got)
	}
}

// new (no Rust test)
func TestExistingFileIsReplacedWith0600AtomicallyWithoutTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, PreferencesFileName)
	if err := os.WriteFile(path, []byte("# dringg-preferences 1\nold=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := OpenFilePreferences(dir)
	p.SetString("new", "2")
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(path)
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %o", st.Mode().Perm())
		}
	}
	assertNoTempFiles(t, dir)
	if got := string(prefsFileBytes(t, dir)); got != "# dringg-preferences 1\nnew=2\nold=1\n" {
		t.Fatalf("got %q", got)
	}
}

// new (no Rust test)
func TestWriteFailuresAreReportedOnEveryFailureAndKeepMemory(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("i am a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := OpenFilePreferences(blocker) // "folder" is a regular file: every write fails
	var msgs []string
	p.SetErrorSink(func(s string) { msgs = append(msgs, s) })
	p.SetString("a", "1")
	p.SetString("b", "2")
	p.Remove("a")
	if len(msgs) != 3 {
		t.Fatalf("messages = %d (%v), want one per failure", len(msgs), msgs)
	}
	for _, m := range msgs {
		if !strings.HasPrefix(m, "[dringg] preferences could not be saved to "+p.Path()+": ") {
			t.Fatalf("message = %q", m)
		}
	}
	if p.GetString("a").IsSome() {
		t.Fatal("a was removed in memory")
	}
	if v, _ := get(p, "b"); v != "2" {
		t.Fatal("b stays in memory after a failed write")
	}
}

// new (no Rust test)
func TestTrySetStringFailureLeavesMemoryUntouched(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := OpenFilePreferences(blocker)
	err := p.TrySetString("k", "v")
	if !errors.Is(err, ErrHostedRoutingNotSaved) || err.Error() != "Hosted routing could not be saved" {
		t.Fatalf("err = %v", err)
	}
	if p.GetString("k").IsSome() {
		t.Fatal("memory updated although the write failed")
	}
}

// new (no Rust test)
func TestTrySetStringWritesEvenWhenUnchangedAndUpdatesMemory(t *testing.T) {
	dir := t.TempDir()
	p := OpenFilePreferences(dir)
	if err := p.TrySetString("k", "v"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.Path()); err != nil {
		t.Fatal(err)
	}
	if err := p.TrySetString("k", "v"); err != nil { // same value: still written
		t.Fatal(err)
	}
	if got := string(prefsFileBytes(t, dir)); got != "# dringg-preferences 1\nk=v\n" {
		t.Fatalf("got %q", got)
	}
	if v, _ := get(OpenFilePreferences(dir), "k"); v != "v" {
		t.Fatal("not durable")
	}
}

// new (no Rust test)
func TestInvalidUTF8TextIsSanitisedSoTheFileStaysReadable(t *testing.T) {
	dir := t.TempDir()
	p := OpenFilePreferences(dir)
	p.SetString("k", "a\xffb")
	p.SetString("other", "ok")
	q := OpenFilePreferences(dir)
	if v, _ := get(q, "k"); v != "a\ufffdb" {
		t.Fatalf("k = %q", v)
	}
	if v, _ := get(q, "other"); v != "ok" {
		t.Fatal("file became unreadable")
	}
}

// new (no Rust test)
func TestConcurrentUse(t *testing.T) {
	dir := t.TempDir()
	p := OpenFilePreferences(dir)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				k := string(rune('a' + i))
				p.SetString(k, strings.Repeat("x", j))
				_ = p.GetString(k)
				_ = p.TrySetString(k+"2", "v")
			}
		}(i)
	}
	wg.Wait()
	q := OpenFilePreferences(dir)
	for i := 0; i < 8; i++ {
		if v, _ := get(q, string(rune('a'+i))); v != strings.Repeat("x", 9) {
			t.Fatalf("key %d = %q", i, v)
		}
	}
	assertNoTempFiles(t, dir)
}

// new (no Rust test)
func TestWriteFileAtomicallyRejectsPathWithoutParent(t *testing.T) {
	if err := WriteFileAtomically("", []byte("x")); err == nil || err.Error() != "no parent folder" {
		t.Fatalf("err = %v", err)
	}
}

// new (no Rust test)
func TestDefaultTrySetStringOfInMemoryStaysUnavailable(t *testing.T) {
	// Documents the contrast: the in-memory store has no durable backing, the file store has.
	if err := platform.NewInMemoryPreferences().TrySetString("k", "v"); !errors.Is(err, platform.ErrDurablePreferencesUnavailable) {
		t.Fatal(err)
	}
}
