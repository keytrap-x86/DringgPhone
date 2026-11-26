#!/usr/bin/env bash
# macOS DEVELOPMENT package: "Dringg Phone Dev.app" (bundle id org.dringg.phone.mygo.dev), ad hoc signed.
#
#   scripts/package-macos.sh [arm64|amd64]      default arm64
#
# 1. mygo build (cgo off, -sign - ad hoc, no DMG, no notarization) into build/desktop-mygo/dist/.stage;
# 2. copy the bundle to dist/macos-<arch>/Dringg Phone Dev.app;
# 3. embed libdringg.dylib (+ any dependent non-system dylib) in Contents/Frameworks, fix install names and
#    rpaths (absolute build-tree rpaths removed, @loader_path added), internal/dgcore finds it there first;
# 4. ad hoc re-sign inside-out (library, then bundle) and verify.
# Re-running replaces dist/macos-<arch> (refused while that bundle's program is running; DRINGG_DIST_SUBDIR=<name> builds
# into dist/<name> instead). It never opens the app. No Developer ID, no notarization, no upload.
set -euo pipefail
# shellcheck source=package-lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/package-lib.sh"

[[ "$(uname -s)" == Darwin ]] || die "macOS packaging runs on macOS"
for t in codesign otool install_name_tool lipo ditto plutil; do command -v "$t" >/dev/null || die "$t is required (Xcode command line tools)"; done

goarch="${1:-arm64}"
case "$goarch" in
  arm64) cpu=arm64;  default_lib="$ROOT/build/desktop-mygo/core-macos-aarch64/libdringg.dylib"; var=DRINGG_CORE_LIB ;;
  amd64) cpu=x86_64; default_lib="$ROOT/build/desktop-mygo/core-macos-x86_64/libdringg.dylib";  var=DRINGG_CORE_LIB_AMD64 ;;
  *) die "usage: package-macos.sh [arm64|amd64]" 2 ;;
esac
# DRINGG_CORE_LIB (set by scripts/env.sh for the host arch) is only honoured for arm64 here; amd64 has its own variable.
lib="${!var:-$default_lib}"
[[ -f "$lib" ]] || core_input_missing "$lib" "$var" "arm64: run scripts/build-core.sh (make core). amd64: the core is not built for x86_64 yet (scripts/build-core.sh wires arm64 only)." "macOS"
lipo -archs "$lib" | tr ' ' '\n' | grep -qx "$cpu" || die "$lib is not a $cpu library ($(lipo -archs "$lib"))"
otool -hv -arch "$cpu" "$lib" 2>/dev/null | grep -qw DYLIB || die "$lib is not a Mach-O dynamic library (MH_DYLIB)"
names="$(mktemp)"; nm -gU -arch "$cpu" "$lib" 2>/dev/null | awk '{print $NF}' | sed 's/^_//' | grep '^dg_' | sort -u > "$names" || true
require_exports "$lib" "$names"; rm -f "$names"

# Never replace a bundle whose program is running: the owner may have launched it from here.
exe_path="$DIST_REAL/macos-$goarch/$DEV_NAME.app/Contents/MacOS/DringgPhone"
if ps -axo command= | awk -v p="$exe_path" 'index($0, p) == 1 { f = 1 } END { exit !f }'; then
  die "$exe_path is running: quit it first, or build elsewhere with DRINGG_DIST_SUBDIR=<name> (output goes to dist/<name>)" 4
fi

mygo_stage "darwin/$goarch" "macos-$goarch" -sign -
built="$(ls -d "$STAGE/macos-$goarch/darwin-$goarch"/*.app 2>/dev/null | head -1 || true)"
[[ -n "$built" && -d "$built" ]] || die "mygo did not produce an .app in $STAGE/macos-$goarch"

outdir="$DIST/macos-$goarch"
app="$outdir/$DEV_NAME.app"
safe_rm "$outdir"; mkdir -p "$outdir"
ditto --norsrc --noextattr "$built" "$app"
fw="$app/Contents/Frameworks"; mkdir -p "$fw"
# mygo copied nothing of the core; make sure no earlier script left one beside the executable.
rm -f "$app/Contents/MacOS/libdringg.dylib"

# install_name_tool without its "will invalidate the code signature" warning (the bundle is re-signed below).
int() { install_name_tool "$@" 2> >(grep -v 'invalidate the code signature' >&2 || true); }

# bundle_lib <source> <name>: copy into Frameworks, drop absolute rpaths, add @loader_path, then bundle the
# dependencies that are neither system libraries nor the library itself (recursive, bounded to 16 libraries).
declare -a seen=()
bundle_lib() {
  local src="$1" name="$2" r dep base
  [[ ${#seen[@]} -lt 16 ]] || die "too many dependent libraries (loop?)"
  seen+=("$name")
  cp -f "$src" "$fw/$name"; chmod 755 "$fw/$name"
  int -id "@rpath/$name" "$fw/$name"
  while IFS= read -r r; do
    [[ -n "$r" ]] && int -delete_rpath "$r" "$fw/$name"
  done < <(otool -l "$fw/$name" | awk '/cmd LC_RPATH/{f=1} f&&/ path /{print $2; f=0}')
  int -add_rpath @loader_path "$fw/$name"
  while IFS= read -r dep; do
    case "$dep" in /usr/lib/*|/System/*|"@rpath/$name"|"@loader_path/$name") continue ;; esac
    base="$(basename "$dep")"
    [[ "$dep" == @rpath/* ]] && die "$name depends on $dep: cannot locate it (resolve it into an absolute path first)"
    [[ -f "$dep" ]] || die "$name depends on $dep, which does not exist"
    say "dependent library $dep"
    int -change "$dep" "@rpath/$base" "$fw/$name"
    case " ${seen[*]} " in *" $base "*) ;; *) bundle_lib "$dep" "$base" ;; esac
  done < <(otool -L "$fw/$name" | sed 1d | awk '{print $1}')
}
bundle_lib "$lib" libdringg.dylib

say "ad hoc signature (local development only; no Developer ID, no notarization)"
for f in "$fw"/*.dylib; do codesign --force --sign - --timestamp=none "$f"; done
codesign --force --sign - --timestamp=none "$app"
codesign --verify --deep --strict --verbose=2 "$app"

write_stamp "$outdir/.stamp"
say "built $app"
otool -L "$fw/libdringg.dylib" | sed 1d
