import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, dirname, join, resolve } from 'node:path';
import test from 'node:test';
import { mygoReleaseEntries, mygoStandaloneEntries } from './stage-releases.mjs';

function fixture(t, version = '0.1.0') {
  const root = mkdtempSync(join(tmpdir(), 'dringg-mygo-staging-'));
  t.after(() => {
    assert.equal(dirname(resolve(root)), resolve(tmpdir()));
    assert.ok(basename(root).startsWith('dringg-mygo-staging-'));
    rmSync(root, { recursive: true });
  });
  mkdirSync(join(root, 'apps/desktop-mygo'), { recursive: true });
  writeFileSync(join(root, 'apps/desktop-mygo/mygo.json'), JSON.stringify({ version }));
  writeFileSync(join(root, 'apps/desktop-mygo/mygo.release.json'), JSON.stringify({ version, identifier: 'org.dringg.phone.mygo' }));
  function archive(name, subdir = '') {
    const folder = join(root, 'build/desktop-mygo/dist', subdir);
    mkdirSync(folder, { recursive: true });
    const file = join(folder, name);
    writeFileSync(file, 'package-selection fixture');
    return file;
  }
  return { root, archive };
}

test('MyGo selects the complete Windows archive and normalizes the root release label', (t) => {
  const { root, archive } = fixture(t);
  const source = archive('dringgphone-dev-0.1.0-windows-amd64.zip');
  assert.deepEqual(mygoReleaseEntries(root, ['--platform', 'windows/amd64']), [
    { source, name: 'DringgPhone-MyGo-0.1.0-windows-x64.zip' },
  ]);
});

test('MyGo requires the exact version and requested architecture without falling back', (t) => {
  const { root, archive } = fixture(t);
  archive('dringgphone-dev-0.0.9-windows-amd64.zip');
  archive('dringgphone-dev-0.1.0-windows-arm64.zip');
  assert.throws(() => mygoReleaseEntries(root, ['--platform=windows/amd64']), /MyGo package missing:.*windows-amd64\.zip/);
});

test('MyGo honors an isolated distribution subdirectory', (t) => {
  const { root, archive } = fixture(t);
  archive('dringgphone-dev-0.1.0-linux-arm64.tar.gz');
  assert.throws(() => mygoReleaseEntries(root, ['--platform', 'linux/arm64'], { DRINGG_DIST_SUBDIR: 'verify' }), /MyGo package missing/);
  const source = archive('dringgphone-dev-0.1.0-linux-arm64.tar.gz', 'verify');
  assert.deepEqual(mygoReleaseEntries(root, ['--platform=linux/arm64'], { DRINGG_DIST_SUBDIR: 'verify' }), [
    { source, name: 'DringgPhone-MyGo-0.1.0-linux-arm64.tar.gz' },
  ]);
});

test('collect all selects only exact current package names and never historical subfolders', (t) => {
  const { root, archive } = fixture(t);
  const mac = archive('dringgphone-dev-0.1.0-macos-arm64.zip');
  const windows = archive('dringgphone-dev-0.1.0-windows-amd64.zip');
  archive('dringgphone-dev-0.0.9-linux-amd64.tar.gz');
  archive('dringgphone-dev-0.1.0-linux-amd64.tar.gz', 'historical');
  assert.deepEqual(mygoReleaseEntries(root, [], {}, true), [
    { source: mac, name: 'DringgPhone-MyGo-0.1.0-macos-arm64.zip' },
    { source: windows, name: 'DringgPhone-MyGo-0.1.0-windows-x64.zip' },
  ]);
});

test('MyGo rejects invalid platforms and path traversal in packaging inputs', (t) => {
  const { root } = fixture(t);
  assert.throws(() => mygoReleaseEntries(root, ['--platform', 'windows/x64']), /Unsupported MyGo platform/);
  for (const subdir of ['../old', 'nested/build', '..', 'a..b']) {
    assert.throws(() => mygoReleaseEntries(root, [], { DRINGG_DIST_SUBDIR: subdir }), /plain folder name/);
  }
  const invalid = fixture(t, '../0.1.0');
  assert.throws(() => mygoReleaseEntries(invalid.root), /Invalid MyGo release version/);
});

test('standalone releases require an exact production verification receipt matching the EXE', (t) => {
  const { root, archive } = fixture(t);
  const source = archive('dringgphone-0.1.0-windows-amd64.exe');
  const payload = Buffer.from('package-selection fixture');
  const receipt = {
    identity: 'org.dringg.phone.mygo', nativeLibrariesAndCrtStatic: true,
    runtimeExtraction: false, development: false, nonSystemDllImports: [], headlessLinkedCoreVerified: true,
    tags: ['release', 'mygo_static', 'mygo_noinspector', 'mygo_nodownload'],
    bytes: payload.length, sha256: createHash('sha256').update(payload).digest('hex'),
  };
  const receiptPath = join(dirname(source), 'dringgphone-0.1.0-windows-amd64.verification.json');
  assert.throws(() => mygoStandaloneEntries(root), /Verified standalone MyGo executable missing/);
  writeFileSync(receiptPath, JSON.stringify(receipt));
  assert.deepEqual(mygoStandaloneEntries(root), [{ source, name: 'DringgPhone-MyGo-0.1.0-windows-x64.exe' }]);
  for (const invalid of [{ sha256: '0'.repeat(64) }, { runtimeExtraction: true }, { development: true }, { headlessLinkedCoreVerified: false }, { identity: 'org.dringg.phone.mygo.dev' }, { tags: ['release'] }, { nonSystemDllImports: ['dringg.dll'] }]) {
    writeFileSync(receiptPath, JSON.stringify({ ...receipt, ...invalid }));
    assert.throws(() => mygoStandaloneEntries(root), /verification does not match/);
  }
});

test('standalone collection never falls back to a development ZIP or another platform', (t) => {
  const { root, archive } = fixture(t);
  archive('dringgphone-dev-0.1.0-windows-amd64.zip');
  assert.throws(() => mygoStandaloneEntries(root), /Verified standalone MyGo executable missing/);
  assert.deepEqual(mygoStandaloneEntries(root, [], {}, true), []);
  assert.throws(() => mygoStandaloneEntries(root, ['--platform', 'windows/arm64']), /supports windows\/amd64/);
});
