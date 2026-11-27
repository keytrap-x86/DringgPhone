#!/usr/bin/env node
import { createHash } from 'node:crypto';
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, readdirSync, lstatSync, readlinkSync, cpSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { basename, dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const OUTPUT = join(ROOT, 'releases');
const MANIFEST = join(OUTPUT, 'manifest.json');
const version = (file) => JSON.parse(readFileSync(join(ROOT, file), 'utf8')).version;
const option = (args, key) => {
  const at = args.indexOf(key);
  return at >= 0 ? args[at + 1] : args.find((arg) => arg.startsWith(`${key}=`))?.slice(key.length + 1);
};
const targetInfo = (target) => ({
  os: target ? target.includes('windows') ? 'windows' : target.includes('apple') ? 'macos' : 'linux' : process.platform === 'darwin' ? 'macos' : process.platform === 'win32' ? 'windows' : 'linux',
  arch: target ? target.startsWith('aarch64') ? 'arm64' : target.startsWith('x86_64') ? 'x64' : target.split('-')[0] : process.arch,
});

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
  write('README.md', '# Build releases\n\nDistributable builds are collected directly in this git-ignored folder. Run `pnpm release:collect` to collect existing builds; release build commands also stage their outputs here.\n\n' + manifest.artifacts.map((a) => `- [${a.name}](${encodeURI(a.name)})\n`).join('') + '\n`manifest.json` records source paths, sizes and SHA256 hashes. App hashes cover the complete bundle tree; `SHA256SUMS.txt` covers files. Windows binaries are unsigned; iOS archives are unsigned. See `../docs/TEST_REPORT.md` for executed validation and runtime limits.\n');
}

export function stageBuild(kind, args = [], env = process.env) {
  const entries = [];
  const add = (source, name) => { if (existsSync(source)) entries.push({ source, name }); };
  if (kind === 'all') {
    const legacy = join(ROOT, 'build/releases');
    function collect(folder) {
      if (!existsSync(folder)) return;
      for (const item of readdirSync(folder, { withFileTypes: true })) {
        const path = join(folder, item.name);
        if (item.isFile() && /\.(?:apk|exe|zip|tar\.gz|dmg|deb|msi|AppImage)$/.test(item.name)) {
          let name = item.name;
          if (/^DringgPhone-[\d.]+\.exe$/.test(name)) name = name.replace('DringgPhone-', 'DringgPhone-Tauri-').replace('.exe', '-windows-x64.exe');
          if (/^DringgPhone-GPUI-[\d.]+-x64\.exe$/.test(name)) name = name.replace('-x64.exe', '-windows-x64.exe');
          if (/^DringgPhone-Tauri-[\d.]+-x64-setup\.exe$/.test(name)) name = name.replace('-x64-setup.exe', '-windows-x64-setup.exe');
          add(path, name);
        }
      }
    }
    for (const folder of ['', 'windows-x64', 'windows-x64/gpui', 'linux-arm64']) collect(join(legacy, folder));
  }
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
  if (kind === 'macos' || kind === 'all') {
    const folder = resolve(ROOT, kind === 'macos' ? args[0] || env.DRINGG_BUNDLE_OUT || 'build/macos-app' : 'build/macos-app');
    const name = kind === 'macos' && env.DRINGG_BUNDLE_ID && env.DRINGG_BUNDLE_ID !== 'org.dringg.phone' ? 'DringgPhone-dev.app' : 'DringgPhone.app';
    add(join(folder, 'DringgPhone.app'), name);
  }
  for (const app of kind === 'all' ? ['desktop', 'tauri'] : [kind]) {
    if (!['desktop', 'tauri'].includes(app)) continue;
    const base = app === 'desktop' ? 'apps/desktop' : 'apps/tauri/src-tauri';
    const target = option(args, '--target');
    const custom = app === 'desktop' ? option(args, '--target-dir') || env.CARGO_TARGET_DIR : env.CARGO_TARGET_DIR;
    const build = custom ? resolve(ROOT, base, custom) : join(ROOT, 'build', app === 'desktop' ? 'desktop' : 'tauri');
    const targets = kind === 'all' ? [undefined, 'x86_64-pc-windows-msvc', 'aarch64-unknown-linux-gnu'] : [target];
    for (const triple of targets) {
      const info = targetInfo(triple);
      const profile = args.includes('--debug') ? 'debug' : 'release';
      const folder = join(build, triple || '', profile);
      const label = app === 'desktop' ? 'GPUI' : 'Tauri';
      const appVersion = app === 'desktop' ? readFileSync(join(ROOT, 'apps/desktop/Cargo.toml'), 'utf8').match(/^version\s*=\s*"([^"]+)"/m)[1] : version('apps/tauri/src-tauri/tauri.conf.json');
      const suffix = profile === 'debug' ? '-debug' : '';
      const executable = `${app === 'desktop' ? 'dringg-desktop' : 'dringg-phone-tauri'}${info.os === 'windows' ? '.exe' : ''}`;
      add(join(folder, executable), `DringgPhone-${label}-${appVersion}-${info.os}-${info.arch}${suffix}${info.os === 'windows' ? '.exe' : ''}`);
      if (app === 'tauri' && !args.includes('--no-bundle')) {
        add(join(folder, 'bundle/macos/Dringg Phone.app'), `DringgPhone-Tauri${suffix}.app`);
        const installers = join(folder, 'bundle/nsis');
        if (existsSync(installers)) for (const name of readdirSync(installers).filter((name) => name.endsWith('.exe') && name.includes(appVersion))) add(join(installers, name), `DringgPhone-Tauri-${appVersion}-${info.os}-${info.arch}${suffix}-setup.exe`);
      }
    }
  }
  stageFiles(entries);
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    const args = process.argv.slice(2);
    if (args.includes('--file')) stageFiles([{ source: option(args, '--file'), name: option(args, '--name') }]);
    else stageBuild(option(args, '--kind') || 'all');
  } catch (error) { console.error(error.message); process.exitCode = 1; }
}
