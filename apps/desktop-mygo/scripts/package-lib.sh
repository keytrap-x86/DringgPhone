#!/usr/bin/env bash
# Shared helpers of the package-*.sh scripts (source it, do not run it). Development packages only:
# ad hoc signature on macOS, nothing signed elsewhere, no notarization, no upload, no installer.
# Output: <repo>/build/desktop-mygo/dist (git-ignored). See docs/packaging.md.
set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT="$(cd "$APP_DIR/../.." && pwd)"
DIST="$ROOT/build/desktop-mygo/dist"
STAGE="$DIST/.stage"
DEV_ID="org.dringg.phone.mygo.dev"
DEV_NAME="Dringg Phone Dev"
SLUG=dringgphone
VERSION="$(sed -n 's/^[[:space:]]*"version":[[:space:]]*"\([^"]*\)".*/\1/p' "$APP_DIR/mygo.json" | head -1)"

say()  { printf '==> %s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
die()  { printf 'error: %s\n' "$*" >&2; exit "${2:-1}"; }
[[ -n "$VERSION" ]] || die "cannot read the version from $APP_DIR/mygo.json"

# The only deletion helper: refuses anything that is not strictly inside build/desktop-mygo/dist.
safe_rm() {
  local p
  for p in "$@"; do
    case "$p" in
      "$DIST"/?*) rm -rf -- "$p" ;;
      *) die "refusing to delete $p: not inside $DIST" ;;
    esac
  done
}

# mygo_stage <goos/goarch> <stage-subdir> [extra mygo flags]: runs `mygo build` (cgo off, offline) into
# $STAGE/<stage-subdir>. mygo writes <out>/<goos>-<goarch>/...
mygo_stage() {
  local platform="$1" sub="$2"; shift 2
  mkdir -p "$STAGE"
  safe_rm "$STAGE/$sub"
  say "mygo build $platform (version $VERSION)"
  "$APP_DIR/scripts/env.sh" env CGO_ENABLED=0 go tool mygo build -platform "$platform" \
    -skip-dmg -skip-notarize -skip-installer "$@" -o "$STAGE/$sub"
}

# machine_of_pe <file>: prints amd64 | arm64 | other for a PE file, "notpe" otherwise.
machine_of_pe() {
  local f="$1" off m
  [[ "$(head -c 2 "$f" 2>/dev/null)" == "MZ" ]] || { echo notpe; return; }
  off=$(od -An -tu4 -j60 -N4 "$f" | tr -d ' ')
  [[ "$(dd if="$f" bs=1 skip="$off" count=4 2>/dev/null | od -An -tx1 | tr -d ' \n')" == 50450000 ]] || { echo notpe; return; }
  m=$(od -An -tx2 -j$((off + 4)) -N2 "$f" | tr -d ' \n')
  case "$m" in 8664) echo amd64 ;; aa64) echo arm64 ;; *) echo other ;; esac
}

# subsystem_of_pe <file>: prints gui | console | other (Optional Header Subsystem field).
subsystem_of_pe() {
  local f="$1" off s
  off=$(od -An -tu4 -j60 -N4 "$f" | tr -d ' ')
  s=$(od -An -tu2 -j$((off + 24 + 68)) -N2 "$f" | tr -d ' ')
  case "$s" in 2) echo gui ;; 3) echo console ;; *) echo "other($s)" ;; esac
}

# machine_of_elf <file>: prints amd64 | arm64 | other for a little-endian ELF64, "notelf" otherwise.
machine_of_elf() {
  local f="$1" m
  [[ "$(dd if="$f" bs=1 count=4 2>/dev/null | od -An -tx1 | tr -d ' \n')" == 7f454c46 ]] || { echo notelf; return; }
  m=$(od -An -tx2 -j18 -N2 "$f" | tr -d ' \n')
  case "$m" in 003e) echo amd64 ;; 00b7) echo arm64 ;; *) echo other ;; esac
}

# core_input_missing <what> <var> <how>: the clear "core library missing" failure (exit status 3).
core_input_missing() {
  printf 'error: core library missing: %s\n' "$1" >&2
  printf '  set %s=<path to the library>. %s\n  Build steps: docs/packaging.md (section "%s").\n' "$2" "$3" "$4" >&2
  exit 3
}

# zip_dir <dir-parent> <dir-name> <zip>: deterministic-ish zip of one folder (no extra attributes).
zip_dir() { (cd "$1" && rm -f "$3" && zip -qrX "$3" "$2"); }
