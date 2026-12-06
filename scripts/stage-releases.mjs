#!/usr/bin/env node
import { createHash } from 'node:crypto';
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, realpathSync, readFileSync, readdirSync, lstatSync, readlinkSync, cpSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { basename, dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const OUTPUT = join(ROOT, 'releases');
const MANIFEST = join(OUTPUT, 'manifest.json');
const option = (args, key) => {
  const at = args.indexOf(key);
  return at >= 0 ? args[at + 1] : args.find((arg) => arg.startsWith(`${key}=`))?.slice(key.length + 1);
};
// MyGo packages include the shared SIP core and its runtime files; a bare executable is not distributable.
export function mygoReleaseEntries(root, args = [], env = {}, collectAll = false) {
  const appVersion = JSON.parse(readFileSync(join(root, 'apps/desktop-mygo/mygo.json'), 'utf8')).version;
  if (typeof appVersion !== 'string' || !/^[0-9A-Za-z.+-]+$/.test(appVersion) || appVersion.includes('..')) throw new Error('Invalid MyGo release version');
  const subdir = env.DRINGG_DIST_SUBDIR || '';
  if (subdir && (!/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(subdir) || subdir.includes('..'))) throw new Error('DRINGG_DIST_SUBDIR must be a plain folder name');
  const dist = join(root, 'build/desktop-mygo/dist', subdir);
  const supported = ['darwin/amd64', 'darwin/arm64', 'windows/amd64', 'windows/arm64', 'linux/amd64', 'linux/arm64'];
  const host = `${process.platform === 'win32' ? 'windows' : process.platform}/${process.arch === 'x64' ? 'amd64' : process.arch}`;
  const platforms = collectAll ? supported : [option(args, '--platform') || host];
  const entries = [];
  for (const platform of platforms) {
    if (!supported.includes(platform)) throw new Error(`Unsupported MyGo platform: ${platform}`);
    const [os, arch] = platform.split('/');
    const labelOS = os === 'darwin' ? 'macos' : os;
    const labelArch = arch === 'amd64' ? 'x64' : arch;
    const source = join(dist, `dringgphone-dev-${appVersion}-${labelOS}-${arch}.${os === 'linux' ? 'tar.gz' : 'zip'}`);
    if (!existsSync(source)) {
      if (collectAll) continue;
      throw new Error(`MyGo package missing: ${source}. Run pnpm build:desktop:mygo --platform ${platform}`);
    }
    entries.push({ source, name: `DringgPhone-MyGo-${appVersion}-${labelOS}-${labelArch}.${os === 'linux' ? 'tar.gz' : 'zip'}` });
  }
  return entries;
}

export function mygoStandaloneEntries(root, args = [], env = {}, collectAll = false) {
  const profile = JSON.parse(readFileSync(join(root, 'apps/desktop-mygo/mygo.release.json'), 'utf8'));
  const platform = option(args, '--platform') || 'windows/amd64';
  if (platform !== 'windows/amd64') throw new Error('The standalone MyGo release currently supports windows/amd64');
  if (profile.identifier !== 'org.dringg.phone.mygo' || typeof profile.version !== 'string' || !/^[0-9A-Za-z.+-]+$/.test(profile.version) || profile.version.includes('..')) throw new Error('Invalid MyGo release profile');
  const subdir = env.DRINGG_DIST_SUBDIR || '';
  if (subdir && (!/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(subdir) || subdir.includes('..'))) throw new Error('DRINGG_DIST_SUBDIR must be a plain folder name');
  const basename = `dringgphone-${profile.version}-windows-amd64`;
  const source = join(root, 'build/desktop-mygo/dist', subdir, `${basename}.exe`);
  const verification = join(root, 'build/desktop-mygo/dist', subdir, `${basename}.verification.json`);
  if (!existsSync(source) || !existsSync(verification)) {
    if (collectAll) return [];
    throw new Error('Verified standalone MyGo executable missing; run pnpm release:desktop:mygo');
  }
  const report = JSON.parse(readFileSync(verification, 'utf8'));
  const bytes = readFileSync(source);
  if (report.identity !== profile.identifier || report.nativeLibrariesAndCrtStatic !== true ||
      report.runtimeExtraction !== false || report.development !== false ||
      report.headlessLinkedCoreVerified !== true ||
      !Array.isArray(report.nonSystemDllImports) || report.nonSystemDllImports.length ||
      !Array.isArray(report.tags) || !['release', 'mygo_static', 'mygo_noinspector', 'mygo_nodownload'].every((tag) => report.tags.includes(tag)) ||
      report.bytes !== bytes.length || report.sha256 !== createHash('sha256').update(bytes).digest('hex')) {
    throw new Error('MyGo standalone verification does not match the release executable');
  }
  return [{ source, name: `DringgPhone-MyGo-${profile.version}-windows-x64.exe` }];
}

function verifyMygoMacPackage(archive) {
  if (process.platform !== 'darwin') throw new Error('MyGo macOS delivery packages must be verified and staged on macOS');
  const verificationRoot = join(ROOT, 'build/desktop-mygo');
  mkdirSync(verificationRoot, { recursive: true });
  const temporary = mkdtempSync(join(verificationRoot, '.delivery-verify-'));
  const resolvedRoot = realpathSync(verificationRoot);
  const resolvedTemporary = realpathSync(temporary);
  if (dirname(resolvedTemporary) !== resolvedRoot || !basename(resolvedTemporary).startsWith('.delivery-verify-')) throw new Error('Unsafe MyGo verification directory');
  const app = join(temporary, 'Dringg Phone Dev.app');
  try {
    const checks = [
      ['ditto', ['-x', '-k', archive, temporary]],
      ['codesign', ['--verify', '--deep', '--strict', app]],
      ['codesign', ['--display', '--verbose=4', app]],
      ['xcrun', ['stapler', 'validate', app]],
      ['spctl', ['--assess', '--type', 'execute', app]],
    ];
    for (const [cmd, args] of checks) {
      const result = spawnSync(cmd, args, { encoding: 'utf8', timeout: 30000 });
      if (result.error || result.status !== 0) throw new Error(`MyGo macOS delivery verification failed (${cmd}); sign, notarize and staple the requested package before staging`);
      if (cmd === 'codesign' && args.includes('--display')) {
        const details = `${result.stdout || ''}\n${result.stderr || ''}`;
        if (!details.includes('Authority=Developer ID Application: Eugene BALL (5547MCNU8G)') || !details.includes('TeamIdentifier=5547MCNU8G')) {
          throw new Error('MyGo macOS delivery requires the configured Developer ID Application identity (5547MCNU8G)');
        }
      }
    }
  } finally {
    if (realpathSync(temporary) !== resolvedTemporary || dirname(resolvedTemporary) !== resolvedRoot) throw new Error('Unsafe MyGo verification cleanup');
    rmSync(resolvedTemporary, { recursive: true });
  }
}

function digest(path) {
  const hash = createHash('sha256');
  let bytes = 0;
  const directory = lstatSync(path).isDirectory();
  function visit(current) {
    const stat = lstatSync(current);
    const name = relative(path, current).split('\\').join('/');
    if (stat.isSymbolicLink()) hash.update(`link\0${name}\0${readlinkSync(current)}\0`);
    else if (stat.isDirectory()) {
      for (const child of readdirSync(current).sort()) visit(join(current, child));
    } else if (stat.isFile()) {
      if (directory) hash.update(`file\0${name}\0${stat.mode & 0o777}\0${stat.size}\0`);
      hash.update(readFileSync(current));
      bytes += stat.size;
    } else throw new Error(`Unsupported artifact entry: ${current}`);
  }
  visit(path);
  return { sha256: hash.digest('hex'), bytes, kind: directory ? 'app' : 'file' };
}

export function stageFiles(entries) {
  mkdirSync(OUTPUT, { recursive: true });
  const lock = join(OUTPUT, '.staging-lock');
  const deadline = Date.now() + 10000;
  while (true) {
    try { mkdirSync(lock); break; }
    catch (error) {
      if (error.code !== 'EEXIST') throw error;
      if (Date.now() >= deadline) throw new Error('Another release collector is running; inspect releases/.staging-lock if it was interrupted');
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 50);
    }
  }
  try { stageFilesLocked(entries); }
  finally { rmSync(lock, { recursive: true }); }
}

function stageFilesLocked(entries) {
  const manifest = existsSync(MANIFEST) ? JSON.parse(readFileSync(MANIFEST, 'utf8')) : { schema: 1, artifacts: [] };
  for (const entry of entries) {
    const source = resolve(ROOT, entry.source);
    if (!existsSync(source)) continue;
    const name = entry.name || basename(source);
    if (name !== basename(name) || ['.', '..', 'manifest.json', 'README.md', 'SHA256SUMS.txt'].includes(name)) throw new Error('Invalid release filename');
    const expected = digest(source);
    const destination = join(OUTPUT, name);
    const temporary = join(OUTPUT, `.${name}.staging-${process.pid}${name.endsWith('.app') ? '.app' : ''}`);
    const previous = join(OUTPUT, `.${name}.previous-${process.pid}`);
    if (existsSync(temporary) || existsSync(previous)) throw new Error('A previous staging operation needs inspection');
    if (source !== destination) {
      cpSync(source, temporary, { recursive: true, dereference: false, verbatimSymlinks: true, preserveTimestamps: true });
      try {
        const copied = digest(temporary);
        if (copied.sha256 !== expected.sha256 || copied.bytes !== expected.bytes) throw new Error(`Copy verification failed: ${name}`);
        if (name.endsWith('.app') && process.platform === 'darwin') {
          const check = spawnSync('codesign', ['--verify', '--deep', '--strict', temporary], { encoding: 'utf8', timeout: 30000 });
          if (check.error || check.status !== 0) throw new Error(`App signature verification failed: ${name}`);
        }
        if (existsSync(destination)) {
          const managed = manifest.artifacts.some((artifact) => artifact.name === name);
          if (!managed && digest(destination).sha256 !== expected.sha256) throw new Error(`Unmanaged release already exists: ${name}`);
          renameSync(destination, previous);
        }
        try { renameSync(temporary, destination); }
        catch (error) { if (existsSync(previous)) renameSync(previous, destination); throw error; }
        if (existsSync(previous)) rmSync(previous, { recursive: true });
      } finally {
        if (existsSync(temporary)) rmSync(temporary, { recursive: true });
      }
    }
    manifest.artifacts = manifest.artifacts.filter((artifact) => artifact.name !== name);
    manifest.artifacts.push({ name, source: relative(ROOT, source).split('\\').join('/'), ...expected });
    console.log(`releases/${name}`);
  }
  manifest.artifacts.sort((a, b) => a.name.localeCompare(b.name));
  manifest.artifacts = manifest.artifacts.filter((artifact) => existsSync(join(OUTPUT, artifact.name)));
  const write = (name, text) => {
    const temporary = join(OUTPUT, `.${name}.tmp-${process.pid}`);
    writeFileSync(temporary, text);
    renameSync(temporary, join(OUTPUT, name));
  };
  write('manifest.json', `${JSON.stringify(manifest, null, 2)}\n`);
  write('SHA256SUMS.txt', manifest.artifacts.filter((a) => a.kind === 'file').map((a) => `${a.sha256}  ${a.name}\n`).join(''));
  write('README.md', '# Build releases\n\nDistributable builds are collected directly in this git-ignored folder. Run `pnpm release:collect` to collect existing builds; release build commands also stage their outputs here.\n\n' + manifest.artifacts.map((a) => `- [${a.name}](${encodeURI(a.name)})\n`).join('') + '\n`manifest.json` records source paths, sizes and SHA256 hashes. App hashes cover the complete bundle tree; `SHA256SUMS.txt` covers files. Check the signing and notarization status of each artifact before distributing it.\n');
}

export function stageBuild(kind, args = [], env = process.env) {
  if (!['all', 'android', 'desktop-mygo', 'desktop-mygo-release'].includes(kind)) throw new Error(`Unknown release kind: ${kind}`);
  const entries = [];
  const add = (source, name) => { if (existsSync(source)) entries.push({ source, name }); };
  if (kind === 'android' || kind === 'all') {
    const folder = join(ROOT, 'apps/android/app/build/outputs/apk/release');
    const metadata = join(folder, 'output-metadata.json');
    if (existsSync(metadata)) {
      const output = JSON.parse(readFileSync(metadata, 'utf8'));
      if (output.applicationId === 'org.dringg.phone' && output.variantName === 'release') {
        for (const apk of output.elements) {
          const abi = apk.filters?.find((filter) => filter.filterType === 'ABI')?.value || 'arm64-v8a';
          const unsigned = apk.outputFile.includes('-unsigned') ? '-unsigned' : '';
          add(join(folder, apk.outputFile), `DringgPhone-${apk.versionName}-${abi}${unsigned}-release.apk`);
        }
      }
    }
  }
  if (kind === 'desktop-mygo' || kind === 'all') {
    for (const entry of mygoReleaseEntries(ROOT, args, env, kind === 'all')) {
      if (entry.name.includes('-macos-')) {
        try { verifyMygoMacPackage(entry.source); }
        catch (error) {
          if (kind !== 'all') throw error;
          console.warn(`Skipping ${entry.name}: ${error.message}`);
          continue;
        }
      }
      entries.push(entry);
    }
  }
  if (kind === 'desktop-mygo-release' || kind === 'all') {
    entries.push(...mygoStandaloneEntries(ROOT, args, env, kind === 'all'));
  }
  stageFiles(entries);
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    const args = process.argv.slice(2);
    if (args.some((arg) => arg === '--file' || arg.startsWith('--file='))) {
      const source = option(args, '--file');
      if (!source) throw new Error('--file requires a path');
      const resolved = resolve(ROOT, source);
      if (!existsSync(resolved)) throw new Error(`File not found: ${source}`);
      stageFiles([{ source, name: option(args, '--name') }]);
    } else {
      const kind = option(args, '--kind') || 'all';
      stageBuild(kind, kind === 'desktop-mygo' || kind === 'desktop-mygo-release' ? args : []);
    }
  } catch (error) { console.error(error.message); process.exitCode = 1; }
}
