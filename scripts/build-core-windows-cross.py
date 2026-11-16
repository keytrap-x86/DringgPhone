#!/usr/bin/env python3
"""Build the pinned native Windows x64 engine with clang-cl and an xwin SDK.

Requires externally provisioned LLVM/lld, xwin SDK, and matching Windows CRT
OpenSSL, Opus and SQLite. DRINGG_WINDOWS_CRT=static (default) selects /MT with
windows-cross-x64-static dependencies; dynamic selects the existing /MD prefix. Never edits the
host PJSIP checkout or Apple artifacts. No Windows runtime verification implied.
"""
import argparse
import hashlib
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile

ROOT = Path(__file__).resolve().parents[1]
CRT = os.environ.get('DRINGG_WINDOWS_CRT', 'static')
if CRT not in ('static', 'dynamic'):
    raise SystemExit('DRINGG_WINDOWS_CRT must be static or dynamic')
STATIC = CRT == 'static'
WORK = ROOT / ('build/windows-cross/native-static' if STATIC else 'build/windows-cross/native')
PREFIX = ROOT / ('third_party/install/windows-cross-x64-static' if STATIC else 'third_party/install/windows-cross-x64')
RUNTIME = 'MultiThreaded' if STATIC else 'MultiThreadedDLL'
LLVM = Path(os.environ.get('DRINGG_WINDOWS_LLVM', '/opt/homebrew/opt/llvm/bin'))
LLD = Path(os.environ.get('DRINGG_WINDOWS_LLD', '/opt/homebrew/opt/lld/bin'))
SDK = Path(os.environ.get('DRINGG_WINDOWS_SDK', str(ROOT / 'build/windows-tools/xwin/xwin')))


def run(*args):
    print('+', ' '.join(map(str, args)), flush=True)
    subprocess.run(list(map(str, args)), check=True)


def toolchain():
    os.environ['PATH'] = f'{LLVM}:{LLD}:' + os.environ.get('PATH', '')
    WORK.mkdir(parents=True, exist_ok=True)
    includes = [SDK / 'crt/include', *(SDK / f'sdk/include/{p}' for p in ['ucrt', 'shared', 'um', 'winrt'])]
    libs = [SDK / 'crt/lib/x86_64', SDK / 'sdk/lib/ucrt/x86_64', SDK / 'sdk/lib/um/x86_64']
    for path in [LLVM / 'clang-cl', LLVM / 'llvm-lib', LLD / 'lld-link', *includes, *libs]:
        if not path.exists():
            raise SystemExit(f'Missing cross toolchain input: {path}')
    base = ROOT / 'build/windows-tools/xwin/cmake/clang-cl/x86_64-pc-windows-msvc-toolchain.cmake'
    if not base.exists():
        raise SystemExit(f'Missing cargo-xwin generated CMake toolchain: {base}')
    path = WORK / 'toolchain.cmake'
    path.write_text(f'''# Generated wrapper around the official cargo-xwin toolchain.
include("{base}")
set(CMAKE_FIND_ROOT_PATH "{PREFIX}" "{SDK}")
set(CMAKE_FIND_ROOT_PATH_MODE_PROGRAM NEVER)
set(CMAKE_FIND_ROOT_PATH_MODE_LIBRARY ONLY)
set(CMAKE_FIND_ROOT_PATH_MODE_INCLUDE ONLY)
set(CMAKE_FIND_ROOT_PATH_MODE_PACKAGE ONLY)
set(CMAKE_TRY_COMPILE_TARGET_TYPE STATIC_LIBRARY)
set(CMAKE_MSVC_RUNTIME_LIBRARY {RUNTIME} CACHE STRING "" FORCE)
add_compile_options(/utf-8 /D_WIN32_WINNT=0x0601 /DPJ_WIN64=1 /DPJ_M_X86_64=1)
''')
    return path


def replace_once(text, before, after):
    if text.count(before) != 1:
        raise RuntimeError(f'Pinned WMME patch mismatch: {before!r}')
    return text.replace(before, after)


def prepare_pjsip():
    version = re.search(r'PJSIP_VERSION=(\S+)', (ROOT / 'third_party/pjsip.version').read_text())[1]
    archive = ROOT / f'.deps/pjproject-{version}.tar.gz'
    expected = (ROOT / 'third_party/pjsip.sha256').read_text().split()[0]
    if hashlib.sha256(archive.read_bytes()).hexdigest() != expected:
        raise SystemExit('Pinned PJSIP archive checksum mismatch')
    source = WORK / f'pjproject-{version}'
    stamp = source / '.dringg-cross-prepared'
    patch = (ROOT / 'scripts/patch-pjsip-wmme.ps1').read_text()
    identity = hashlib.sha256((patch + (ROOT / 'third_party/config_site.h').read_text()).encode()).hexdigest()
    if stamp.exists() and stamp.read_text() == identity:
        return source
    if source.exists():
        shutil.rmtree(source)
    with tarfile.open(archive) as tar:
        for member in tar.getmembers():
            if not (WORK / member.name).resolve().is_relative_to(WORK.resolve()):
                raise RuntimeError('Unsafe pinned source archive member')
        tar.extractall(WORK)
    shutil.copy2(ROOT / 'third_party/config_site.h', source / 'pjlib/include/pj/config_site.h')
    # Consume the exact native-Windows patch's literal substitutions, including
    # its markers. This keeps both Windows build routes tied to one patch source.
    variables = {}
    for match in re.finditer(r"\$(\w+) = @'\n(.*?)\n'@", patch, re.S):
        variables[match[1]] = match[2]
    for match in re.finditer(r"\$(\w+) = '([^'\n]*)'", patch):
        variables[match[1]] = match[2]
    substitutions = re.findall(r"\$(wmme|audio) = Replace-Once \$\1 (\$\w+|'[^'\n]*') @'\n(.*?)\n'@", patch, re.S)
    if len(substitutions) != 7:
        raise RuntimeError(f'Expected seven pinned WMME substitutions, got {len(substitutions)}')
    texts = {name: (source / rel).read_text(encoding='latin1') for name, rel in {
        'wmme': 'pjmedia/src/pjmedia-audiodev/wmme_dev.c', 'audio': 'pjmedia/src/pjmedia/audiodev.c'}.items()}
    for name, marker, replacement in substitutions:
        before = variables[marker[1:]] if marker.startswith('$') else marker[1:-1]
        texts[name] = replace_once(texts[name], before, replacement)
    for name, rel in {'wmme': 'pjmedia/src/pjmedia-audiodev/wmme_dev.c', 'audio': 'pjmedia/src/pjmedia/audiodev.c'}.items():
        (source / rel).write_text(texts[name], encoding='latin1')
    count = 0
    pattern = re.compile(r'^(#\s*pragma comment\(lib, (?:"libcrypto"|"libssl"|PJMEDIA_CODEC_OPUS_LIB_NAME)\))', re.M)
    for part in ['pjlib', 'pjlib-util', 'pjnath', 'pjmedia', 'pjsip']:
        for path in (source / part / 'src').rglob('*'):
            if path.suffix not in ['.c', '.cpp']:
                continue
            text = path.read_text(encoding='latin1')
            text, n = pattern.subn(r'// Dringg merged archive: \1', text)
            if n:
                count += n
                path.write_text(text, encoding='latin1')
    if count != 6:
        raise RuntimeError(f'Expected six external-library autolink directives, got {count}')
    # Upstream's generated os_auto.h uses the host CPU for PJ_WIN64. Fix the
    # isolated source to use the target's pointer width, as its own pool config does.
    path = source / 'pjlib/CMakeLists.txt'
    text = path.read_text().replace('OR CMAKE_HOST_SYSTEM_PROCESSOR MATCHES "AMD64"', 'OR CMAKE_SIZEOF_VOID_P EQUAL 8')
    path.write_text(text)
    stamp.write_text(identity)
    return source


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--toolchain-only', action='store_true')
    parser.add_argument('--jobs', default=str(min(os.cpu_count() or 4, 8)))
    args = parser.parse_args()
    tc = toolchain()
    if args.toolchain_only:
        print(tc)
        return
    for path in [PREFIX / f'lib/{name}.lib' for name in ['libssl', 'libcrypto', 'opus', 'sqlite3']]:
        if not path.exists():
            raise SystemExit(f'Missing Windows dependency: {path}')
    source = prepare_pjsip()
    # Match the native MSVC build's Windows headers in BOTH PJSIP and its
    # consumers; do not mix generated autoconf structures with os_win32.h.
    pjcmake = source / 'pjlib/CMakeLists.txt'
    pjtext = pjcmake.read_text()
    pjtext = pjtext.replace('target_compile_definitions(pjlib PUBLIC PJ_AUTOCONF=1)',
        '# Dringg: native Windows config, identical to installed consumer headers')
    pjtext = pjtext.replace('src/pj/ip_helper_generic.c', 'src/pj/ip_helper_win32.c')
    if pjtext != pjcmake.read_text():
        pjcmake.write_text(pjtext)
    # Upstream CMake omits the per-translation-unit ISA flags used by its
    # native build. Keep runtime CPU dispatch and baseline x64 files unchanged.
    aec = source / 'third_party/webrtc_aec3/CMakeLists.txt'
    if '# Dringg clang-cl AVX2 source flags' not in aec.read_text():
        avx_sources = sorted((source / 'third_party/webrtc_aec3/src').rglob('*avx2.cc'))
        with aec.open('a') as stream:
            stream.write('\n# Dringg clang-cl AVX2 source flags\n')
            for path in avx_sources:
                stream.write(f'set_source_files_properties("{path.relative_to(aec.parent)}" PROPERTIES COMPILE_OPTIONS "/arch:AVX2")\n')
    build = WORK / 'pjsip-build'
    flags = dict(CMAKE_EXPORT_COMPILE_COMMANDS='ON', OPENSSL_MSVC_STATIC_RT='ON' if STATIC else 'OFF', OPENSSL_USE_STATIC_LIBS='ON', OpenSSL_DIR='OpenSSL_DIR-NOTFOUND', BUILD_TESTING='OFF', BUILD_SHARED_LIBS='OFF', PJLIB_WITH_SSL='openssl',
        PJLIB_WITH_IOQUEUE='select', PJMEDIA_WITH_VIDEO='OFF', PJMEDIA_WITH_AUDIODEV_WMME='ON',
        PJMEDIA_WITH_AUDIODEV_WASAPI='OFF', PJMEDIA_WITH_OPUS_CODEC='ON',
        PJMEDIA_WITH_L16_CODEC='OFF', PJMEDIA_WITH_GSM_CODEC='OFF', PJMEDIA_WITH_SPEEX_CODEC='OFF',
        PJMEDIA_WITH_ILBC_CODEC='OFF', PJMEDIA_WITH_G7221_CODEC='OFF',
        OPENSSL_ROOT_DIR=str(PREFIX), OPENSSL_INCLUDE_DIR=str(PREFIX / 'include'),
        OPENSSL_SSL_LIBRARY=str(PREFIX / 'lib/libssl.lib'), OPENSSL_CRYPTO_LIBRARY=str(PREFIX / 'lib/libcrypto.lib'),
        OPUS_INCLUDE_DIR=str(PREFIX / 'include'), OPUS_LIBRARY=str(PREFIX / 'lib/opus.lib'))
    run('cmake', '-S', source, '-B', build, '-G', 'Ninja', f'-DCMAKE_TOOLCHAIN_FILE={tc}', '-DCMAKE_BUILD_TYPE=Release',
        *(f'-D{k}={v}' for k, v in flags.items()))
    targets = ['pjlib', 'pjlib-util', 'pjnath', 'pjmedia', 'pjmedia-codec', 'pjmedia-audiodev', 'pjmedia-videodev', 'pjsip', 'pjsip-simple', 'pjsip-ua', 'pjsua-lib', 'pjsua2']
    run('cmake', '--build', build, '--parallel', args.jobs, '--target', *targets)
    pjprefix = PREFIX / 'pjsip'
    (pjprefix / 'lib').mkdir(parents=True, exist_ok=True)
    (pjprefix / 'include').mkdir(parents=True, exist_ok=True)
    for part in ['pjlib', 'pjlib-util', 'pjnath', 'pjmedia', 'pjsip']:
        shutil.copytree(source / part / 'include', pjprefix / 'include', dirs_exist_ok=True)
    # Both PJSIP and consumers use the ordinary native-Windows header layout.
    libraries = sorted(p for p in build.rglob('*.lib') if 'CMakeFiles' not in p.parts)
    run(LLVM / 'llvm-lib', f'/out:{pjprefix / "lib/pjproject.lib"}', *libraries)
    corebuild = WORK / 'core-build'
    coreproject = ROOT
    if STATIC:
        # The repository's native VS route intentionally enforces /MD. Build the
        # same core target via an isolated parent with an explicit /MT interface,
        # preserving that existing build contract and every original artifact.
        version = re.search(r'project\(DringgPhone VERSION ([0-9.]+)', (ROOT / 'CMakeLists.txt').read_text())[1]
        coreproject = WORK / 'core-project'
        coreproject.mkdir(exist_ok=True)
        (coreproject / 'CMakeLists.txt').write_text(f'''cmake_minimum_required(VERSION 3.25)
project(DringgWindowsStaticCore VERSION {version} LANGUAGES C CXX)
set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)
set(CMAKE_EXPORT_COMPILE_COMMANDS ON)
set(DRINGG_BUILD_TESTS OFF)
find_package(Threads REQUIRED)
add_compile_options(/utf-8)
add_compile_definitions(NOMINMAX WIN32_LEAN_AND_MEAN)
set(DRINGG_PJSIP_PREFIX "{pjprefix}")
set(SQLite3_INCLUDE_DIR "{PREFIX / 'include'}" CACHE PATH "")
set(SQLite3_LIBRARY "{PREFIX / 'lib/sqlite3.lib'}" CACHE FILEPATH "")
set(DRINGG_OPENSSL_INCLUDE_DIR "{PREFIX / 'include'}" CACHE PATH "")
add_library(dringg_pjproject INTERFACE)
target_include_directories(dringg_pjproject SYSTEM INTERFACE "{pjprefix / 'include'}")
target_compile_definitions(dringg_pjproject INTERFACE PJ_WIN64=1 PJ_M_X86_64=1)
target_link_libraries(dringg_pjproject INTERFACE "{pjprefix / 'lib/pjproject.lib'}"
  "{PREFIX / 'lib/libssl.lib'}" "{PREFIX / 'lib/libcrypto.lib'}" "{PREFIX / 'lib/opus.lib'}"
  ws2_32 winmm ole32 crypt32 advapi32 user32 uuid)
add_subdirectory("{ROOT / 'core'}" core)
''')
    run('cmake', '-S', coreproject, '-B', corebuild, '-G', 'Ninja', f'-DCMAKE_TOOLCHAIN_FILE={tc}',
        '-DCMAKE_BUILD_TYPE=Release', '-DDRINGG_BUILD_TESTS=OFF', f'-DDRINGG_WINDOWS_DEPS_PREFIX={PREFIX}',
        f'-DDRINGG_OPENSSL_INCLUDE_DIR={PREFIX / "include"}')
    run('cmake', '--build', corebuild, '--parallel', args.jobs, '--target', 'dringg_core')
    output = WORK / 'DringgCore.lib'
    run(LLVM / 'llvm-lib', f'/out:{output}', corebuild / 'core/dringg_core.lib', pjprefix / 'lib/pjproject.lib',
        *(PREFIX / f'lib/{name}.lib' for name in ['libssl', 'libcrypto', 'opus', 'sqlite3']))
    # Link a genuine Windows PE executable against the complete engine. It is
    # deliberately not executed on the host; this verifies native symbol closure.
    smoke = WORK / 'link-smoke'
    smoke.mkdir(exist_ok=True)
    (smoke / 'main.c').write_text('#include <dringg/dringg.h>\nint main(void) { dg_engine *engine = 0; dg_status s = dg_engine_create(0, &engine); if (engine) { dg_engine_set_availability(engine, DG_AVAILABILITY_DO_NOT_DISTURB); dg_engine_destroy(engine); } return (int)s; }\n')
    (smoke / 'CMakeLists.txt').write_text(f'''cmake_minimum_required(VERSION 3.25)
project(DringgWindowsLinkSmoke LANGUAGES C CXX)
add_executable(dringg-windows-link-smoke main.c)
set_target_properties(dringg-windows-link-smoke PROPERTIES LINKER_LANGUAGE CXX)
target_include_directories(dringg-windows-link-smoke PRIVATE "{ROOT / 'core/include'}")
target_link_libraries(dringg-windows-link-smoke PRIVATE "{output}" ws2_32 winmm ole32 crypt32 advapi32 user32 uuid)
''')
    run('cmake', '-S', smoke, '-B', smoke / 'build', '-G', 'Ninja', f'-DCMAKE_TOOLCHAIN_FILE={tc}', '-DCMAKE_BUILD_TYPE=Release')
    run('cmake', '--build', smoke / 'build')
    headers = subprocess.check_output([str(LLVM / 'llvm-readobj'), '--file-headers', str(output)], text=True)
    machines = re.findall(r'^  Machine: (.+)$', headers, re.M)
    if not machines or any('IMAGE_FILE_MACHINE_AMD64' not in m for m in machines):
        raise RuntimeError('Merged archive includes a non-AMD64 COFF member')
    symbols = subprocess.check_output([str(LLVM / 'llvm-nm'), '--defined-only', '--extern-only', str(output)], text=True)
    public = set(re.findall(r'DG_API[^;]*?\b(dg_\w+)\s*\(', (ROOT / 'core/include/dringg/dringg.h').read_text(), re.S))
    missing = sorted(name for name in public if not re.search(r'\b' + name + r'$', symbols, re.M))
    if missing:
        raise RuntimeError(f'Missing public C ABI exports: {missing}')
    imports_text = subprocess.check_output([str(LLVM / 'llvm-readobj'), '--coff-imports', str(smoke / 'build/dringg-windows-link-smoke.exe')], text=True)
    imports = re.findall(r'^  Name: (.+)$', imports_text, re.M)
    directives = subprocess.check_output([str(LLVM / 'llvm-readobj'), '--coff-directives', str(output)], text=True)
    (WORK / 'crt-directives.txt').write_text(directives)
    if STATIC:
        if re.search(r'/(?:DEFAULTLIB:["\s]*(?:msvcrt|msvcprt)|FAILIFMISMATCH:["\s]*RuntimeLibrary=MD_)', directives, re.I):
            raise RuntimeError('Static archive contains a dynamic CRT directive')
        if not re.search(r'/DEFAULTLIB:["\s]*libcmt(?:\.lib)?', directives, re.I):
            raise RuntimeError('Static archive does not request LIBCMT')
        if any(re.match(r'(?:msvcp|vcruntime|ucrtbase|api-ms-win-crt)', name, re.I) for name in imports):
            raise RuntimeError(f'Static smoke executable imports a CRT DLL: {imports}')
        for commands in [build / 'compile_commands.json', corebuild / 'compile_commands.json']:
            if commands.exists() and re.search(r'(?<!\w)[/-]MDd?(?!\w)', commands.read_text()):
                raise RuntimeError(f'/MD found in static build compile commands: {commands}')
    (WORK / 'pe-imports.txt').write_text('\n'.join(imports) + '\n')
    (WORK / 'archive-verification.txt').write_text(f'AMD64 COFF members: {len(machines)}\nPublic C ABI functions: {len(public)}\nSHA256: {hashlib.sha256(output.read_bytes()).hexdigest()}\n')
    with (WORK / 'archive-verification.txt').open('a') as manifest:
        manifest.write(f'CRT: {CRT}\nPE imports: {chr(44).join(imports)}\n')
    print(f'Built Windows x64 MSVC-ABI archive: {output}; {len(machines)} COFF members, {len(public)} C ABI functions')

if __name__ == '__main__':
    main()
