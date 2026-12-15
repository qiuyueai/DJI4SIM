param(
    [string]$GoExe = 'go',
    [string]$Output = ''
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
if (-not $Output) {
    $Output = Join-Path $root 'dist\dji4sim.exe'
}

Push-Location $root
try {
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'

    & $GoExe test ./...
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }

    New-Item -ItemType Directory -Force (Split-Path -Parent $Output) | Out-Null
    & $GoExe build -trimpath -ldflags='-s -w' -o $Output ./cmd/dji4sim
    exit $LASTEXITCODE
} finally {
    Pop-Location
}
