# DringgPhone desktop (MyGo)

The desktop DringgPhone SIP softphone written in Go with the [MyGo](https://github.com/egoist/mygo) native UI
framework (GPU rendering, no webview, no JavaScript). It talks to the SIP core, a C++ shared library
(`libdringg.dylib` / `libdringg.so` / `dringg.dll`), through `internal/dgcore` (purego, no cgo). The native macOS app
(`apps/macos`) remains the functional reference; this app does not replace any existing application.

Status: UI foundations. The design tokens, theme, component kit, test helpers, language and async mechanisms and a
placeholder window are in place; the screens and the core wiring come in later phases (see `docs/`).

- Development identifier: `org.dringg.phone.mygo.dev`. It is never `org.dringg.phone` or
  `org.dringg.phone.desktop`: those are the production apps, and this app must not touch their data or Keychain items.
- Visual language: the one of the Dringg design system (`design/theme.css` copied unchanged); name, handset icon and
  strings are DringgPhone's own.

## Layout

| Path | Content |
| --- | --- |
| `main.go`, `view.go` | placeholder composition root and view (one window, kit button) |
| `mygo.json` | MyGo app configuration (name, slug, identifier, icon, out dir `build/out`); no signing, no updates |
| `design/` | token inputs, handset mark, Geist and Geist Mono fonts with their licences |
| `internal/tokens`, `theme`, `kit`, `kit/kittest` | tokens (generated + spec), theme, components, test helpers |
| `internal/i18n`, `prefs`, `async`, `shell` | mechanisms (no strings, no storage location) |
| `internal/core/**`, `internal/dgcore`, `internal/coretest` | core bridge and GUI-independent logic |
| `scripts/` | `env.sh`, `build-core.sh`, `check-no-web.sh`, `build-{macos,windows,linux}.sh` |
| `docs/` | `conventions.md` (read it), parity, UI spec, MyGo digest |

## Build the core

```sh
make core        # scripts/build-core.sh: libdringg.dylib into ../../build/desktop-mygo/core-macos-aarch64/
```

macOS arm64 only for now; it needs the pinned dependencies installed by `scripts/build-deps-apple.sh` and
`scripts/build-pjsip-apple.sh` (the script says what is missing). Linux and Windows core libraries are not built by
this script yet (see ADR 0016). `internal/dgcore` looks for the library in `$DRINGG_CORE_LIB`, else next to the
executable.

## Check

```sh
make check        # check-core, build, vet, modcheck, check-no-web, test, cross
make test-short   # skips the slow engine create/destroy test
make generate     # regenerate internal/tokens/tokens_gen.go from design/
make check-no-web
```

All commands go through `./scripts/env.sh` (Go 1.27.4, offline module cache; `make tidy` is the one online target).
Tests are headless. Visual review: run the snapshot test (see `docs/conventions.md`, "Tests") and open the PNGs in
`.local/snapshots/`.

## Local builds (not distribution)

```sh
scripts/build-macos.sh      # build/out/darwin-arm64/DringgPhone.app with libdringg.dylib in Contents/MacOS, ad hoc signed
scripts/build-windows.sh    # build/out/windows-amd64/ executable; dringg.dll must be provided (DRINGG_CORE_DLL)
scripts/build-linux.sh      # mygo build for linux/<arch>; libdringg.so is not buildable yet
```

These scripts make unsigned (ad hoc) local artifacts only: no distribution signing, no notarization, no DMG or
installer, no store package, no upload. Distribution is a separate, explicitly authorised step.

## What an agent must never do here

- Run the app: no `go tool mygo dev`, no `go run .`, no executing the built binary or the `.app` (it opens a window).
  The user checks the visuals.
- Touch the production apps (`org.dringg.phone`, `org.dringg.phone.desktop`), their data folders or Keychain items.
  MyGo's default user-data folder is `~/Library/Application Support/DringgPhone` (the name in `mygo.json`), which is the
  production folder of the native macOS app: `main.go` redirects user data, cache and logs to
  `DringgPhoneDesktop.org.dringg.phone.mygo.dev` folders (`paths.go`) before anything runs. Never use a window
  `StateKey` or `App.SetLocale` before that call (a test enforces it), and never pick a data folder with
  `os.UserConfigDir` yourself.
- Use distribution signing identities, notarize, publish, upload, deploy or push without explicit authorisation.
- Write secrets to logs, snapshots, preference files or web storage.
- Run git commands that change state in a tree with other people's uncommitted work.
- Add a webview, a web page, a web package or a different component library (`make check-no-web` guards it, including
  aliased imports, `WindowOptions.URL`/`.Page` and windows without `Content`: `internal/noweb`).
