#!/usr/bin/env bash
# Windows DEVELOPMENT package, cross-compiled from macOS/Linux (cgo off): COMPILED, NOT EXECUTED here.
#
#   scripts/package-windows.sh [amd64|arm64 ...]        default: amd64 arm64
#
# Inputs (the core DLL cannot be built on this Mac; docs/packaging.md "Windows" says how to build it on the PC):
#   DRINGG_CORE_DLL_AMD64 / DRINGG_CORE_DLL_ARM64   path of that architecture's dringg.dll (required)
#   DRINGG_CORE_DEPS_DIR_AMD64 / _ARM64             optional folder whose *.dll files (OpenSSL, runtime DLLs the
#                                                   core needs: `dumpbin /dependents dringg.dll`) are copied beside it
#   DRINGG_CORE_DLL / DRINGG_CORE_DEPS_DIR          the same, honoured only when exactly one architecture is asked
# The DLL must be a PE DLL (not an EXE) of the right machine type exporting every dg_* function internal/dgcore binds; every
# dependent DLL must be a Windows system DLL or sit in the deps folder (vcruntime140*.dll and msvcp140*.dll included). Without it the executable is still built (in dist/.stage) and the
# script stops with status 3 and the message below; no layout or zip is produced.
# Output: dist/windows-<arch>/DringgPhoneDev/{DringgPhone.exe, dringg.dll, deps *.dll, DEV-PACKAGE.txt}
#         and dist/dringgphone-dev-<version>-windows-<arch>.zip. Not signed (no Authenticode), no installer.
# The executable is built by mygo with the GUI subsystem (-H=windowsgui: no console window) and mygo embeds the
# icon, version info and manifest (mygo.json: icon, windows.displayName, version).
set -euo pipefail
# shellcheck source=package-lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/package-lib.sh"

archs=("$@"); [[ ${#archs[@]} -gt 0 ]] || archs=(amd64 arm64)
for a in "${archs[@]}"; do case "$a" in amd64|arm64) ;; *) die "usage: package-windows.sh [amd64|arm64 ...]" 2 ;; esac; done

missing=0
for a in "${archs[@]}"; do
  up="$(echo "$a" | tr a-z A-Z)"; v="DRINGG_CORE_DLL_$up"; dv="DRINGG_CORE_DEPS_DIR_$up"
  dll="${!v:-}"; deps="${!dv:-}"
  if [[ ${#archs[@]} -eq 1 ]]; then dll="${dll:-${DRINGG_CORE_DLL:-}}"; deps="${deps:-${DRINGG_CORE_DEPS_DIR:-}}"; fi

  mygo_stage "windows/$a" "windows-$a"
  exe="$STAGE/windows-$a/windows-$a/DringgPhone.exe"
  [[ -f "$exe" ]] || die "mygo did not produce $exe"
  [[ "$(machine_of_pe "$exe")" == "$a" ]] || die "$exe is not a $a PE executable"
  [[ "$(subsystem_of_pe "$exe")" == gui ]] || die "$exe is not a GUI-subsystem executable ($(subsystem_of_pe "$exe")): a console window would appear"
  say "executable built (compiled, not executed; GUI subsystem, no console window): $exe"

  # A run without the input must not leave an earlier layout for package-check to bless.
  safe_rm "$DIST/windows-$a" "$DIST/dringgphone-dev-$VERSION-windows-$a.zip"

  if [[ -z "$dll" || ! -f "$dll" ]]; then
    printf 'error: core library missing: dringg.dll for windows/%s (%s)\n' "$a" "${dll:-$v is not set}" >&2
    printf '  set %s=<path to the %s dringg.dll built with MSVC on Windows>; see docs/packaging.md, section "Windows".\n' "$v" "$a" >&2
    printf '  the executable is at %s; no layout or zip was produced for %s.\n' "$exe" "$a" >&2
    missing=1; continue
  fi
  validate_pe_core "$dll" "$a" "$deps" "$dv"

  outdir="$DIST/windows-$a"; folder="$outdir/DringgPhoneDev"
  safe_rm "$outdir"; mkdir -p "$folder"
  cp -R "$(dirname "$exe")/." "$folder/"   # the executable and what mygo ships next to it (icon.png, sounds/)
  cp -f "$dll" "$folder/dringg.dll"
  if [[ -n "$deps" ]]; then
    [[ -d "$deps" ]] || die "$dv=$deps is not a folder"
    for d in "$deps"/*.dll; do [[ -f "$d" ]] && cp -f "$d" "$folder/"; done
  fi
  write_stamp "$outdir/.stamp"
  cat > "$folder/DEV-PACKAGE.txt" <<TXT
Dringg Phone Dev $VERSION (windows/$a), development package ($DEV_ID).
Not signed, not installed by anything: unzip anywhere and run DringgPhone.exe.
Keep dringg.dll and the other DLLs in this folder beside the executable.
Windows SmartScreen may warn: the package carries no Authenticode signature.
TXT
  zip="$DIST/dringgphone-dev-$VERSION-windows-$a.zip"
  zip_dir "$outdir" DringgPhoneDev "$zip"
  say "package: $folder"; say "zip: $zip"
done
[[ "$missing" -eq 0 ]] || exit 3
