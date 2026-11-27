#!/usr/bin/env bash
# Shared helpers of the package-*.sh scripts (source it, do not run it). Development packages only:
# ad hoc signature on macOS, nothing signed elsewhere, no notarization, no upload, no installer.
# Output: <repo>/build/desktop-mygo/dist (git-ignored); DRINGG_DIST_SUBDIR=<name> redirects everything (stage, layouts,
# archives) to dist/<name> instead, e.g. for a verification build next to an existing package. See docs/packaging.md.
set -euo pipefail

APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT="$(cd "$APP_DIR/../.." && pwd)"
DIST_BASE="$ROOT/build/desktop-mygo/dist"
DEV_ID="org.dringg.phone.mygo.dev"
DEV_NAME="Dringg Phone Dev"
BUNDLE_SHORT_NAME="Dringg Dev"   # CFBundleName: at most 15 characters (the menu bar truncates longer ones)
SLUG=dringgphone

say()  { printf '==> %s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
die()  { printf 'error: %s\n' "$*" >&2; exit "${2:-1}"; }

# Version: from mygo.json, restricted to characters that are safe in a path.
VERSION="$(sed -n 's/^[[:space:]]*"version":[[:space:]]*"\([^"]*\)".*/\1/p' "$APP_DIR/mygo.json" | head -1)"
[[ -n "$VERSION" ]] || die "cannot read the version from $APP_DIR/mygo.json"
[[ "$VERSION" =~ ^[0-9A-Za-z.+-]+$ && "$VERSION" != *..* ]] || die "version '$VERSION' of mygo.json has characters that are not allowed in a path"

# Output folder: dist, or dist/<DRINGG_DIST_SUBDIR> (a plain name: no slash, not . or ..).
sub="${DRINGG_DIST_SUBDIR:-}"
if [[ -n "$sub" ]]; then
  [[ "$sub" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ && "$sub" != *..* ]] || die "DRINGG_DIST_SUBDIR='$sub' must be a plain folder name (letters, digits, . _ -)"
  DIST="$DIST_BASE/$sub"
else
  DIST="$DIST_BASE"
fi
STAGE="$DIST/.stage"
[[ ! -L "$ROOT/build" && ! -L "$ROOT/build/desktop-mygo" && ! -L "$DIST_BASE" && ! -L "$DIST" ]] || die "build/desktop-mygo/dist (or a parent) is a symbolic link: refusing to work there"
mkdir -p "$DIST"
DIST_REAL="$(cd -P "$DIST" && pwd -P)"
case "$DIST_REAL" in "$(cd -P "$DIST_BASE" && pwd -P)"|"$(cd -P "$DIST_BASE" && pwd -P)"/?*) ;; *) die "$DIST resolves outside $DIST_BASE" ;; esac

# The only deletion helper. Refuses: a path with a '..' segment, a symbolic link, and anything whose resolved parent is
# not strictly inside the (resolved) output folder.
safe_rm() {
  local p parent real
  for p in "$@"; do
    case "/$p/" in */../*) die "refusing to delete $p: contains '..'" ;; esac
    [[ -e "$p" || -L "$p" ]] || continue
    [[ ! -L "$p" ]] || die "refusing to delete $p: it is a symbolic link"
    parent="$(cd -P "$(dirname "$p")" && pwd -P)" || die "cannot resolve $p"
    real="$parent/$(basename "$p")"
    case "$real" in "$DIST_REAL"/?*) rm -rf -- "$real" ;; *) die "refusing to delete $p: it resolves to $real, outside $DIST_REAL" ;; esac
  done
}

# Build stamp: ties staged executables and packages to the build that made them (version, commit, state of the app folder).
commit_id() { git -C "$ROOT" rev-parse HEAD 2>/dev/null || echo unknown; }
tree_id()   { (git -C "$ROOT" status --porcelain -- apps/desktop-mygo 2>/dev/null; git -C "$ROOT" diff HEAD -- apps/desktop-mygo 2>/dev/null) | shasum | cut -c1-12; }
write_stamp() { # <file>
  printf 'version=%s\ncommit=%s\ntree=%s\n' "$VERSION" "$(commit_id)" "$(tree_id)" > "$1"
}

# mygo_stage <goos/goarch> <stage-subdir> [extra mygo flags]: runs `mygo build` (cgo off, offline) into
# $STAGE/<stage-subdir>, then writes the build stamp $STAGE/<stage-subdir>/.stamp.
mygo_stage() {
  local platform="$1" sub="$2"; shift 2
  mkdir -p "$STAGE"
  safe_rm "$STAGE/$sub"
  say "mygo build $platform (version $VERSION)"
  "$APP_DIR/scripts/env.sh" env CGO_ENABLED=0 go tool mygo build -platform "$platform" \
    -skip-dmg -skip-notarize -skip-installer "$@" -o "$STAGE/$sub"
  write_stamp "$STAGE/$sub/.stamp"
}

# machine_of_pe <file>: amd64 | arm64 | other for a PE file, "notpe" otherwise.
machine_of_pe() {
  local f="$1" off m
  [[ -f "$f" && "$(head -c 2 "$f" 2>/dev/null)" == "MZ" ]] || { echo notpe; return 0; }
  off=$(od -An -tu4 -j60 -N4 "$f" 2>/dev/null | tr -d ' ')
  [[ -n "$off" && "$(dd if="$f" bs=1 skip="$off" count=4 2>/dev/null | od -An -tx1 | tr -d ' \n')" == 50450000 ]] || { echo notpe; return 0; }
  m=$(od -An -tx2 -j$((off + 4)) -N2 "$f" | tr -d ' \n')
  case "$m" in 8664) echo amd64 ;; aa64) echo arm64 ;; *) echo other ;; esac
}

# subsystem_of_pe <file>: gui | console | other(n).
subsystem_of_pe() {
  local f="$1" off s
  off=$(od -An -tu4 -j60 -N4 "$f" 2>/dev/null | tr -d ' ')
  s=$(od -An -tu2 -j$((off + 24 + 68)) -N2 "$f" 2>/dev/null | tr -d ' ')
  case "$s" in 2) echo gui ;; 3) echo console ;; *) echo "other($s)" ;; esac
}

# pe_is_dll <file>: succeeds when the IMAGE_FILE_DLL characteristic (0x2000) is set.
pe_is_dll() {
  local f="$1" off c
  off=$(od -An -tu4 -j60 -N4 "$f" | tr -d ' '); c=$(od -An -tu2 -j$((off + 22)) -N2 "$f" | tr -d ' ')
  (( (c & 8192) != 0 ))
}

# machine_of_elf <file>: amd64 | arm64 | other for a little-endian ELF64, "notelf" otherwise.
machine_of_elf() {
  local f="$1" m
  [[ -f "$f" && "$(dd if="$f" bs=1 count=4 2>/dev/null | od -An -tx1 | tr -d ' \n')" == 7f454c46 ]] || { echo notelf; return 0; }
  m=$(od -An -tx2 -j18 -N2 "$f" | tr -d ' \n')
  case "$m" in 003e) echo amd64 ;; 00b7) echo arm64 ;; *) echo other ;; esac
}

# elf_type <file>: the e_type number (3 = ET_DYN shared object, 2 = ET_EXEC).
elf_type() { od -An -tu2 -j16 -N2 "$1" | tr -d ' '; }

objdump_bin() { xcrun --find llvm-objdump 2>/dev/null || command -v llvm-objdump 2>/dev/null || true; }

# expected_exports: the dg_* names internal/dgcore binds (its one registration table), one per line.
expected_exports() {
  local n
  n="$(grep -o '{"dg_[a-z0-9_]*"' "$APP_DIR/internal/dgcore/lib.go" | tr -d '{"' | sort -u)"
  [[ "$(wc -l <<<"$n" | tr -d ' ')" -ge 20 ]] || die "cannot read the bound function names from internal/dgcore/lib.go"
  printf '%s\n' "$n"
}

# require_exports <label> <file with the exported names, one per line>: every expected name must be there.
require_exports() {
  local label="$1" names="$2" missing want n=0
  want="$(expected_exports)"
  missing="$(comm -23 <(printf '%s\n' "$want") <(sort -u "$names"))"
  [[ -z "$missing" ]] || die "$label does not export: $(tr '\n' ' ' <<<"$missing")(expected the $(wc -l <<<"$want" | tr -d ' ') dg_* functions internal/dgcore binds, incl. dg_abi_version)" 3
  n="$(grep -c '^dg_' "$names" || true)"
  say "$label exports $n dg_* names; all $(wc -l <<<"$want" | tr -d ' ') bound functions present"
}

# core_input_missing <what> <var> <how> <section>: the clear "core library missing" failure (exit status 3).
core_input_missing() {
  printf 'error: core library missing: %s\n' "$1" >&2
  printf '  set %s=<path to the library>. %s\n  Build steps: docs/packaging.md (section "%s").\n' "$2" "$3" "$4" >&2
  exit 3
}

# system_dll <lowercase name>: succeeds for Windows system DLLs (shipped with the OS). The Visual C++ runtime
# (vcruntime140*, msvcp140*, concrt140, vcomp140) is NOT one: it must be shipped beside the core DLL.
system_dll() {
  case "$1" in
    api-ms-win-*|ext-ms-win-*|kernel32.dll|kernelbase.dll|ntdll.dll|user32.dll|gdi32.dll|advapi32.dll|shell32.dll|shlwapi.dll|ole32.dll|oleaut32.dll|\
    ws2_32.dll|wsock32.dll|mswsock.dll|iphlpapi.dll|dnsapi.dll|winmm.dll|bcrypt.dll|bcryptprimitives.dll|crypt32.dll|secur32.dll|ncrypt.dll|\
    rpcrt4.dll|setupapi.dll|cfgmgr32.dll|version.dll|userenv.dll|netapi32.dll|wintrust.dll|imm32.dll|comctl32.dll|comdlg32.dll|\
    avrt.dll|mmdevapi.dll|mfplat.dll|ucrtbase.dll|msvcrt.dll|win32u.dll|powrprof.dll|normaliz.dll|uxtheme.dll|dwmapi.dll|d3d11.dll|dxgi.dll) return 0 ;;
  esac
  return 1
}

# validate_pe_core <dll> <arch> <deps dir or ""> <var>: PE DLL (not EXE), machine type, dg_* exports, dependents.
validate_pe_core() {
  local dll="$1" a="$2" deps="$3" var="$4" od out names dep l miss=""
  [[ "$(machine_of_pe "$dll")" == "$a" ]] || die "$dll is not a $a PE file (machine type: $(machine_of_pe "$dll"))"
  pe_is_dll "$dll" || die "$dll is a PE executable, not a DLL (IMAGE_FILE_DLL is not set)"
  od="$(objdump_bin)"
  [[ -n "$od" ]] || die "llvm-objdump is needed to validate the core DLL (xcrun --find llvm-objdump)"
  out="$("$od" -p "$dll" 2>/dev/null || true)"
  names="$(mktemp)"; grep -oE '\bdg_[a-z0-9_]+\b' <<<"$(sed -n '/Export Table/,$p' <<<"$out")" | sort -u > "$names" || true
  [[ -s "$names" ]] || { rm -f "$names"; die "$dll has no readable export table (expected the dg_* functions, see /DEF in core/CMakeLists.txt)" 3; }
  require_exports "$dll" "$names"; rm -f "$names"
  while IFS= read -r dep; do
    [[ -n "$dep" ]] || continue
    l="$(tr 'A-Z' 'a-z' <<<"$dep")"
    system_dll "$l" && continue
    if [[ -z "$deps" ]] || ! find "$deps" -maxdepth 1 -iname "$dep" -print -quit 2>/dev/null | grep -q .; then miss="$miss $dep"; fi
  done < <(awk '/DLL Name:/{print $3}' <<<"$out")
  say "dependents of $(basename "$dll"): $(awk '/DLL Name:/{printf "%s ", $3}' <<<"$out")"
  [[ -z "$miss" ]] || die "$(basename "$dll") depends on DLL(s) that are neither Windows system DLLs nor in the deps folder:$miss (set the DRINGG_CORE_DEPS_DIR for $a; vcruntime140*.dll and msvcp140*.dll must be shipped too)" 3
}

# validate_elf_core <so> <arch> <deps dir or "">: ET_DYN, machine type, dg_* dynamic exports, NEEDED and RUNPATH.
validate_elf_core() {
  local so="$1" a="$2" deps="$3" od out names rp n
  [[ "$(machine_of_elf "$so")" == "$a" ]] || die "$so is not a $a ELF file (machine type: $(machine_of_elf "$so"))"
  [[ "$(elf_type "$so")" == 3 ]] || die "$so is not a shared object (ELF e_type $(elf_type "$so"), expected ET_DYN = 3)"
  od="$(objdump_bin)"
  [[ -n "$od" ]] || die "llvm-objdump is needed to validate the core library (xcrun --find llvm-objdump)"
  names="$(mktemp)"; "$od" -T "$so" 2>/dev/null | awk '{print $NF}' | grep '^dg_' | sort -u > "$names" || true
  [[ -s "$names" ]] || { rm -f "$names"; die "$so exports no dg_* dynamic symbol" 3; }
  require_exports "$so" "$names"; rm -f "$names"
  out="$("$od" -p "$so" 2>/dev/null || true)"
  say "NEEDED of $(basename "$so"): $(awk '/NEEDED/{printf "%s ", $2}' <<<"$out")"
  rp="$(awk '/RUNPATH|RPATH/{print $2}' <<<"$out" | tr -d ' ')"
  say "RUNPATH/RPATH of $(basename "$so"): ${rp:-none}"
  for n in $(tr ':' ' ' <<<"$rp"); do
    case "$n" in /*) die "$so has an absolute RUNPATH/RPATH entry '$n' (a build tree?): relink with RUNPATH \$ORIGIN" 3 ;; esac
  done
  if [[ -n "$rp" && "$rp" != *ORIGIN* ]]; then die "$so has RUNPATH '$rp' without \$ORIGIN" 3; fi
}

# zip_dir <dir-parent> <dir-name> <zip>: zip of one folder, symbolic links stored as links, no extra attributes.
zip_dir() { (cd "$1" && rm -f "$3" && zip -qryX "$3" "$2"); }
