#!/usr/bin/env bash
# Linux DEVELOPMENT tarball, cross-compiled from macOS (cgo off): COMPILED, NOT EXECUTED here.
#
#   scripts/package-linux.sh [amd64|arm64 ...]          default: amd64 arm64
#
# Inputs (scripts/build-core.sh does not build the Linux .so yet; docs/packaging.md "Linux"):
#   DRINGG_CORE_SO_AMD64 / DRINGG_CORE_SO_ARM64    path of that architecture's libdringg.so (required)
#   DRINGG_CORE_DEPS_DIR_AMD64 / _ARM64            optional folder whose *.so* files are copied into lib/ beside it
#   DRINGG_CORE_SO / DRINGG_CORE_DEPS_DIR          the same, honoured only when exactly one architecture is asked
# The library must be an ELF shared object (ET_DYN) of the right machine type exporting every dg_* function internal/dgcore
# binds; its RUNPATH must not be an absolute path (a build tree). Without it the executable is still built (dist/.stage)
# and the script stops with status 3; no tarball is produced.
# Output: dist/linux-<arch>/dringgphone-dev-<version>-linux-<arch>/
#           dringgphone                       executable (internal/dgcore also looks in ../lib when it sits in bin/)
#           lib/libdringg.so (+ deps)         found first by internal/dgcore (lib/ beside the executable)
#           share/applications/org.dringg.phone.mygo.dev.desktop, share/icons/hicolor/{256x256,512x512}/apps/org.dringg.phone.mygo.dev.png
#           DEV-PACKAGE.txt
#         and dist/dringgphone-dev-<version>-linux-<arch>.tar.gz. No deb/rpm, no signature.
# mygo itself also writes a tar.gz, deb, rpm and PKGBUILD into dist/.stage; they are NOT part of this package.
set -euo pipefail
# shellcheck source=package-lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/package-lib.sh"

archs=("$@"); [[ ${#archs[@]} -gt 0 ]] || archs=(amd64 arm64)
for a in "${archs[@]}"; do case "$a" in amd64|arm64) ;; *) die "usage: package-linux.sh [amd64|arm64 ...]" 2 ;; esac; done
tmpl="$APP_DIR/packaging/linux/org.dringg.phone.mygo.dev.desktop.in"
icon="$APP_DIR/resources/icon.png"
[[ -f "$tmpl" && -f "$icon" ]] || die "missing $tmpl or $icon"

missing=0
for a in "${archs[@]}"; do
  up="$(echo "$a" | tr a-z A-Z)"; v="DRINGG_CORE_SO_$up"; dv="DRINGG_CORE_DEPS_DIR_$up"
  so="${!v:-}"; deps="${!dv:-}"
  if [[ ${#archs[@]} -eq 1 ]]; then so="${so:-${DRINGG_CORE_SO:-}}"; deps="${deps:-${DRINGG_CORE_DEPS_DIR:-}}"; fi

  mygo_stage "linux/$a" "linux-$a"
  exe="$(find "$STAGE/linux-$a/linux-$a" -maxdepth 1 -type f -perm -u+x ! -name '*.*' | head -1)"
  [[ -n "$exe" && -f "$exe" ]] || die "mygo did not produce an executable in $STAGE/linux-$a/linux-$a"
  [[ "$(machine_of_elf "$exe")" == "$a" ]] || die "$exe is not a $a ELF executable"
  say "executable built (compiled, not executed): $exe"

  # A run without the input must not leave an earlier layout for package-check to bless.
  safe_rm "$DIST/linux-$a" "$DIST/dringgphone-dev-$VERSION-linux-$a.tar.gz"

  if [[ -z "$so" || ! -f "$so" ]]; then
    printf 'error: core library missing: libdringg.so for linux/%s (%s)\n' "$a" "${so:-$v is not set}" >&2
    printf '  set %s=<path to the %s libdringg.so built on Linux>; see docs/packaging.md, section "Linux".\n' "$v" "$a" >&2
    printf '  the executable is at %s; no tarball was produced for %s.\n' "$exe" "$a" >&2
    missing=1; continue
  fi
  validate_elf_core "$so" "$a" "$deps"

  top="dringgphone-dev-$VERSION-linux-$a"
  outdir="$DIST/linux-$a"; root="$outdir/$top"
  safe_rm "$outdir"; mkdir -p "$root/lib" "$root/share/applications" "$root/share/icons/hicolor/256x256/apps" "$root/share/icons/hicolor/512x512/apps"
  cp -f "$exe" "$root/dringgphone"; chmod 755 "$root/dringgphone"
  # what mygo ships next to the executable (not read by the app today: the ringtone is embedded)
  cp -f "$(dirname "$exe")/icon.png" "$root/icon.png"; cp -R "$(dirname "$exe")/sounds" "$root/sounds"
  cp -f "$so" "$root/lib/libdringg.so"; chmod 755 "$root/lib/libdringg.so"
  if [[ -n "$deps" ]]; then
    [[ -d "$deps" ]] || die "$dv=$deps is not a folder"
    for d in "$deps"/*.so*; do [[ -f "$d" ]] && cp -f "$d" "$root/lib/"; done
  fi
  sed -e 's|@EXEC@|dringgphone|' -e 's|@WMCLASS@|dringgphone|' "$tmpl" > "$root/share/applications/$DEV_ID.desktop"
  # the sizes MyGo's own staging renders (256 and 512), not the 1024 source
  for sz in 256 512; do
    src="$(dirname "$exe")/dringgphone-${sz}x${sz}.png"
    [[ -f "$src" ]] || die "mygo did not stage $src"
    cp -f "$src" "$root/share/icons/hicolor/${sz}x${sz}/apps/$DEV_ID.png"
  done
  cat > "$root/DEV-PACKAGE.txt" <<TXT
Dringg Phone Dev $VERSION (linux/$a), development package ($DEV_ID).
Run in place: ./dringgphone   (the core library is lib/libdringg.so, found by the program beside lib/).
The desktop entry and icon under share/ are NOT installed by anything. To use the launcher, edit Exec= to the
absolute path of dringgphone (double-quote it when the path contains a space or other reserved character) and copy the two files into ~/.local/share yourself. No URL scheme is registered.
If the core library has dependencies, they belong in lib/ and the library needs RUNPATH \$ORIGIN
(readelf -d lib/libdringg.so | grep -E 'RPATH|RUNPATH'; patchelf --set-rpath '\$ORIGIN' lib/libdringg.so).
TXT
  write_stamp "$outdir/.stamp"
  tgz="$DIST/dringgphone-dev-$VERSION-linux-$a.tar.gz"
  rm -f "$tgz"
  (cd "$outdir" && COPYFILE_DISABLE=1 tar --no-xattrs -czf "$tgz" "$top" 2>/dev/null || COPYFILE_DISABLE=1 tar -czf "$tgz" "$top")
  say "package: $root"; say "tarball: $tgz"
done
[[ "$missing" -eq 0 ]] || exit 3
