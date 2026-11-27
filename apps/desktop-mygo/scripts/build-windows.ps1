<#
.SYNOPSIS
  Builds the native Windows x64 MyGo development package without launching it.
.DESCRIPTION
  Reuses pinned Windows SIP dependencies and the CMake desktop shared-library target. The Go toolchain,
  offline modules and temporary directory follow env.ps1. An explicit DRINGG_CORE_DLL_AMD64 (or
  DRINGG_CORE_DLL) supplies a caller-built core; optional DRINGG_CORE_DEPS_DIR_AMD64 (or the unsuffixed
  equivalent) supplies its dependencies. Only the required DLL dependency closure is packaged.
  Output: build/desktop-mygo/dist[/DRINGG_DIST_SUBDIR]/windows-amd64/DringgPhoneDev and a ZIP alongside it.
  No GUI, installer, signing, upload or installation is performed.
#>
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$appDirectory = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$repoDirectory = (Resolve-Path -LiteralPath (Join-Path $appDirectory '..\..')).Path
. (Join-Path $repoDirectory 'scripts\windows-common.ps1')

function Invoke-Checked([string]$Program, [string[]]$Arguments) {
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Program failed (exit $LASTEXITCODE)" }
}

# Every recursive removal and directory move stays strictly below the selected distribution directory.
function Assert-DistributionPath([string]$Path) {
    $resolved = [IO.Path]::GetFullPath($Path)
    $prefix = $distributionDirectory.TrimEnd('\') + '\'
    if (-not $resolved.StartsWith($prefix, [StringComparison]::OrdinalIgnoreCase)) {
        throw "Refusing to change a path outside $distributionDirectory"
    }
    $probe = $resolved
    while ($probe -and $probe.Length -ge $distributionDirectory.Length) {
        if (Test-Path -LiteralPath $probe) {
            if ((Get-Item -LiteralPath $probe -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) {
                throw "Refusing to change a symbolic link or junction: $probe"
            }
        }
        $probe = [IO.Path]::GetDirectoryName($probe)
    }
}
function Remove-DistributionPath([string]$Path) {
    Assert-DistributionPath $Path
    if (Test-Path -LiteralPath $Path) { Remove-Item -LiteralPath $Path -Recurse -Force }
}
function Move-DistributionPath([string]$Source, [string]$Destination) {
    Assert-DistributionPath $Source
    Assert-DistributionPath $Destination
    Move-Item -LiteralPath $Source -Destination $Destination
}

function Assert-Pe([string]$Path, [bool]$Dll) {
    $bytes = [IO.File]::ReadAllBytes($Path)
    if ($bytes.Length -lt 256 -or [BitConverter]::ToUInt16($bytes, 0) -ne 0x5a4d) { throw "$Path is not a PE file" }
    $offset = [BitConverter]::ToInt32($bytes, 60)
    if ($offset -lt 64 -or $offset -gt $bytes.Length - 94 -or [BitConverter]::ToUInt32($bytes, $offset) -ne 0x4550) {
        throw "$Path has an invalid PE header"
    }
    if ([BitConverter]::ToUInt16($bytes, $offset + 4) -ne 0x8664) { throw "$Path is not Windows x64" }
    $isDll = ([BitConverter]::ToUInt16($bytes, $offset + 22) -band 0x2000) -ne 0
    if ($isDll -ne $Dll) { throw "$Path has the wrong PE executable/DLL type" }
    if (-not $Dll -and [BitConverter]::ToUInt16($bytes, $offset + 24 + 68) -ne 2) {
        throw "$Path does not use the Windows GUI subsystem"
    }
}

$systemLibraries = @(
    'kernel32.dll','kernelbase.dll','ntdll.dll','user32.dll','gdi32.dll','advapi32.dll','shell32.dll',
    'shlwapi.dll','ole32.dll','oleaut32.dll','ws2_32.dll','wsock32.dll','mswsock.dll','iphlpapi.dll',
    'dnsapi.dll','winmm.dll','bcrypt.dll','bcryptprimitives.dll','crypt32.dll','secur32.dll','ncrypt.dll',
    'rpcrt4.dll','setupapi.dll','cfgmgr32.dll','version.dll','userenv.dll','netapi32.dll','wintrust.dll',
    'imm32.dll','comctl32.dll','comdlg32.dll','avrt.dll','mmdevapi.dll','mfplat.dll','ucrtbase.dll',
    'msvcrt.dll','win32u.dll','powrprof.dll','normaliz.dll','uxtheme.dll','dwmapi.dll','d3d11.dll','dxgi.dll'
)
function Test-SystemLibrary([string]$Name) {
    return $Name -match '^(api-ms-win-|ext-ms-win-)' -or $systemLibraries -contains $Name.ToLowerInvariant()
}
function Get-Dependencies([string]$Path) {
    $output = & dumpbin.exe /nologo /dependents $Path
    if ($LASTEXITCODE -ne 0) { throw "dumpbin failed for $Path" }
    foreach ($line in $output) {
        if ($line -match '^\s+([A-Za-z0-9_.-]+\.dll)\s*$') { $Matches[1] }
    }
}

$configuration = Get-Content -LiteralPath (Join-Path $appDirectory 'mygo.json') -Raw | ConvertFrom-Json
$version = [string]$configuration.version
if ($configuration.identifier -ne 'org.dringg.phone.mygo.dev') { throw 'Expected the MyGo development identity' }
if ($version -notmatch '^[0-9A-Za-z.+-]+$' -or $version.Contains('..')) { throw 'Invalid package version' }
$distributionBase = Join-Path $repoDirectory 'build\desktop-mygo\dist'
$distributionDirectory = $distributionBase
if ($env:DRINGG_DIST_SUBDIR) {
    if ($env:DRINGG_DIST_SUBDIR -notmatch '^[A-Za-z0-9][A-Za-z0-9._-]*$' -or $env:DRINGG_DIST_SUBDIR.Contains('..')) {
        throw 'DRINGG_DIST_SUBDIR must be a plain folder name'
    }
    $distributionDirectory = Join-Path $distributionBase $env:DRINGG_DIST_SUBDIR
}
# Reject junctions in output parents before making any directories.
$parent = $distributionDirectory
while ($parent -and $parent.Length -ge $repoDirectory.Length) {
    if ((Test-Path -LiteralPath $parent) -and
        ((Get-Item -LiteralPath $parent -Force).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
        throw "Output parent is a symbolic link or junction: $parent"
    }
    $parent = [IO.Path]::GetDirectoryName($parent)
}
New-Item -ItemType Directory -Force -Path $distributionDirectory | Out-Null

Enter-VsDevEnvironment
$coreDll = if ($env:DRINGG_CORE_DLL_AMD64) { $env:DRINGG_CORE_DLL_AMD64 } else { $env:DRINGG_CORE_DLL }
$coreDependencies = if ($env:DRINGG_CORE_DEPS_DIR_AMD64) { $env:DRINGG_CORE_DEPS_DIR_AMD64 } else { $env:DRINGG_CORE_DEPS_DIR }
$buildCore = -not $coreDll
if ($buildCore) {
    & (Join-Path $repoDirectory 'scripts\build-deps-windows.ps1')
    $coreBuildDirectory = Join-Path $repoDirectory 'build\desktop-mygo\core-build-windows-x64'
    Write-Step 'MyGo SIP core: Windows x64 shared library'
    Invoke-Checked 'cmake.exe' @('-S', $repoDirectory, '-B', $coreBuildDirectory, '-G', 'Ninja',
        '-DCMAKE_C_COMPILER=cl', '-DCMAKE_CXX_COMPILER=cl', '-DCMAKE_BUILD_TYPE=Release',
        '-DCMAKE_MSVC_RUNTIME_LIBRARY=MultiThreadedDLL', '-DDRINGG_BUILD_TESTS=OFF', '-DDRINGG_BUILD_DESKTOP_SHARED=ON')
    Invoke-Checked 'cmake.exe' @('--build', $coreBuildDirectory, '--target', 'dringg_desktop_shared')
    $coreDll = Join-Path $coreBuildDirectory 'core\dringg.dll'
}
if (-not (Test-Path -LiteralPath $coreDll -PathType Leaf)) { throw 'The selected MyGo core DLL does not exist' }
$coreDll = (Resolve-Path -LiteralPath $coreDll).Path
if ($coreDependencies -and -not (Test-Path -LiteralPath $coreDependencies -PathType Container)) {
    throw 'The selected MyGo core dependency directory does not exist'
}
Assert-Pe $coreDll $true
$expectedExports = @([regex]::Matches((Get-Content -LiteralPath (Join-Path $appDirectory 'internal\dgcore\lib.go') -Raw),
    '\{"(dg_[a-z0-9_]+)"') | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique)
if ($expectedExports.Count -lt 20) { throw 'Cannot read the dgcore binding registration table' }
$exports = & dumpbin.exe /nologo /exports $coreDll
if ($LASTEXITCODE -ne 0) { throw 'Cannot inspect the core DLL exports' }
$exportNames = @($exports | ForEach-Object {
    if ($_ -match '^\s*\d+\s+[0-9A-Fa-f]+\s+[0-9A-Fa-f]+\s+(dg_[a-z0-9_]+)(\s|$)') { $Matches[1] }
})
foreach ($name in $expectedExports) { if ($exportNames -notcontains $name) { throw "Core DLL is missing $name" } }
Write-Step ("core DLL: all {0} bound C ABI exports present" -f $expectedExports.Count)

$identifier = [Guid]::NewGuid().ToString('N')
$stageDirectory = Join-Path $distributionDirectory ".windows-amd64-$identifier"
Assert-DistributionPath $stageDirectory
New-Item -ItemType Directory -Path $stageDirectory | Out-Null
try {
    $mygoOutput = Join-Path $stageDirectory 'mygo'
    $environmentScript = Join-Path $PSScriptRoot 'env.ps1'
    $env:CGO_ENABLED = '0'
    Write-Step 'MyGo: building the native automation bridge and Windows GUI executable'
    Invoke-Checked $environmentScript @('go', '-C', 'internal/nativeautomationbridge', 'build', './...')
    Invoke-Checked $environmentScript @('go', 'tool', 'mygo', 'build', '-platform', 'windows/amd64',
        '-skip-dmg', '-skip-notarize', '-skip-installer', '-o', $mygoOutput)
    $builtDirectory = Join-Path $mygoOutput 'windows-amd64'
    Assert-Pe (Join-Path $builtDirectory 'DringgPhone.exe') $false
    $layoutDirectory = Join-Path $stageDirectory 'layout'
    $packageDirectory = Join-Path $layoutDirectory 'DringgPhoneDev'
    New-Item -ItemType Directory -Path $packageDirectory -Force | Out-Null
    Get-ChildItem -LiteralPath $builtDirectory -Force | ForEach-Object {
        Copy-Item -LiteralPath $_.FullName -Destination $packageDirectory -Recurse -Force
    }
    Copy-Item -LiteralPath $coreDll -Destination (Join-Path $packageDirectory 'dringg.dll') -Force

    $searchDirectories = @(@($coreDependencies, (Split-Path -Parent $coreDll)) | Where-Object { $_ })
    $redistDirectory = $env:VCToolsRedistDir
    if (-not $redistDirectory) { $redistDirectory = Join-Path (Find-VsInstallation) 'VC\Redist\MSVC\v143' }
    $runtimeDirectory = Join-Path $redistDirectory 'x64\Microsoft.VC143.CRT'
    if (Test-Path -LiteralPath $runtimeDirectory) { $searchDirectories += $runtimeDirectory }
    $pending = New-Object 'System.Collections.Generic.Queue[string]'
    $visited = New-Object 'System.Collections.Generic.HashSet[string]' ([StringComparer]::OrdinalIgnoreCase)
    $pending.Enqueue((Join-Path $packageDirectory 'DringgPhone.exe'))
    Get-ChildItem -LiteralPath $packageDirectory -Filter '*.dll' -File | ForEach-Object { $pending.Enqueue($_.FullName) }
    while ($pending.Count -gt 0) {
        $image = $pending.Dequeue()
        if (-not $visited.Add([IO.Path]::GetFileName($image))) { continue }
        foreach ($dependency in @(Get-Dependencies $image)) {
            if (Test-SystemLibrary $dependency) { continue }
            $destination = Join-Path $packageDirectory $dependency
            if (-not (Test-Path -LiteralPath $destination)) {
                $source = $null
                foreach ($directory in $searchDirectories) {
                    $candidate = Join-Path $directory $dependency
                    if (Test-Path -LiteralPath $candidate -PathType Leaf) { $source = $candidate; break }
                }
                if (-not $source) { throw "Missing required DLL $dependency; set DRINGG_CORE_DEPS_DIR_AMD64" }
                Copy-Item -LiteralPath $source -Destination $destination
            }
            Assert-Pe $destination $true
            $pending.Enqueue($destination)
        }
    }
    if ($buildCore) {
        $coreDirectory = Join-Path $repoDirectory 'build\desktop-mygo\core-windows-x64'
        New-Item -ItemType Directory -Path $coreDirectory -Force | Out-Null
        Get-ChildItem -LiteralPath $packageDirectory -Filter '*.dll' -File | ForEach-Object {
            Copy-Item -LiteralPath $_.FullName -Destination $coreDirectory -Force
        }
    }
    @"
Dringg Phone Dev $version (windows/amd64), org.dringg.phone.mygo.dev.
Keep the executable, dringg.dll, runtime DLLs and resources together.
Development package: no Authenticode signature or installer. Built without launching the app.
"@ | Set-Content -LiteralPath (Join-Path $packageDirectory 'DEV-PACKAGE.txt') -Encoding UTF8
    $archiveName = "dringgphone-dev-$version-windows-amd64.zip"
    $stagedArchive = Join-Path $stageDirectory $archiveName
    Compress-Archive -LiteralPath $packageDirectory -DestinationPath $stagedArchive -CompressionLevel Optimal
    $finalLayout = Join-Path $distributionDirectory 'windows-amd64'
    $finalArchive = Join-Path $distributionDirectory $archiveName
    $oldLayout = Join-Path $distributionDirectory ".windows-amd64-previous-$identifier"
    $oldArchive = Join-Path $distributionDirectory ".windows-amd64-previous-$identifier.zip"
    if (Test-Path -LiteralPath $finalLayout) { Move-DistributionPath $finalLayout $oldLayout }
    try {
        if (Test-Path -LiteralPath $finalArchive) { Move-DistributionPath $finalArchive $oldArchive }
        try {
            Move-DistributionPath $layoutDirectory $finalLayout
            Move-DistributionPath $stagedArchive $finalArchive
        } catch {
            Remove-DistributionPath $finalLayout
            if (Test-Path -LiteralPath $oldArchive) { Move-DistributionPath $oldArchive $finalArchive }
            throw
        }
    } catch {
        if (Test-Path -LiteralPath $oldLayout) { Move-DistributionPath $oldLayout $finalLayout }
        throw
    }
    Remove-DistributionPath $oldLayout
    Remove-DistributionPath $oldArchive
    Write-Step "MyGo Windows development package: $finalArchive"
} finally {
    Remove-DistributionPath $stageDirectory
}
