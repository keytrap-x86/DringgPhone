#!/usr/bin/env bash
# Static verification of the packages under build/desktop-mygo/dist (or dist/$DRINGG_DIST_SUBDIR). Executes nothing of
# the app and modifies nothing (read-only: codesign -d/--verify, otool, plutil, grep).
#
#   scripts/package-check.sh
#   DRINGG_CHECK_APP=/path/to/X.app scripts/package-check.sh     check that bundle instead of dist/macos-*
#                                                                (DRINGG_CHECK_STAMP=<file> for its build stamp)
#
# macOS bundle: Info.plist keys; bundle id is the development id and neither production id; CFBundleName <= 15 characters;
#   no URL scheme; localized strings; microphone text non-empty and naming the display name; ad hoc signature
#   (Signature=adhoc, no Authority/Team, no hardened runtime, NO entitlements); codesign --verify --deep --strict;
#   for EVERY Mach-O file in the bundle: dependencies and rpaths fully resolved and inside Contents/Frameworks (no '..',
#   no absolute path, no web view framework) and `minos` not above LSMinimumSystemVersion; no home-directory path, key
#   material or secret in any file (the core library's compile-time paths are a WARNING); quarantine attribute warns.
# Windows / Linux layouts and the executables staged by the last package-windows / package-linux run (when present):
#   machine type, GUI subsystem, imported libraries, the core library beside the executable. A missing file is a FAILED
#   line, never an abort; every section runs.
# Build stamps (version, commit, tree) tie staged executables and bundles to the current tree: a mismatch warns.
# DRINGG_CHECK_STRICT_PATHS=1 turns the core-library path warning into a failure.
set -euo pipefail
# shellcheck source=package-lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/package-lib.sh"
# A checker reports every failure: no abort on the first non-zero status (set -e off, -u and pipefail stay).
set +e

fails=0; warns=0
ok()    { printf 'ok    %s\n' "$*"; }
bad()   { printf 'FAIL  %s\n' "$*" >&2; fails=$((fails + 1)); }
note()  { printf 'warn  %s\n' "$*" >&2; warns=$((warns + 1)); }
expect() { if [[ "$2" == "$3" ]]; then ok "$1 = $2"; else bad "$1: got '$2', want '$3'"; fi; }
WEB_RE='webkit|webview|WebView2Loader'
HOME_RE='/Users/[^/]+|/home/[^/]+|C:\\Users\\'
KEY_RE='-----BEGIN [A-Z ]*PRIVATE KEY-----|AKIA[0-9A-Z]{16}'

plist_get() { /usr/libexec/PlistBuddy -c "Print :$2" "$1" 2>/dev/null; }
ver_gt() { [[ "$1" != "$2" && "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -1)" == "$1" ]]; }
minos_of() { otool -l "$1" 2>/dev/null | awk '/LC_BUILD_VERSION/{b=1} /LC_VERSION_MIN_MACOSX/{m=1} b&&/ minos /{print $2; exit} m&&/ version /{print $2; exit}'; }

# stamp_check <label> <stamp file>: warn when the stamp is missing or differs from the current tree.
stamp_check() {
  local label="$1" f="$2" v c t cur
  cur="$(commit_id)"
  if [[ ! -f "$f" ]]; then note "$label: no build stamp ($f): cannot tell which build made it"; return; fi
  v="$(sed -n 's/^version=//p' "$f")"; c="$(sed -n 's/^commit=//p' "$f")"; t="$(sed -n 's/^tree=//p' "$f")"
  if [[ "$v" != "$VERSION" || "$c" != "$cur" ]]; then note "$label: STALE, built from version $v commit ${c:0:10}, the tree is $VERSION ${cur:0:10}"
  elif [[ "$t" != "$(tree_id)" ]]; then note "$label: built from the same commit but a different state of apps/desktop-mygo (uncommitted changes since the build)"
  else ok "$label: build stamp matches the tree ($v, ${c:0:10})"; fi
}

# macho_list <app>: every Mach-O file inside Contents.
macho_list() { find "$1/Contents" -type f | while IFS= read -r g; do file -b "$g" 2>/dev/null | grep -q 'Mach-O' && echo "$g"; done; }

# ref_target <app> <file> <ref>: the path a dependency/rpath reference of <file> resolves to ('' when it does not).
ref_target() {
  local app="$1" f="$2" ref="$3" r base cand
  case "$ref" in
    @loader_path/*) echo "$(dirname "$f")/${ref#@loader_path/}" ;;
    @executable_path/*) echo "$app/Contents/MacOS/${ref#@executable_path/}" ;;
    @rpath/*)
      while IFS= read -r r; do
        [[ -n "$r" ]] || continue
        base="$(ref_target "$app" "$f" "$r")"; [[ -n "$base" ]] || continue
        cand="$base/${ref#@rpath/}"; if [[ -e "$cand" ]]; then echo "$cand"; return; fi
      done < <(otool -l "$f" 2>/dev/null | awk '/cmd LC_RPATH/{p=1} p&&/ path /{print $2; p=0}') ;;
    /*) echo "$ref" ;;
  esac
}
# inside_frameworks <app real path> <path>: succeeds when <path> exists and resolves inside Contents/Frameworks.
inside_frameworks() {
  local real; real="$(cd -P "$(dirname "$2")" 2>/dev/null && pwd -P)/$(basename "$2")" || return 1
  [[ -e "$real" ]] && case "$real" in "$1/Contents/Frameworks"/?*) return 0 ;; esac
  return 1
}

check_macos() {
  local ents app="$1" arch="$2" stamp="$3" plist exe fw lib f id disp mic lsmin sig fl deps r t real own appreal n hits min
  echo "== macOS $arch: $app"
  if [[ ! -d "$app" ]]; then bad "no bundle at $app"; return; fi
  plist="$app/Contents/Info.plist"; appreal="$(cd -P "$app" && pwd -P)"
  [[ -f "$plist" ]] || { bad "no Info.plist"; return; }
  plutil -lint "$plist" >/dev/null && ok "Info.plist is valid" || bad "Info.plist is not valid"
  id="$(plist_get "$plist" CFBundleIdentifier)"
  expect "CFBundleIdentifier" "$id" "$DEV_ID"
  case "$id" in org.dringg.phone|org.dringg.phone.desktop) bad "bundle id is a production id" ;; esac
  disp="$(plist_get "$plist" CFBundleDisplayName)"
  expect "CFBundleDisplayName" "$disp" "$DEV_NAME"
  expect "CFBundleName" "$(plist_get "$plist" CFBundleName)" "$BUNDLE_SHORT_NAME"
  (( ${#BUNDLE_SHORT_NAME} <= 15 )) && ok "CFBundleName has at most 15 characters" || bad "CFBundleName is longer than 15 characters"
  mic="$(plist_get "$plist" NSMicrophoneUsageDescription)"
  if [[ -n "$mic" && -n "$disp" && "$mic" == *"$disp"* ]]; then ok "NSMicrophoneUsageDescription is set and names \"$disp\""; else bad "NSMicrophoneUsageDescription is empty or does not contain the display name \"$disp\""; fi
  lsmin="$(plist_get "$plist" LSMinimumSystemVersion)"
  [[ -n "$lsmin" ]] && ok "LSMinimumSystemVersion = $lsmin" || bad "LSMinimumSystemVersion missing"
  if /usr/libexec/PlistBuddy -c "Print :CFBundleURLTypes" "$plist" >/dev/null 2>&1; then bad "CFBundleURLTypes present: a development build registers no URL scheme"; else ok "no CFBundleURLTypes (no URL scheme in the development build)"; fi
  grep -q '"urlSchemes"' "$APP_DIR/mygo.json" && bad "mygo.json declares urlSchemes (release builds only)" || ok "mygo.json declares no urlSchemes"
  for n in en fr; do
    f="$app/Contents/Resources/$n.lproj/InfoPlist.strings"
    if [[ -f "$f" ]] && plutil -lint "$f" >/dev/null 2>&1 && grep -a '^"NSMicrophoneUsageDescription"' "$f" | grep -qF -- "$disp"; then ok "$n.lproj/InfoPlist.strings: microphone text names \"$disp\""; else bad "$n.lproj/InfoPlist.strings missing, invalid, or its microphone text lacks \"$disp\""; fi
  done
  exe="$app/Contents/MacOS/$(plist_get "$plist" CFBundleExecutable)"
  [[ -x "$exe" ]] && ok "executable $(basename "$exe")" || bad "executable missing: $exe"
  fw="$app/Contents/Frameworks"; lib="$fw/libdringg.dylib"

  # signature: ad hoc, no hardened runtime, no entitlements (the app and every nested Mach-O)
  sig="$(codesign -dv --verbose=4 "$app" 2>&1)"
  grep -q '^Signature=adhoc' <<<"$sig" && ok "codesign: Signature=adhoc" || bad "codesign: signature is not ad hoc"
  grep -q "^Identifier=$DEV_ID\$" <<<"$sig" && ok "codesign identifier = $DEV_ID" || bad "codesign identifier is not $DEV_ID"
  grep -qE '^(Authority|TeamIdentifier=[A-Z0-9]{10})' <<<"$sig" && bad "codesign shows an Authority or a Team: not an ad hoc signature" || ok "no Authority / Team identifier"
  codesign --verify --deep --strict "$app" 2>/dev/null && ok "codesign --verify --deep --strict" || bad "codesign --verify --deep --strict failed"
  while IFS= read -r f; do
    fl="$(codesign -dv --verbose=4 "$f" 2>&1 | sed -n 's/.*flags=0x[0-9a-f]*(\(.*\)).*/\1/p' | head -1)"
    [[ "$fl" == *runtime* ]] && bad "${f#"$app"/}: hardened runtime flag set ($fl); the development package is ad hoc without it"
    ents="$(codesign -d --entitlements - --xml "$f" 2>/dev/null | tr -d '[:space:]')"
    if [[ -n "$ents" ]]; then
      bad "${f#"$app"/}: carries entitlements (none intended)$([[ "$ents" == *disable-library-validation* ]] && echo ", incl. com.apple.security.cs.disable-library-validation")"
    fi
  done < <({ echo "$app"; macho_list "$app"; })
  ok "hardened-runtime flag and entitlements inspected (app and every Mach-O)"
  if xattr -p com.apple.quarantine "$app" >/dev/null 2>&1; then note "the bundle carries com.apple.quarantine (Gatekeeper will assess it)"; fi

  # every Mach-O in the bundle: dependencies, rpaths, minos
  [[ -f "$lib" ]] && ok "embedded core: Contents/Frameworks/libdringg.dylib" || bad "Contents/Frameworks/libdringg.dylib missing"
  [[ -e "$app/Contents/MacOS/libdringg.dylib" ]] && bad "a second copy of the core sits in Contents/MacOS"
  n=0
  while IFS= read -r f; do
    n=$((n + 1)); own="$(basename "$f")"
    if [[ -n "$lsmin" ]]; then
      min="$(minos_of "$f")"
      if [[ -z "$min" ]]; then note "$own: no minos (build version) load command"
      elif ver_gt "$min" "$lsmin"; then bad "$own: minos $min is above LSMinimumSystemVersion $lsmin (it would fail to load on macOS $lsmin)"; fi
    fi
    id="$(otool -D "$f" 2>/dev/null | sed -n 2p)"
    deps="$(otool -L "$f" 2>/dev/null | sed 1d | awk '{print $1}')"
    while IFS= read -r r; do
      [[ -n "$r" ]] || continue
      [[ -n "$id" && "$r" == "$id" ]] && continue
      case "$r" in
        /usr/lib/*|/System/*) ;;
        @rpath/*|@loader_path/*|@executable_path/*)
          [[ "$r" == *..* ]] && { bad "$own: dependency $r contains '..'"; continue; }
          t="$(ref_target "$appreal" "$f" "$r")"
          if [[ -z "$t" ]]; then bad "$own: dependency $r does not resolve (no matching rpath)"
          elif ! inside_frameworks "$appreal" "$t"; then bad "$own: dependency $r resolves to $t, not an existing file inside Contents/Frameworks"; fi ;;
        *) bad "$own: absolute dependency $r" ;;
      esac
      grep -qiE "$WEB_RE" <<<"$r" && bad "$own: links a web view framework ($r)"
    done <<<"$deps"
    while IFS= read -r r; do
      [[ -n "$r" ]] || continue
      case "$r" in
        *..*) bad "$own: LC_RPATH $r contains '..'" ;;
        @loader_path|@loader_path/*|@executable_path/*)
          t="$(ref_target "$appreal" "$f" "$r/x")"; t="$(dirname "$t")"
          [[ -d "$t" ]] && case "$(cd -P "$t" && pwd -P)" in "$appreal/Contents/Frameworks"|"$appreal/Contents/Frameworks"/*) ;; *) bad "$own: LC_RPATH $r resolves outside Contents/Frameworks ($t)" ;; esac ;;
        *) bad "$own: LC_RPATH $r is not relative to the loader or executable" ;;
      esac
    done < <(otool -l "$f" 2>/dev/null | awk '/cmd LC_RPATH/{p=1} p&&/ path /{print $2; p=0}')
  done < <(macho_list "$app")
  ok "dependencies, rpaths and minos of $n Mach-O file(s) inspected"
  [[ -f "$lib" ]] && { otool -D "$lib" | sed -n 2p | grep -qx "@rpath/libdringg.dylib" && ok "install name @rpath/libdringg.dylib" || bad "install name of libdringg.dylib is not @rpath/libdringg.dylib"; }

  # home-directory paths and key material, in text and binaries alike (grep -a)
  hits=0
  while IFS= read -r f; do
    [[ "$f" == "$lib" ]] && continue
    n="$(grep -aEc -e "$HOME_RE" "$f" 2>/dev/null)"
    if [[ "${HOME:-/}" != "/" && ${#HOME} -gt 1 ]]; then n=$((n + $(grep -aFc -e "$HOME" "$f" 2>/dev/null))); fi
    if (( n > 0 )); then bad "${f#"$app"/}: $n match(es) of a home-directory path"; hits=1; fi
  done < <(find "$app" -type f)
  (( hits == 0 )) && ok "no home-directory path (/Users/x, /home/x, C:\\Users\\) outside the core library"
  n="$( (grep -rlaE -e "$KEY_RE" "$app" 2>/dev/null || true) | wc -l | tr -d ' ')"
  [[ "$n" == 0 ]] && ok "no private key or cloud key material in any file (binaries included)" || bad "$n file(s) with PEM private key / cloud key material"
  if [[ -f "$lib" ]]; then
    n="$(grep -aEc -e "$HOME_RE" "$lib" 2>/dev/null)"
    if (( n > 0 )); then
      if [[ "${DRINGG_CHECK_STRICT_PATHS:-}" == 1 ]]; then bad "libdringg.dylib: $n compile-time path line(s) with a home directory"
      else note "libdringg.dylib carries $n compile-time build-tree path line(s) (source file names, OpenSSL OPENSSLDIR); not a secret; owner decision, docs/packaging.md"; fi
    else ok "libdringg.dylib: no home directory path"; fi
  fi
  stamp_check "macOS $arch" "$stamp"
}

check_pe_exe() { # <exe> <arch> <label>
  local exe="$1" a="$2" od libs
  [[ -f "$exe" ]] || { bad "$3: $exe is missing"; return; }
  [[ "$(machine_of_pe "$exe")" == "$a" ]] && ok "$3: PE machine $a" || bad "$3: not a $a PE file"
  [[ "$(subsystem_of_pe "$exe")" == gui ]] && ok "$3: GUI subsystem (no console window)" || bad "$3: subsystem is $(subsystem_of_pe "$exe")"
  od="$(objdump_bin)"
  if [[ -n "$od" ]]; then
    libs="$("$od" -p "$exe" 2>/dev/null | awk '/DLL Name:/{print $3}' | tr '\n' ' ')"
    ok "$3: imports $libs"
    grep -qiE "$WEB_RE" <<<"$libs" && bad "$3: imports a web view library" || ok "$3: no WebView2/WebKit import"
  else note "$3: llvm-objdump (xcrun) not found: imports not inspected"; fi
}
check_elf_exe() { # <exe> <arch> <label>
  local exe="$1" a="$2" od libs
  [[ -f "$exe" ]] || { bad "$3: $exe is missing"; return; }
  [[ "$(machine_of_elf "$exe")" == "$a" ]] && ok "$3: ELF machine $a" || bad "$3: not a $a ELF file"
  od="$(objdump_bin)"
  if [[ -n "$od" ]]; then
    libs="$("$od" -p "$exe" 2>/dev/null | awk '/NEEDED/{print $2}' | tr '\n' ' ')"
    ok "$3: NEEDED $libs"
    grep -qiE "$WEB_RE" <<<"$libs" && bad "$3: links a web view library" || ok "$3: no webkit2gtk linkage"
  else note "$3: llvm-objdump (xcrun) not found: NEEDED not inspected"; fi
}

found=0
if [[ -n "${DRINGG_CHECK_APP:-}" ]]; then
  found=1; check_macos "$DRINGG_CHECK_APP" custom "${DRINGG_CHECK_STAMP:-/nonexistent-stamp}"
else
  for arch in arm64 amd64; do
    app="$DIST/macos-$arch/$DEV_NAME.app"
    if [[ -d "$app" ]]; then found=1; check_macos "$app" "$arch" "$DIST/macos-$arch/.stamp"; fi
  done
fi
[[ "$found" == 1 ]] || bad "no macOS bundle under $DIST: run make package-macos first"

for a in amd64 arm64; do
  d="$DIST/windows-$a/DringgPhoneDev"
  if [[ -d "$d" ]]; then
    echo "== Windows $a layout"
    check_pe_exe "$d/DringgPhone.exe" "$a" "windows-$a"
    if [[ -f "$d/dringg.dll" ]]; then
      [[ "$(machine_of_pe "$d/dringg.dll")" == "$a" ]] && pe_is_dll "$d/dringg.dll" && ok "dringg.dll beside the executable ($a, a DLL)" || bad "dringg.dll is not a $a DLL"
    else bad "dringg.dll missing beside the executable"; fi
    [[ -f "$DIST/windows-$a/.stamp" ]] && stamp_check "windows-$a layout" "$DIST/windows-$a/.stamp" || note "windows-$a layout: no build stamp"
  elif [[ -d "$STAGE/windows-$a" ]]; then
    echo "== Windows $a executable only (no core DLL was given: no layout)"
    check_pe_exe "$STAGE/windows-$a/windows-$a/DringgPhone.exe" "$a" "windows-$a (stage)"
    stamp_check "windows-$a stage" "$STAGE/windows-$a/.stamp"
  fi
  d="$(ls -d "$DIST/linux-$a"/dringgphone-dev-* 2>/dev/null | head -1)"
  if [[ -n "$d" ]]; then
    echo "== Linux $a layout"
    check_elf_exe "$d/dringgphone" "$a" "linux-$a"
    if [[ -f "$d/lib/libdringg.so" ]]; then
      [[ "$(machine_of_elf "$d/lib/libdringg.so")" == "$a" && "$(elf_type "$d/lib/libdringg.so")" == 3 ]] && ok "lib/libdringg.so ($a, ET_DYN)" || bad "lib/libdringg.so is not a $a shared object"
    else bad "lib/libdringg.so missing"; fi
    f="$d/share/applications/$DEV_ID.desktop"
    if [[ -f "$f" ]]; then
      grep -q "^X-Dringg-AppId=$DEV_ID\$" "$f" && ok "desktop entry carries the development id" || bad "desktop entry without X-Dringg-AppId=$DEV_ID"
      grep -q '^MimeType=' "$f" && bad "desktop entry declares a MimeType (no URL scheme in a development build)" || ok "desktop entry declares no MimeType"
      grep -q '^StartupWMClass=dringgphone$' "$f" && ok "StartupWMClass=dringgphone (the executable's base name)" || bad "StartupWMClass is not the executable's base name"
    else bad "desktop entry $f missing"; fi
    for sz in 256 512; do [[ -f "$d/share/icons/hicolor/${sz}x${sz}/apps/$DEV_ID.png" ]] && ok "icon ${sz}x${sz}" || bad "icon ${sz}x${sz} missing"; done
    stamp_check "linux-$a layout" "$DIST/linux-$a/.stamp"
  elif [[ -d "$STAGE/linux-$a" ]]; then
    echo "== Linux $a executable only (no core library was given: no tarball)"
    check_elf_exe "$STAGE/linux-$a/linux-$a/dringgphone" "$a" "linux-$a (stage)"
    stamp_check "linux-$a stage" "$STAGE/linux-$a/.stamp"
  fi
done

echo "== sources and dependency graph"
if "$APP_DIR/scripts/check-no-web.sh" >/dev/null 2>&1; then ok "scripts/check-no-web.sh"; else bad "scripts/check-no-web.sh failed (run it for details)"; fi

echo
if [[ "$fails" -eq 0 ]]; then echo "package-check: OK ($warns warning(s))"; else echo "package-check: FAILED ($fails failure(s), $warns warning(s))" >&2; exit 1; fi
