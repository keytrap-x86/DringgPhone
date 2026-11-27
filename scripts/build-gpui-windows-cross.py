#!/usr/bin/env python3
"""Build the pinned GPUI Windows release using genuine precompiled FXC shaders.

The upstream Windows build script only runs FXC on a Windows host. This helper
uses a private source snapshot and a build-script-only override; the repository
lockfile, installed crate cache and other platform artifacts remain untouched.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import importlib.util
import tarfile

ROOT = Path(__file__).resolve().parents[1]
WORK = ROOT / "build/windows-cross/gpui"
MODULES = ["quad", "shadow", "path_rasterization", "path_sprite", "underline",
           "monochrome_sprite", "subpixel_sprite", "polychrome_sprite"]


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def registry_source():
    registry = Path(os.environ.get("CARGO_HOME", str(Path.home() / ".cargo"))) / "registry/src"
    matches = list(registry.glob("*/gpui-pre-windows-0.3.12"))
    if len(matches) != 1:
        raise SystemExit("Expected exactly one installed gpui-pre-windows 0.3.12 source")
    source = matches[0]
    locked = re.search(r'name = "gpui-pre-windows"\nversion = "0\.3\.12"\nsource = [^\n]+\nchecksum = "([^"]+)"',
                       (ROOT / "apps/desktop/Cargo.lock").read_text())
    archive = registry.parent / "cache" / source.parent.name / "gpui-pre-windows-0.3.12.crate"
    if not locked or not archive.is_file() or digest(archive) != locked[1]:
        raise SystemExit("GPUI Windows package does not match the repository lockfile")
    with tarfile.open(archive) as package:
        for member in package.getmembers():
            if not member.isfile():
                continue
            relative = Path(member.name).relative_to("gpui-pre-windows-0.3.12")
            expected = hashlib.sha256(package.extractfile(member).read()).hexdigest()
            if digest(source / relative) != expected:
                raise SystemExit(f"Installed GPUI source was modified: {relative}")
    return source


def validate_shaders(source, shaders, manifest_path):
    manifest = json.loads(manifest_path.read_text())
    for name in ["shaders.hlsl", "alpha_correction.hlsl"]:
        if manifest["sourceFiles"][name] != digest(source / "src" / name):
            raise SystemExit(f"Shader source changed: {name}; recompile with FXC")
    if manifest["shaderFileSha256"] != digest(shaders):
        raise SystemExit("Compiled shader binding checksum mismatch")
    text = shaders.read_text()
    arrays = dict(re.findall(r"const\s+(\w+)\s*:\s*&\[u8\]\s*=\s*&\[(.*?)\];", text, re.S))
    checked = []
    expected = {f"{module.upper()}_{stage}_BYTES" for module in MODULES for stage in ["VERTEX", "FRAGMENT"]}
    if set(arrays) != expected:
        raise SystemExit("Expected all sixteen pinned GPUI shader entry points")
    for name, tokens in arrays.items():
        values = [int(token.strip(), 0) for token in tokens.split(",") if token.strip()]
        data = bytes(values)
        if data[:4] != b"DXBC" or len(data) < 36:
            raise SystemExit(f"Not authentic Direct3D bytecode: {name}")
        size, count = struct.unpack_from("<II", data, 24)
        if size != len(data) or count < 1 or 32 + count * 4 > len(data):
            raise SystemExit(f"Invalid DXBC container: {name}")
        shader_version = None
        for offset in struct.unpack_from(f"<{count}I", data, 32):
            if offset + 8 > len(data):
                raise SystemExit(f"Invalid DXBC chunk offset: {name}")
            chunk_size, = struct.unpack_from("<I", data, offset + 4)
            if offset + 8 + chunk_size > len(data):
                raise SystemExit(f"Truncated DXBC chunk: {name}")
            if data[offset:offset + 4] in [b"SHDR", b"SHEX"]:
                shader_version, = struct.unpack_from("<I", data, offset + 8)
        expected_version = (1 << 16 if "_VERTEX_" in name else 0) | 0x41
        if shader_version != expected_version:
            raise SystemExit(f"Expected Shader Model 4.1 with matching stage: {name}")
        checked.append({"name": name, "bytes": len(data), "sha256": hashlib.sha256(data).hexdigest()})
    return manifest, checked


def snapshot_sources():
    shadow = WORK / "workspace"
    if shadow.exists():
        shutil.rmtree(shadow)
    inventory = {}
    for relative in ["apps/desktop", "bindings/rust", "core/include"]:
        source = ROOT / relative
        destination = shadow / relative
        shutil.copytree(source, destination,
                        ignore=shutil.ignore_patterns(".git", "target", ".build"))
        for path in destination.rglob("*"):
            if path.is_file():
                inventory[str(path.relative_to(shadow))] = digest(path)
    for asset in [Path("assets/icons/app-icon.ico"), Path("assets/icons/app-icon-256.png"), Path("assets/audio/ringtone.wav")]:
        (shadow / asset).parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(ROOT / asset, shadow / asset)
        inventory[str(asset)] = digest(ROOT / asset)
    return shadow, inventory


def prepare_vendor(source, shaders):
    vendor = WORK / "gpui-pre-windows-0.3.12"
    if vendor.exists():
        shutil.rmtree(vendor)
    shutil.copytree(source, vendor)
    shutil.copy2(shaders, vendor / "dringg-fxc-shaders.rs")
    (vendor / "build.rs").write_text('''use std::{env, fs, path::PathBuf};

fn main() {
    println!("cargo:rerun-if-changed=build.rs");
    println!("cargo:rerun-if-changed=dringg-fxc-shaders.rs");
    if env::var("CARGO_CFG_TARGET_OS").as_deref() == Ok("windows") {
        let out = PathBuf::from(env::var_os("OUT_DIR").expect("Cargo output directory"));
        fs::write(out.join("shaders_bytes.rs"), include_bytes!("dringg-fxc-shaders.rs"))
            .expect("write verified FXC shader bindings");
    }
}
''')
    return vendor


def stage_release(binary, shaders, inputs):
    verifier = importlib.util.spec_from_file_location("tauri_import_policy", ROOT / "scripts/verify-windows-standalone.py")
    policy = importlib.util.module_from_spec(verifier)
    verifier.loader.exec_module(policy)
    allowed = policy.SYSTEM_DLLS | {"dwrite.dll", "d2d1.dll", "d3dcompiler_47.dll", "gdiplus.dll", "icuuc.dll", "uiautomationcore.dll"}
    output = subprocess.check_output(["/opt/homebrew/opt/llvm/bin/llvm-readobj", "--file-headers", "--coff-imports", str(binary)], text=True)
    if "IMAGE_FILE_MACHINE_AMD64" not in output or "IMAGE_SUBSYSTEM_WINDOWS_GUI" not in output:
        raise SystemExit("Expected a Windows x64 GUI executable")
    imports = sorted(set(re.findall(r"^  Name: (.+)$", output, re.M)))
    if not imports:
        raise SystemExit("No Windows DLL import table found")
    for library in imports:
        name = library.lower()
        if name.startswith("api-ms-win-crt-") or re.match(r"(?:msvcp|vcruntime|vccorlib|concrt|vcamp|vcomp|ucrtbase)", name):
            raise SystemExit(f"Dynamic Visual C++ runtime dependency: {library}")
        if name not in allowed and not name.startswith(("api-ms-win-", "ext-ms-win-")):
            raise SystemExit(f"Non-system DLL dependency: {library}")
    data = binary.read_bytes()
    embedded = []
    arrays = re.findall(r"const\s+(\w+)\s*:\s*&\[u8\]\s*=\s*&\[(.*?)\];", shaders.read_text(), re.S)
    for name, tokens in arrays:
        code = bytes(int(token.strip(), 0) for token in tokens.split(",") if token.strip())
        offset = data.find(code)
        if offset < 0:
            raise SystemExit(f"Compiled shader missing from final executable: {name}")
        embedded.append({"name": name, "bytes": len(code), "offset": offset, "sha256": hashlib.sha256(code).hexdigest()})
    pe_offset, = struct.unpack_from("<I", data, 0x3c)
    certificate_offset, certificate_size = struct.unpack_from("<II", data, pe_offset + 24 + 112 + 4 * 8)
    if certificate_offset or certificate_size:
        raise SystemExit("Unexpected distribution signature; this build must remain unsigned")
    version = re.search(r'^version\s*=\s*"([^"]+)"', (ROOT / "apps/desktop/Cargo.toml").read_text(), re.M)[1]
    destination_dir = ROOT / "build/releases/windows-x64/gpui"
    destination_dir.mkdir(parents=True, exist_ok=True)
    destination = destination_dir / f"DringgPhone-GPUI-{version}-x64.exe"
    temporary = destination.with_suffix(".exe.tmp")
    shutil.copy2(binary, temporary)
    executable_hash = digest(temporary)
    temporary.replace(destination)
    report = {"application": "GPUI", "version": version, "target": "x86_64-pc-windows-msvc", "guiSubsystem": True,
              "executable": destination.name, "bytes": destination.stat().st_size, "sha256": executable_hash,
              "imports": imports, "nonSystemDllImports": [], "nativeLibrariesAndCrtStatic": True,
              "authenticodeSigned": False, "windowsRuntimeExecuted": False, "embeddedShaders": embedded,
              "systemImportReferences": [
                  "https://learn.microsoft.com/en-us/windows/win32/intl/international-components-for-unicode--icu-",
                  "https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-uiautomationoverview",
                  "https://learn.microsoft.com/en-us/windows/win32/api/gdiplusinit/nf-gdiplusinit-gdiplusstartup",
              ],
              "buildInputsSha256": digest(inputs), "buildInputs": str(inputs.relative_to(ROOT))}
    (destination_dir / "verification.json").write_text(json.dumps(report, indent=2) + "\n")
    (destination_dir / "SHA256SUMS.txt").write_text(executable_hash + "  " + destination.name + "\n")
    (destination_dir / "pe-inspection.txt").write_text(output)
    subprocess.run(["node", str(ROOT / "scripts/stage-releases.mjs"), "--file", str(destination),
                    "--name", f"DringgPhone-GPUI-{version}-windows-x64.exe"], check=True, stdout=subprocess.DEVNULL)
    print(json.dumps(report, indent=2))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--shaders", type=Path, default=ROOT / "build/windows-cross/gpui-shaders/shaders_bytes.rs")
    parser.add_argument("--shader-manifest", type=Path, default=ROOT / "build/windows-cross/gpui-shaders/manifest.json")
    parser.add_argument("--prepare-only", action="store_true")
    args = parser.parse_args()
    source = registry_source()
    provenance, shaders = validate_shaders(source, args.shaders, args.shader_manifest)
    WORK.mkdir(parents=True, exist_ok=True)
    shadow, inventory = snapshot_sources()
    vendor = prepare_vendor(source, args.shaders)
    core = Path(os.environ.get("DRINGG_CORE_LIB_DIR", str(ROOT / "build/windows-cross/native-static")))
    if not (core / "DringgCore.lib").is_file():
        raise SystemExit("Build the Windows static native core first")
    environment = os.environ.copy()
    environment.update({
        "PATH": f'{ROOT / "build/windows-tools/venv/bin"}:/opt/homebrew/opt/llvm/bin:/opt/homebrew/opt/lld/bin:/opt/homebrew/opt/rustup/bin:' + environment.get("PATH", ""),
        "XWIN_CACHE_DIR": str(ROOT / "build/windows-tools/xwin"),
        "XWIN_ARCH": "x86_64", "DRINGG_CORE_LIB_DIR": str(core),
        "CARGO_TARGET_DIR": str(ROOT / "build/desktop"),
        "RUSTFLAGS": "-C target-feature=+crt-static", "RC": "/opt/homebrew/opt/llvm/bin/llvm-rc",
    })
    patch = f"patch.crates-io.gpui-pre-windows.path={json.dumps(str(vendor))}"
    command = [str(ROOT / "build/windows-tools/venv/bin/cargo-xwin"), "build", "--release", "--offline",
               "-p", "dringg-app-ui", "--target", "x86_64-pc-windows-msvc", "--config", patch]
    report = {"target": "x86_64-pc-windows-msvc", "originalLockfileSha256": digest(ROOT / "apps/desktop/Cargo.lock"),
              "upstreamBuildScriptSha256": digest(source / "build.rs"), "sourceFiles": inventory,
              "shaderProvenance": provenance, "shaders": shaders, "coreArchiveSha256": digest(core / "DringgCore.lib"),
              "command": command, "cwd": str(shadow / "apps/desktop"), "windowsRuntimeExecuted": False}
    (WORK / "build-inputs.json").write_text(json.dumps(report, indent=2) + "\n")
    if args.prepare_only:
        print("Prepared Windows GPUI source snapshot and verified all sixteen FXC shaders")
        return
    subprocess.run(command, cwd=shadow / "apps/desktop", env=environment, check=True)
    if digest(ROOT / "apps/desktop/Cargo.lock") != report["originalLockfileSha256"]:
        raise SystemExit("Original Cargo lockfile changed during build")
    stage_release(ROOT / "build/desktop/x86_64-pc-windows-msvc/release/dringg-desktop.exe", args.shaders, WORK / "build-inputs.json")


if __name__ == "__main__":
    main()
