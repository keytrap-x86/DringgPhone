#!/bin/sh
# Local Windows x64 build, cross-compiled from macOS/Linux (no cgo): the executable only.
#
#   scripts/build-windows.sh
#
# Output (build/out/windows-amd64/): the executable produced by mygo build, with no
# installer (-skip-installer), no signature and no store package.
#
# NOT done here, and needed before this runs on Windows:
#   * the core DLL (dringg.dll: the name internal/dgcore expects) must sit NEXT TO the
#     executable. It is built with MSVC on Windows (docs of ADR 0016, CMake option
#     DRINGG_BUILD_DESKTOP_SHARED); scripts/build-core.sh does not build it. If
#     DRINGG_CORE_DLL points at a dringg.dll it is copied beside the executable;
#   * the DLL's own dependencies (OpenSSL, Opus, the MSVC runtime if linked dynamically)
#     must be beside it too: unknown until the DLL exists.
set -eu
. "$(dirname "$0")/lib.sh"

say "mygo build windows/amd64 (version $VERSION)"
mygo_build -platform windows/amd64 -skip-notarize -skip-installer -o "$OUT_DIR"
out="$OUT_DIR/windows-amd64"
[ -d "$out" ] || die "mygo did not produce $out"
if [ -n "${DRINGG_CORE_DLL:-}" ]; then
  [ -f "$DRINGG_CORE_DLL" ] || die "DRINGG_CORE_DLL=$DRINGG_CORE_DLL does not exist"
  cp -f "$DRINGG_CORE_DLL" "$out/dringg.dll"
  say "core DLL -> $out/dringg.dll"
else
  warn "no core DLL staged: set DRINGG_CORE_DLL=<path to dringg.dll> or copy it beside the executable"
fi
ls -la "$out"
