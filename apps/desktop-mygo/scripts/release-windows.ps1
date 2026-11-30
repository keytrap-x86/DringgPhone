<#
.SYNOPSIS
  Builds the Windows x64 MyGo release as one statically linked executable, without launching it.
.DESCRIPTION
  Uses an isolated /MT native dependency/core tree and a copied source project with mygo.release.json.
  The native C ABI is exported by the process image; no native DLL is shipped or extracted at runtime.
  The default development configuration, artifacts and data namespaces remain untouched.
#>
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$applicationDirectory = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$repositoryDirectory = (Resolve-Path -LiteralPath (Join-Path $applicationDirectory '..\..')).Path
. (Join-Path $repositoryDirectory 'scripts\windows-common.ps1')
. (Join-Path $repositoryDirectory 'scripts\ensure-llvm-windows.ps1')

function Invoke-ReleaseCommand([string]$Program, [string[]]$Arguments) {
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Program failed (exit $LASTEXITCODE)" }
}
function Quote-GoArgument([string]$Value) {
    if ($Value -notmatch '[\s''"]') { return $Value }
    if (-not $Value.Contains("'")) { return "'" + $Value + "'" }
    if (-not $Value.Contains('"')) { return '"' + $Value + '"' }
    throw 'A release build argument contains both quote characters and cannot be passed safely to Go'
}
function Write-ReleaseJson([string]$Path, $Value) {
    $json = $Value | ConvertTo-Json -Depth 8
    [IO.File]::WriteAllText($Path, $json + "`n", (New-Object Text.UTF8Encoding $false))
}
function Assert-ReleaseOutput([string]$Path) {
    $absolute = [IO.Path]::GetFullPath($Path)
    $base = [IO.Path]::GetFullPath((Join-Path $repositoryDirectory 'build\desktop-mygo')).TrimEnd('\')
    if (-not $absolute.StartsWith($base + '\', [StringComparison]::OrdinalIgnoreCase)) {
        throw "Release output resolves outside build/desktop-mygo: $absolute"
    }
    $probe = $absolute
    while ($probe) {
        if ((Test-Path -LiteralPath $probe) -and
            ((Get-Item -LiteralPath $probe -Force).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "Refusing to write a release through a symbolic link or junction: $probe"
        }
        $probe = [IO.Path]::GetDirectoryName($probe)
    }
}
function Assert-ReleasePe([string]$Path) {
    $bytes = [IO.File]::ReadAllBytes($Path)
    if ($bytes.Length -lt 256 -or [BitConverter]::ToUInt16($bytes, 0) -ne 0x5a4d) { throw 'Release is not a PE executable' }
    $offset = [BitConverter]::ToInt32($bytes, 60)
    if ($offset -lt 64 -or $offset -gt $bytes.Length - 94 -or [BitConverter]::ToUInt32($bytes, $offset) -ne 0x4550) {
        throw 'Release has an invalid PE header'
    }
    if ([BitConverter]::ToUInt16($bytes, $offset + 4) -ne 0x8664) { throw 'Release is not Windows x64' }
    if (([BitConverter]::ToUInt16($bytes, $offset + 22) -band 0x2000) -ne 0 -or
        [BitConverter]::ToUInt16($bytes, $offset + 24 + 68) -ne 2) { throw 'Release must be a GUI executable, not a DLL or console application' }
}

$releaseConfigurationPath = Join-Path $applicationDirectory 'mygo.release.json'
$configuration = Get-Content -LiteralPath $releaseConfigurationPath -Raw | ConvertFrom-Json
$version = [string]$configuration.version
if ($configuration.identifier -ne 'org.dringg.phone.mygo') { throw 'Expected the separate MyGo release identity' }
if ($version -notmatch '^[0-9A-Za-z.+-]+$' -or $version.Contains('..')) { throw 'Invalid release version' }
if ($configuration.windows.displayName -match '(?i)\bdev\b') { throw 'A release must not use development branding' }

$distributionDirectory = Join-Path $repositoryDirectory 'build\desktop-mygo\dist'
if ($env:DRINGG_DIST_SUBDIR) {
    if ($env:DRINGG_DIST_SUBDIR -notmatch '^[A-Za-z0-9][A-Za-z0-9._-]*$' -or $env:DRINGG_DIST_SUBDIR.Contains('..')) {
        throw 'DRINGG_DIST_SUBDIR must be a plain folder name'
    }
    $distributionDirectory = Join-Path $distributionDirectory $env:DRINGG_DIST_SUBDIR
}
Assert-ReleaseOutput $distributionDirectory
New-Item -ItemType Directory -Path $distributionDirectory -Force | Out-Null
Enter-VsDevEnvironment
$llvmDirectory = Ensure-DringgLLVM
$compiler = Join-Path $llvmDirectory 'bin\clang.exe'
& (Join-Path $repositoryDirectory 'scripts\build-deps-windows.ps1') -Runtime Static

$dependencyPrefix = Join-Path $repositoryDirectory 'third_party\install\windows-x64-static'
$coreBuildDirectory = Join-Path $repositoryDirectory 'build\desktop-mygo\core-build-windows-x64-static'
Assert-ReleaseOutput $coreBuildDirectory
Write-Step 'MyGo release core: Windows x64 with the static CRT'
Invoke-ReleaseCommand 'cmake.exe' @('-S', $repositoryDirectory, '-B', $coreBuildDirectory, '-G', 'Ninja',
    '-DCMAKE_C_COMPILER=cl', '-DCMAKE_CXX_COMPILER=cl', '-DCMAKE_BUILD_TYPE=Release',
    '-DCMAKE_MSVC_RUNTIME_LIBRARY=MultiThreaded', '-DDRINGG_WINDOWS_STATIC_CRT=ON',
    ('-DDRINGG_WINDOWS_DEPS_PREFIX=' + $dependencyPrefix), '-DDRINGG_BUILD_TESTS=OFF')
Invoke-ReleaseCommand 'cmake.exe' @('--build', $coreBuildDirectory, '--target', 'dringg_core')
$nativeLibraries = @(
    (Join-Path $coreBuildDirectory 'core\dringg_core.lib'),
    (Join-Path $dependencyPrefix 'pjsip\lib\pjproject.lib'),
    (Join-Path $dependencyPrefix 'lib\libssl.lib'),
    (Join-Path $dependencyPrefix 'lib\libcrypto.lib'),
    (Join-Path $dependencyPrefix 'lib\opus.lib'),
    (Join-Path $dependencyPrefix 'lib\sqlite3.lib')
)
foreach ($library in $nativeLibraries) {
    if (-not (Test-Path -LiteralPath $library -PathType Leaf)) { throw "Missing static release input: $library" }
    Assert-StaticCrt $library
}

$boundExports = @([regex]::Matches((Get-Content -LiteralPath (Join-Path $applicationDirectory 'internal\dgcore\lib.go') -Raw),
    '\{"(dg_[a-z0-9_]+)"') | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique)
if ($boundExports.Count -lt 20) { throw 'Cannot read the dgcore binding registration table' }
$buildIdentifier = [Guid]::NewGuid().ToString('N')
$workDirectory = Join-Path $repositoryDirectory "build\desktop-mygo\release-work\$buildIdentifier"
$projectDirectory = Join-Path $workDirectory 'project'
Assert-ReleaseOutput $projectDirectory
New-Item -ItemType Directory -Path $projectDirectory -Force | Out-Null

# Build the release configuration in a private source copy; never rewrite the working development config.
$excluded = @('build', '.local', '.git', '.mygo', 'desktop', 'desktop.exe', 'desktop-mygo')
Get-ChildItem -LiteralPath $applicationDirectory -Force | Where-Object {
    $_.Name -notin $excluded -and $_.Name -notlike 'mygo_windows_*.syso'
} | ForEach-Object { Copy-Item -LiteralPath $_.FullName -Destination $projectDirectory -Recurse -Force }
# The Windows release has no self-update files yet (docs/packaging.md, "Self-update releases": only the macOS pipeline
# writes them). Its project copy therefore drops the profile's `updates` section: the executable links no update feed and
# Settings says the copy does not update itself, instead of checking a feed that has no Windows manifest.
$windowsConfiguration = $configuration | Select-Object -Property * -ExcludeProperty updates
if ($null -ne $windowsConfiguration.PSObject.Properties['updates']) { throw 'The Windows project profile still has an updates section' }
Write-ReleaseJson (Join-Path $projectDirectory 'mygo.json') $windowsConfiguration

# lld-link's response file keeps native library paths unambiguous, including spaces.
$responseFile = Join-Path $workDirectory 'native-link.rsp'
$responseArguments = @()
foreach ($library in $nativeLibraries) {
    $path = $library.Replace('\', '/')
    $argument = if ($library -eq $nativeLibraries[0]) { '/WHOLEARCHIVE:' + $path } else { $path }
    $responseArguments += '"' + $argument + '"'
}
$responseArguments += @('ws2_32.lib', 'winmm.lib', 'ole32.lib', 'crypt32.lib', 'advapi32.lib', 'user32.lib', 'uuid.lib')
# clang's MSVC target does not translate Go's -mwindows switch. Keep the GUI subsystem
# explicit while retaining C startup so the statically linked C++ initializers run.
$responseArguments += @('/SUBSYSTEM:WINDOWS', '/ENTRY:mainCRTStartup')
$responseArguments += @($boundExports | ForEach-Object { '/EXPORT:' + $_ })
[IO.File]::WriteAllLines($responseFile, $responseArguments, (New-Object Text.UTF8Encoding $false))

# All Go commands keep the app's pinned toolchain/offline/temp convention. The only config selected in the
# source copy is the release config, and the controlled build flags exclude inspector and library overrides.
. (Join-Path $applicationDirectory 'scripts\env.ps1')
$releaseTags = @('release', 'mygo_static', 'mygo_noinspector', 'mygo_nodownload')
$env:GOFLAGS = '-mod=readonly -tags=' + ($releaseTags -join ',')
$env:CGO_ENABLED = '1'
$env:CC = (Quote-GoArgument $compiler) + ' --target=x86_64-pc-windows-msvc'
$env:CGO_CFLAGS = '-fms-runtime-lib=static'
$env:CGO_LDFLAGS = '-fms-runtime-lib=static'
$env:MYGO_INSPECTOR = '0'
$nativeLinkFlags = '-fms-runtime-lib=static -fuse-ld=lld ' + (Quote-GoArgument ('-Wl,@' + $responseFile.Replace('\', '/')))
$env:MYGO_LDFLAGS = '-linkmode=external -extldflags ' + (Quote-GoArgument $nativeLinkFlags)
$mygoOutputDirectory = Join-Path $workDirectory 'output'
$linkEnvironment = [ordered]@{}
foreach ($name in @('GOTOOLCHAIN', 'GOPROXY', 'GOFLAGS', 'CGO_ENABLED', 'CC', 'CGO_CFLAGS', 'CGO_LDFLAGS', 'MYGO_INSPECTOR', 'MYGO_LDFLAGS')) {
    $linkEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}
$receipt = [ordered]@{
    version = $version; identity = $configuration.identifier; platform = 'windows/amd64'
    projectDirectory = $projectDirectory; workDirectory = $workDirectory; coreBuildDirectory = $coreBuildDirectory
    nativeLibraries = $nativeLibraries; boundExports = $boundExports; linkerEnvironment = $linkEnvironment
    nativeResponseFile = $responseFile; builtExecutable = (Join-Path $mygoOutputDirectory 'windows-amd64\DringgPhone.exe')
    runtimeExecuted = $false; windowsRuntimeExecuted = $false; authenticodeSigned = $false
    nativeLibrariesAndCrtStatic = $true; runtimeExtraction = $false; development = $false; tags = $releaseTags
}
$receiptPath = Join-Path $workDirectory 'BUILD-RECEIPT.json'
Write-ReleaseJson $receiptPath $receipt
Write-ReleaseJson (Join-Path $workDirectory 'linker-env.json') $linkEnvironment
$staticTestPattern = '^(TestStatic.*|TestLoadAndVersion|TestEngineEventsLogsAudioErrorsDestroy|TestDestroyFromHandlerIsRefused|TestCoreSavedAccountsRoundTripAndEmptyHistory|TestCoreWithoutDatabaseRefusesPersistenceCalls)$'
Push-Location -LiteralPath $projectDirectory
try {
    Write-Step 'MyGo release: native bridge and optimized static GUI executable'
    Invoke-ReleaseCommand 'go.exe' @('-C', 'internal/nativeautomationbridge', 'build', './...')
    Invoke-ReleaseCommand 'go.exe' @('tool', 'mygo', 'build', '-platform', 'windows/amd64',
        '-skip-dmg', '-skip-notarize', '-skip-installer', '-o', $mygoOutputDirectory)
    # These tests load the core from their own linked image, use null audio/temporary storage,
    # and exercise callbacks only against refused loopback. They never open the application UI.
    Write-Step 'MyGo release: headless linked-core and callback verification'
    $env:DRINGG_REQUIRE_CORE = '1'
    Invoke-ReleaseCommand 'go.exe' @('test', '-count=1', '-timeout=2m', '-ldflags', $env:MYGO_LDFLAGS,
        '-run', $staticTestPattern, './internal/dgcore')
    $receipt.headlessLinkedCoreVerified = $true
    $receipt.headlessTestPattern = $staticTestPattern
} finally { Pop-Location }

$executable = $receipt.builtExecutable
Assert-ReleasePe $executable
$exportListing = & dumpbin.exe /nologo /exports $executable
if ($LASTEXITCODE -ne 0) { throw 'Cannot inspect the release C ABI exports' }
$exportNames = @($exportListing | ForEach-Object {
    if ($_ -match '^\s*\d+\s+[0-9A-Fa-f]+\s+[0-9A-Fa-f]+\s+(dg_[a-z0-9_]+)(\s|$)') { $Matches[1] }
})
foreach ($name in $boundExports) { if ($exportNames -notcontains $name) { throw "Static executable is missing $name" } }
$dependencyListing = & dumpbin.exe /nologo /dependents $executable
if ($LASTEXITCODE -ne 0) { throw 'Cannot inspect the release import table' }
$imports = @($dependencyListing | ForEach-Object {
    if ($_ -match '^\s+([A-Za-z0-9_.-]+\.dll)\s*$') { $Matches[1].ToLowerInvariant() }
} | Sort-Object -Unique)
if (-not $imports.Count) { throw 'The release has no readable import table' }
$systemImports = @('advapi32.dll','avrt.dll','bcrypt.dll','bcryptprimitives.dll','cfgmgr32.dll','combase.dll',
    'comctl32.dll','comdlg32.dll','crypt32.dll','d3d11.dll','dcomp.dll','dnsapi.dll','dwmapi.dll','dxgi.dll',
    'gdi32.dll','hid.dll','imm32.dll','iphlpapi.dll','kernel32.dll','msimg32.dll','mswsock.dll','ncrypt.dll',
    'netapi32.dll','normaliz.dll','ntdll.dll','ole32.dll','oleaut32.dll','powrprof.dll','propsys.dll',
    'psapi.dll','rpcrt4.dll','secur32.dll','setupapi.dll','shell32.dll','shlwapi.dll','user32.dll',
    'userenv.dll','usp10.dll','uxtheme.dll','version.dll','winhttp.dll','wininet.dll','winmm.dll',
    'wintrust.dll','wldap32.dll','ws2_32.dll','wtsapi32.dll')
foreach ($import in $imports) {
    if ($import -match '^(api-ms-win-crt-|msvcp|vcruntime|vccorlib|concrt|vcamp|vcomp|ucrtbase|msvcrt)' -or
        ($import -notin $systemImports -and $import -notmatch '^(api-ms-win-|ext-ms-win-)')) {
        throw "Static release still imports a non-system or CRT DLL: $import"
    }
}
$metadata = (Get-Item -LiteralPath $executable).VersionInfo
if ($metadata.FileDescription -match '(?i)\bdev\b' -or $metadata.ProductName -match '(?i)\bdev\b' -or
    $metadata.ProductVersion -ne $version) { throw 'Release VERSIONINFO does not match the production configuration' }
$goMetadata = & go.exe version -m $executable
if ($LASTEXITCODE -ne 0) { throw 'Cannot inspect the release Go build metadata' }
$tagLine = @($goMetadata | Where-Object { $_ -match '\s-tags=' }) -join ' '
foreach ($tag in @('release', 'mygo_static', 'mygo_noinspector')) {
    if ($tagLine -notmatch ('(^|[=,])' + [regex]::Escape($tag) + '([,\s]|$)')) { throw "Release build is missing tag $tag" }
}

$finalExecutable = Join-Path $distributionDirectory "dringgphone-$version-windows-amd64.exe"
Assert-ReleaseOutput $finalExecutable
$pendingExecutable = Join-Path $distributionDirectory ".release-$buildIdentifier.exe"
Assert-ReleaseOutput $pendingExecutable
Copy-Item -LiteralPath $executable -Destination $pendingExecutable
try { Move-Item -LiteralPath $pendingExecutable -Destination $finalExecutable -Force }
finally { if (Test-Path -LiteralPath $pendingExecutable) { Remove-Item -LiteralPath $pendingExecutable -Force } }
$receipt.executable = [IO.Path]::GetFileName($finalExecutable)
$receipt.executablePath = $finalExecutable
$receipt.bytes = (Get-Item -LiteralPath $finalExecutable).Length
$receipt.sha256 = Get-Sha256 $finalExecutable
$receipt.imports = $imports
$receipt.nonSystemDllImports = @()
$receipt.staticCrt = $true
$receipt.cAbiExports = $exportNames
$receipt.fileDescription = $metadata.FileDescription
$receipt.productName = $metadata.ProductName
$receipt.buildMetadata = $goMetadata
Write-ReleaseJson $receiptPath $receipt
Copy-Item -LiteralPath $receiptPath -Destination (Join-Path $repositoryDirectory 'build\desktop-mygo\RELEASE-BUILD-RECEIPT.json') -Force
$verification = [ordered]@{
    version = $version; identity = $configuration.identifier; platform = 'windows/amd64'
    executable = $receipt.executable; bytes = $receipt.bytes; sha256 = $receipt.sha256
    nativeLibrariesAndCrtStatic = $true; nonSystemDllImports = @(); imports = $imports
    tags = $releaseTags; runtimeExtraction = $false; development = $false; headlessLinkedCoreVerified = $true
    windowsRuntimeExecuted = $false; authenticodeSigned = $false; cAbiExports = $exportNames
}
Write-ReleaseJson (Join-Path $distributionDirectory "dringgphone-$version-windows-amd64.verification.json") $verification
Write-Step "single-file MyGo release: $finalExecutable"
Write-Host ("    {0} bytes; SHA256 {1}" -f $receipt.bytes, $receipt.sha256)
Write-Host ("    {0} bound C ABI exports; system imports: {1}" -f $boundExports.Count, ($imports -join ', '))
