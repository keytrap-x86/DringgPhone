#!/usr/bin/env bash
# Explicit production build/sign/notarize workflow. Never opens or installs the app.
# Keeps mygo.json and the development packaging workflow intact.
# Required: DRINGG_MACOS_SIGN_IDENTITY and DRINGG_NOTARY_PROFILE.
# Optional: DRINGG_RELEASE_SUBDIR, DRINGG_CORE_LIB (arm64), DRINGG_CORE_LIB_AMD64.
set -euo pipefail
APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT="$(cd "$APP_DIR/../.." && pwd)"
[[ "$(uname -s)" == Darwin ]] || { echo 'macOS is required' >&2; exit 1; }
: "${DRINGG_MACOS_SIGN_IDENTITY:?Set the explicitly authorized Developer ID Application identity}"
: "${DRINGG_NOTARY_PROFILE:?Set the existing notarytool keychain profile}"
[[ "$DRINGG_MACOS_SIGN_IDENTITY" != '-' ]] || { echo 'A production package requires Developer ID signing' >&2; exit 1; }
arch="${1:-arm64}"
case "$arch" in
  arm64) cpu=arm64; lib="${DRINGG_CORE_LIB:-$ROOT/build/desktop-mygo/core-macos-aarch64/libdringg.dylib}" ;;
  amd64) cpu=x86_64; lib="${DRINGG_CORE_LIB_AMD64:-$ROOT/build/desktop-mygo/core-macos-x86_64/libdringg.dylib}" ;;
  *) echo 'usage: package-macos-release.sh [arm64|amd64]' >&2; exit 2 ;;
esac
[[ -f "$lib" ]] || { echo "Missing $cpu core: $lib" >&2; exit 1; }
[[ "$(lipo -archs "$lib")" == "$cpu" ]] || { echo 'Core architecture mismatch' >&2; exit 1; }
sub="${DRINGG_RELEASE_SUBDIR:-production-$(date -u +%Y%m%dT%H%M%SZ)}"
[[ "$sub" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ && "$sub" != *..* ]] || { echo 'Invalid release output name' >&2; exit 2; }
out="$ROOT/build/desktop-mygo/dist/$sub"
mkdir -p "$out"
[[ "$(cd -P "$out" && pwd)" == "$out" ]] || { echo 'Release output must not contain symlinked parents' >&2; exit 1; }
project="$out/.source-$arch"
target="$out/macos-$arch"
[[ ! -e "$project" && ! -e "$target" ]] || { echo 'Preserving existing release output; choose a fresh DRINGG_RELEASE_SUBDIR' >&2; exit 1; }

# MyGo accepts a project directory, not an alternate configuration filename.
# Build an immutable, private project copy with production metadata/locales.
python3 - "$ROOT" "$APP_DIR" "$project" "$out" "$arch" <<'PY'
from pathlib import Path
import hashlib, json, shutil, subprocess, sys
root, app, project, out = map(Path, sys.argv[1:5]); arch = sys.argv[5]
project.mkdir(mode=0o700)
paths = subprocess.check_output(['git', '-C', str(root), 'ls-files', '--cached', '--others', '--exclude-standard', '-z', '--', 'apps/desktop-mygo']).split(b'\0')
before = {}
for raw in paths:
    if not raw:
        continue
    src = root / raw.decode()
    if not src.is_file():
        continue
    rel = src.relative_to(app)
    if src.is_symlink():
        raise SystemExit(f'Refusing symlinked source: {rel}')
    dst = project / rel; dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(src, dst)
    before[str(rel)] = hashlib.sha256(src.read_bytes()).hexdigest()
profile = json.loads((app / 'mygo.release.json').read_text())
assert profile['identifier'] == 'org.dringg.phone.mygo'
# The update signing key never enters the build: `mygo build` would archive ITS bundle (ad hoc, no core library, no ticket).
# The update files are made from the delivered bundle by update-files-macos-release.sh.
assert 'privateKey' not in profile.get('updates', {}), 'mygo.release.json must not name the update signing key'
assert profile['macos']['infoPlist']['CFBundleDisplayName'] == 'Dringg Phone'
(project / 'mygo.json').write_text(json.dumps(profile, indent=2) + '\n')
for locale in ['en', 'fr']:
    shutil.copy2(app / f'packaging/macos/release-locales/{locale}.lproj/InfoPlist.strings', project / f'resources/darwin/{locale}.lproj/InfoPlist.strings')
(out / f'source-before-{arch}.json').write_text(json.dumps(before, indent=2, sort_keys=True) + '\n')
effective = {str(f.relative_to(project)): hashlib.sha256(f.read_bytes()).hexdigest() for f in project.rglob('*') if f.is_file()}
(out / f'effective-build-source-{arch}.json').write_text(json.dumps(effective, indent=2, sort_keys=True) + '\n')
PY

"$APP_DIR/scripts/env.sh" env -u MYGO_UPDATER_PRIVATE_KEY CGO_ENABLED=0 GOAMD64=v1 GOWORK=off MYGO_INSPECTOR=0 MYGO_LDFLAGS= \
  GOFLAGS='-mod=readonly -tags=release,mygo_nodownload,mygo_noinspector' \
  go tool mygo build -platform "darwin/$arch" -sign - -skip-dmg -skip-notarize -skip-installer \
  -o "$out/.stage-$arch" "$project"
if find "$out/.stage-$arch" \( -name 'update-*.json' -o -name '*.tar.gz' -o -name '*.delta' \) -print | grep -q .; then
  echo 'mygo build wrote update files of the unsigned bundle; refusing' >&2; exit 1
fi
mkdir -p "$target"
app="$target/Dringg Phone.app"
ditto --norsrc --noextattr "$out/.stage-$arch/darwin-$arch/DringgPhone.app" "$app"
fw="$app/Contents/Frameworks"; mkdir -p "$fw"
cp "$lib" "$fw/libdringg.dylib"; chmod 755 "$fw/libdringg.dylib"
install_name_tool -id @rpath/libdringg.dylib "$fw/libdringg.dylib"
while IFS= read -r rpath; do
  [[ -n "$rpath" ]] && install_name_tool -delete_rpath "$rpath" "$fw/libdringg.dylib"
done < <(otool -l "$fw/libdringg.dylib" | awk '/cmd LC_RPATH/{f=1} f&&/ path /{print $2; f=0}')
install_name_tool -add_rpath @loader_path "$fw/libdringg.dylib"
while IFS= read -r dep; do
  case "$dep" in /usr/lib/*|/System/*|@rpath/libdringg.dylib|@loader_path/libdringg.dylib) ;;
    *) echo "Unbundled core dependency: $dep" >&2; exit 1 ;;
  esac
done < <(otool -L "$fw/libdringg.dylib" | sed 1d | awk '{print $1}')
nm -gU "$fw/libdringg.dylib" | awk '{print $NF}' | sed 's/^_//' | sort -u > "$out/exports-$arch.txt"
while IFS= read -r symbol; do
  grep -qx "$symbol" "$out/exports-$arch.txt" || { echo "Missing $symbol" >&2; exit 1; }
done < <(grep -o '{"dg_[a-z0-9_]*"' "$APP_DIR/internal/dgcore/lib.go" | tr -d '{"' | sort -u)

codesign --force --sign "$DRINGG_MACOS_SIGN_IDENTITY" --options runtime --timestamp "$fw/libdringg.dylib"
codesign --force --sign "$DRINGG_MACOS_SIGN_IDENTITY" --options runtime --timestamp \
  --entitlements "$ROOT/apps/macos/Resources/DringgPhone.entitlements" "$app"
codesign --verify --deep --strict --verbose=2 "$app" > "$out/codesign-$arch.log" 2>&1
codesign -dv --verbose=4 "$app" > "$out/signature-$arch.log" 2>&1
grep -q '^Authority=Developer ID Application:' "$out/signature-$arch.log"
grep -q '(runtime)' "$out/signature-$arch.log"
grep -q '^Timestamp=' "$out/signature-$arch.log"
upload="$out/notary-submission-$arch.zip"
ditto -c -k --norsrc --noextattr --keepParent "$app" "$upload"
xcrun notarytool submit "$upload" --keychain-profile "$DRINGG_NOTARY_PROFILE" --output-format json > "$out/notary-submit-$arch.json"
submission="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["id"])' "$out/notary-submit-$arch.json")"
echo "Submitted $arch for notarization: $submission"
# Return after upload so callers can poll without a long blocking wait.
# Finalize only after Accepted: notarytool log, stapler staple/validate, codesign,
# spctl, final ZIP/extraction/byte+mode/ticket/signature checks. See packaging.md.
python3 - "$app" "$out" "$arch" "$submission" "$APP_DIR" <<'PY'
from pathlib import Path
import hashlib, json, sys
app, out = map(Path, sys.argv[1:3]); arch, submission = sys.argv[3:5]; source = Path(sys.argv[5])
before = json.loads((out / f'source-before-{arch}.json').read_text())
after = {p: hashlib.sha256((source / p).read_bytes()).hexdigest() for p in before}
assert before == after, 'Source changed during production build'
(out / f'source-after-{arch}.json').write_text(json.dumps(after, indent=2, sort_keys=True) + '\n')
(out / f'BUILD-STAGE-{arch}.json').write_text(json.dumps({'bundle': str(app), 'identifier': 'org.dringg.phone.mygo', 'arch': arch, 'tags': ['release', 'mygo_nodownload', 'mygo_noinspector'], 'CGO_ENABLED': 0, 'submission_id': submission, 'notarization_status': 'submitted; awaiting verdict', 'source_file_count': len(before), 'source_unchanged': True}, indent=2) + '\n')
PY
