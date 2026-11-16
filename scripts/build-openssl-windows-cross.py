#!/usr/bin/env python3
"""Build the pinned OpenSSL as static MSVC-ABI x64 libraries from a Unix host."""
import hashlib
import os
from pathlib import Path
import shlex
import shutil
import subprocess

ROOT = Path(__file__).resolve().parents[1]
CRT = os.environ.get("DRINGG_WINDOWS_CRT", "static")
if CRT not in ("static", "dynamic"):
    raise SystemExit("DRINGG_WINDOWS_CRT must be static or dynamic")
SUFFIX = "-static" if CRT == "static" else ""
BUILD = ROOT / ("build/windows-cross/openssl" + SUFFIX)
PREFIX = ROOT / ("third_party/install/windows-cross-x64" + SUFFIX)
SDK = ROOT / "build/windows-tools/xwin/xwin"
LLVM = Path(os.environ.get("DRINGG_LLVM_BIN", "/opt/homebrew/opt/llvm/bin"))


def run(args, cwd=None, env=None):
    print("+", shlex.join(map(str, args)), flush=True)
    subprocess.run(list(map(str, args)), cwd=cwd, env=env, check=True)


def main():
    version = next(line.split("=", 1)[1] for line in
                   (ROOT / "third_party/openssl.version").read_text().splitlines()
                   if line.startswith("OPENSSL_VERSION="))
    archive = ROOT / f".deps/openssl-{version}.tar.gz"
    expected = (ROOT / "third_party/openssl.sha256").read_text().strip()
    if hashlib.sha256(archive.read_bytes()).hexdigest() != expected:
        raise SystemExit("OpenSSL archive checksum mismatch")
    if not (SDK / "sdk/include/ucrt/stdio.h").exists():
        raise SystemExit("Prepare the cargo-xwin SDK before building OpenSSL")
    BUILD.mkdir(parents=True, exist_ok=True)
    source = BUILD / f"openssl-{version}"
    if not source.exists():
        run(["tar", "-xf", archive, "-C", BUILD])
    includes = [SDK / "crt/include"] + [SDK / f"sdk/include/{part}"
                                        for part in ("ucrt", "um", "shared", "winrt")]
    compiler = BUILD / "clang-windows"
    runtime = "static" if CRT == "static" else "dll"
    flags = ["--target=x86_64-pc-windows-msvc", f"-fms-runtime-lib={runtime}"]
    for include in includes:
        flags += ["-isystem", str(include)]
    compiler.write_text("#!/bin/sh\nexec " + shlex.join([str(LLVM / "clang"), *flags]) + ' "$@"\n')
    compiler.chmod(0o755)
    config = BUILD / "windows-clang.conf"
    # Use OpenSSL's Unix make generator while clang emits MSVC COFF and the selected CRT.
    config.write_text('''my %targets = (
    "dringg-windows-clang" => {
        inherit_from => [ "mingw64" ],
        sys_id => "WIN32",
        CC => $ENV{DRINGG_OPENSSL_CC},
        AR => $ENV{DRINGG_OPENSSL_AR},
        RANLIB => $ENV{DRINGG_OPENSSL_RANLIB},
        cppflags => add("-D_CRT_SECURE_NO_WARNINGS -D_WINSOCK_DEPRECATED_NO_WARNINGS"),
    },
);
''')
    env = dict(os.environ,
               DRINGG_OPENSSL_CC=str(compiler),
               DRINGG_OPENSSL_AR=str(LLVM / "llvm-ar"),
               DRINGG_OPENSSL_RANLIB=str(LLVM / "llvm-ranlib"))
    run(["perl", "Configure", f"--config={config}", "dringg-windows-clang",
         "no-shared", "no-tests", "no-apps", "no-docs", "no-module", "no-legacy", "no-dso", "no-asm",
         f"--prefix={PREFIX}", "--openssldir=C:/Program Files/Common Files/SSL"], source, env)
    run(["make", "-j8", "build_libs", "OPENSSLDIR=C:/Program Files/Common Files/SSL",
         "ENGINESDIR=C:/Program Files/Common Files/SSL/engines",
         "MODULESDIR=C:/Program Files/Common Files/SSL/modules"], source, env)
    include_dir = PREFIX / "include/openssl"
    library_dir = PREFIX / "lib"
    include_dir.mkdir(parents=True, exist_ok=True)
    library_dir.mkdir(parents=True, exist_ok=True)
    for header in (source / "include/openssl").glob("*.h"):
        shutil.copy2(header, include_dir / header.name)
    for name in ("ssl", "crypto"):
        shutil.copy2(source / f"lib{name}.a", library_dir / f"lib{name}.lib")
    print(f"OpenSSL {version}: {library_dir}", flush=True)


if __name__ == "__main__":
    main()
