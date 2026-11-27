<#
.SYNOPSIS
  Builds the pinned third-party dependencies of the DringgPhone core for Windows x64 with MSVC, as static
  libraries linked against the DLL C runtime by default (/MD, used by Rust), or the static runtime (/MT):

    OpenSSL 3.6.5  (third_party/openssl.{version,sha256})  -> third_party\install\windows-x64\{include\openssl, lib\libssl.lib, lib\libcrypto.lib}
    Opus 1.6.1     (third_party/opus.{version,sha256})     -> third_party\install\windows-x64\{include\opus, lib\opus.lib}
    SQLite 3.x     (third_party/sqlite.{version,sha256})   -> third_party\install\windows-x64\{include\sqlite3.h, lib\sqlite3.lib}
    PJSIP 2.17     (third_party/pjsip.{version,sha256})    -> third_party\install\windows-x64\pjsip\{include, lib\pjproject.lib}

.DESCRIPTION
  Every source archive is checksum-verified before it is unpacked. Build tools that Visual Studio does not
  provide are fetched as portable archives into .deps\tools (git-ignored), pinned by SHA-256:
    Strawberry Perl (portable)  - OpenSSL's Configure needs a native Windows perl (Git's msys perl is not supported)
    NASM                        - OpenSSL's x86_64 assembler code
  Nothing is installed system-wide; PATH and the MSVC environment are changed for this process only.

  Idempotent: a component whose stamp (versions, build settings, inputs) matches is skipped.
  Requirements: Visual Studio 2022 or Build Tools 2022 with "Desktop development with C++" (MSVC v143,
  a Windows 10/11 SDK; VS's bundled CMake and Ninja are used), Windows PowerShell 5.1 or later.

.PARAMETER Clean
  Removes the selected runtime's install/build trees first (downloads are kept).

.PARAMETER Runtime
  Dynamic (default) preserves windows-x64 and build-windows (/MD). Static uses the isolated
  windows-x64-static install prefix and build-windows-static build tree (/MT).

.EXAMPLE
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-deps-windows.ps1
#>
[CmdletBinding()]
param([switch]$Clean, [ValidateSet('Dynamic', 'Static')][string]$Runtime = 'Dynamic')

. (Join-Path $PSScriptRoot 'windows-common.ps1')

$Root = $script:RepoRoot
$Deps = if ($env:DRINGG_DEPS_DIR) { $env:DRINGG_DEPS_DIR } else { Join-Path $Root '.deps' }
$Downloads = Join-Path $Deps 'downloads'
$Tools = Join-Path $Deps 'tools'
$staticRuntime = $Runtime -eq 'Static'
$crtName = if ($staticRuntime) { 'MT' } else { 'MD' }
$cmakeRuntime = if ($staticRuntime) { 'MultiThreaded' } else { 'MultiThreadedDLL' }
$pjConfiguration = if ($staticRuntime) { 'Release-Static' } else { 'Release-Dynamic' }
$buildFolder = if ($staticRuntime) { 'build-windows-static' } else { 'build-windows' }
$installFolder = if ($staticRuntime) { 'windows-x64-static' } else { 'windows-x64' }
$Build = Join-Path $Deps $buildFolder
$Logs = Join-Path $Build 'logs'
$Prefix = Join-Path (Join-Path $Root 'third_party\install') $installFolder
$PjPrefix = Join-Path $Prefix 'pjsip'

# Recursive cleanup is confined to this runtime's two selected trees, with no junction traversal.
function Remove-DependencyPath([string[]]$Paths) {
    foreach ($path in $Paths) {
        $absolute = [IO.Path]::GetFullPath($path)
        $allowed = $false
        foreach ($base in @($Build, $Prefix)) {
            $basePath = [IO.Path]::GetFullPath($base).TrimEnd('\')
            if ($absolute -eq $basePath -or $absolute.StartsWith($basePath + '\', [StringComparison]::OrdinalIgnoreCase)) {
                $allowed = $true
                break
            }
        }
        if (-not $allowed) { throw "Refusing to remove dependency path outside the selected $Runtime trees: $absolute" }
        $probe = $absolute
        while ($probe) {
            if ((Test-Path -LiteralPath $probe) -and
                ((Get-Item -LiteralPath $probe -Force).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
                throw "Refusing to remove dependency path through a symbolic link or junction: $probe"
            }
            $probe = [IO.Path]::GetDirectoryName($probe)
        }
        if (Test-Path -LiteralPath $absolute) { Remove-Item -LiteralPath $absolute -Recurse -Force }
    }
}
function Assert-SelectedCrt([string]$Library) {
    if ($staticRuntime) { Assert-StaticCrt $Library } else { Assert-DynamicCrt $Library }
}

# ---- pinned build tools (portable, not installed) ------------------------------------------------------
# Strawberry Perl: SHA-256 published by the project on its GitHub release (asset digest).
$PerlVersion = '5.42.3.1'
$PerlUrl = 'https://github.com/StrawberryPerl/Perl-Dist-Strawberry/releases/download/SP_54231_64bit/strawberry-perl-5.42.3.1-64bit-portable.zip'
$PerlSha256 = '6a081a811781c30aca51dbc036afd93092af91e3297901f02c17043795a10690'
# NASM: nasm.us publishes no checksum for the win64 zip; this SHA-256 was recorded from the official
# release directory (https://www.nasm.us/pub/nasm/releasebuilds/3.02/win64/) on first download.
$NasmVersion = '3.02'
$NasmUrl = 'https://www.nasm.us/pub/nasm/releasebuilds/3.02/win64/nasm-3.02-win64.zip'
$NasmSha256 = '161d0bfaff53c2f9e9f3e69fd0672323ebabafd1268976a5cec11be92a19aee7'

$ssl = Read-VersionFile (Join-Path $Root 'third_party\openssl.version')
$opus = Read-VersionFile (Join-Path $Root 'third_party\opus.version')
$sqlite = Read-VersionFile (Join-Path $Root 'third_party\sqlite.version')
$pj = Read-VersionFile (Join-Path $Root 'third_party\pjsip.version')
$pin = { param($name) (Get-Content -LiteralPath (Join-Path $Root "third_party\$name.sha256") -Raw).Trim() }

if ($Clean) {
    Write-Step "clean: removing $Prefix and $Build"
    Remove-DependencyPath @($Prefix, $Build)
}
New-Item -ItemType Directory -Force -Path $Downloads, $Tools, $Build, $Logs, $Prefix | Out-Null

Enter-VsDevEnvironment
$clVersion = "msvc-$env:VCToolsVersion"   # e.g. 14.44.35207 (set by VsDevCmd)
Write-Host "    compiler: $clVersion"

function Test-Stamp([string]$File, [string]$Want, [string[]]$Outputs) {
    if (-not (Test-Path $File)) { return $false }
    if ((Get-Content -LiteralPath $File -Raw).Trim() -ne $Want) { return $false }
    foreach ($o in $Outputs) { if (-not (Test-Path $o)) { return $false } }
    return $true
}
function Get-TextHash([string]$Path) {
    # Line endings normalised, so a CRLF checkout (core.autocrlf=true) stamps like an LF one.
    $text = (Get-Content -LiteralPath $Path -Raw) -replace "`r`n", "`n"
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $bytes = $sha.ComputeHash([System.Text.Encoding]::UTF8.GetBytes($text))
    return ([BitConverter]::ToString($bytes) -replace '-', '').Substring(0, 16).ToLowerInvariant()
}

# ---- tools ---------------------------------------------------------------------------------------------
$PerlDir = Join-Path $Tools "strawberry-perl-$PerlVersion"
$NasmDir = Join-Path $Tools "nasm-$NasmVersion"
if (-not (Test-Path (Join-Path $PerlDir 'perl\bin\perl.exe'))) {
    Write-Step "tool: Strawberry Perl $PerlVersion (portable)"
    $zip = Join-Path $Downloads (Split-Path -Leaf $PerlUrl)
    Get-VerifiedDownload $PerlUrl $zip $PerlSha256
    Expand-Source $zip $PerlDir
}
if (-not (Test-Path (Join-Path $NasmDir 'nasm.exe'))) {
    Write-Step "tool: NASM $NasmVersion"
    $zip = Join-Path $Downloads (Split-Path -Leaf $NasmUrl)
    Get-VerifiedDownload $NasmUrl $zip $NasmSha256
    Expand-Source $zip $Tools   # the zip holds nasm-<version>\nasm.exe
}
# Only perl\bin: Strawberry's c\bin holds a MinGW toolchain (gcc, ld, make) that must not shadow MSVC.
Add-ToPath @((Join-Path $PerlDir 'perl\bin'), $NasmDir)

$summary = New-Object System.Collections.Generic.List[string]

# ---- OpenSSL -------------------------------------------------------------------------------------------
$sslWant = "openssl=$($ssl.OPENSSL_VERSION) target=VC-WIN64A-dringg(crt=$crtName,no-pdb) cl=$clVersion"
$sslStamp = Join-Path $Prefix '.openssl-stamp'
$sslLibs = @((Join-Path $Prefix 'lib\libssl.lib'), (Join-Path $Prefix 'lib\libcrypto.lib'))
if (Test-Stamp $sslStamp $sslWant $sslLibs) {
    Write-Step "OpenSSL $($ssl.OPENSSL_VERSION): up to date"
} else {
    Write-Step "OpenSSL $($ssl.OPENSSL_VERSION): building (VC-WIN64A, static, /$crtName, no PDB; takes a while with nmake)"
    $tar = Join-Path $Downloads "openssl-$($ssl.OPENSSL_VERSION).tar.gz"
    Get-VerifiedDownload $ssl.OPENSSL_URL $tar (& $pin 'openssl')
    $src = Join-Path $Build "openssl-$($ssl.OPENSSL_VERSION)"
    Remove-DependencyPath @($src)
    Expand-Source $tar $Build
    $log = Join-Path $Logs 'openssl.log'; Set-Content -LiteralPath $log -Value "OpenSSL build"
    # no-shared: static libs. For them VC-WIN64A compiles with "/Zi /Fdossl_static.pdb /MT /Zl": a separate
    # PDB that consumers never find (thousands of LNK4099 warnings when linking DringgCore.lib) and the
    # static CRT. The target VC-WIN64A-dringg (a --config file, OpenSSL's supported way to adjust a target)
    # inherits everything from VC-WIN64A but sets library flags to "/Zl" only. The explicit -MD or -MT
    # below selects the matching CRT without adding a separate PDB dependency.
    # --openssldir is left at OpenSSL's Windows default (under "C:\Program Files\Common Files\SSL", writable
    # by administrators only): the libraries look for openssl.cnf there at initialisation, so it must not
    # point at a user-writable build directory. Engines, modules and DSO loading are disabled anyway.
    $sslConf = Join-Path $Build 'openssl-dringg.conf'
    Set-Content -LiteralPath $sslConf -Value @(
        'my %targets = (',
        '    "VC-WIN64A-dringg" => { inherit_from => [ "VC-WIN64A" ], lib_cflags => "/Zl" },',
        ');')
    $configure = '"' + (Join-Path $PerlDir 'perl\bin\perl.exe') + '" Configure --config="' + $sslConf + '" VC-WIN64A-dringg -' + $crtName + ' ' +
        'no-shared no-tests no-apps no-docs no-module no-legacy no-dso --prefix="' + $Prefix + '"'
    Invoke-Logged $log $src $configure
    # Guard: the flags really are what the comment above says.
    $mk = Get-Content -LiteralPath (Join-Path $src 'makefile') -Raw
    if ($mk -notmatch '(?m)^LIB_CFLAGS=/Zl \$\(CNF_CFLAGS\) \$\(CFLAGS\)') { throw "OpenSSL makefile: unexpected LIB_CFLAGS (see $log)" }
    Invoke-Logged $log $src 'nmake /nologo build_libs'
    # Installed by hand: "nmake install_dev" also copies ossl_static.pdb, which this configuration does not
    # produce. Headers (public + generated; in-tree build) and the two static libraries are all the core needs.
    $sslInc = Join-Path $Prefix 'include\openssl'
    Remove-DependencyPath @($sslInc)
    New-Item -ItemType Directory -Force -Path $sslInc, (Join-Path $Prefix 'lib') | Out-Null
    Get-ChildItem (Join-Path $src 'include\openssl') -Filter *.h | Where-Object { $_.Name -notlike '__DECC_*' } |
        Copy-Item -Destination $sslInc
    Copy-Item (Join-Path $src 'libssl.lib'), (Join-Path $src 'libcrypto.lib') (Join-Path $Prefix 'lib')
    foreach ($l in $sslLibs) { if (-not (Test-Path $l)) { throw "OpenSSL build produced no $l" } }
    foreach ($l in $sslLibs) { Assert-SelectedCrt $l }
    Set-Content -LiteralPath $sslStamp -Value $sslWant
    Remove-DependencyPath @($src)   # ~1 GB of objects; the install tree is all that is needed
}
$summary.Add("OpenSSL $($ssl.OPENSSL_VERSION): $($sslLibs -join ', ')")

# ---- Opus ----------------------------------------------------------------------------------------------
$opusWant = "opus=$($opus.OPUS_VERSION) crt=$crtName cl=$clVersion"
# Opus overrides CMAKE_MSVC_RUNTIME_LIBRARY from this upstream option; its default is /MD.
$opusRuntimeOption = if ($staticRuntime) { '-DOPUS_STATIC_RUNTIME=ON ' } else { '' }
if ($staticRuntime) { $opusWant += ' static-runtime=ON' }
$opusStamp = Join-Path $Prefix '.opus-stamp'
$opusLib = Join-Path $Prefix 'lib\opus.lib'
if (Test-Stamp $opusStamp $opusWant @($opusLib)) {
    Write-Step "Opus $($opus.OPUS_VERSION): up to date"
} else {
    Write-Step "Opus $($opus.OPUS_VERSION): building (CMake + Ninja, static, /$crtName)"
    $tar = Join-Path $Downloads "opus-$($opus.OPUS_VERSION).tar.gz"
    Get-VerifiedDownload $opus.OPUS_URL $tar (& $pin 'opus')
    $src = Join-Path $Build "opus-$($opus.OPUS_VERSION)"
    $bld = Join-Path $Build 'opus-build'
    Remove-DependencyPath @($src, $bld)
    Expand-Source $tar $Build
    $log = Join-Path $Logs 'opus.log'; Set-Content -LiteralPath $log -Value "Opus build"
    Invoke-Logged $log $Build ('cmake -S "' + $src + '" -B "' + $bld + '" -G Ninja -DCMAKE_BUILD_TYPE=Release ' +
        '-DCMAKE_MSVC_RUNTIME_LIBRARY=' + $cmakeRuntime + ' ' + $opusRuntimeOption + '-DBUILD_SHARED_LIBS=OFF -DOPUS_BUILD_SHARED_LIBRARY=OFF ' +
        '-DOPUS_BUILD_TESTING=OFF -DOPUS_BUILD_PROGRAMS=OFF -DOPUS_INSTALL_PKG_CONFIG_MODULE=OFF ' +
        '-DOPUS_INSTALL_CMAKE_CONFIG_MODULE=OFF -DCMAKE_INSTALL_PREFIX="' + $Prefix + '"')
    Invoke-Logged $log $Build ('cmake --build "' + $bld + '"')
    Invoke-Logged $log $Build ('cmake --install "' + $bld + '"')
    if (-not (Test-Path $opusLib)) { throw "Opus build produced no $opusLib" }
    Assert-SelectedCrt $opusLib
    Set-Content -LiteralPath $opusStamp -Value $opusWant
    Remove-DependencyPath @($src, $bld)
}
$summary.Add("Opus $($opus.OPUS_VERSION): $opusLib")

# ---- SQLite (amalgamation) -----------------------------------------------------------------------------
# Default amalgamation options plus SQLITE_OMIT_LOAD_EXTENSION (the core never loads extensions; less attack
# surface). Everything the core uses is in the default build: WAL, secure_delete, SQLITE_DBCONFIG_DEFENSIVE,
# SQLITE_DBCONFIG_TRUSTED_SCHEMA, sqlite3_wal_checkpoint_v2, SQLITE_OPEN_FULLMUTEX (SQLITE_THREADSAFE=1).
$sqliteFlags = '/nologo /c /O2 /' + $crtName + ' /W3 /DSQLITE_THREADSAFE=1 /DSQLITE_OMIT_LOAD_EXTENSION'
$sqliteWant = "sqlite=$($sqlite.SQLITE_VERSION) flags=$sqliteFlags cl=$clVersion"
$sqliteStamp = Join-Path $Prefix '.sqlite-stamp'
$sqliteLib = Join-Path $Prefix 'lib\sqlite3.lib'
if (Test-Stamp $sqliteStamp $sqliteWant @($sqliteLib, (Join-Path $Prefix 'include\sqlite3.h'))) {
    Write-Step "SQLite $($sqlite.SQLITE_VERSION): up to date"
} else {
    Write-Step "SQLite $($sqlite.SQLITE_VERSION): building the amalgamation (static, /$crtName)"
    $zip = Join-Path $Downloads "$($sqlite.SQLITE_AMALGAMATION).zip"
    Get-VerifiedDownload $sqlite.SQLITE_URL $zip (& $pin 'sqlite')
    $src = Join-Path $Build $sqlite.SQLITE_AMALGAMATION
    Remove-DependencyPath @($src)
    Expand-Source $zip $Build
    $log = Join-Path $Logs 'sqlite.log'; Set-Content -LiteralPath $log -Value "SQLite build"
    Invoke-Logged $log $src "cl $sqliteFlags sqlite3.c"
    New-Item -ItemType Directory -Force -Path (Join-Path $Prefix 'lib'), (Join-Path $Prefix 'include') | Out-Null
    Invoke-Logged $log $src ('lib /nologo /OUT:"' + $sqliteLib + '" sqlite3.obj')
    Copy-Item (Join-Path $src 'sqlite3.h'), (Join-Path $src 'sqlite3ext.h') (Join-Path $Prefix 'include')
    Assert-SelectedCrt $sqliteLib
    Set-Content -LiteralPath $sqliteStamp -Value $sqliteWant
    Remove-DependencyPath @($src)
}
$summary.Add("SQLite $($sqlite.SQLITE_VERSION): $sqliteLib")

# ---- PJSIP ---------------------------------------------------------------------------------------------
# PJSIP's supported Windows build is its Visual Studio solution (2.17 also has a CMakeLists.txt, but it is
# marked experimental and tested on Linux/macOS only). Configuration "Release-Dynamic" = Release with the
# DLL CRT (/MD); "Release" leaves the CRT to defaults and "Release-Static" is /MT. The libraries are static
# in every configuration. The target libpjproject is PJSIP's own "everything" library: msbuild builds all
# projects it references (pjlib ... pjsua2, the bundled third-party codecs, SRTP, resample, WebRTC AEC) and
# lib.exe joins them into one libpjproject-<cpu>-<platform>-vc14-<config>.lib, installed as pjproject.lib.
# OpenSSL and Opus headers come from INCLUDE (/p:UseEnv=true makes the projects honour INCLUDE/LIB).
$cfgHash = Get-TextHash (Join-Path $Root 'third_party\config_site.h')
$wmmePatchHash = Get-TextHash (Join-Path $Root 'scripts\patch-pjsip-wmme.ps1')
$pjWant = "pjsip=$($pj.PJSIP_VERSION) config_site=$cfgHash wmme_names=$wmmePatchHash cfg=$pjConfiguration|x64,no-pdb,no-autolink2 cl=$clVersion deps=[$sslWant][$opusWant]"
$pjStamp = Join-Path $PjPrefix '.pjsip-stamp'
$pjLib = Join-Path $PjPrefix 'lib\pjproject.lib'
if (Test-Stamp $pjStamp $pjWant @($pjLib, (Join-Path $PjPrefix 'include\pjsua2.hpp'))) {
    Write-Step "PJSIP $($pj.PJSIP_VERSION): up to date"
} else {
    Write-Step "PJSIP $($pj.PJSIP_VERSION): building (msbuild pjproject-vs14.sln, $pjConfiguration|x64, toolset v143)"
    $tar = Join-Path $Downloads "pjproject-$($pj.PJSIP_VERSION).tar.gz"
    Get-VerifiedDownload $pj.PJSIP_URL $tar (& $pin 'pjsip')
    $src = Join-Path $Build "pjproject-$($pj.PJSIP_VERSION)"
    Remove-DependencyPath @($src)
    Expand-Source $tar $Build
    Copy-Item (Join-Path $Root 'third_party\config_site.h') (Join-Path $src 'pjlib\include\pj\config_site.h')
    & (Join-Path $Root 'scripts\patch-pjsip-wmme.ps1') -SourceRoot $src
    # MSVC auto-linking: PJSIP sources name OpenSSL and Opus libraries in "#pragma comment(lib, ...)"
    # (/DEFAULTLIB directives: ssl_sock_ossl.c, sip_auth_client.c, transport_srtp_sdes.c, opus.c). Inside the
    # merged DringgCore.lib those directives make every consumer's link fail with LNK1104 "cannot open file
    # 'libcrypto.lib'" although the code is in the library itself (a dependent Rust crate cannot pass
    # /NODEFAULTLIB to the final link). They are commented out here; every consumer links OpenSSL and Opus
    # explicitly (CMakeLists.txt, DringgCore.lib). The edit is exact: all library sources are scanned and the
    # number of directives must be the known 6 (2.17), so an upstream change stops the build instead of
    # slipping through.
    $autolinkPattern = '(?m)^(#\s*pragma comment\(lib, ("libcrypto"|"libssl"|PJMEDIA_CODEC_OPUS_LIB_NAME)\))'
    $autolinkFound = 0
    $latin1 = [System.Text.Encoding]::GetEncoding(28591)   # byte-preserving read/write of the C sources
    foreach ($part in 'pjlib', 'pjlib-util', 'pjnath', 'pjmedia', 'pjsip') {
        foreach ($f in Get-ChildItem -Recurse -File (Join-Path $src "$part\src") -Include *.c, *.cpp) {
            $text = [System.IO.File]::ReadAllText($f.FullName, $latin1)
            $n = ([regex]::Matches($text, $autolinkPattern)).Count
            if ($n -eq 0) { continue }
            $autolinkFound += $n
            [System.IO.File]::WriteAllText($f.FullName, [regex]::Replace($text, $autolinkPattern, '/* DringgPhone: linked explicitly */ /* $1 */'), $latin1)
        }
    }
    if ($autolinkFound -ne 6) { throw "PJSIP auto-link edit: expected 6 OpenSSL/Opus '#pragma comment(lib, ...)' lines, found $autolinkFound" }
    # No debug information in the release libraries: PJSIP's projects compile with /Zi into per-project PDBs
    # that consumers of the merged library never find (LNK4099). Forced through a property sheet imported
    # before Microsoft.Cpp.targets, i.e. after the projects' own settings.
    $noPdb = Join-Path $Build 'pjsip-no-pdb.props'
    Set-Content -LiteralPath $noPdb -Value @(
        '<Project xmlns="http://schemas.microsoft.com/developer/msbuild/2003">',
        '  <ItemDefinitionGroup><ClCompile><DebugInformationFormat>None</DebugInformationFormat></ClCompile></ItemDefinitionGroup>',
        '</Project>')
    $log = Join-Path $Logs 'pjsip.log'; Set-Content -LiteralPath $log -Value "PJSIP build"
    $savedInclude = $env:INCLUDE
    $env:INCLUDE = (Join-Path $Prefix 'include') + ';' + $env:INCLUDE
    try {
        Invoke-Logged $log $src ('msbuild pjproject-vs14.sln /nologo /m /v:minimal /t:libpjproject ' +
            '/p:Configuration=' + $pjConfiguration + ' /p:Platform=x64 /p:PlatformToolset=v143 /p:UseEnv=true ' +
            '/p:ForceImportBeforeCppTargets="' + $noPdb + '"')
    } finally { $env:INCLUDE = $savedInclude }
    $built = Get-ChildItem (Join-Path $src 'lib') -Filter "libpjproject-*-$pjConfiguration.lib" | Select-Object -First 1
    if (-not $built) { throw "PJSIP build produced no lib\libpjproject-*-$pjConfiguration.lib" }
    Remove-DependencyPath @($PjPrefix)
    New-Item -ItemType Directory -Force -Path (Join-Path $PjPrefix 'lib'), (Join-Path $PjPrefix 'include') | Out-Null
    Copy-Item $built.FullName $pjLib
    # Same header layout as PJSIP's "make install": the five include trees merged into one.
    foreach ($part in 'pjlib', 'pjlib-util', 'pjnath', 'pjmedia', 'pjsip') {
        Copy-Item -Recurse -Force (Join-Path $src "$part\include\*") (Join-Path $PjPrefix 'include')
    }
    Assert-SelectedCrt $pjLib
    Set-Content -LiteralPath $pjStamp -Value $pjWant
    Remove-DependencyPath @($src)
}
$summary.Add("PJSIP $($pj.PJSIP_VERSION): $pjLib")

Write-Step "done: dependencies for $installFolder (/$crtName) in $Prefix"
foreach ($s in $summary) { Write-Host "    $s" }
Get-ChildItem (Join-Path $Prefix 'lib'), (Join-Path $PjPrefix 'lib') -Filter *.lib |
    ForEach-Object { Write-Host ("    {0,-60} {1,8:N1} MB" -f $_.FullName.Substring($Root.Length + 1), ($_.Length / 1MB)) }
