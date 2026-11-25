# Conventions for the desktop-mygo app

Adapted from the conventions of the sibling native app (Dringg, `apps/desktop-native`), whose generic packages
(`tokens`, `theme`, `kit`, `kittest`, `async`, `i18n` mechanism, `prefs` mechanism, `shell` helpers) were copied
here with only imports, brand and non-compiling parts changed, so later fixes can be compared file by file.
Read `internal/kit/doc.go` (component rules) and `docs/notes/mygo-digest.md` (MyGo facts and pitfalls) too.

## Commands
All commands run from `apps/desktop-mygo` through `./scripts/env.sh` (Go 1.27.4, test temp folder
`.local/test-tmp`, `DRINGG_CORE_LIB`). The Makefile does it for you.

| Command | What it does |
| --- | --- |
| `make build` / `make vet` | `go build ./...`, `go vet ./...` |
| `make test` / `make test-short` / `make test-race` | tests with `CGO_ENABLED=0` (race: cgo on); a missing core library fails them |
| `make generate` | `go generate ./...`: rewrites `internal/tokens/tokens_gen.go` from `design/` |
| `make check-no-web` | `scripts/check-no-web.sh`: no webview, Wails, JS or CSS in the app |
| `make cross` | compile-only checks (build, vet, `test -c`) for windows and linux, amd64 and arm64 |
| `make core` | builds `libdringg` from the repository core (`scripts/build-core.sh`) |
| `make modcheck` / `make tidy` | offline module checks / `go mod tidy` (the one online target, Go proxy only) |
| `make check` | check-core, build, vet, modcheck, check-no-web, test, cross |

- Never run a GUI from an agent: no `go tool mygo dev`, no app binary, no `.app`. Tests are headless
  (`ui.Tester` through `kittest`).
- MyGo changes fast: use `./scripts/env.sh go doc github.com/egoist/mygo/ui <Symbol>`, never memory.
- Cross-OS check by hand: `GOOS=windows CGO_ENABLED=0 go build ./...` (same for linux).
- The identifier of this development app is `org.dringg.phone.mygo.dev`. Never use `org.dringg.phone` or
  `org.dringg.phone.desktop`: they belong to the production apps and their data and Keychain items.

## Package layout and naming
- `design/`: the inputs of the tokens (copied unchanged from the Dringg design system: `theme.css`; the brand
  numbers `brand.css`, `brand/brand.json`; the handset mark `brand/mark.svg`) and the Geist fonts with their SIL
  licences, embedded through `design.Assets`. Nobody else keeps a copy of them.
- `internal/tokens`: design tokens as Go values. `tokens_gen.go` is generated, `spec.go`, `typography.go`,
  `spec_kit.go` hold the spec numbers, `fonts.go` registers Geist and Geist Mono, `contrast.go` the high-contrast palette.
- `internal/theme`: `Build`, `Of(c)`, `Env`, and `Manager` (preference, `Apply` each frame).
- `internal/kit`: the component library; `internal/kit/kittest`: test helpers and PNG snapshots.
- `internal/i18n`: the mechanism only (language preference, detection, `Controller`, `Interpolate`). No strings.
- `internal/prefs`: the `KV` interface, `Store` (file path given by the caller), `Memory`. No default location.
- `internal/async`: `Sink` (stream of core events to the UI thread) and `Latest`/`Run` (newest result wins).
- `internal/shell`: `Activation` and `ExternalURL`. Dringg's launch modes, close policy and host tray were not copied.
- `internal/core/**`, `internal/dgcore`, `internal/coretest`: the core bridge and the GUI-independent logic (not
  documented here).
- A window is a package `internal/<window>`: `window.go` (state struct, Deps, Options, Open/Close), `view.go`
  (root view), one file per view or region. No package-level mutable state. The composition root is `main.go`.
- Views are methods `func (w *Window) name(c *ui.Context, env theme.Env, tr translate)`; kit components are
  functions `kit.Name(c, kit.NameProps{...}) ui.Element`. Props structs have useful zero values.
- Exported names carry doc comments with ownership, cancellation and concurrency when they matter.
- Spec numbers live in `internal/tokens`; never write a literal colour or size in a view.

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
- Window background: `BackgroundColor: "light-dark(#ffffff, #121212)"` (`tokens.HomeWindowBackgroundCSS`) follows the
  appearance before the first paint.
- `HideWindowButtons` keeps native resize edges on Windows/Linux; `Frameless` loses the top one on Windows.
- `mygo build` runs `go` with `CGO_ENABLED=0` unless set; the core is loaded at run time with purego, so no cgo is needed.
- The integrated title bar is not shared code: in the source app it lives in the home window (brand lockup, version,
  actions, window controls per OS). The window options it relies on are: macOS `TitleBarHiddenInset` +
  `TrafficLightPosition{13, 9}` (a guess, unverified on a device), Windows/Linux `TitleBarHidden` +
  `HideWindowButtons` with controls drawn by the view. This module's placeholder window uses the system title bar.
