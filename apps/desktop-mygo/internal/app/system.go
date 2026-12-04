package app

import (
	"context"
	"os"
	"runtime"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/attention"
	"dringgphone/desktop/internal/platform/audiohw"
	"dringgphone/desktop/internal/platform/autostart"
	"dringgphone/desktop/internal/platform/desktopfile"
	"dringgphone/desktop/internal/platform/dns"
	"dringgphone/desktop/internal/platform/instance"
	"dringgphone/desktop/internal/platform/keytone"
	"dringgphone/desktop/internal/platform/micaccess"
	"dringgphone/desktop/internal/platform/netstate"
	"dringgphone/desktop/internal/platform/notify"
	"dringgphone/desktop/internal/platform/power"
	"dringgphone/desktop/internal/platform/ringtone"
	"dringgphone/desktop/internal/platform/secrets"
	"dringgphone/desktop/internal/platform/tray"
	"dringgphone/desktop/internal/platform/urlhandler"
	"dringgphone/desktop/internal/platform/urlhandler/winreg"
)

// SystemHost is what the production wiring needs from the running UI toolkit, passed by main.go as plain values and
// functions so that this package never imports the toolkit itself.
type SystemHost struct {
	// IsUIGoroutine reports whether the caller is the UI goroutine (secrets.MainThreadPredicate(): true on the locked
	// main thread; nil on a system where it cannot be told).
	IsUIGoroutine func() bool
	// OSLanguages are the languages the OS prefers (mygo.App.PreferredLanguages; needs the running app).
	OSLanguages func() []string
	// URLHost is mygo.App: it feeds macOS Apple Event links (OnOpenURL) and registers the macOS call-link handler.
	// nil: neither.
	URLHost interface {
		instance.URLHost
		urlhandler.MacHost
	}
	// MainWindow returns the main window for the incoming-call attention policy (nil result: no window).
	MainWindow func() attention.Window
	// AppVersion returns the app's version (mygo.App.Version) for the SIP User-Agent.
	AppVersion func() string
	// RingtoneWAV is the bundled ringtone (resources.RingtoneWAV).
	RingtoneWAV []byte
	// KeyToneFiles are the bundled dial-key tones by key (resources.KeyTones()); empty: no key tones.
	KeyToneFiles map[rune][]byte
}

// SystemDeps is the production Deps: the real process, the OS credential store, the real core library and the real OS
// integrations. NOTHING in a test may use it.
func SystemDeps(args []string, h SystemHost) Deps {
	d := Deps{
		Args: args, Env: os.LookupEnv, GOOS: runtime.GOOS, Release: platform.ReleaseBuild,
		Stdout: os.Stdout, Stderr: os.Stderr, Exit: os.Exit, Started: time.Now(),
		IsUIGoroutine: h.IsUIGoroutine, OSLanguages: h.OSLanguages, AppVersion: h.AppVersion, Engine: RealEngine, DNS: dns.SystemServers,
		SecretsHooks: func(id platform.AppIdentity, isUI func() bool, h SecretsHooks) (platform.SecretStore, func(), error) {
			s, err := secrets.System(id, secrets.Options{OnUIGoroutine: isUI, OnSlowCall: h.OnSlow, OnSlowCallEnd: h.OnSlowEnd})
			if err != nil {
				return nil, nil, err
			}
			// Warm: one harmless "not found" lookup in the background, so what the OS store needs before it can answer
			// happens early and not under the user's first login. Bounded and cancelled at shutdown.
			ctx, cancel := context.WithCancel(context.Background())
			var wg sync.WaitGroup
			wg.Add(1)
			go func() { defer wg.Done(); _ = s.Warm(ctx) }()
			return s, func() {
				cancel()
				done := make(chan struct{})
				go func() { wg.Wait(); close(done) }()
				select {
				case <-done:
				case <-time.After(2 * time.Second):
				}
				s.Close()
			}, nil
		},
		Integrations: func(ic IntegrationContext) Integrations { return systemIntegrations(ic, h) },
	}
	if h.URLHost != nil {
		d.WatchOpenURLs = func(sink func(instance.Forwarded)) func() {
			return instance.WatchOpenURLs(runtime.GOOS, h.URLHost, sink)
		}
	}
	return d
}

// systemIntegrations builds the real OS backends of this OS (Rust `OsBackends::system`). Nothing is started and nothing
// is written here: autostart and the call-link handler are written only when the user flips the switch in Settings.
func systemIntegrations(ic IntegrationContext, h SystemHost) Integrations {
	exe, _ := os.Executable()
	ig := Integrations{
		OS: ic.GOOS, NotifySurface: notify.MyGoSurface{}, TrayTemplate: ic.GOOS == "darwin", AttentionWindow: h.MainWindow,
		AttentionPolicy: attention.PolicySpec,
		Network:         netstate.SystemSource(netstate.MyGoTrigger, nil),
		Wake:            power.SystemSource(),
		AudioHW:         audiohw.New(0),
		Ringtone:        &ringtone.MyGoBackend{WAV: h.RingtoneWAV},
		Microphone:      micaccess.System(ic.GOOS),
	}
	if len(h.KeyToneFiles) > 0 {
		ig.KeyTones = &keytone.MyGo{Files: h.KeyToneFiles}
	}
	if surf, err := tray.NewMyGoSurface(ic.Identity, ic.GOOS); err == nil {
		ig.TraySurface = surf
	}
	cfgHome, _ := desktopfile.XDGConfigHome(os.LookupEnv)
	dataHome, _ := desktopfile.XDGDataHome(os.LookupEnv)
	ig.Autostart = autostart.New(autostart.Config{GOOS: ic.GOOS, Identity: ic.Identity, Exe: exe, ConfigHome: cfgHome, Registry: winreg.NewSystem()})
	cfg := urlhandler.Config{GOOS: ic.GOOS, Identity: ic.Identity, Exe: exe, DataHome: dataHome, ConfigHome: cfgHome, Registry: winreg.NewSystem()}
	if h.URLHost != nil {
		cfg.Host = h.URLHost
	}
	ig.URLHandler = urlhandler.New(cfg)
	return ig
}
