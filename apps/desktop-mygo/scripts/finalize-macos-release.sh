#!/usr/bin/env bash
# Poll once; after Apple's Accepted verdict, staple/check/archive a production build.
# A pending verdict exits 75; rerun later. No app launch, installation or publication.
set -euo pipefail
APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT="$(cd "$APP_DIR/../.." && pwd)"
: "${DRINGG_NOTARY_PROFILE:?Set the existing notarytool keychain profile}"
: "${DRINGG_RELEASE_SUBDIR:?Set the output folder used by package-macos-release.sh}"
[[ "$DRINGG_RELEASE_SUBDIR" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ && "$DRINGG_RELEASE_SUBDIR" != *..* ]] || exit 2
arch="${1:-arm64}"
case "$arch" in arm64) cpu=arm64 ;; amd64) cpu=x86_64 ;; *) exit 2 ;; esac
out="$ROOT/build/desktop-mygo/dist/$DRINGG_RELEASE_SUBDIR"
[[ "$(cd -P "$out" && pwd)" == "$out" ]] || { echo 'Symlinked release output refused' >&2; exit 1; }
app="$out/macos-$arch/Dringg Phone.app"
submission="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["id"])' "$out/notary-submit-$arch.json")"
xcrun notarytool info "$submission" --keychain-profile "$DRINGG_NOTARY_PROFILE" --output-format json > "$out/notary-info-$arch.json"
status="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["status"])' "$out/notary-info-$arch.json")"
if [[ "$status" == 'In Progress' ]]; then echo 'Notarization pending; rerun later'; exit 75; fi
[[ "$status" == Accepted ]] || { echo "Apple notarization: $status" >&2; exit 1; }
xcrun notarytool log "$submission" --keychain-profile "$DRINGG_NOTARY_PROFILE" "$out/notary-log-$arch.json"
if ! xcrun stapler validate "$app" > "$out/stapler-existing-$arch.log" 2>&1; then
  # macOS can protect an output app bundle after code inspection. Recreate an
  # identical private copy before writing a ticket; preserve the original and
  # never change ACLs, privacy settings, signing or executable bytes.
  python3 - "$app" "$out" "$arch" <<'PY'
from pathlib import Path
import hashlib, os, stat, subprocess, sys, time
app, out = map(Path, sys.argv[1:3]); arch = sys.argv[3]
backup = out / ('pre-staple-' + arch + '-' + str(time.time_ns()))
target = app.parent
target.rename(backup)
target.mkdir()
old = backup / app.name
subprocess.run(['ditto', '--norsrc', '--noextattr', str(old), str(app)], check=True)
def tree(root):
    result = {}
    for f in root.rglob('*'):
        st = f.lstat()
        result[str(f.relative_to(root))] = (stat.S_IMODE(st.st_mode),
            ('link', os.readlink(f)) if f.is_symlink() else
            ('file', hashlib.sha256(f.read_bytes()).hexdigest()) if f.is_file() else ('directory',))
    return result
assert tree(old) == tree(app), 'Pre-staple copy changed bytes or modes'
assert os.access(app / 'Contents', os.W_OK), 'Fresh output bundle is not writable'
PY
  xcrun stapler staple "$app" > "$out/stapler-staple-$arch.log" 2>&1
fi
xcrun stapler validate "$app" > "$out/stapler-validate-$arch.log" 2>&1
codesign --verify --deep --strict --verbose=2 "$app" > "$out/codesign-final-$arch.log" 2>&1
spctl --assess --type execute --verbose=4 "$app" > "$out/gatekeeper-$arch.log" 2>&1
python3 "$APP_DIR/scripts/verify-production-metadata.py" "$out" "$arch"
python3 - "$APP_DIR" "$app" "$out" "$arch" "$cpu" <<'PY'
from pathlib import Path
import hashlib, json, os, plistlib, stat, subprocess, sys
source, app, out = map(Path, sys.argv[1:4]); arch, cpu = sys.argv[4:6]
def run(args):
    return subprocess.run(args, capture_output=True, text=True, check=True).stdout
info = plistlib.loads((app / 'Contents/Info.plist').read_bytes())
assert info['CFBundleIdentifier'] == 'org.dringg.phone.mygo'
assert info['CFBundleDisplayName'] == info['CFBundleName'] == 'Dringg Phone'
assert info['LSMinimumSystemVersion'] == '14.0'
exe = app / 'Contents/MacOS/DringgPhone'; core = app / 'Contents/Frameworks/libdringg.dylib'
assert run(['lipo', '-archs', str(exe)]).strip() == cpu
assert run(['lipo', '-archs', str(core)]).strip() == cpu
buildinfo = run([str(source / 'scripts/env.sh'), 'go', 'version', '-m', str(exe)])
(out / f'buildinfo-{arch}.txt').write_text(buildinfo)
assert '-tags=release,mygo_nodownload,mygo_noinspector' in buildinfo
for flag in ['CGO_ENABLED=0']:
    assert flag in buildinfo, flag
metadata_proof = json.loads((out / f'SDK-METADATA-PROOF-{arch}.json').read_text())
assert metadata_proof['all_file_backed_sections_identical']
assert metadata_proof['production_executable_sha256'] == hashlib.sha256(exe.read_bytes()).hexdigest()
for locale in ['en', 'fr']:
    text = (app / f'Contents/Resources/{locale}.lproj/InfoPlist.strings').read_text()
    assert 'Dringg Phone Dev' not in text and 'Dringg Dev' not in text
version = info['CFBundleShortVersionString']
assert all(c in '0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ.-+' for c in version)
name = f'dringgphone-mygo-{version}-macos-{cpu}-release.zip'
archive = out / name
assert not archive.exists(), 'Preserve existing final release archive'
subprocess.run(['ditto', '-c', '-k', '--norsrc', '--noextattr', '--keepParent', str(app), str(archive)], check=True)
extract = out / f'archive-verification-{arch}'; extract.mkdir()
subprocess.run(['ditto', '-x', '-k', '--norsrc', '--noextattr', str(archive), str(extract)], check=True)
def tree(p):
    result = {}
    for f in p.rglob('*'):
        st = f.lstat(); entry = {'mode': stat.S_IMODE(st.st_mode)}
        if f.is_symlink(): entry.update(type='symlink', target=os.readlink(f))
        elif f.is_file(): entry.update(type='file', sha256=hashlib.sha256(f.read_bytes()).hexdigest())
        elif f.is_dir(): entry.update(type='directory')
        else: raise AssertionError(str(f))
        result[str(f.relative_to(p))] = entry
    return result
assert tree(app) == tree(extract / app.name), 'Archive bytes or modes differ'
for label, cmd in [
    ('codesign', ['codesign', '--verify', '--deep', '--strict', '--verbose=2']),
    ('stapler', ['xcrun', 'stapler', 'validate']),
    ('gatekeeper', ['spctl', '--assess', '--type', 'execute', '--verbose=4']),
]:
    p = subprocess.run(cmd + [str(extract / app.name)], capture_output=True, text=True, check=True)
    (out / f'archive-{label}-{arch}.log').write_text(p.stdout + p.stderr)
artifact = {'path': str(archive), 'bytes': archive.stat().st_size, 'sha256': hashlib.sha256(archive.read_bytes()).hexdigest()}
receipt = {'artifact': artifact, 'bundle': str(app), 'identifier': info['CFBundleIdentifier'], 'version': version, 'architecture': cpu, 'production_release_tags_verified': True, 'core_sha256': hashlib.sha256(core.read_bytes()).hexdigest(), 'notarization': 'Accepted; ticket stapled and validated', 'original_and_extracted_signature_ticket_gatekeeper': 'PASS', 'archive_bytes_and_modes_identical': True, 'application_launched': False}
(out / f'RELEASE-VALIDATION-{arch}.json').write_text(json.dumps(receipt, indent=2) + '\n')
(out / f'SHA256SUMS-{arch}').write_text(artifact['sha256'] + '  ' + name + '\n')
print(json.dumps(artifact))
PY
