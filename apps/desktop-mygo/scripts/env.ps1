# Windows counterpart of env.sh. Dot-source to configure this process, or pass a command and arguments.
# Example: powershell -NoProfile -File scripts/env.ps1 go test -short ./internal/core/...
param([Parameter(Position = 0, ValueFromRemainingArguments = $true)][string[]]$Command)

$ErrorActionPreference = 'Stop'
$appDirectory = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$repoDirectory = (Resolve-Path -LiteralPath (Join-Path $appDirectory '..\..')).Path
$env:GOTOOLCHAIN = if ($env:GOTOOLCHAIN_DRINGG) { $env:GOTOOLCHAIN_DRINGG } else { 'go1.27.4' }
$testTemporaryDirectory = Join-Path $appDirectory '.local\test-tmp'
New-Item -ItemType Directory -Force -Path $testTemporaryDirectory | Out-Null
$env:TMPDIR = $testTemporaryDirectory
$env:TMP = $testTemporaryDirectory
$env:TEMP = $testTemporaryDirectory
if (-not $env:DRINGG_CORE_LIB) {
    $env:DRINGG_CORE_LIB = Join-Path $repoDirectory 'build\desktop-mygo\core-windows-x64\dringg.dll'
}
if (-not $env:DRINGG_GO_ONLINE) { $env:GOPROXY = 'off' }

if ($Command.Count -gt 0) {
    Push-Location -LiteralPath $appDirectory
    try {
        $program = $Command[0]
        $programArguments = @($Command | Select-Object -Skip 1)
        & $program @programArguments
        $commandExitCode = $LASTEXITCODE
    } finally { Pop-Location }
    exit $commandExitCode
}
