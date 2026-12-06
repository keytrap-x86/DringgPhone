# Portable compiler for Go's MSVC-compatible external linker. No machine-wide installation.
# Official release asset digest: https://github.com/llvm/llvm-project/releases/tag/llvmorg-21.1.8
function Ensure-DringgLLVM {
    $compilerVersion = '21.1.8'
    $compilerHash = '7a5386c26497db1691f320121e5b113364dd0274b98e55f15f4dbc00c0450113'
    $toolsDirectory = Join-Path $script:RepoRoot ".deps\tools\llvm-$compilerVersion"
    $compiler = Join-Path $toolsDirectory 'bin\clang.exe'
    $linker = Join-Path $toolsDirectory 'bin\lld-link.exe'
    $stamp = Join-Path $toolsDirectory '.verified-source-sha256'
    if ((Test-Path -LiteralPath $compiler) -and (Test-Path -LiteralPath $linker) -and
        (Test-Path -LiteralPath $stamp) -and (Get-Content -LiteralPath $stamp -Raw).Trim() -eq $compilerHash) {
        return $toolsDirectory
    }
    $archive = Join-Path $script:RepoRoot ".deps\downloads\LLVM-$compilerVersion-win64.exe"
    Get-VerifiedDownload "https://github.com/llvm/llvm-project/releases/download/llvmorg-$compilerVersion/LLVM-$compilerVersion-win64.exe" $archive $compilerHash
    $extractor = Get-Command 7z.exe -ErrorAction SilentlyContinue
    $extractorPath = if ($extractor) { $extractor.Source } else { Join-Path $env:ProgramFiles '7-Zip\7z.exe' }
    if (-not (Test-Path -LiteralPath $extractorPath)) { throw '7-Zip is required to extract the portable LLVM compiler' }
    $probe = $toolsDirectory
    while ($probe -and $probe.Length -ge $script:RepoRoot.Length) {
        if ((Test-Path -LiteralPath $probe) -and ((Get-Item -LiteralPath $probe -Force).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "Refusing to extract the compiler through a junction or symlink: $probe"
        }
        $probe = [IO.Path]::GetDirectoryName($probe)
    }
    New-Item -ItemType Directory -Path $toolsDirectory -Force | Out-Null
    $extractionLog = Join-Path $script:RepoRoot 'build\llvm-extract.log'
    New-Item -ItemType Directory -Path (Split-Path -Parent $extractionLog) -Force | Out-Null
    & $extractorPath x $archive "-o$toolsDirectory" -y 'bin/clang.exe' 'bin/lld-link.exe' 'lib/clang/*' *> $extractionLog
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $compiler) -or -not (Test-Path -LiteralPath $linker)) {
        throw "Portable LLVM extraction failed; see $extractionLog"
    }
    Set-Content -LiteralPath $stamp -Value $compilerHash -Encoding ASCII
    return $toolsDirectory
}
