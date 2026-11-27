<#
.SYNOPSIS
  Builds the DringgPhone core for Windows x64 (MSVC, Release, /MD) and packages ONE static library for the Rust
  binding and the desktop app:

    build\desktop\core-windows-x64\DringgCore.lib       (the desktop app; apps/desktop/.cargo/config.toml)
    build\rust-binding\core-windows-x64\DringgCore.lib  (bindings/rust's own tests)

  DringgCore.lib = dringg_core + PJSIP (pjproject.lib) + OpenSSL (libssl, libcrypto) + Opus + SQLite, merged with
  lib.exe. The Win32 system libraries it needs are listed in bindings/rust/dringg-sys/build.rs.

.DESCRIPTION
  Runs scripts\build-deps-windows.ps1 first (idempotent: it only builds what is missing or outdated), then
  configures the core with the windows-release preset (CMakePresets.json) and builds the dringg_core target.
  Needs Visual Studio 2022 / Build Tools 2022 with the x64 C++ toolset; the MSVC environment is set up for this
  process if cl.exe is not already on PATH.

.PARAMETER Clean
  Passed to build-deps-windows.ps1 (rebuilds the dependencies) and removes build\windows-release first.

.EXAMPLE
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-core-windows.ps1
#>
[CmdletBinding()]
param([switch]$Clean)

. (Join-Path $PSScriptRoot 'windows-common.ps1')
$Root = $script:RepoRoot

$depsArgs = @{}
if ($Clean) { $depsArgs['Clean'] = $true }
& (Join-Path $PSScriptRoot 'build-deps-windows.ps1') @depsArgs

Enter-VsDevEnvironment
$Prefix = Join-Path $Root 'third_party\install\windows-x64'
$BuildDir = Join-Path $Root 'build\windows-release'
if ($Clean -and (Test-Path $BuildDir)) { Remove-Item -Recurse -Force $BuildDir }
$logDir = Join-Path $Root 'build'
New-Item -ItemType Directory -Force -Path $logDir | Out-Null
$log = Join-Path $logDir 'core-windows-release.log'
Set-Content -LiteralPath $log -Value "DringgPhone core, windows-release"

Write-Step "core: cmake --preset windows-release, target dringg_core"
Invoke-Logged $log $Root 'cmake --preset windows-release'
Invoke-Logged $log $Root 'cmake --build --preset windows-release --target dringg_core'
$coreLib = Join-Path $BuildDir 'core\dringg_core.lib'
if (-not (Test-Path $coreLib)) { throw "core build produced no $coreLib" }

$inputs = @(
    $coreLib,
    (Join-Path $Prefix 'pjsip\lib\pjproject.lib'),
    (Join-Path $Prefix 'lib\libssl.lib'),
    (Join-Path $Prefix 'lib\libcrypto.lib'),
    (Join-Path $Prefix 'lib\opus.lib'),
    (Join-Path $Prefix 'lib\sqlite3.lib')
)
foreach ($i in $inputs) { if (-not (Test-Path $i)) { throw "missing $i" } }

$outDirs = @((Join-Path $Root 'build\desktop\core-windows-x64'), (Join-Path $Root 'build\rust-binding\core-windows-x64'))
$merged = Join-Path $outDirs[0] 'DringgCore.lib'
New-Item -ItemType Directory -Force -Path $outDirs | Out-Null
# lib.exe takes libraries as input and copies their members; /ignore:4221 (an object that defines no public
# symbol, e.g. a source compiled out by config_site.h) is noise, as in PJSIP's own projects.
# Preserve unchanged archives: dringg-sys watches them and otherwise relinks on every build.
$mergeNeeded = $Clean -or -not (Test-Path -LiteralPath $merged)
if (-not $mergeNeeded) {
    $mergedTime = (Get-Item -LiteralPath $merged).LastWriteTimeUtc
    foreach ($inputFile in ($inputs + @($PSCommandPath))) {
        if ((Get-Item -LiteralPath $inputFile).LastWriteTimeUtc -gt $mergedTime) {
            $mergeNeeded = $true
            break
        }
    }
}
if ($mergeNeeded) {
    Write-Step "merging into $merged"
    # A failed merge/validation must not leave a new timestamp on the last good archive.
    $pendingLib = Join-Path $outDirs[0] 'DringgCore.pending.lib'
    try {
        Invoke-Logged $log $Root ('lib /nologo /ignore:4221 /OUT:"' + $pendingLib + '" "' + ($inputs -join '" "') + '"')
        Assert-DynamicCrt $pendingLib
        Move-Item -LiteralPath $pendingLib -Destination $merged -Force
    } finally {
        if (Test-Path -LiteralPath $pendingLib) { Remove-Item -LiteralPath $pendingLib -Force }
    }
} else {
    Write-Step "core archive: up to date"
}
$bindingLib = Join-Path $outDirs[1] 'DringgCore.lib'
$mergedInfo = Get-Item -LiteralPath $merged
$bindingInfo = Get-Item -LiteralPath $bindingLib -ErrorAction SilentlyContinue
if (-not $bindingInfo -or $bindingInfo.Length -ne $mergedInfo.Length -or
    $bindingInfo.LastWriteTimeUtc -ne $mergedInfo.LastWriteTimeUtc) {
    Copy-Item -LiteralPath $merged -Destination $bindingLib -Force
}

Write-Step "done"
foreach ($d in $outDirs) {
    $f = Get-Item (Join-Path $d 'DringgCore.lib')
    Write-Host ("    {0}  {1:N1} MB" -f $f.FullName, ($f.Length / 1MB))
}
