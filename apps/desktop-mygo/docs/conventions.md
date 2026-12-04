# Conventions for the desktop-mygo app

The generic packages (`tokens`, `theme`, `kit`, `kittest`, `async`, `i18n` mechanism, `prefs` mechanism, `shell`
helpers) come from a sibling Go/MyGo app and were stripped of everything product specific: only generic
components, tokens and helpers remain. Read `internal/kit/doc.go` (component rules) too.

## Commands
Unix commands run from `apps/desktop-mygo` through `./scripts/env.sh` (Go 1.27.4, test temp folder
`.local/test-tmp`, `DRINGG_CORE_LIB`). The Makefile does it for you. Native Windows packaging uses the matching
`scripts/env.ps1` environment through `scripts/build-windows.ps1`; it does not require WSL or Make.
From the repository root, `pnpm build:desktop:mygo [--platform os/arch]` builds/packages this app, including the nested
automation module, and collects the complete archive in `releases/`. Native Windows supports `windows/amd64`;
cross-packaging keeps the matching core-library input requirements in [packaging.md](packaging.md).
The macOS root Dev task uses `release-macos.sh` for standing authorized signing/notarization; raw `make package-macos`
stays ad hoc. Actual production Mac builds use `make package-macos-release` / `make finalize-macos-release` with the
separate production config/locales and release-pinned identity. Signing a Dev app does not change its identity.

`pnpm release:desktop:mygo` is the native Windows x64 release command: the standalone EXE, and since 2026-12-01 the per-user installer and the signed update files made from the same executable (it needs the update signing key; `packaging.md`, "Self-update releases"). It uses `mygo.release.json` in an
isolated project, the `release,mygo_static,mygo_noinspector,mygo_nodownload` tags and statically linked `/MT` native
archives. The resulting EXE resolves the core from its own image and extracts no runtime files. Its release identity
is `org.dringg.phone.mygo`; the Dev configuration and existing applications keep their identities. Collection through
`pnpm release:collect --kind desktop-mygo-release` requires the matching verification receipt and EXE hash.

| Command | What it does |
| --- | --- |
| `make build` / `make vet` | `go build ./...`, `go vet ./...` |
| `make test` / `make test-short` / `make test-race` | tests with `CGO_ENABLED=0` (race: cgo on); a missing core library fails them |
| `make generate` | `go generate ./...`: rewrites `internal/tokens/tokens_gen.go` from `design/` |
| `make check-no-web` | `scripts/check-no-web.sh` (no Wails, JS or CSS, dependency graph, text scan) then `go test ./internal/noweb` (the alias-proof guard, see "No web" below) |
| `make cross` | compile-only checks (build, vet, `test -c`) for windows and linux, amd64 and arm64 |
| `make core` | builds `libdringg` from the repository core (`scripts/build-core.sh`) |
| `make modcheck` / `make tidy` | offline root/bridge module checks / root `go mod tidy` (the online target, Go proxy only) |
| `make bridge-test` / `make bridge-race` | nested native bridge tests (default and no-inspector) / race tests |
| `make check-update-files` | the update files `internal/updatefiles` writes are read back by an unchanged copy of the pinned MyGo updater's reader (offline, throwaway key) |
| `make check` | check-core, build, vet, modcheck, check-no-web, check-update-files, test, cross |

- Never run a GUI from an agent: no `go tool mygo dev`, no app binary, no `.app`. Tests are headless
  (`ui.Tester` through `kittest`).
- MyGo changes fast: use `./scripts/env.sh go doc github.com/egoist/mygo/ui <Symbol>`, never memory.
- Cross-OS check by hand: `GOOS=windows CGO_ENABLED=0 go build ./...` (same for linux).
- The default development identifier is `org.dringg.phone.mygo.dev` (`mygo.json` / `devAppID`); the production
  release identifier is `org.dringg.phone.mygo` (`mygo.release.json`, `release` build tag). Release ignores
  `DRINGG_APP_ID`; the existing development environment-override policy remains separate. Never use legacy
  `org.dringg.phone` or `org.dringg.phone.desktop`, their data or Keychain items. Agents must not access real
  production data/credential stores, including the new MyGo production namespace.
- Canonical `platform.MyGoProductionAppID` / `MyGoProductionIdentity` and compatibility aliases
  `MyGoReleaseAppID` / `MyGoReleaseIdentity` refer to the same production namespace. Development builds reject
  that namespace at storage, credential and tray boundaries; the release pin still ignores `DRINGG_APP_ID`.

## Where each build writes

Production profile/identity tests run with pure/fake or temporary resources. The final packaged-core fixtures run seven
tests per CPU through non-release harness executables with exact signed production libraries, null audio and TLS off;
they are not permission to launch the production app or inspect its real folders/credential service. Final package
identity/signing and headless limits are in the [production report](../../../build/desktop-mygo/dist/production-0.1.0-20261127/RELEASE-REPORT.json).

MyGo's DEFAULT user-data folder is `<UserConfigDir>/<App.Name()>` and `App.Name()` falls back to the name in
`mygo.json`, `DringgPhone`: on macOS `~/Library/Application Support/DringgPhone`, the production folder of the native
app. So `main.go` calls `configureStorage()` (`paths.go`) FIRST, before `App.Run` or any window, which sets
`mygo.App.SetPath` for `PathUserData`, `PathCache` and `PathLogs` to folders named after the identity
(`platform.AppIdentity.DataFolderName`: `DringgPhoneDesktop.org.dringg.phone.mygo.dev` for default Dev,
`DringgPhoneDesktop.org.dringg.phone.mygo` for production) under the OS config, cache and log bases. Credential
services are respectively `org.dringg.phone.mygo.dev.sip` and `org.dringg.phone.mygo.sip`; preferences and instance
endpoints derive from the selected identity too. `storageFor` is pure/tested and rejects protected legacy identities,
legacy folders and results outside `DringgPhoneDesktop.<suffix>`. `DRINGG_DATA_DIR` can relocate the base while retaining
the selected namespace. No automatic Dev/legacy import or account/credential read is implemented. Rules:
- Never use a window `StateKey` or `App.SetLocale` unless `main.go` calls `configureStorage` first
  (`TestPersistenceNeedsConfiguredStorage` fails otherwise): both write under `PathUserData`.
- `App.Path` does NOT create an overridden folder (it does create its defaults), and the window-state writer writes
  `window-state.json.tmp` without `MkdirAll`: a future `StateKey` would silently fail to persist in a missing folder.
  So `configureStorage` makes the user-data folder (mode 0700; `TestConfigureStorageSetsThePaths` checks that this
  and nothing else is made). The cache and log folders are made by whoever writes there (`os.MkdirAll`).
- Never call `os.UserConfigDir`/`UserCacheDir` to put app data yourself: take the folders from the identity
  (`platform.AppIdentity.DataDirectory`) or from `mygo.App.Path`.

What MyGo v0.10.0 writes, read from its source (`paths.go`, `locale_file.go`, `locale.go`, `window_state.go`, `restore.go`,
`recent_docs.go`, `document_recovery.go`, `session.go`, `single_instance.go`, `secrets.go`, `ui/devstate.go`,
`internal/**`), and what covers it:

| File or store | Written by | Location | Covered by `SetPath`? |
| --- | --- | --- | --- |
| `window-state.json` (only with a window `StateKey`) | `window_state.go` | `PathUserData` | yes |
| `locale` file (Windows/Linux, `SetLocale`); it is also READ at start | `locale_file.go` | `PathUserData` | yes |
| `recent-documents.json`, document recovery folders (document API only) | `recent_docs.go`, `document_recovery.go` | `PathUserData` | yes |
| `restoration.state` (phones, `mygo dev`) | `restore.go` | `PathUserData` | yes |
| page sessions (Linux; web views only, refused by `internal/noweb`) | `session.go` | `PathUserData`, `PathCache` | yes |
| logs: `dringg.log` and one older file `dringg.log.1` (rotated at 1 MiB; mode 0600, folder 0700) | MyGo writes none; the app's journal (`internal/app/journal.go`), on its own goroutine | `PathLogs` | yes |
| macOS language (`SetLocale`: `AppleLanguages`) | darwin backend, CFPreferences | defaults domain of the bundle id | no: not a file under a path; Dev uses `org.dringg.phone.mygo.dev`, production uses `org.dringg.phone.mygo` (profile tests pin both; an unpackaged binary uses its executable name) |
| single-instance socket and lock (only `RequestSingleInstanceLock`) | `single_instance.go` | temp or `XDG_RUNTIME_DIR`, `mygo-<uid>-<hash of identifier+name>.sock` | no: the name carries the identifier, nothing is written under a data folder |
| `mygo dev` state | `ui/devstate.go` | `<UserCacheDir>/mygo-dev-state` | no: `mygo dev` only, named after the executable |
| Windows shader cache | `internal/gpu/d3d11/effectcache.go` | `<UserCacheDir>/MyGo/ShaderCache` | no: shared by all MyGo apps, never named `DringgPhone` |
| native libraries, Linux font cache, `netimage` cache | `internal/nativelib`, `internal/text`, `ui/netimage` | `<UserCacheDir>/mygo/natives`, `mygo/fonts`, `mygo-netimage` | no: MyGo's own names |
| Windows WebView2 user data | `internal/windows/webview2_env.go`, started by `window.go` NewWindow only when `!o.Surface` (mygo sets `Surface = Content != nil`, window.go:653), by `webview_embed.go` and by the cookie API | `%LocalAppData%\<App.Name()>\WebView2` = `...\DringgPhone\WebView2` | no, and it would land in a `DringgPhone` folder. Read: a window WITH `Content` never starts it; a window without `Content`, a web view or cookies would. `internal/noweb` refuses all three |
| Linux cookie jar and content-rule store | `internal/linux/cookies.go:93`, `content_rules.go:84` (`os.UserConfigDir()/<backend name>`) | `~/.config/<App.Name()>/cookies.sqlite`, `.../content-rules` | no, would be `~/.config/DringgPhone`. Read: reached only through WebKitGTK calls (`persistCookies` on the first WebKit use, content rules on use); not verified beyond that, and refused by `internal/noweb` anyway |
| custom ringtone: `ringtones/ringtone-<32 hex>.dat` (the app's own copy of the file the user chose; at most one after a start, a choice or a reset) and the preferences `ringtoneFile` / `ringtoneName` | `internal/app/ringtone.go` through `internal/platform/ringtonestore` (temp file, then rename; mode 0600, folder 0700), on the slow lane | the identity's data folder (`store.Locations.DataDirectory`); the two keys in `preferences.txt` | n/a: not a MyGo path; derived from the same identity, relocated by `DRINGG_DATA_DIR` |
| key tones preference `keyTones` (on unless stored off) | `Core.SetKeyTones` through `present.AppPreferences`, on the slow lane | `preferences.txt` in the identity's data folder; the twelve tones are embedded (`resources/sounds/keytones`), nothing is written for them | n/a: not a MyGo path |
| `updates.json` (the update flow's two preferences: `updates.automatic`, `updates.last-check`) | `updates.go` through `internal/prefs`, read and written on `internal/platform/selfupdate`'s goroutines | `PathUserData` | yes |
| leftovers of a self-update | `updater.go` `cleanUpdateLeftovers`, run at every `App.Run` (not macOS) | deletes `.*.old-*` files next to the executable | n/a: no user data; read and harmless |
| login item, URL scheme and file association registrations (only if used) | `login.go`, `deeplink.go` | system registries, named by identifier and `App.Name()` | no: set the identity-derived names if they are ever used |
| Keychain / credential items of `mygo.Secrets` | `secrets.go` | service = identifier (the app name when unpackaged) | no: use `mygo.Secrets.Service(identity.CredentialService())` when secrets are wired |

`mygo.App.SetName` would also move the default folders (they use `App.Name()`), but it renames the app in menus and
titles and the single-instance key, so the three `SetPath` calls are used instead.

## Package layout and naming
- `design/`: the inputs of the tokens (copied unchanged from the Dringg design system: `theme.css`; the brand
  numbers `brand.css`, `brand/brand.json`; the handset mark `brand/mark.svg`) and the Geist fonts with their SIL
  licences, embedded through `design.Assets`. Nobody else keeps a copy of them.
- `internal/tokens`: design tokens as Go values. `tokens_gen.go` is generated, `spec.go`, `typography.go`,
  `spec_kit.go` hold the spec numbers, `fonts.go` registers Geist and Geist Mono, `contrast.go` the high-contrast palette.
- `internal/theme`: `Build`, `Of(c)`, `Env`, and `Manager` (preference, `Apply` each frame). The preference is
  stored under a key the caller gives (`NewManager(store, key, setSource)`): `main.go` passes
  `devIdentity().PrefKey("appearance")`, i.e. `<app id>.pref.appearance`, with the values `system`, `light`, `dark`,
  exactly the existing preference of the other DringgPhone apps. An empty key persists nothing.
- `internal/kit`: the component library; `internal/kit/kittest`: test helpers and PNG snapshots
  (`Snapshot` refuses a name with a path separator or `..`).
- `internal/i18n`: the mechanism only (language preference, detection, `Controller`, `Interpolate`). No strings.
  The storage key is a parameter too (`NewController(store, key, system, setLocale, translate)`); the existing apps
  keep no language preference (chosen at launch from `--lang` or the system), so `main.go` persists none. No callback
  runs under the lock, notifications arrive in commit order, `Subscribe(nil)` is ignored.
- `internal/noweb`: the guard that keeps every MyGo web surface out of the module (below).
- `internal/prefs`: the `KV` interface, `Store` (file path given by the caller), `Memory`. No default location.
- `internal/async`: `Sink` (stream of core events to the UI thread) and `Latest`/`Run` (newest result wins).
- `internal/shell`: `Activation` and `ExternalURL`. Launch modes, close policy and tray state are not here.
- `internal/core/**`, `internal/dgcore`, `internal/coretest`: the core bridge and the GUI-independent logic (not
  documented here).
- A window is a package `internal/<window>`: `window.go` (state struct, Deps, Options, Open/Close), `view.go`
  (root view), one file per view or region. No package-level mutable state. The composition root is `main.go`.
- Views are methods `func (w *Window) name(c *ui.Context, env theme.Env, tr translate)`; kit components are
  functions `kit.Name(c, kit.NameProps{...}) ui.Element`. Props structs have useful zero values.
- Exported names carry doc comments with ownership, cancellation and concurrency when they matter.
- Spec numbers live in `internal/tokens`; never write a literal colour or size in a view. "ui-spec 4.2" in the comments of
  `internal/tokens` and `internal/kit` names sections of the SOURCE design specification of the Dringg design system, not
  `docs/ui-spec.md`, which is the DringgPhone screen specification.

## State and updates
- State is one struct per window, read and written on the UI thread only. The view builds from state, events mutate it.
- All blocking core calls run off the UI thread. Slow work: `async.Run(win, &w.listLatest, ctx, work, apply)`:
  the worker never touches state, `apply` runs through `Window.Update` and only if its generation is still the
  newest. Call `Latest.Close()` when the window closes. Core events: `async.NewSink(win, apply)`; `Close` on shutdown.
- Subscriptions (`theme.Manager.Subscribe`, `i18n.Controller.Subscribe`) call `win.Update`; unsubscribe in `Close`
  (idempotent).
- Do not call `mygo.Theme.IsDark`, `App.PreferredLanguages` or anything that needs the running app from
  constructors or `NewTester` code: they panic before `Run`. Use `theme.Of(c)` / `Controller.T` inside views.
- No secrets in logs, snapshots or preference files.

## The journal (2026-12-02)
- Every line of the app's logger (`Core.log.printf`, `Core.Logf` for code outside the core) goes to stderr as before, to a ring
  of the newest 500 lines (Settings > Logs, `docs/ui-spec.md` 4.12) and, in a normal run, to `dringg.log` in the identity's log
  folder. No file under `--autopilot` or `--no-os-integration`, nor in tests (`Deps.LogFile` is empty). The file is opened by
  `Build`, so only by the instance that runs; a second launch that hands over writes nothing.
- Logging never waits for the disk: the file has its own goroutine and a bounded queue; lines that do not fit are dropped and
  counted in the file. The file is closed at the end of the quit sequence. A Go panic trace goes to stderr only.
- Logged on change only (`logTransitions`, on the publisher goroutine): the engine, the network, each saved account's
  registration, each call's states, the update flow's phases (`main.go`), and the realtime link (the failing request and its
  cause, `internal/realtime/diagnostics.go`).
- A line names an account by its position ("account 1") and a call by its number in the run; it may carry a SIP status and the
  reason a server gave, through `present.Sanitize`. It never holds an address, a name, a number, a password or a token. As a
  second guard every line passes `cleanLogLine` (one line, 400 characters, `sip:`/`sips:`/`tel:` and bare `user@host` addresses
  replaced) before it
  reaches stderr, the ring or the file. `TestLogTransitionsSayWhatChangedWithoutAnyAddress` is the canary: extend it with any
  new kind of line. A line may hold a folder path of this computer (the data folder at start, a file that could not be written).

## Theme and motion
- First line of every root view: `env := manager.Apply(c)`. Everywhere else `theme.Of(c)`.
- Motion only through `fade`/`pressScale` in kit (they honour `ReduceMotion`); durations from `tokens.Motion*`.
- Weights: ask for the spec value (450, 550, 650); MyGo rounds them (450 to 500, 550 and 650 to 600).
- The palette is the Dringg one on purpose (accent cobalt `#013dc4`, warm neutrals, 4 DIP radius). Do not add an
  app-local palette; change `design/theme.css` and run `make generate`.

## Strings
- The strings of the app are NOT in this package tree's UI code and NOT in `internal/i18n`. They come from
  `internal/core/i18n` and its typed message keys. A view gets a translator `tr` (built from
  `i18n.Controller.T`, whose `Translator` is an adapter over `internal/core/i18n`) and passes translated strings to
  kit; components never import i18n.
- `i18n.Controller` is created with a `Translator func(lang, key, params)`; without one it shows the key. Tests of
  the mechanism use their own tiny catalogue (see `internal/i18n/i18n_test.go`), never the real one.
- Parameters are `{name}` placeholders: `i18n.Interpolate(text, i18n.Params{"name": v})`.
- Test every view in each shipped language (`kittest.Options.Locale` sets MyGo's own controls; the view's language
  comes from the controller).
- The placeholder texts in `view.go` ("Placeholder", "Clicked n") and the English test strings in `internal/kit/*_test.go`
  are throwaway; real screens use catalogue keys.

## Adding a view
1. New file in the window package; method with the `(c, env, tr)` signature, called from `content` or a parent view.
2. Build with kit components and `kit.Text(c, s, tokens.Style)`. Containers: `ui.Row/Column/Box`.
3. Test with `kittest.New` in light and dark, in every language, at the narrow and wide widths of the spec (this
   module's gallery uses 360 and 1040); add a snapshot (`kittest.Snapshot`) and look at it.

## Adding a component
Copy `kit/button.go`: Props, a pure `Look` function, `stateOf`, `fade`, `focusRing`/`supportOutline`, Children.
Tests copy `kit/button_test.go`: look table, sizes via `Bounds`, pixels at rest/hover/focus/disabled in both themes,
reduced motion. Add it to `kit/gallery_test.go`.

## Kit API for screens (lot 2)
What a screen uses in place of a local workaround. Tokens are in `internal/tokens/spec_kit.go`; every item has a test in `internal/kit`.
- **Contrast.** The dark switch on is `--ui-toggle-on` (mid blue; the dark accent is white), the off track `--ui-toggle-track` is 3:1 on the
  surfaces in light too, a focused text field draws `--ui-focus` (mid blue in dark) at `tokens.FieldRingAlpha`, selected text sits on `--ui-selection`, the focused switch outline is `--ui-focus`, and a disabled solid button's
  label reaches `tokens.DisabledSolidMinContrast` (4.55) through a neutral grey. `tokens.TestToggleAndFocusTokenContrast` and
  `kit.TestUIStateContrastAllPalettes` compute the ratios from the palettes (light, dark, both high contrast); a new colour pair
  that carries a state goes in one of them.
- **`kit.Button` `Wrap`**: multi-line centred label, height grows from the size's height, never wider than the parent.
- **`kit.Select`**: `SelectOption.Suffix` (a status that is never truncated, part of the accessible value) and `SelectProps.Wrap`
  (value on two lines with the suffix under it, long popup rows wrap at the trigger's width).
- **`kit.SelectProps.Open`**: a caller-owned open flag (`ui.SelectBaseOpen`). A screen that must never keep a popup over something more urgent (a ringing
  call: a popup takes the first press outside it to close itself, so the first press on Answer or Decline would be lost) sets the flag false before it builds
  the select, in the frame it sees the call ring; the list is gone in that frame and cannot be opened while the call rings (Settings audio pickers, the Dial account select).
- **`kit.IncomingCallProps.NoText`** (banner form): the avatar and the two buttons only; a narrow host writes the caller whole beside the card instead of letting the
  card cut it to « Appel… » (the quit dialog under 400 DIPs). The accessible name still carries everything.
- **`kit.Dialog`**: `Actions func()` (stacked buttons with `tokens.DialogActionsTop`/`DialogActionsGap`: no padding of your own) and
  `Opener *ui.Handle` (bind the opener with `Element.Bind`; after the close the kit asks once for the opener only while nothing has the focus, never takes it from anything else, and cancels its own request after at most half a second).
- **`kit.RowList`** keeps its identity under its own key (`rowlist-box`): a `Header` that draws unkeyed children and gains or loses a line leaves the list and its
  keyboard focus alone (kit test `TestRowListKeepsTheFocusWhenItsHeaderChangesItsLines`; the screens' keyed header block was a workaround and is no longer needed). `RowListState.Focus(row)` (choose, scroll to, and take the keyboard once; a request not consumed within 250 ms expires) and `RowListProps.Header` (built above
  the list, outside it, first in Tab order).
- **`kit.NavItem.BadgeTone`** (`NavBadgeAlert` red, `NavBadgeLive` green): say the meaning in `AccessLabel`, never by colour alone.
- **Incoming card**: a SIP address is cut in the middle (a number is never cut); the popup holds at 320.
- **Call cards**: `CallCardProps.NoHangUp` and `kit.HangUpButton` (rule 11: Enter and Space claimed, no auto-repeat, 600 ms from focus,
  once per `CallID`, `Rearm`). **A screen that can show a call action in more than one place (the card's Hang up or a pinned
  `HangUpButton`, an incoming banner or the hosted card, a `CallBar`) MUST share one `kit.CallLatch`** (kept in the window state, passed as
  `Latch` to every call control, `Retain(ids...)` called with the calls it presents): without it each control has its own latch and a swap or a
  remount reports the same hang up, answer or complete twice. The 600 ms guard is per control and a remount only restarts it.
- **`kit.Segmented`**: with `Fill` the options share the width by what their labels need (equal shares only while every label fits), then with tight
  padding (`tokens.SegmentedPadXTight`); the default keeps the track's height and ends a label that still does not fit with an ellipsis and a
  tooltip; `Wrap: true` shows it whole on two lines and the track grows (opt in where the screen can take the height).
- **Names**: `kit.DefaultAppName` ("Dringg Phone") names the brand badge; `kit.BrandBadgeNamed` takes the caller's own name.
- **Screen tokens**: `tokens.ListNarrowHistory` (310), `ListNarrowContacts` (340), `NotesFieldMinHeight` (76), `ScrollbarGutter` (8).

## Tests
- `kittest.New(t, view, Options{Dark, ReduceMotion, W, H, Locale})` registers fonts and builds two frames.
- The Tester clock stands still: after hover/press/focus call `kittest.Settle` (or `Hover`, `Tab`) before reading pixels.
- Pixels: `kittest.Pixel`, `kittest.Near`. Keyboard focus: `kittest.Tab`; a mouse click does not show the ring.
- Never test only the implementation: assert acceptance and rejection, stale async results, shutdown, both OS layouts.
- Snapshots: set `DRINGGPHONE_SNAPSHOTS` to a folder; `kittest.Snapshot(t, tt, name)` writes `<name>.png` there and
  does nothing otherwise. The folder of this module is `.local/snapshots/` (git-ignored):

  ```sh
  DRINGGPHONE_SNAPSHOTS=$PWD/.local/snapshots ./scripts/env.sh go test -count=1 -run TestGallerySnapshots ./internal/kit/
  ```

  Snapshots are for looking at; tests assert pixels and geometry, never compare PNG files.
- On Linux several kit text-height tests may differ by 1 to 2 px (Geist line boxes in MyGo's Linux text engine). Not
  verified here: nothing of this module was executed on Linux or Windows, only compiled.

## Pitfalls met with MyGo 0.10
- `c.Theme()` starts every frame from the system appearance; `SetTheme` only lasts one frame. Call `Apply` each frame.
- `Tester.Texts()`/`HasText` include accessibility labels, not only visible text. Use `Access(name).Bounds` for geometry.
- A `Column` stretches children: `AlignItems(ui.Start)` for inline buttons. `Context.Key` (not `Element.Key`) for stateful controls.
- `Disabled(true)` dims to 50% by itself; use `DimDisabled(false)` + `Opacity` for the 45% bars.
- MyGo's focus ring is theme-width; the 3 DIP shadcn ring is a `Shadow(0,0,0,3,color)` with `FocusRing(false)`.
- `AnimateColor` keeps animating under ReduceMotion; use `kit.fade`. `Animate*` scales go to target at once.
- Fractional weights snap. `LineHeight` is a multiplier, not DIPs. Variable-font weights were verified on Core Text only;
  DirectWrite (Windows) and Pango (Linux) may need static instances.
- `ui.Hex` accepts `#rrggbbaa`. `Color` has unexported fields: compare with `==` only against `ui.Hex` values.
- Window background: `BackgroundColor: "light-dark(#ffffff, #121212)"` (`tokens.WindowBackgroundCSS`) follows the
  appearance before the first paint.
- `HideWindowButtons` keeps native resize edges on Windows/Linux; `Frameless` loses the top one on Windows.
- `mygo build` runs `go` with `CGO_ENABLED=0` unless set; the core is loaded at run time with purego, so no cgo is needed.
- The integrated title bar is not shared code (brand lockup, version, actions, window controls per OS belong to the
  main window). The window options it relies on are: macOS `TitleBarHiddenInset` +
  `TrafficLightPosition{13, 9}` (a guess, unverified on a device), Windows/Linux `TitleBarHidden` +
  `HideWindowButtons` with controls drawn by the view. This module's placeholder window uses the system title bar.

## No web
No window may load a page and no web view may exist. Two checks, both in `make check-no-web` and `make check`:
`scripts/check-no-web.sh` (files, dependency graph, a text scan) and `go test ./internal/noweb` (go/parser + go/types
over every Go file of the module, tests and other operating systems included, import aliases and dot imports resolved).
It refuses: the `WebView` function and type of `mygo` and `mygo/ui` (and `NativeWebView`, `Window.NewWebView`,
`WebViewOptions`), `WindowOptions.URL` and `.Page` (and the same fields of `FlyoutOptions`), `Window.Page()` and
everything of `Page` (`LoadURL`, `LoadHTML`, `LoadFile`, `Eval*`, ...), a `NewWindow`/`NewFlyout` call that is not given
a literal with a `Content` field (MyGo loads a page in a window without `Content`), the bindings and frontend API
(`Bind`, `BindAs`, `SetFrontend`, `GenerateTypeScript`), cookies, sessions, content rules, custom URL schemes, downloads,
TLS and auth prompts, developer tools, `ClearBrowsingData`, `SetDMABUFRenderer`, the plugins `maps`, `updater` and
`automation`, any identifier containing "webview", and `//go:linkname`. `TestAPIIsClassified` compares the table
(`internal/noweb/api.go`) with the exported API of the MyGo release in `go.mod`: an upgrade that adds a web-looking name
fails until it is classified. Limits: files of other operating systems (`*_windows.go`, `*_linux.go`, tags) get the syntax layer only, because the type
layer follows the build constraints of the host that runs the test; the packages of the module that do not compile at
that moment are checked by the syntax layer only (the test logs them); reflection (a method looked up by a string) and
generated code are not seen. The native-view
plugins (`camera`, `glass`, `terminal`, `videoplayer`) are shown with `ui.WebView`, which is refused: they cannot be used
without changing the guard on purpose.

## Updates (2026-11-30)
The app updates itself through MyGo's signed updater, `mygo.Updater` (`Check`, `Update.Install`, `App.Relaunch`), with the
app's own interface: `internal/platform/selfupdate` (the flow, no toolkit import, tested over a fake backend), `updates.go`
(the adapter and the restart) and `internal/ui/settings/updates.go` (General > Updates). The toolkit's update window
(`plugins/updater`, also its `native` variant, which imports the same package) stays refused by `internal/noweb`.

- With the automatic preference on (the default; `updates.automatic` in `updates.json`), the flow asks the feed at every
  start, whatever the age of the last check, then once a day, and installs what it finds without a click. With it off, only
  the user's buttons check and install. It is not created under `--autopilot` or `--no-os-integration`.
- Start-up (2026-12-02, `holdStart` in `updates.go`, wired in `main.go`): the engine starts and the first window opens only
  once the flow has answered (`selfupdate.Status.StartupStep`). An update found at start is installed BEFORE the engine exists,
  then the launch quits through the core and relaunches (`finishExit`) with `startupRelaunchArgs`: every argument of the launch
  is kept (tray start, call link), so the new version opens the way this launch was opened. The wait is bounded:
  `startCheckHold` (5 s) until a download began, `startInstallHold` (30 s) from then; past them the app starts and the flow
  goes on behind it.
- No network at start: the check fails, the app starts at once, and the check is tried again after 15 s, doubled after each
  failure up to 10 min, until one completes. An update installed while the app runs NEVER restarts it: it applies at the next
  start (macOS: the staged bundle replaces the app when the process exits; Windows: the files are already replaced) or through
  Settings' "Restart now". An automatic install that fails is quiet: the update is shown as available and tried again, three times in a row at most, then once a day with the daily check.
- No restart loop: an instance started with `--relaunched` (`Options.Relaunched`, also honoured on a link launch) never waits
  and never restarts by itself, so an update that did not take cannot restart the app again and again.
- A build without `updates` in its configuration (every Dev build, every package built before 2026-11-30, and on Windows every copy that is not the installed one: `installedCopy` in `updates.go` requires the executable's own name in the `.mygo-files` list beside it, so the portable EXE never updates) reports
  `Enabled() == false`: the section says the copy does not update itself and nothing reaches the network.
- Restart: `appUpdates.Restart` refuses while a call is live, a quit runs or nothing is installed; otherwise it marks the
  relaunch and calls `Core.RequestQuit`. When the shutdown has finished with exit code 0, `finishExit` calls
  `mygo.App.Relaunch` instead of `App.Exit` (the before-quit rule answers `NativeQuitDone`, so the toolkit's quit is not
  prevented; `App.Exit` skips the toolkit's relaunch, which is why the exit goes through `Relaunch`). A 10 s fallback exits
  anyway. On macOS the staged bundle replaces the app once the process is gone, whichever way it exits.
- The restarted instance gets `relaunchArgs(os.Args[1:])`, never this launch's arguments as they were (MyGo replays them when
  `Relaunch` is given none): `--relaunched` (`app.RelaunchedFlag`: the instance does not restart by itself for an update) then only `--null-audio`, `--trace` and
  `--lang`; `--start-in-tray`, the login item's argument and a call link are dropped. `Core.PrepareRelaunch` runs first.
- Texts of the updater are sanitised and bounded before they are shown: an error to 300 characters, the notes to 8 plain lines
  of 200 characters (headings lose their marks, list items get a bullet; the Markdown is not rendered).
- Not executed: a real check, download, signature verification, bundle swap or relaunch (they need a published signed
  release and a run of the packaged app, both owner-operated).

## Call handoff (2026-12-01, logic only)
Moving an active call to another device of the same account through provider call parking. No UI yet. Flow and phases:
`intents.HandoffModel` (`internal/core/intents/handoff.go`, CALL lane, `CallEnv.Handoff`); gateway requests and the listing
(fetched when the handoff revision moves, never on a timer): `internal/realtime/handoff.go` (own goroutine and HTTP client,
3 s per request; offer 20 s and claim deadline 12 s at the gateway, give-up 25 s, claimed wait 15 s, takeover setup budgeted from the claim (at most 8 s)); glue, intents (`BeginHandoff`, `CancelHandoff`, `AcceptHandoff`, `DeclineHandoff`), availability and the
per-account settings (`SetParkSettings`; preferences `handoff.parkTemplate.<uuid>` / `handoff.parkSlots.<uuid>`):
`internal/app/handoff.go`; published as `Snapshot.Handoff` / `Snapshot.HandoffInputs`.
- The slot, the caller name and number never reach a log, a preference or a file; their types print redacted. Known
  exceptions outside this code: the core's call history and the opt-in `--trace` event dump record the retrieve/takeover
  call's remote URI, which contains the slot.
- Requests: every sync sends `X-Dringg-Realtime-Handoff: 1`; a gateway with handoff answers `handoff_revision`, without it
  the client sends no `/v1/handoff/*` request at all. The listing is fetched when support is first seen and when
  `handoff_revision` changes (never for the global revision); peers only for the open Move panel (every 5 s). List and
  peers back off 2, 4, 8 ... 60 s (Retry-After honoured), a 404 on the listing pauses everything 15 min, and they share a
  budget of 20 a minute; actions have their own goroutine, are counted but never held. Measured: 0 a minute idle, at most
  20 a minute with `handoff_revision` changing every second (`TestOneHourOfMovingHandoffRevisionStaysInBudget`).
- Lost offer reply: the slot is not dialled until a listing shows no live offer of this device, its cancel is confirmed
  (a 404: gone; a 409 follows the claimed path, capped by the bound; a listing showing it completed: moved, no dial), or
  37 s after the offer's request exchange STARTED (`HandoffBlindRetrieveAfter` = offer lifetime 20 s + claim deadline
  12 s + request timeout 3 s + margin 2 s). Cancels are retried 2 s, 4 s, 8 s apart (a 429's Retry-After when longer),
  about 10 at most; the call stays parked. Actions are never refused or delayed by the request budget.
- A retrieve/takeover call dials the slot: the main window substitutes the original party in every snapshot it takes
  (`vm.PartyMemo`, `shell.Window.refresh`), so no screen shows the slot. The history row is written by the core with the
  dialled URI; no app-side override exists. UI: `docs/ui-spec.md` 4.6a.
- Not executed: any real gateway, provider parking or SIP call; tests use the fake engine and a loopback service double.

## Native widget automation

Only explicit `--autopilot` creates a native driver. `internal/nativeautomationbridge` is a locally authored nested module under the MyGo module prefix, pinned to v0.10.0 to use its native surface hook. Keep its local replace and provenance clear; never modify the installed SDK cache or import the general web-capable automation plugin. Root build/vet/modcheck/test/cross targets cover the nested module, and the no-web guard scans its source across files and OS variants.

Probes record constant names (or account/call IDs), current painted geometry, clipping/disabled state and element IDs. Store no input values or Context beyond its view call. Text input must validate the exact current native focus; posts and text loops honor cancellation. Window/driver close revokes targets. Keep UI business actions on normal widget handlers; only stats/state reads and tracked-resource emergency cleanup may use core APIs in the scenario. Do not relax strict queued profile ownership or remove the startup/cleanup lane fences.

The full proof is `autopilot_native_test.go`: production mount/core, actual windowHost events, memory surface and fake SIP. It is safe for agents and does not execute a platform window. Real `--autopilot` runs remain owner-operated. SDK-stripped builds report unavailable explicitly; no API-only fallback is allowed.
