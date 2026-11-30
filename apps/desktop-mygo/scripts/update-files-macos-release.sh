#!/usr/bin/env bash
# Writes the signed self-update files of a FINALIZED production macOS build: the archive and manifest that installed copies
# update from (internal/updatefiles), made from the stapled bundle that finalize-macos-release.sh validated.
# Run it after finalize-macos-release.sh, with the same DRINGG_RELEASE_SUBDIR. It uploads and publishes nothing, and never
# opens or installs the app.
#
# Required: DRINGG_RELEASE_SUBDIR, and the update signing key in MYGO_UPDATER_PRIVATE_KEY (the contents of mygo-update.key)
# or in the file DRINGG_UPDATE_KEY_FILE names. The key is never written to a log, a receipt or the release folder.
# Optional: DRINGG_UPDATE_CHANGELOG, a Markdown changelog whose "## <version>" section becomes the release notes.
set -euo pipefail
APP_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ROOT="$(cd "$APP_DIR/../.." && pwd)"
[[ "$(uname -s)" == Darwin ]] || { echo 'macOS is required' >&2; exit 1; }
: "${DRINGG_RELEASE_SUBDIR:?Set the output folder used by package-macos-release.sh}"
[[ "$DRINGG_RELEASE_SUBDIR" =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ && "$DRINGG_RELEASE_SUBDIR" != *..* ]] || exit 2
arch="${1:-arm64}"
case "$arch" in arm64|amd64) ;; *) echo 'usage: update-files-macos-release.sh [arm64|amd64]' >&2; exit 2 ;; esac
[[ -n "${MYGO_UPDATER_PRIVATE_KEY:-}" || -n "${DRINGG_UPDATE_KEY_FILE:-}" ]] || { echo 'Set MYGO_UPDATER_PRIVATE_KEY or DRINGG_UPDATE_KEY_FILE' >&2; exit 2; }
out="$ROOT/build/desktop-mygo/dist/$DRINGG_RELEASE_SUBDIR"
[[ "$(cd -P "$out" && pwd)" == "$out" ]] || { echo 'Symlinked release output refused' >&2; exit 1; }
app="$out/macos-$arch/Dringg Phone.app"
profile="$out/.source-$arch/mygo.json" # the frozen profile this bundle was built from
target="darwin-$arch"
updates="$out/updates-$arch"
[[ ! -e "$updates" ]] || { echo 'Preserving existing update files; they are never replaced' >&2; exit 1; }

# 1. Only a finalized, unchanged bundle whose executable was proved to trust this profile's feed and key.
python3 - "$out" "$arch" "$app" "$profile" <<'PY'
from pathlib import Path
import hashlib, json, plistlib, sys
out, arch, app, profile = Path(sys.argv[1]), sys.argv[2], Path(sys.argv[3]), Path(sys.argv[4])
config = json.loads(profile.read_text())
updates = config.get('updates')
assert isinstance(updates, dict), 'The frozen profile has no updates section: this build cannot update, so it gets no update files'
assert 'privateKey' not in updates, 'The profile must not name the update signing key'
receipt = json.loads((out / f'RELEASE-VALIDATION-{arch}.json').read_text())
assert receipt['notarization'].startswith('Accepted') and receipt['bundle'] == str(app), 'Run finalize-macos-release.sh first'
info = plistlib.loads((app / 'Contents/Info.plist').read_bytes())
assert info['CFBundleShortVersionString'] == config['version'] == receipt['version'], 'Bundle, profile and receipt versions differ'
proof = json.loads((out / f'SDK-METADATA-PROOF-{arch}.json').read_text())
exe = app / 'Contents/MacOS/DringgPhone'
assert proof['production_executable_sha256'] == hashlib.sha256(exe.read_bytes()).hexdigest(), 'The executable changed since the metadata proof'
assert proof['sdk_metadata'].get('packageUpdateKey') == updates['publicKey'], 'The executable was not proved to trust this update key'
assert proof['sdk_metadata'].get('packageUpdateFeed'), 'The executable was not proved to read an update feed'
core = app / 'Contents/Frameworks/libdringg.dylib'
assert receipt['core_sha256'] == hashlib.sha256(core.read_bytes()).hexdigest(), 'The core library changed since finalization'
PY
codesign --verify --deep --strict "$app"
xcrun stapler validate "$app" >/dev/null

# 2. Write and sign. The key reaches the writer through the environment or its file, never an argument.
# env.sh changes directory, so the two optional paths are made absolute first.
absolute() { case "$1" in /*) printf '%s\n' "$1" ;; *) printf '%s/%s\n' "$PWD" "$1" ;; esac; }
mkdir "$updates"
# A run that fails before anything was written leaves no empty folder to block the next one; written files are never removed.
trap 'rmdir "$updates" 2>/dev/null || true' EXIT
args=(-profile "$profile" -target "$target" -bundle "$app" -out "$updates")
[[ -z "${DRINGG_UPDATE_CHANGELOG:-}" ]] || args+=(-changelog "$(absolute "$DRINGG_UPDATE_CHANGELOG")")
if [[ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" ]]; then args+=(-key-file "$(absolute "$DRINGG_UPDATE_KEY_FILE")"); fi
"$APP_DIR/scripts/env.sh" env CGO_ENABLED=0 go -C "$APP_DIR" run ./cmd/updatefiles "${args[@]}" > "$out/update-files-$arch.json"

# 3. What an installed copy will get: verify the signature without the key, extract, and check the extracted bundle is the
# delivered one, byte for byte, still signed, stapled and accepted by Gatekeeper.
env -u MYGO_UPDATER_PRIVATE_KEY "$APP_DIR/scripts/env.sh" env CGO_ENABLED=0 go -C "$APP_DIR" run ./cmd/updatefiles -verify -profile "$profile" -target "$target" -out "$updates" >/dev/null
python3 - "$out" "$arch" "$app" "$updates" "$target" <<'PY'
from pathlib import Path
import hashlib, json, os, stat, subprocess, sys
out, arch, app, updates, target = Path(sys.argv[1]), sys.argv[2], Path(sys.argv[3]), Path(sys.argv[4]), sys.argv[5]
written = json.loads((out / f'update-files-{arch}.json').read_text())
archive, manifest_path = Path(written['archive']), Path(written['manifest'])
assert archive.parent == updates and manifest_path == updates / f'update-{target}.json'
manifest = json.loads(manifest_path.read_text())
assert set(manifest) <= {'version', 'notes', 'date', 'url', 'size', 'signature'} and manifest['url'].startswith('https://')
assert manifest['url'].rsplit('/', 1)[1] == archive.name and manifest['size'] == archive.stat().st_size == written['bytes']
assert hashlib.sha256(archive.read_bytes()).hexdigest() == written['sha256']
extract = out / f'update-verification-{arch}'; extract.mkdir()
subprocess.run(['tar', '-xzpf', str(archive), '-C', str(extract)], check=True)
assert [p.name for p in extract.iterdir()] == [app.name], 'The update must hold exactly the app bundle'
def tree(p):
    result = {}
    for f in p.rglob('*'):
        st = f.lstat(); entry = {'mode': stat.S_IMODE(st.st_mode)}
        if f.is_symlink(): entry = {'type': 'symlink', 'target': os.readlink(f)}
        elif f.is_file(): entry.update(type='file', sha256=hashlib.sha256(f.read_bytes()).hexdigest())
        elif f.is_dir(): entry.update(type='directory')
        else: raise AssertionError(str(f))
        result[str(f.relative_to(p))] = entry
    return result
assert tree(app) == tree(extract / app.name), 'Update archive bytes or modes differ from the delivered bundle'
for label, cmd in [
    ('codesign', ['codesign', '--verify', '--deep', '--strict', '--verbose=2']),
    ('stapler', ['xcrun', 'stapler', 'validate']),
    ('gatekeeper', ['spctl', '--assess', '--type', 'execute', '--verbose=4']),
]:
    p = subprocess.run(cmd + [str(extract / app.name)], capture_output=True, text=True, check=True)
    (out / f'update-{label}-{arch}.log').write_text(p.stdout + p.stderr)
receipt = {'archive': {'path': str(archive), 'bytes': written['bytes'], 'sha256': written['sha256']},
           'manifest': {'path': str(manifest_path), 'sha256': hashlib.sha256(manifest_path.read_bytes()).hexdigest()},
           'version': manifest['version'], 'target': target, 'published_archive_url': manifest['url'],
           'signature_verified_with_profile_public_key': True, 'deltas': 0,
           'extracted_bundle_identical_to_delivered_bundle': True, 'extracted_signature_ticket_gatekeeper': 'PASS',
           'uploaded': False, 'application_launched': False}
(out / f'UPDATE-VALIDATION-{arch}.json').write_text(json.dumps(receipt, indent=2) + '\n')
print(json.dumps(receipt['archive']))
PY
echo "Update files for $target are in $updates. Nothing was uploaded: publish the archive first and the manifest last."
