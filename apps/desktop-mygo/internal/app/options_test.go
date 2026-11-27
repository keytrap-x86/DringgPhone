package app

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func envOf(m map[string]string) LookupEnv {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

// NOTE: the autopilot cases put test values into an INJECTED lookup only; no test ever sets DRINGG_IT_SERVER in the
// process environment.
// UI-001, UI-006, UI-263: exact defaults, ignored malformed seconds and bounded autopilot watchdog.
func TestParseTable(t *testing.T) {
	const pw = "s3cret-PW-9"
	ap := map[string]string{EnvAutopilotServer: "pbx.invalid", EnvAutopilotPassword: pw, DataDirEnv: "/tmp/dringg-autopilot-data"}
	cases := []struct {
		name    string
		args    []string
		env     map[string]string
		check   func(t *testing.T, r ParseResult)
		stderr  []string
		exit    bool
		code    int
		wantOut string
	}{
		{name: "defaults", check: func(t *testing.T, r ParseResult) {
			o := r.Options
			if o.NullAudio || o.NoOSIntegration || o.StartInTray || o.Trace || o.Lang != "" || o.Autopilot != nil || len(o.Links) != 0 || o.Help {
				t.Errorf("not the defaults: %+v", o)
			}
			if _, ok := o.Watchdog.Get(); ok {
				t.Error("watchdog set")
			}
		}},
		{name: "env null audio exactly 1", env: map[string]string{EnvNullAudio: "1"}, check: func(t *testing.T, r ParseResult) {
			if !r.Options.NullAudio {
				t.Error("DRINGG_NULL_AUDIO=1 ignored")
			}
		}},
		{name: "env null audio other values", env: map[string]string{EnvNullAudio: "true"}, check: func(t *testing.T, r ParseResult) {
			if r.Options.NullAudio {
				t.Error("only exactly 1 counts")
			}
		}},
		{name: "all flags", args: []string{"--null-audio", "--no-os-integration", "--start-in-tray", "--trace", "--lang", "fr", "--watchdog", "20", "--exit-after", "5"},
			check: func(t *testing.T, r ParseResult) {
				o := r.Options
				if !o.NullAudio || !o.NoOSIntegration || !o.StartInTray || !o.Trace || o.Lang != "fr" {
					t.Errorf("flags: %+v", o)
				}
				if w, _ := o.Watchdog.Get(); w != 20*time.Second {
					t.Errorf("watchdog %v", w)
				}
				if x, _ := o.ExitAfter.Get(); x != 5*time.Second {
					t.Errorf("exit-after %v", x)
				}
			}},
		{name: "non numeric seconds are ignored", args: []string{"--watchdog", "soon", "--exit-after", "-3"}, check: func(t *testing.T, r ParseResult) {
			if _, ok := r.Options.Watchdog.Get(); ok {
				t.Error("watchdog parsed")
			}
			if _, ok := r.Options.ExitAfter.Get(); ok {
				t.Error("exit-after parsed")
			}
		}},
		{name: "a missing value is no value", args: []string{"--lang"}, check: func(t *testing.T, r ParseResult) {
			if r.Options.Lang != "" {
				t.Error("lang")
			}
		}},
		{name: "a value flag consumes the next argument whatever it is", args: []string{"--lang", "--trace"}, check: func(t *testing.T, r ParseResult) {
			if r.Options.Lang != "--trace" || r.Options.Trace {
				t.Errorf("%+v", r.Options)
			}
		}},
		{name: "unknown argument is reported and skipped", args: []string{"--bogus", "--trace"}, stderr: []string{"[dringg] unknown argument ignored: --bogus"}, check: func(t *testing.T, r ParseResult) {
			if !r.Options.Trace {
				t.Error("later flags are still read")
			}
		}},
		{name: "help", args: []string{"--help"}, exit: true, code: 0, wantOut: Usage + "\n"},
		{name: "-h", args: []string{"-h"}, exit: true, code: 0, wantOut: Usage + "\n"},
		{name: "help stops the parse", args: []string{"--trace", "-h", "--bogus"}, exit: true, code: 0, wantOut: Usage + "\n"},
		{name: "help beats a missing autopilot environment", args: []string{"--autopilot", "100", "--help"}, exit: true, code: 0, wantOut: Usage + "\n"},
		{name: "a sip link", args: []string{"sip:100@example.com"}, check: func(t *testing.T, r ParseResult) {
			if !r.Options.LinkInvocation || len(r.Options.Links) != 1 || r.Options.Links[0] != "sip:100@example.com" {
				t.Errorf("%+v", r.Options)
			}
		}},
		{name: "a link invocation honours no flag", args: []string{"--no-os-integration", "--watchdog", "1", "--trace", "tel:+4915112345"}, check: func(t *testing.T, r ParseResult) {
			o := r.Options
			if o.NoOSIntegration || o.Trace || o.Help || o.Autopilot != nil || len(o.Links) != 1 {
				t.Errorf("a flag was honoured: %+v", o)
			}
			if _, ok := o.Watchdog.Get(); ok {
				t.Error("watchdog honoured")
			}
		}},
		{name: "--open-link takes the link after it and drops the rest as data", args: []string{"--open-link", "sips:a@b.c", "--autopilot", "x"}, check: func(t *testing.T, r ParseResult) {
			if len(r.Options.Links) != 1 || r.Options.Links[0] != "sips:a@b.c" || r.Options.Autopilot != nil {
				t.Errorf("%+v", r.Options)
			}
		}},
		{name: "--open-link with no link", args: []string{"--open-link", "--trace"}, check: func(t *testing.T, r ParseResult) {
			if len(r.Options.Links) != 0 || r.Options.Trace || !r.Options.LinkInvocation {
				t.Errorf("%+v", r.Options)
			}
		}},
		{name: "the environment null-audio default survives a link", env: map[string]string{EnvNullAudio: "1"}, args: []string{"tel:100"}, check: func(t *testing.T, r ParseResult) {
			if !r.Options.NullAudio {
				t.Error("env default lost")
			}
		}},
		{name: "autopilot without a destination is off, silently", args: []string{"--autopilot"}, check: func(t *testing.T, r ParseResult) {
			if r.Options.Autopilot != nil || r.Options.NullAudio {
				t.Errorf("%+v", r.Options)
			}
		}},
		{name: "autopilot needs the server", args: []string{"--autopilot", "100"}, env: map[string]string{DataDirEnv: "/d"}, stderr: []string{"--autopilot needs " + EnvAutopilotServer}, exit: true, code: ExitUsage},
		{name: "autopilot needs a password", args: []string{"--autopilot", "100"}, env: map[string]string{EnvAutopilotServer: "pbx.invalid", DataDirEnv: "/d"},
			stderr: []string{"--autopilot needs " + EnvAutopilotPassword + " or " + EnvAutopilotPassword2}, exit: true, code: ExitUsage},
		{name: "autopilot implies null audio, no OS integration and a 15 s watchdog", args: []string{"--autopilot", "100"}, env: ap, check: func(t *testing.T, r ParseResult) {
			o := r.Options
			if !o.NullAudio || !o.NoOSIntegration || o.Autopilot == nil {
				t.Fatalf("%+v", o)
			}
			if w, _ := o.Watchdog.Get(); w != 15*time.Second {
				t.Errorf("watchdog %v", w)
			}
			if o.Autopilot.User != "1003" || o.Autopilot.Server != "pbx.invalid" || o.Autopilot.Destination != "100" || o.Autopilot.Password.Reveal() != pw {
				t.Errorf("script: %v", *o.Autopilot)
			}
		}},
		{name: "autopilot caps the watchdog at 15 s and keeps a shorter one", args: []string{"--autopilot", "100", "--watchdog", "99"}, env: ap, check: func(t *testing.T, r ParseResult) {
			if w, _ := r.Options.Watchdog.Get(); w != 15*time.Second {
				t.Errorf("%v", w)
			}
		}},
		{name: "autopilot keeps a shorter watchdog", args: []string{"--watchdog", "4", "--autopilot", "100"}, env: ap, check: func(t *testing.T, r ParseResult) {
			if w, _ := r.Options.Watchdog.Get(); w != 4*time.Second {
				t.Errorf("%v", w)
			}
		}},
		{name: "autopilot password fallback and user", args: []string{"--autopilot", "100"}, env: map[string]string{EnvAutopilotServer: "s", EnvAutopilotPassword2: "p2", EnvAutopilotUser: "2001", DataDirEnv: "/d"}, check: func(t *testing.T, r ParseResult) {
			a := r.Options.Autopilot
			if a == nil || a.User != "2001" || a.Password.Reveal() != "p2" {
				t.Errorf("%v", a)
			}
		}},
		{name: "autopilot needs an isolated data folder", args: []string{"--autopilot", "100"}, env: map[string]string{EnvAutopilotServer: "s", EnvAutopilotPassword: "p"},
			stderr: []string{"--autopilot needs " + DataDirEnv + " (an isolated, disposable data folder): the run creates and deletes an account and must never touch your own data"}, exit: true, code: ExitUsage},
		{name: "an empty data folder is none", args: []string{"--autopilot", "100"}, env: map[string]string{EnvAutopilotServer: "s", EnvAutopilotPassword: "p", DataDirEnv: ""},
			stderr: []string{"--autopilot needs " + DataDirEnv + " (an isolated, disposable data folder): the run creates and deletes an account and must never touch your own data"}, exit: true, code: ExitUsage},
		{name: "an autopilot destination that looks like a link is still an autopilot run", args: []string{"--autopilot", "sip:1001@x"}, env: ap, check: func(t *testing.T, r ParseResult) {
			o := r.Options
			if o.LinkInvocation || len(o.Links) != 0 || o.Autopilot == nil || o.Autopilot.Destination != "sip:1001@x" || !o.NoOSIntegration || !o.NullAudio {
				t.Errorf("%+v", o)
			}
		}},
		{name: "a lang value that looks like a link is the language, not a link launch", args: []string{"--lang", "sip:x", "--trace"}, check: func(t *testing.T, r ParseResult) {
			o := r.Options
			if o.LinkInvocation || len(o.Links) != 0 || o.Lang != "sip:x" || !o.Trace {
				t.Errorf("%+v", o)
			}
		}},
		{name: "watchdog and exit-after values that look like links", args: []string{"--watchdog", "tel:1", "--exit-after", "sip:2"}, check: func(t *testing.T, r ParseResult) {
			if r.Options.LinkInvocation || len(r.Stderr) != 0 {
				t.Errorf("%+v %v", r.Options, r.Stderr)
			}
		}},
		{name: "help beats a link", args: []string{"sip:1@x", "--help"}, exit: true, code: 0, wantOut: Usage + "\n"},
		{name: "help before a link", args: []string{"-h", "tel:1"}, exit: true, code: 0, wantOut: Usage + "\n"},
		{name: "help after open-link", args: []string{"--open-link", "tel:1", "--help"}, exit: true, code: 0, wantOut: Usage + "\n"},
		{name: "help as the value of a flag still prints the usage", args: []string{"--lang", "--help"}, exit: true, code: 0, wantOut: Usage + "\n"},
		{name: "a link with a flag after it honours no flag", args: []string{"tel:1", "--autopilot", "x"}, env: ap, check: func(t *testing.T, r ParseResult) {
			if !r.Options.LinkInvocation || r.Options.Autopilot != nil || len(r.Options.Links) != 1 {
				t.Errorf("%+v", r.Options)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Parse(c.args, envOf(c.env))
			if r.Exit != c.exit || (c.exit && r.ExitCode != c.code) {
				t.Fatalf("exit=%v code=%d, want %v %d (%+v)", r.Exit, r.ExitCode, c.exit, c.code, r)
			}
			if c.exit && r.Stdout != c.wantOut {
				t.Errorf("stdout %q, want %q", r.Stdout, c.wantOut)
			}
			if strings.Join(r.Stderr, "\n") != strings.Join(c.stderr, "\n") {
				t.Errorf("stderr %q, want %q", r.Stderr, c.stderr)
			}
			if c.check != nil {
				c.check(t, r)
			}
		})
	}
}

// The password of the autopilot script can never be printed.
func TestAutopilotScriptNeverPrintsThePassword(t *testing.T) {
	r := Parse([]string{"--autopilot", "100"}, envOf(map[string]string{EnvAutopilotServer: "s", EnvAutopilotPassword: "hunter2-distinct", DataDirEnv: "/d"}))
	s := *r.Options.Autopilot
	for _, v := range []string{fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %s %q", s, s, s, s, s), fmt.Sprintf("%+v", r.Options.Autopilot), fmt.Sprintf("%#v", r.Options)} {
		if strings.Contains(v, "hunter2-distinct") {
			t.Errorf("the password leaks: %s", v)
		}
	}
}

func TestUsageIsTheRustLine(t *testing.T) {
	want := "dringg-desktop [--null-audio] [--no-os-integration] [--start-in-tray] [--autopilot <destination>] [--watchdog <secs>] [--exit-after <secs>] [--trace] [--lang <code>] [sip:…|sips:…|tel:…]"
	if Usage != want {
		t.Errorf("%q", Usage)
	}
}
