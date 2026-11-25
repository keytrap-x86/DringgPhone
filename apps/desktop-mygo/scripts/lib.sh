#!/bin/sh
# Shared helpers of the build-*.sh and check-no-web.sh scripts. Source it:
# ". scripts/lib.sh". POSIX sh only: this module ships no JavaScript.
#
# Provides: APP_DIR, REPO_DIR, OUT_DIR, VERSION (read from mygo.json), say/warn/die/need,
# and mygo_build (a `go tool mygo build` run through scripts/env.sh).
#
# Local builds only: nothing here signs for distribution, notarizes, creates an
# installer or uploads. See README.md.
APP_DIR=$(cd "$(dirname "$0")/.." && pwd)
REPO_DIR=$(cd "$APP_DIR/../.." && pwd)
OUT_DIR="${DRINGGPHONE_OUT_DIR:-$APP_DIR/build/out}"

say() { printf '==> %s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "$1 is required. $2"; }

VERSION=$(sed -n 's/^[[:space:]]*"version":[[:space:]]*"\([^"]*\)".*/\1/p' "$APP_DIR/mygo.json" | head -1)
[ -n "$VERSION" ] || die "cannot read the version from $APP_DIR/mygo.json"

mkdir -p "$APP_DIR/.local/test-tmp"
export TMPDIR="$APP_DIR/.local/test-tmp" TMP="$APP_DIR/.local/test-tmp" TEMP="$APP_DIR/.local/test-tmp"

# Run a command in the module with the Go 1.27.4 toolchain and the test temp folder of scripts/env.sh.
in_env() { "$APP_DIR/scripts/env.sh" "$@"; }
# CGO_ENABLED=0 on purpose: the core is loaded at run time with purego (no C code in the Go build).
mygo_build() { in_env env CGO_ENABLED=0 go tool mygo build "$@"; }
