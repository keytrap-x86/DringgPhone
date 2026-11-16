#!/usr/bin/env python3
"""Build pinned Windows x64 Opus/SQLite; DRINGG_WINDOWS_CRT=static selects /MT."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import tarfile
import zipfile

ROOT = Path(__file__).resolve().parent.parent
CRT_VARIANT = os.environ.get("DRINGG_WINDOWS_CRT", "static")
STATIC_CRT = CRT_VARIANT == "static"
WORK = ROOT / ("build/windows-cross/media-static" if STATIC_CRT else "build/windows-cross/media")
PREFIX = ROOT / ("third_party/install/windows-cross-x64-static" if STATIC_CRT else "third_party/install/windows-cross-x64")
ENV_FILE = ROOT / "build/windows-tools/xwin-env.txt"
TARGET = "x86_64-pc-windows-msvc"


def run(arguments, env, cwd=ROOT):
    arguments = [str(value) for value in arguments]
    print("+ " + shlex.join(arguments), flush=True)
    subprocess.run(arguments, cwd=cwd, env=env, check=True)


def environment():
    env = os.environ.copy()
    for line in ENV_FILE.read_text().splitlines():
        parts = shlex.split(line.rstrip().removesuffix(";"))
        if not parts or parts[0] != "export":
            continue
        name, value = parts[1].split("=", 1)
        env[name] = value
    for tool in ("clang-cl", "llvm-lib", "llvm-nm", "llvm-readobj", "lld-link", "cmake", "ninja"):
        if not shutil.which(tool, path=env.get("PATH")):
            raise RuntimeError("Missing cross-build tool: " + tool)
    return env


def source(archive_name, checksum_name, directory):
    archive = ROOT / ".deps" / archive_name
    expected = (ROOT / "third_party" / checksum_name).read_text().split()[0]
    actual = hashlib.sha256(archive.read_bytes()).hexdigest()
    if actual != expected:
        raise RuntimeError("Source checksum mismatch: " + archive_name)
    print("SHA256 verified: " + archive_name + " " + actual, flush=True)
    destination = WORK / "source"
    destination.mkdir(parents=True, exist_ok=True)
    extracted = destination / directory
    stamp = extracted / ".dringg-source-sha256"
    if stamp.exists():
        if stamp.read_text().strip() != actual:
            raise RuntimeError("Existing source tree has a different checksum: " + str(extracted))
        return extracted
    if extracted.exists():
        raise RuntimeError("Refusing to overwrite an unmarked source tree: " + str(extracted))

    def check_path(name):
        resolved = (destination / name).resolve()
        if destination.resolve() not in resolved.parents:
            raise RuntimeError("Unsafe source archive path: " + name)

    if archive_name.endswith(".zip"):
        with zipfile.ZipFile(archive) as package:
            for item in package.infolist():
                check_path(item.filename)
                if (item.external_attr >> 16) & 0o170000 == 0o120000:
                    raise RuntimeError("Source archive contains a symbolic link")
            package.extractall(destination)
    else:
        with tarfile.open(archive) as package:
            for item in package.getmembers():
                check_path(item.name)
                if not item.isfile() and not item.isdir():
                    raise RuntimeError("Source archive contains a non-regular entry: " + item.name)
            package.extractall(destination)
    stamp.write_text(actual + "\n")
    return extracted


def audit(name, symbol, env):
    library = PREFIX / "lib" / (name + ".lib")
    headers = subprocess.check_output(["llvm-readobj", "--file-headers", "--coff-directives", str(library)], env=env, text=True)
    (WORK / (name + "-coff-audit.txt")).write_text(headers)
    formats = re.findall(r"^Format: (.+)$", headers, re.MULTILINE)
    if not formats or any(value != "COFF-x86-64" for value in formats):
        raise RuntimeError("Archive contains a non-AMD64 COFF member: " + str(library))
    directives = re.findall(r"Directive\(s\): (.+)$", headers, re.MULTILINE)
    expected = "libcmt" if STATIC_CRT else "msvcrt"
    forbidden = {"msvcrt", "msvcrtd", "libcmtd"} if STATIC_CRT else {"libcmt", "libcmtd", "msvcrtd"}
    for directive in directives:
        libraries = {value.lower().removesuffix(".lib") for value in
                     re.findall(r'/DEFAULTLIB:"?([^\s"]+)', directive, re.I)}
        if expected not in libraries or forbidden.intersection(libraries):
            raise RuntimeError("Archive has incompatible or missing release CRT directives: " + str(library))
    if not directives:
        raise RuntimeError("Archive has no release CRT directives: " + str(library))
    symbols = subprocess.check_output(["llvm-nm", "--defined-only", str(library)], env=env, text=True)
    (WORK / (name + "-symbols.txt")).write_text(symbols)
    if not re.search(r"\b" + re.escape(symbol) + r"$", symbols, re.MULTILINE):
        raise RuntimeError("Missing public API symbol: " + symbol)
    print("VALIDATED {}: {} bytes, {} AMD64 COFF members, {} release CRT, symbol {}".format(
        library, library.stat().st_size, len(formats), CRT_VARIANT, symbol), flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--jobs", type=int, default=4)
    options = parser.parse_args()
    if options.jobs < 1:
        parser.error("--jobs must be positive")
    if CRT_VARIANT not in ("dynamic", "static"):
        parser.error("DRINGG_WINDOWS_CRT must be dynamic or static")
    env = environment()
    WORK.mkdir(parents=True, exist_ok=True)
    (PREFIX / "lib").mkdir(parents=True, exist_ok=True)
    (PREFIX / "include").mkdir(parents=True, exist_ok=True)
    opus = source("opus-1.6.1.tar.gz", "opus.sha256", "opus-1.6.1")
    sqlite = source("sqlite-amalgamation-3540100.zip", "sqlite.sha256", "sqlite-amalgamation-3540100")
    opus_build = WORK / "opus-build"
    toolchain = Path(env["CMAKE_TOOLCHAIN_FILE_x86_64_pc_windows_msvc"])
    if STATIC_CRT:
        wrapper = WORK / "toolchain-static.cmake"
        wrapper.write_text('include("' + toolchain.as_posix() + '")\n'
                           'set(CMAKE_MSVC_RUNTIME_LIBRARY "MultiThreaded" CACHE STRING "" FORCE)\n')
        toolchain = wrapper
    runtime = "MultiThreaded" if STATIC_CRT else "MultiThreadedDLL"
    run(["cmake", "-S", opus, "-B", opus_build, "-G", "Ninja",
         "-DCMAKE_TOOLCHAIN_FILE=" + str(toolchain),
         "-DCMAKE_BUILD_TYPE=Release", "-DCMAKE_MSVC_RUNTIME_LIBRARY=" + runtime,
         "-DCMAKE_INSTALL_PREFIX=" + str(PREFIX), "-DCMAKE_INSTALL_LIBDIR=lib",
         "-DBUILD_SHARED_LIBS=OFF", "-DBUILD_TESTING=OFF", "-DOPUS_BUILD_SHARED_LIBRARY=OFF",
         "-DOPUS_BUILD_TESTING=OFF", "-DOPUS_BUILD_PROGRAMS=OFF", "-DOPUS_STATIC_RUNTIME=" + ("ON" if STATIC_CRT else "OFF"),
         "-DOPUS_DISABLE_INTRINSICS=OFF"], env)
    run(["cmake", "--build", opus_build, "--parallel", str(options.jobs)], env)
    run(["cmake", "--install", opus_build], env)
    sqlite_build = WORK / "sqlite-build"
    sqlite_build.mkdir(exist_ok=True)
    # clang-cl reads /Users/... as /U without the source separator; keep /Fo before --.
    flags = shlex.split(env["CFLAGS_x86_64_pc_windows_msvc"])
    run(["clang-cl", *flags, "/nologo", "/O2", "/MT" if STATIC_CRT else "/MD", "/c", "/DSQLITE_THREADSAFE=1",
         "/DSQLITE_OMIT_LOAD_EXTENSION", "/Fo" + str(sqlite_build / "sqlite3.obj"),
         "--", sqlite / "sqlite3.c"], env)
    run(["llvm-lib", "/nologo", "/OUT:" + str(PREFIX / "lib/sqlite3.lib"), sqlite_build / "sqlite3.obj"], env)
    for name in ("sqlite3.h", "sqlite3ext.h"):
        shutil.copy2(sqlite / name, PREFIX / "include" / name)
    audit("opus", "opus_encoder_create", env)
    audit("sqlite3", "sqlite3_open_v2", env)
    print("Windows source/build validation only; no Windows runtime execution.", flush=True)


if __name__ == "__main__":
    main()
