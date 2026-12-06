#!/usr/bin/env bash
# Builds the production desktop release for every shipped target from this Mac, by chaining the existing workflows:
#
#   darwin/arm64, darwin/amd64   core, package-macos-release, finalize-macos-release, update-files-macos-release
#                                (apps/desktop-mygo/docs/packaging.md; Developer ID signing and notarization)
#   windows/amd64                `pnpm release:desktop:mygo` inside the local Windows VM, through ~/bin/winbuild
#                                (AGENTS.md, "Windows builds from the Mac"); runs while the macOS targets build
#
#   pnpm release:desktop [darwin/arm64] [darwin/amd64] [windows/amd64]      (default: all three)
#
# Everything lands in build/desktop-mygo/dist/production-<version>-<date>/ (Windows files in windows-amd64/).
# It launches, installs, uploads and publishes nothing. A build is not runtime verification.
#
# All three targets are built from HEAD: the VM only receives commits, so tracked changes are refused unless
# DRINGG_RELEASE_ALLOW_DIRTY=1 (the macOS targets then include them and the Windows one does not).
#
# Environment (defaults in brackets):
#   DRINGG_MACOS_SIGN_IDENTITY  [Developer ID Application: Eugene BALL (5547MCNU8G)]
#   DRINGG_NOTARY_PROFILE       [dringg-notary]
#   DRINGG_UPDATE_KEY_FILE      [~/Library/Application Support/mygo/update-keys/mygo-update.key]  (macOS update files)
#   DRINGG_UPDATE_CHANGELOG     optional Markdown changelog for the macOS manifests
#   DRINGG_RELEASE_SUBDIR       [production-<version>-<YYYYMMDD>, with a time suffix when that folder exists]
#   DRINGG_WINBUILD             [~/bin/winbuild]; WINBUILD_VM / WINBUILD_HOST are passed through to it
#   DRINGG_WINDOWS_KEEP_VM=1    leave the VM running afterwards
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP="$ROOT/apps/desktop-mygo"
[[ "$(uname -s)-$(uname -m)" == Darwin-arm64 ]] || { echo 'release-desktop.sh needs an Apple Silicon Mac' >&2; exit 2; }

targets=("$@")
[[ ${#targets[@]} -gt 0 ]] || targets=(darwin/arm64 darwin/amd64 windows/amd64)
for t in "${targets[@]}"; do
  case "$t" in darwin/arm64|darwin/amd64|windows/amd64) ;;
    *) echo "usage: pnpm release:desktop [darwin/arm64] [darwin/amd64] [windows/amd64]" >&2; exit 2 ;;
  esac
done
wants() { local t; for t in "${targets[@]}"; do [[ "$t" == "$1" ]] && return 0; done; return 1; }
step() { printf '\n==> %s\n' "$*"; }

version="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$APP/mygo.release.json")"
[[ "$version" =~ ^[0-9A-Za-z.+-]+$ && "$version" != *..* ]] || { echo 'Invalid release version' >&2; exit 1; }
commit="$(git -C "$ROOT" rev-parse --short HEAD)"; commit_full="$(git -C "$ROOT" rev-parse HEAD)"

if [[ -n "$(git -C "$ROOT" status --porcelain --untracked-files=no)" && -z "${DRINGG_RELEASE_ALLOW_DIRTY:-}" ]]; then
  echo 'Tracked files have uncommitted changes. Commit them first (the Windows VM only builds commits),' >&2
  echo 'or set DRINGG_RELEASE_ALLOW_DIRTY=1 to release HEAD on Windows and the working tree on macOS.' >&2
  exit 1
fi

sub="${DRINGG_RELEASE_SUBDIR:-production-$version-$(date +%Y%m%d)}"
[[ -z "${DRINGG_RELEASE_SUBDIR:-}" && -e "$ROOT/build/desktop-mygo/dist/$sub" ]] && sub="$sub-$(date +%H%M%S)"
[[ "$sub" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ && "$sub" != *..* ]] || { echo 'Invalid release output name' >&2; exit 2; }
out="$ROOT/build/desktop-mygo/dist/$sub"
[[ ! -e "$out" ]] || { echo "Preserving existing release output $out; choose a fresh DRINGG_RELEASE_SUBDIR" >&2; exit 1; }
mkdir -p "$out"
export DRINGG_RELEASE_SUBDIR="$sub"
step "Dringg Phone $version ($commit) -> $out"
echo "    targets: ${targets[*]}"

# ---- Windows, in the background --------------------------------------------------------------------------------
win_pid=''
bundle=''
win_log="$out/windows-build.log"
cleanup_release() {
  if [[ -n "$bundle" ]]; then rm -f "$bundle"; fi
  if [[ -n "$win_pid" ]] && kill -0 "$win_pid" 2>/dev/null; then
    kill "$win_pid" 2>/dev/null || true
  fi
}
trap cleanup_release EXIT INT TERM
if wants windows/amd64; then
  winbuild="${DRINGG_WINBUILD:-$HOME/bin/winbuild}"
  [[ -x "$winbuild" ]] || { echo "Missing $winbuild (see AGENTS.md, 'Windows builds from the Mac')" >&2; exit 1; }
  host="${WINBUILD_HOST:-winbuild}"
  bundle="$out/.source.bundle"
  git -C "$ROOT" bundle create -q "$bundle" HEAD
  step "windows/amd64: building $commit in the VM (log: $win_log)"
  (
    set -e
    "$winbuild" -- 'New-Item -ItemType Directory -Force C:\winbuild | Out-Null'
    scp -q "$bundle" "$host:C:/winbuild/DringgPhone.bundle"
    shutdown=(-s); [[ -z "${DRINGG_WINDOWS_KEEP_VM:-}" ]] || shutdown=()
    # The delta files MyGo writes for earlier versions stay in its work folder; they belong with the archive.
    "$winbuild" "${shutdown[@]}" -d 'C:\src\DringgPhone' -a "build\\desktop-mygo\\dist\\$sub\\*" -o "$out/windows-amd64" -- "
      git fetch -q C:\\winbuild\\DringgPhone.bundle HEAD; if (\$LASTEXITCODE) { exit 1 }
      git checkout -q --detach FETCH_HEAD; if (\$LASTEXITCODE) { exit 1 }
      if ((git rev-parse HEAD) -ne '$commit_full') { throw 'The VM is not on the commit being released' }
      \$env:DRINGG_UPDATE_KEY_FILE = \"\$env:APPDATA\\mygo\\update-keys\\mygo-update.key\"
      \$env:DRINGG_DIST_SUBDIR = '$sub'; \$env:DRINGG_GO_ONLINE = '1'
      pnpm release:desktop:mygo; if (\$LASTEXITCODE) { exit \$LASTEXITCODE }
      Get-ChildItem build\\desktop-mygo -Recurse -File -Filter '*-to-$version-windows-amd64.delta' |
        Where-Object { \$_.DirectoryName -notlike '*\\dist\\$sub' } | Copy-Item -Destination 'build\\desktop-mygo\\dist\\$sub' -Force
    "
  ) > "$win_log" 2>&1 &
  win_pid=$!
fi

# ---- macOS -----------------------------------------------------------------------------------------------------
mac_failed=''
if wants darwin/arm64 || wants darwin/amd64; then
  export DRINGG_MACOS_SIGN_IDENTITY="${DRINGG_MACOS_SIGN_IDENTITY:-Developer ID Application: Eugene BALL (5547MCNU8G)}"
  export DRINGG_NOTARY_PROFILE="${DRINGG_NOTARY_PROFILE:-dringg-notary}"
  if [[ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" ]]; then
    export DRINGG_UPDATE_KEY_FILE="${DRINGG_UPDATE_KEY_FILE:-$HOME/Library/Application Support/mygo/update-keys/mygo-update.key}"
    [[ -f "$DRINGG_UPDATE_KEY_FILE" ]] || { echo "Update signing key not found: $DRINGG_UPDATE_KEY_FILE" >&2; mac_failed=key; }
  fi
  # The metadata relink of finalize needs the pinned Go toolchain itself first on PATH (packaging.md, 2026-11-30).
  toolchain="$("$APP/scripts/env.sh" go env GOROOT)"
  export PATH="$toolchain/bin:$PATH"

  # Called on the left of ||, where errexit is off: every command checks its own status.
  macos_target() {
    local arch="$1" core_arch="$2" tries=0 status
    step "darwin/$arch: core library"
    "$APP/scripts/build-core.sh" "$core_arch" || return 1
    step "darwin/$arch: production build, Developer ID signature, notary submission"
    make -C "$APP" package-macos-release ARCH="$arch" || return 1
    step "darwin/$arch: waiting for the notary verdict, then staple and verify"
    while :; do
      status=0; make -C "$APP" finalize-macos-release ARCH="$arch" || status=$?
      [[ $status -eq 0 ]] && break
      # make reports the script's 75 ("pending") as its own failure; the receipt tells the two apart.
      if grep -q '"status": *"In Progress"' "$out/notary-info-$arch.json" 2>/dev/null && (( ++tries < 90 )); then sleep 20; continue; fi
      return 1
    done
    step "darwin/$arch: signed update archive and manifest"
    make -C "$APP" update-files-macos-release ARCH="$arch" || return 1
  }
  if [[ -z "$mac_failed" ]]; then
    if wants darwin/arm64; then macos_target arm64 arm64  || mac_failed="${mac_failed:+$mac_failed }darwin/arm64"; fi
    if wants darwin/amd64; then macos_target amd64 x86_64 || mac_failed="${mac_failed:+$mac_failed }darwin/amd64"; fi
  fi
fi

# ---- Windows result --------------------------------------------------------------------------------------------
win_failed=''
if [[ -n "$win_pid" ]]; then
  step 'windows/amd64: waiting for the VM build'
  wait "$win_pid" || win_failed=1
  win_pid=''
  grep -E '^==>|^winbuild:' "$win_log" | sed 's/^/    /' || true
  rm -f "$out/.source.bundle"
  bundle=''
  if [[ -z "$win_failed" ]]; then
    for f in "dringgphone-$version-windows-amd64.exe" "dringgphone-mygo-setup-$version-amd64.exe" \
             "dringgphone-mygo-$version-windows-amd64.tar.gz" update-windows-amd64.json; do
      [[ -s "$out/windows-amd64/$f" ]] || { echo "    missing $f" >&2; win_failed=1; }
    done
  fi
  [[ -z "$win_failed" ]] || echo "    windows/amd64 FAILED; see $win_log" >&2
fi

# ---- Summary ---------------------------------------------------------------------------------------------------
step "Release $version ($commit): $out"
list() { local f; for f in "$@"; do [[ -e "$f" ]] && printf '    %s\n' "${f#"$ROOT"/}"; done; return 0; }
if wants darwin/arm64; then list "$out"/dringgphone-mygo-"$version"-macos-arm64-release.zip "$out"/updates-arm64/*; fi
if wants darwin/amd64; then list "$out"/dringgphone-mygo-"$version"-macos-x86_64-release.zip "$out"/updates-amd64/*; fi
if wants windows/amd64; then list "$out"/windows-amd64/*; fi
if [[ -n "$mac_failed$win_failed" ]]; then
  echo "FAILED:${mac_failed:+ $mac_failed}${win_failed:+ windows/amd64}" >&2
  exit 1
fi
echo 'Nothing was launched, uploaded or published. Each target still needs a run on a real machine.'
