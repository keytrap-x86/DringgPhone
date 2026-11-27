#!/usr/bin/env python3
"""Verify and stage a single-file Tauri Windows release without application DLLs."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess

ROOT = Path(__file__).resolve().parents[1]
SYSTEM_DLLS = {
    "advapi32.dll", "avrt.dll", "bcrypt.dll", "bcryptprimitives.dll", "cfgmgr32.dll",
    "combase.dll", "comctl32.dll", "comdlg32.dll", "crypt32.dll", "d3d11.dll",
    "dcomp.dll", "dnsapi.dll", "dwmapi.dll", "dxgi.dll", "gdi32.dll", "hid.dll",
    "imm32.dll", "iphlpapi.dll", "kernel32.dll", "msimg32.dll", "mswsock.dll",
    "ncrypt.dll", "netapi32.dll", "normaliz.dll", "ntdll.dll", "ole32.dll",
    "oleaut32.dll", "powrprof.dll", "propsys.dll", "psapi.dll", "rpcrt4.dll",
    "secur32.dll", "setupapi.dll", "shell32.dll", "shlwapi.dll", "user32.dll",
    "userenv.dll", "usp10.dll", "uxtheme.dll", "version.dll", "winhttp.dll",
    "wininet.dll", "winmm.dll", "winspool.drv", "wintrust.dll", "wldap32.dll",
    "ws2_32.dll", "wtsapi32.dll",
}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", nargs="?", type=Path,
                        default=ROOT / "build/tauri/x86_64-pc-windows-msvc/release/dringg-phone-tauri.exe")
    args = parser.parse_args()
    readobj = os.environ.get("LLVM_READOBJ", "/opt/homebrew/opt/llvm/bin/llvm-readobj")
    inspection = subprocess.check_output([readobj, "--file-headers", "--coff-imports", str(args.binary)], text=True)
    if "IMAGE_FILE_MACHINE_AMD64" not in inspection or "IMAGE_SUBSYSTEM_WINDOWS_GUI" not in inspection:
        raise SystemExit("Expected a Windows x64 GUI application")
    imports = sorted(set(re.findall(r"^  Name: (.+)$", inspection, re.MULTILINE)))
    if not imports:
        raise SystemExit("No import table was found")
    rejected = []
    for name in imports:
        lower = name.lower()
        if lower.startswith("api-ms-win-crt-") or re.match(r"(?:msvcp|vcruntime|vccorlib|concrt|vcamp|vcomp|ucrtbase)", lower):
            rejected.append(name)
        elif lower not in SYSTEM_DLLS and not lower.startswith(("api-ms-win-", "ext-ms-win-")):
            rejected.append(name)
    if rejected:
        raise SystemExit("Application DLL dependencies remain: " + ", ".join(rejected))
    version = json.loads((ROOT / "apps/tauri/src-tauri/tauri.conf.json").read_text())["version"]
    output = ROOT / "build/releases/windows-x64"
    output.mkdir(parents=True, exist_ok=True)
    destination = output / f"DringgPhone-{version}.exe"
    temporary = destination.with_suffix(".exe.tmp")
    shutil.copy2(args.binary, temporary)
    digest = hashlib.sha256(temporary.read_bytes()).hexdigest()
    temporary.replace(destination)
    report = {
        "version": version, "target": "x86_64-pc-windows-msvc", "guiSubsystem": True,
        "executable": destination.name, "bytes": destination.stat().st_size, "sha256": digest,
        "imports": imports, "nonSystemDllImports": [], "nativeLibrariesAndCrtStatic": True,
        "webView2RuntimeRequired": True, "authenticodeSigned": False, "windowsRuntimeExecuted": False,
    }
    (output / "verification.json").write_text(json.dumps(report, indent=2) + "\n")
    (output / "SHA256SUMS.txt").write_text(digest + "  " + destination.name + "\n")
    subprocess.run(["node", str(ROOT / "scripts/stage-releases.mjs"), "--file", str(destination),
                    "--name", f"DringgPhone-Tauri-{version}-windows-x64.exe"], check=True, stdout=subprocess.DEVNULL)
    print(json.dumps(report, indent=2))


if __name__ == "__main__":
    main()
