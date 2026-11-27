# Helpers shared by the Windows build scripts (dot-sourced; Windows PowerShell 5.1 compatible).
# Nothing here changes the machine: environment changes are made to THIS process only.

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'   # Invoke-WebRequest / Expand-Archive progress bars are very slow in 5.1

$script:RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path

function Write-Step([string]$Message) { Write-Host "==> $Message" -ForegroundColor Cyan }

# Reads KEY=VALUE lines of a third_party/*.version file (comments and blank lines ignored).
function Read-VersionFile([string]$Path) {
    $result = @{}
    foreach ($line in Get-Content -LiteralPath $Path) {
        if ($line -match '^\s*#' -or $line -notmatch '=') { continue }
        $key, $value = $line -split '=', 2
        $result[$key.Trim()] = $value.Trim()
    }
    return $result
}

# Lower-case hex SHA-256 of a file, computed with certutil (present on every Windows).
function Get-Sha256([string]$Path) {
    $out = & certutil.exe -hashfile $Path SHA256
    if ($LASTEXITCODE -ne 0) { throw "certutil could not hash $Path" }
    # line 0: header, line 1: the hash (older Windows versions print it with spaces), line 2: status
    return ($out[1] -replace '\s', '').ToLowerInvariant()
}

# Downloads $Url to $Destination unless it is already there, then checks the SHA-256. A mismatching
# file is deleted and the script stops: nothing unverified is ever unpacked.
function Get-VerifiedDownload([string]$Url, [string]$Destination, [string]$Sha256) {
    $Sha256 = $Sha256.Trim().ToLowerInvariant()
    if (-not (Test-Path -LiteralPath $Destination)) {
        New-Item -ItemType Directory -Force -Path (Split-Path $Destination) | Out-Null
        Write-Host "    downloading $Url"
        # curl.exe ships with Windows 10 1803+; it follows redirects (GitHub release assets).
        & curl.exe -fsSL --retry 3 -o "$Destination.part" $Url
        if ($LASTEXITCODE -ne 0) { Remove-Item -Force -ErrorAction SilentlyContinue "$Destination.part"; throw "download failed: $Url" }
        Move-Item -Force "$Destination.part" $Destination
    }
    $got = Get-Sha256 $Destination
    if ($got -ne $Sha256) {
        Remove-Item -Force $Destination
        throw "SHA-256 mismatch for $Destination (expected $Sha256, got $got); file deleted, refusing to build"
    }
    Write-Host ("    verified {0} ({1:N1} MB, sha256 {2})" -f (Split-Path -Leaf $Destination), ((Get-Item $Destination).Length / 1MB), $got)
}

# Unpacks a .zip / .tar.gz with the bsdtar that ships with Windows 10+ into $Into (created).
function Expand-Source([string]$Archive, [string]$Into) {
    New-Item -ItemType Directory -Force -Path $Into | Out-Null
    & tar.exe -xf $Archive -C $Into
    if ($LASTEXITCODE -ne 0) { throw "could not unpack $Archive" }
}

# Runs one command line through cmd.exe with stdout+stderr appended to $Log. On failure prints the
# end of the log and throws. ProcessStartInfo passes the arguments verbatim (no PowerShell 5.1
# re-quoting of embedded quotes), and the child inherits this process's environment.
function Invoke-Logged([string]$Log, [string]$WorkDir, [string]$CommandLine) {
    Add-Content -LiteralPath $Log -Value "`r`n>>> [$WorkDir] $CommandLine"
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $env:ComSpec
    $psi.Arguments = '/d /s /c "' + $CommandLine + ' >> "' + $Log + '" 2>&1"'
    $psi.WorkingDirectory = $WorkDir
    $psi.UseShellExecute = $false
    $p = [System.Diagnostics.Process]::Start($psi)
    $p.WaitForExit()
    if ($p.ExitCode -ne 0) {
        Write-Host "---- last lines of $Log ----" -ForegroundColor Yellow
        Get-Content -LiteralPath $Log -Tail 60 | ForEach-Object { Write-Host $_ }
        throw "command failed (exit $($p.ExitCode)): $CommandLine`nfull log: $Log"
    }
}

# Locates Visual Studio 2022 (or Build Tools) with the x64 C++ toolset via vswhere.
function Find-VsInstallation {
    $vswhere = Join-Path ${env:ProgramFiles(x86)} 'Microsoft Visual Studio\Installer\vswhere.exe'
    if (-not (Test-Path $vswhere)) { throw "vswhere.exe not found: install Visual Studio 2022 or the Build Tools with 'Desktop development with C++'" }
    $path = & $vswhere -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
    if (-not $path) { throw "no Visual Studio installation with the x64 C++ toolset (Microsoft.VisualStudio.Component.VC.Tools.x86.x64) found" }
    return ($path | Select-Object -First 1)
}

# Imports the environment of VsDevCmd.bat (x64 host and target) into THIS PowerShell process, unless
# cl.exe is already on PATH (a Developer prompt). VS's own cmake, ninja, msbuild, lib and dumpbin
# come with it. Git for Windows puts a coreutils link.exe on PATH: make sure MSVC's wins.
function Enter-VsDevEnvironment {
    if (-not (Get-Command cl.exe -ErrorAction SilentlyContinue)) {
        $vs = Find-VsInstallation
        $devcmd = Join-Path $vs 'Common7\Tools\VsDevCmd.bat'
        Write-Host "    MSVC environment from $devcmd"
        $psi = New-Object System.Diagnostics.ProcessStartInfo
        $psi.FileName = $env:ComSpec
        $psi.Arguments = '/d /s /c ""' + $devcmd + '" -arch=x64 -host_arch=x64 -no_logo >nul && set"'
        $psi.UseShellExecute = $false
        $psi.RedirectStandardOutput = $true
        $p = [System.Diagnostics.Process]::Start($psi)
        $text = $p.StandardOutput.ReadToEnd()
        $p.WaitForExit()
        if ($p.ExitCode -ne 0) { throw "VsDevCmd.bat failed (exit $($p.ExitCode))" }
        $previousEnvironment = [Environment]::GetEnvironmentVariables('Process')
        foreach ($line in $text -split "`r?`n") {
            $i = $line.IndexOf('=')
            if ($i -gt 0) {
                $name = $line.Substring(0, $i)
                $value = $line.Substring($i + 1)
                # Windows PowerShell 5.1 deletes an environment entry when assigned ''. Leave
                # inherited empty values intact (Git's numbered config overrides require them).
                if ($value -eq '' -and $previousEnvironment.Contains($name) -and $previousEnvironment[$name] -eq '') { continue }
                Set-Item -Path ("env:" + $name) -Value $value
            }
        }
    }
    foreach ($tool in 'cl.exe', 'link.exe', 'lib.exe', 'cmake.exe', 'ninja.exe', 'msbuild.exe') {
        if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) { throw "$tool not found in the Visual Studio environment" }
    }
    $link = (Get-Command link.exe).Source
    if ($link -notmatch '\\VC\\Tools\\MSVC\\') { throw "link.exe resolves to $link (not MSVC's): fix PATH order" }
}

# Prepends directories to PATH for this process only.
function Add-ToPath([string[]]$Dirs) {
    foreach ($d in $Dirs) { $env:PATH = $d + ';' + $env:PATH }
}

# Static libraries need the same CRT as the consumer: checks that every object in $Lib that names a
# C runtime names the DLL CRT (/MD -> MSVCRT), none the static one (/MT -> LIBCMT).
function Assert-DynamicCrt([string]$Lib) {
    $directives = & dumpbin.exe /nologo /directives $Lib
    if ($LASTEXITCODE -ne 0) { throw "dumpbin failed on $Lib" }
    $static = @($directives | Select-String -Pattern '/DEFAULTLIB:"?LIBCMTD?(\.lib)?"?' -AllMatches)
    $debug = @($directives | Select-String -Pattern '/DEFAULTLIB:"?MSVCRTD(\.lib)?"?')
    if ($static.Count -gt 0 -or $debug.Count -gt 0) {
        throw "$Lib contains objects built with a static or debug CRT (/MT or /MDd); every library must use /MD"
    }
}

# The standalone Windows release selects /MT throughout its isolated dependency tree.
function Assert-StaticCrt([string]$Lib) {
    $directives = & dumpbin.exe /nologo /directives $Lib
    if ($LASTEXITCODE -ne 0) { throw "dumpbin failed on $Lib" }
    $dynamic = @($directives | Select-String -Pattern '/DEFAULTLIB:"?(MSVCRT|MSVCPRT)D?(\.lib)?"?|RuntimeLibrary=MD_')
    $debug = @($directives | Select-String -Pattern '/DEFAULTLIB:"?(LIBCMTD|LIBCPMTD)(\.lib)?"?|RuntimeLibrary=MTd_')
    if ($dynamic.Count -gt 0 -or $debug.Count -gt 0) {
        throw "$Lib contains objects built with a dynamic or debug CRT (/MD, /MDd or /MTd); static release libraries must use /MT"
    }
}
