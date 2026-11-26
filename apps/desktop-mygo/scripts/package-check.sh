#!/usr/bin/env bash
# Static verification of the packages under build/desktop-mygo/dist. Executes nothing of the app.
#
#   scripts/package-check.sh
#
# macOS bundle (required): Info.plist keys, bundle id is the development id and neither production id, no URL
#   scheme, localized strings, ad hoc signature (codesign -dv: Signature=adhoc, no Authority/Team), codesign --verify
#   --deep --strict, otool -L / LC_RPATH of the executable and the embedded core (no build-tree, Homebrew or other
#   absolute path), no secrets or user paths in the bundle (the core library's compile-time paths are a WARNING).
# Windows / Linux layouts and the executables staged by the last package-windows / package-linux run (when present):
#   machine type, GUI subsystem, imported libraries (no WebView2/WebKit linkage), the core library beside the executable.
# Everywhere: scripts/check-no-web.sh (sources and dependency graph). DRINGG_CHECK_STRICT_PATHS=1 turns the
# core-library path warning into a failure.
set -euo pipefail
# shellcheck source=package-lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/package-lib.sh"

fails=0; warns=0
ok()    { printf 'ok    %s\n' "$*"; }
bad()   { printf 'FAIL  %s\n' "$*" >&2; fails=$((fails + 1)); }
note()  { printf 'warn  %s\n' "$*" >&2; warns=$((warns + 1)); }
expect() { # <description> <actual> <expected>
  if [[ "$2" == "$3" ]]; then ok "$1 = $2"; else bad "$1: got '$2', want '$3'"; fi
}
objdump_bin() { xcrun --find llvm-objdump 2>/dev/null; }
WEB_RE='webkit|webview|WebView2Loader|WebKit'

plist_get() { /usr/libexec/PlistBuddy -c "Print :$2" "$1" 2>/dev/null || true; }

check_macos() {
  local app="$1" arch="$2" plist exe fw lib f id deps r
  plist="$app/Contents/Info.plist"
  echo "== macOS $arch: $app"
  [[ -f "$plist" ]] || { bad "no Info.plist"; return; }
  plutil -lint "$plist" >/dev/null && ok "Info.plist is valid" || bad "Info.plist is not valid"
  id="$(plist_get "$plist" CFBundleIdentifier)"
  expect "CFBundleIdentifier" "$id" "$DEV_ID"
  case "$id" in org.dringg.phone|org.dringg.phone.desktop) bad "bundle id is a production id" ;; esac
  expect "CFBundleName" "$(plist_get "$plist" CFBundleName)" "$DEV_NAME"
  expect "CFBundleDisplayName" "$(plist_get "$plist" CFBundleDisplayName)" "$DEV_NAME"
  [[ "$(plist_get "$plist" NSMicrophoneUsageDescription)" == *icrophone* || "$(plist_get "$plist" NSMicrophoneUsageDescription)" == *icro* ]] \
    && ok "NSMicrophoneUsageDescription present" || bad "NSMicrophoneUsageDescription missing"
  [[ -n "$(plist_get "$plist" LSMinimumSystemVersion)" ]] && ok "LSMinimumSystemVersion = $(plist_get "$plist" LSMinimumSystemVersion)" || bad "LSMinimumSystemVersion missing"
  if /usr/libexec/PlistBuddy -c "Print :CFBundleURLTypes" "$plist" >/dev/null 2>&1; then bad "CFBundleURLTypes present: a development build registers no URL scheme"; else ok "no CFBundleURLTypes (no URL scheme in the development build)"; fi
  grep -q '"urlSchemes"' "$APP_DIR/mygo.json" && bad "mygo.json declares urlSchemes (release builds only)" || ok "mygo.json declares no urlSchemes"
  for l in en fr; do
    f="$app/Contents/Resources/$l.lproj/InfoPlist.strings"
    if [[ -f "$f" ]] && plutil -lint "$f" >/dev/null 2>&1 && grep -q NSMicrophoneUsageDescription "$f"; then ok "$l.lproj/InfoPlist.strings (microphone text)"; else bad "$l.lproj/InfoPlist.strings missing, invalid or without NSMicrophoneUsageDescription"; fi
  done
  exe="$app/Contents/MacOS/$(plist_get "$plist" CFBundleExecutable)"
  [[ -x "$exe" ]] && ok "executable $(basename "$exe")" || bad "executable missing: $exe"

  # signature
  local sig; sig="$(codesign -dv --verbose=4 "$app" 2>&1 || true)"
  grep -q '^Signature=adhoc' <<<"$sig" && ok "codesign: Signature=adhoc" || bad "codesign: signature is not ad hoc"
  grep -q "^Identifier=$DEV_ID\$" <<<"$sig" && ok "codesign identifier = $DEV_ID" || bad "codesign identifier is not $DEV_ID"
  grep -qE '^(Authority|TeamIdentifier=[A-Z0-9]{10})' <<<"$sig" && bad "codesign shows an Authority or a Team: not an ad hoc signature" || ok "no Authority / Team identifier"
  codesign --verify --deep --strict "$app" 2>/dev/null && ok "codesign --verify --deep --strict" || bad "codesign --verify --deep --strict failed"

  # linkage of the executable and of every embedded library
  fw="$app/Contents/Frameworks"
  lib="$fw/libdringg.dylib"
  [[ -f "$lib" ]] && ok "embedded core: Contents/Frameworks/libdringg.dylib" || bad "Contents/Frameworks/libdringg.dylib missing"
  [[ -e "$app/Contents/MacOS/libdringg.dylib" ]] && bad "a second copy of the core sits in Contents/MacOS"
  for f in "$exe" "$fw"/*.dylib; do
    [[ -f "$f" ]] || continue
    deps="$(otool -L "$f" | sed 1d | awk '{print $1}')"
    # every dependency: system, or an @rpath/@loader_path name of a library that is in Frameworks
    while IFS= read -r r; do
      case "$r" in
        /usr/lib/*|/System/*) ;;
        @rpath/*|@loader_path/*|@executable_path/*) [[ -f "$fw/$(basename "$r")" ]] || bad "$(basename "$f"): $r is not in Contents/Frameworks" ;;
        *) bad "$(basename "$f"): absolute dependency $r" ;;
      esac
    done <<<"$deps"
    grep -qiE "$WEB_RE" <<<"$deps" && bad "$(basename "$f"): links a web view framework"
    while IFS= read -r r; do
      [[ -z "$r" ]] && continue
      case "$r" in @*) ;; *) bad "$(basename "$f"): absolute LC_RPATH $r" ;; esac
    done < <(otool -l "$f" | awk '/cmd LC_RPATH/{p=1} p&&/ path /{print $2; p=0}')
  done
  ok "otool -L / LC_RPATH of the executable and Frameworks inspected"
  otool -D "$lib" | tail -1 | grep -qx "@rpath/libdringg.dylib" && ok "install name @rpath/libdringg.dylib" || bad "install name of libdringg.dylib is not @rpath/libdringg.dylib"

  # secrets and user paths
  local home user hits
  home="${HOME:-/nonexistent-home}"; user="$(id -un)"
  while IFS= read -r f; do
    [[ "$f" == "$lib" ]] && continue
    hits="$(strings -a "$f" | grep -cF -e "$home" -e "/Users/$user" || true)"
    [[ "$hits" == 0 ]] || bad "$(basename "$f"): $hits string(s) with the home directory"
  done < <(find "$app" -type f ! -name '*.png' ! -name '*.icns' ! -name '*.wav')
  hits="$( (grep -rIlE 'BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY|AKIA[0-9A-Z]{16}' "$app" 2>/dev/null || true) | wc -l | tr -d ' ')"
  [[ "$hits" == 0 ]] && ok "no private key or cloud key material in text files" || bad "$hits file(s) with key material"
  hits="$(strings -a "$lib" | grep -cF -e "$home" -e "/Users/$user" || true)"
  if [[ "$hits" != 0 ]]; then
    if [[ "${DRINGG_CHECK_STRICT_PATHS:-}" == 1 ]]; then bad "libdringg.dylib: $hits compile-time path(s) with the home directory"
    else note "libdringg.dylib carries $hits compile-time build-tree path(s) (source file names, OpenSSL OPENSSLDIR); not a secret; owner decision, docs/packaging.md"; fi
  else ok "libdringg.dylib: no home directory path"; fi
  [[ -d /Applications/"$DEV_NAME.app" ]] && note "an /Applications copy of $DEV_NAME exists (not made by these scripts)" || true
}

check_pe_exe() { # <exe> <arch> <label>
  local exe="$1" a="$2" od libs
  [[ "$(machine_of_pe "$exe")" == "$a" ]] && ok "$3: PE machine $a" || bad "$3: not a $a PE file"
  [[ "$(subsystem_of_pe "$exe")" == gui ]] && ok "$3: GUI subsystem (no console window)" || bad "$3: subsystem is $(subsystem_of_pe "$exe")"
  od="$(objdump_bin || true)"
  if [[ -n "$od" ]]; then
    libs="$("$od" -p "$exe" 2>/dev/null | awk '/DLL Name:/{print $3}' | tr '\n' ' ')"
    ok "$3: imports $libs"
    grep -qiE "$WEB_RE" <<<"$libs" && bad "$3: imports a web view library" || ok "$3: no WebView2/WebKit import"
  else note "$3: llvm-objdump (xcrun) not found: imports not inspected"; fi
}
check_elf_exe() { # <exe> <arch> <label>
  local exe="$1" a="$2" od libs
  [[ "$(machine_of_elf "$exe")" == "$a" ]] && ok "$3: ELF machine $a" || bad "$3: not a $a ELF file"
  od="$(objdump_bin || true)"
  if [[ -n "$od" ]]; then
    libs="$("$od" -p "$exe" 2>/dev/null | awk '/NEEDED/{print $2}' | tr '\n' ' ')"
    ok "$3: NEEDED $libs"
    grep -qiE "$WEB_RE" <<<"$libs" && bad "$3: links a web view library" || ok "$3: no webkit2gtk linkage"
  else note "$3: llvm-objdump (xcrun) not found: NEEDED not inspected"; fi
}

found=0
for arch in arm64 amd64; do
  app="$DIST/macos-$arch/$DEV_NAME.app"
  if [[ -d "$app" ]]; then found=1; check_macos "$app" "$arch"; fi
done
[[ "$found" == 1 ]] || { printf 'error: no macOS bundle under %s: run make package-macos first\n' "$DIST" >&2; exit 1; }

for a in amd64 arm64; do
  if [[ -d "$DIST/windows-$a/DringgPhoneDev" ]]; then
    echo "== Windows $a layout"; d="$DIST/windows-$a/DringgPhoneDev"
    check_pe_exe "$d/DringgPhone.exe" "$a" "windows-$a"
    [[ "$(machine_of_pe "$d/dringg.dll")" == "$a" ]] && ok "dringg.dll beside the executable ($a)" || bad "dringg.dll missing or not $a"
  elif [[ -f "$STAGE/windows-$a/windows-$a/DringgPhone.exe" ]]; then
    echo "== Windows $a executable only (no core DLL was given: no layout)"
    check_pe_exe "$STAGE/windows-$a/windows-$a/DringgPhone.exe" "$a" "windows-$a (stage)"
  fi
  d="$(ls -d "$DIST/linux-$a"/dringgphone-dev-* 2>/dev/null | head -1 || true)"
  if [[ -n "$d" ]]; then
    echo "== Linux $a layout"
    check_elf_exe "$d/dringgphone" "$a" "linux-$a"
    [[ "$(machine_of_elf "$d/lib/libdringg.so")" == "$a" ]] && ok "lib/libdringg.so ($a)" || bad "lib/libdringg.so missing or not $a"
    grep -q "^X-Dringg-AppId=$DEV_ID\$" "$d/share/applications/$DEV_ID.desktop" && ok "desktop entry carries the development id" || bad "desktop entry missing or without $DEV_ID"
    grep -q '^MimeType=' "$d/share/applications/$DEV_ID.desktop" && bad "desktop entry declares a MimeType (no URL scheme in a development build)" || ok "desktop entry declares no MimeType"
  elif [[ -f "$STAGE/linux-$a/linux-$a/dringgphone" ]]; then
    echo "== Linux $a executable only (no core library was given: no tarball)"
    check_elf_exe "$STAGE/linux-$a/linux-$a/dringgphone" "$a" "linux-$a (stage)"
  fi
done

echo "== sources and dependency graph"
if "$APP_DIR/scripts/check-no-web.sh" >/dev/null 2>&1; then ok "scripts/check-no-web.sh"; else bad "scripts/check-no-web.sh failed (run it for details)"; fi

echo
if [[ "$fails" -eq 0 ]]; then echo "package-check: OK ($warns warning(s))"; else echo "package-check: FAILED ($fails failure(s), $warns warning(s))" >&2; exit 1; fi
