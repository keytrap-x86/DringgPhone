package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/platform/links"
)

// Process exit codes (Rust `main.rs`): 0 normal quit or a successful autopilot run, 1 failure (the main window could
// not be opened, an autopilot run failed, start-up failed), 2 usage or environment error, 3 watchdog, 4 (added) another
// instance is running but does not answer.
const (
	ExitOK       = 0
	ExitFailed   = 1
	ExitUsage    = 2
	ExitWatchdog = 3
	// ExitInstanceUnresponsive: another instance holds the single-instance endpoint but does not answer (BootResult.Fatal).
	ExitInstanceUnresponsive = 4
)

// Usage is the usage line of `--help` (Rust text, byte for byte).
const Usage = "dringg-desktop [--null-audio] [--no-os-integration] [--start-in-tray] [--autopilot <destination>] [--watchdog <secs>] [--exit-after <secs>] [--trace] [--lang <code>] [sip:…|sips:…|tel:…]"

// Environment variable names of the command line options and of the autopilot.
const (
	EnvNullAudio          = "DRINGG_NULL_AUDIO"
	EnvAutopilotServer    = "DRINGG_IT_SERVER"
	EnvAutopilotPassword  = "DRINGG_AUTOPILOT_PASSWORD"
	EnvAutopilotPassword2 = "EXT1003_PASSWORD"
	EnvAutopilotUser      = "DRINGG_AUTOPILOT_USER"
	EnvLang               = "DRINGG_LANG"
	AppIDEnv              = "DRINGG_APP_ID"
	DataDirEnv            = "DRINGG_DATA_DIR"

	// maxSecs clamps absurd values (Rust parses a u64): ten years.
	maxSecs              = 10 * 365 * 24 * 3600
	defaultAutopilotUser = "1003"
	maxAutopilotWatchdog = 15 * time.Second
)

// LookupEnv has the signature of os.LookupEnv. Every environment read of this package goes through one.
type LookupEnv func(key string) (string, bool)

// AutopilotScript is what `--autopilot` needs (Rust `autopilot::Script`). It holds a password: it never prints it
// (Format, String and GoString show the other fields only).
type AutopilotScript struct {
	User        string
	Server      string
	Password    domain.Secret
	Destination string
}

// Format implements fmt.Formatter: the password never appears under any verb.
func (s AutopilotScript) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "Script{user: %q, server: %q, destination: %q}", s.User, s.Server, s.Destination)
}

// Options is the parsed command line (Rust `Args`).
type Options struct {
	// NullAudio: never open a sound device or the microphone (DRINGG_NULL_AUDIO=1 is the default, exactly "1").
	NullAudio bool
	// NoOSIntegration: no single instance, tray, notifications, ringtone, network/wake/audio sources, realtime client,
	// autostart or handler registration, call-link opening.
	NoOSIntegration bool
	// StartInTray: start without a window when a tray is shown and the keep-running preference is on.
	StartInTray bool
	// Relaunched: this instance was started by the app in its own place after an update was installed (RelaunchedFlag).
	Relaunched bool
	// Trace: one stderr line per core event and per autopilot step.
	Trace bool
	// Lang overrides the language ("" = none; the environment DRINGG_LANG is the second source).
	Lang string
	// Watchdog ends the process with exit code 3 after this long. Autopilot implies min(value or 15 s, 15 s).
	Watchdog domain.Option[time.Duration]
	// ExitAfter quits normally after this long.
	ExitAfter domain.Option[time.Duration]
	// Autopilot is the scripted live run, absent without --autopilot.
	Autopilot *AutopilotScript
	// Links are the raw, untrusted call links of the launch (at most one: links.ParseInvocation keeps one).
	Links []string
	// LinkInvocation is true when the launch was made for a call link: no flag was honoured.
	LinkInvocation bool
	// Help: print Usage on stdout and exit 0 before anything else happens.
	Help bool
}

// ParseResult is the outcome of Parse: the options, what to write to stderr (unknown arguments, usage errors) and,
// when the process must end at once, the exit code.
type ParseResult struct {
	Options Options
	// Stderr are the lines to print on stderr, in order (without a trailing newline).
	Stderr []string
	// Exit is true when the process must end with ExitCode before anything else (help, or a missing autopilot input).
	Exit     bool
	ExitCode int
	// Stdout is what to print on stdout before exiting (the usage line for --help).
	Stdout string
}

// ValueFlags are the flags that consume the NEXT argument as their value. links.ParseInvocation skips those values in the
// link scan, so `--autopilot sip:1001@x` is an autopilot run, not a link launch; Parse's own loop reads them identically.
// RelaunchedFlag is the argument the app gives the instance it starts in its place after an update was installed
// (Options.Relaunched). Such an instance never restarts by itself for another update: an update that did not take (a swap that
// failed, a feed that names a version the archive is not) must not make the app restart in a loop. It also exists because the
// toolkit replays the arguments of this launch when a relaunch is given none.
const RelaunchedFlag = "--relaunched"

var ValueFlags = []string{"--autopilot", "--watchdog", "--exit-after", "--lang"}

// Parse reads the command line exactly as Rust `parse_args` does, through links.ParseInvocation (the one entry point
// of the command line): a launch for a call link honours NO flag. env is the only way the environment is read. Parse
// does no I/O and touches nothing.
//
// Semantics and deviations from Rust:
//   - `--autopilot`, `--watchdog`, `--exit-after`, `--lang` consume the NEXT argument, whatever it is. A missing value
//     is silently no value; a non-numeric number is silently ignored (Rust `parse().ok()`), a negative one too.
//   - `--help` / `-h` ANYWHERE (a link launch, a flag's value included) ends the parse at once: Help is set, the usage is
//     printed and the process exits 0; nothing else is validated and nothing is launched.
//   - An unknown argument is reported on stderr and skipped.
//   - `--autopilot <dest>` implies null audio, no OS integration and a watchdog of min(value, 15 s) (default 15 s);
//     it needs DRINGG_IT_SERVER, a password in DRINGG_AUTOPILOT_PASSWORD or EXT1003_PASSWORD and, DEVIATION from Rust,
//     DRINGG_DATA_DIR (a disposable, isolated data folder: the run creates and deletes an account, and without the
//     override it would run against the user's own development accounts); a missing one is a stderr message and exit
//     code 2. The user is DRINGG_AUTOPILOT_USER, default "1003".
//   - DEVIATION from Rust: a launch for a call link (an `--open-link <link>` or any argument that looks like a call
//     link) honours no flag at all (but RelaunchedFlag, the app's own), and keeps ONE link (Rust honoured flags and kept up to MAX_LINKS links). The
//     environment default DRINGG_NULL_AUDIO still applies (it is not a flag).
func Parse(args []string, env LookupEnv) ParseResult {
	var r ParseResult
	o := &r.Options
	if v, ok := env(EnvNullAudio); ok && v == "1" {
		o.NullAudio = true
	}
	inv := links.ParseInvocation(args, ValueFlags...)
	if inv.Help {
		o.Help = true
		r.Stdout = Usage + "\n"
		r.Exit, r.ExitCode = true, ExitOK
		return r
	}
	if inv.Kind == links.InvocationLink {
		o.LinkInvocation = true
		if inv.HasLink() {
			o.Links = []string{inv.Link}
		}
		// The one flag a link launch honours: the app's own mark of a restart after an update (it only keeps the instance
		// from restarting by itself again; a launch that was opened for a link and updated itself first carries both).
		for _, a := range args {
			if a == RelaunchedFlag {
				o.Relaunched = true
			}
		}
		return r
	}
	flags := inv.Flags
	var autopilotDest *string
	next := func(i *int) (string, bool) {
		if *i+1 < len(flags) {
			*i++
			return flags[*i], true
		}
		return "", false
	}
	secs := func(i *int) domain.Option[time.Duration] {
		s, ok := next(i)
		if !ok {
			return domain.None[time.Duration]()
		}
		n, err := strconv.ParseUint(strings.TrimPrefix(s, "+"), 10, 64)
		if err != nil {
			return domain.None[time.Duration]()
		}
		n = min(n, maxSecs)
		return domain.Some(time.Duration(n) * time.Second)
	}
	for i := 0; i < len(flags); i++ {
		switch a := flags[i]; a {
		case "--null-audio":
			o.NullAudio = true
		case "--autopilot":
			if s, ok := next(&i); ok {
				autopilotDest = &s
			} else {
				autopilotDest = nil
			}
		case "--watchdog":
			o.Watchdog = secs(&i)
		case "--exit-after":
			o.ExitAfter = secs(&i)
		case "--trace":
			o.Trace = true
		case "--lang":
			s, _ := next(&i)
			o.Lang = s
		case "--no-os-integration":
			o.NoOSIntegration = true
		case "--start-in-tray":
			o.StartInTray = true
		case RelaunchedFlag:
			o.Relaunched = true // the restart into an installed update (main.go)
		case "--help", "-h":
			o.Help = true
			r.Stdout = Usage + "\n"
			r.Exit, r.ExitCode = true, ExitOK
			return r
		default:
			r.Stderr = append(r.Stderr, "[dringg] unknown argument ignored: "+a)
		}
	}
	if autopilotDest != nil {
		o.NullAudio, o.NoOSIntegration = true, true
		w := maxAutopilotWatchdog
		if d, ok := o.Watchdog.Get(); ok && d < w {
			w = d
		}
		o.Watchdog = domain.Some(w)
		if dir, ok := env(DataDirEnv); !ok || dir == "" {
			r.Stderr = append(r.Stderr, "--autopilot needs "+DataDirEnv+" (an isolated, disposable data folder): the run creates and deletes an account and must never touch your own data")
			r.Exit, r.ExitCode = true, ExitUsage
			return r
		}
		server, ok := env(EnvAutopilotServer)
		if !ok {
			r.Stderr = append(r.Stderr, "--autopilot needs "+EnvAutopilotServer)
			r.Exit, r.ExitCode = true, ExitUsage
			return r
		}
		password, ok := env(EnvAutopilotPassword)
		if !ok {
			password, ok = env(EnvAutopilotPassword2)
		}
		if !ok {
			r.Stderr = append(r.Stderr, "--autopilot needs "+EnvAutopilotPassword+" or "+EnvAutopilotPassword2)
			r.Exit, r.ExitCode = true, ExitUsage
			return r
		}
		user, ok := env(EnvAutopilotUser)
		if !ok {
			user = defaultAutopilotUser
		}
		o.Autopilot = &AutopilotScript{User: user, Server: server, Password: domain.NewSecret(password), Destination: *autopilotDest}
	}
	return r
}
