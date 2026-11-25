#!/bin/sh
# Fails when web technology creeps into the native app (no webview, no JS, no CSS).
#
#   scripts/check-no-web.sh
#
# 1. no .html .css .js .mjs .cjs .jsx .ts .tsx .svelte file, package.json,
#    node_modules or lock file of a JS package manager under apps/desktop-mygo
#    (pruned: build, .mygo, .local, docs, .git). The two design token inputs
#    design/theme.css and design/brand.css are plain text that internal/tokens/gen
#    reads, not web assets: they are the only allowed .css files;
# 2. `go list -deps ./...` mentions no Wails package and no third-party webview module
#    (github.com/webview, go-webview2, webkit2gtk) for darwin/arm64, windows/amd64,
#    linux/amd64 and linux/arm64 (all with cgo off, as the app builds). MyGo's own
#    internal/webview2 package is part of the framework on Windows whether or not an app
#    shows a page; it is not an app dependency and is allowed;
# 3. a quick text scan for mygo.WebView, ui.WebView or a "webview" import path in
#    Go sources (comment lines and internal/noweb/testdata are ignored). It is only
#    a first net: aliased imports, WindowOptions.URL / .Page, Window.Page(), a window
#    without Content and the web plugins are caught by the Go guard,
#    `go test ./internal/noweb` (go/parser + go/types, alias-proof), which
#    `make check-no-web` and `make check` run right after this script.
# DRINGGPHONE_CHECK_PKGS (default ./...) narrows the package list of step 2.
set -eu
. "$(dirname "$0")/lib.sh"
cd "$APP_DIR"
fail=0
bad() { printf 'FAIL: %s\n' "$*" >&2; fail=1; }

# 1. web files
found=$(find . \( -path ./build -o -path ./.mygo -o -path ./.local -o -path ./docs -o -path ./.git \) -prune -o \
  \( -path ./design/theme.css -o -path ./design/brand.css \) -prune -o \
  \( -name node_modules -o -name package.json -o -name package-lock.json -o -name pnpm-lock.yaml -o -name yarn.lock -o -name bun.lock \
     -o -name '*.html' -o -name '*.css' -o -name '*.js' -o -name '*.mjs' -o -name '*.cjs' -o -name '*.jsx' \
     -o -name '*.ts' -o -name '*.tsx' -o -name '*.svelte' \) -print)
if [ -n "$found" ]; then bad "web files:"; printf '%s\n' "$found" >&2; fi

# 2. Wails / webview packages in the dependency graph
pkgs=${DRINGGPHONE_CHECK_PKGS:-./...}
dep_check() { # <goos> <goarch>
  # shellcheck disable=SC2086
  out=$(./scripts/env.sh env GOOS="$1" GOARCH="$2" CGO_ENABLED=0 go list -deps $pkgs 2>&1) \
    || { printf '%s\n' "$out" | tail -5 >&2; bad "go list failed for $1/$2"; return; }
  hits=$(printf '%s\n' "$out" | grep -iE 'wails|github\.com/webview|go-webview2|webkit2gtk' || true)
  if [ -n "$hits" ]; then bad "Wails or third-party webview package in the dependencies of $1/$2:"; printf '%s\n' "$hits" >&2
  else printf 'ok   go list -deps %s/%s: no Wails or third-party webview package\n' "$1" "$2"; fi
}
dep_check darwin arm64
dep_check windows amd64
dep_check linux amd64
dep_check linux arm64

# 3. webview in Go sources: a use of mygo.WebView / ui.WebView, or an import path
# containing "webview" or "webkit". Comments and strings that merely mention WebView are not imports.
hits=$(grep -rnE --include='*.go' '\b(mygo|ui)\.(New)?WebView[A-Za-z]*\b|^[[:space:]]*([A-Za-z_.]+[[:space:]]+)?"[^"]*(webview|webkit)[^"]*"[[:space:]]*$' . 2>/dev/null \
  | grep -v '^./build/' | grep -v '^./internal/noweb/testdata/' | grep -vE '^[^:]+:[0-9]+:[[:space:]]*(//|\*|/\*)' || true)
if [ -n "$hits" ]; then bad "webview used in Go sources:"; printf '%s\n' "$hits" >&2
else echo 'ok   no webview import or use in Go sources'; fi

[ "$fail" -eq 0 ] && echo 'check-no-web: OK'
exit "$fail"
