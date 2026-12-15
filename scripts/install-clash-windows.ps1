#Requires -RunAsAdministrator
[CmdletBinding()]
param(
    [string]$InstallDir = "$env:ProgramData\DJI4SIM\proxy"
)

$ErrorActionPreference = "Stop"
$mihomoVersion = "v1.19.35"
$mihomoUrls = @(
    "https://github.com/MetaCubeX/mihomo/releases/download/$mihomoVersion/mihomo-windows-amd64-$mihomoVersion.zip",
    "https://gh-proxy.com/https://github.com/MetaCubeX/mihomo/releases/download/$mihomoVersion/mihomo-windows-amd64-$mihomoVersion.zip",
    "https://ghproxy.net/https://github.com/MetaCubeX/mihomo/releases/download/$mihomoVersion/mihomo-windows-amd64-$mihomoVersion.zip"
)
$mihomoSha256 = "802bfedf75c9ae55dbf8140941467dffb38750e802a2332dc3f6ad66fc436a18"
$wintunVersion = "0.14.1"
$wintunUrls = @(
    "https://www.wintun.net/builds/wintun-$wintunVersion.zip",
    "https://pkgs.netbird.io/wintun/wintun-$wintunVersion.zip"
)
$wintunSha256 = "07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51"

function Get-Download {
    param([string[]]$Urls, [string]$Destination, [string]$ExpectedSha256)
    $errors = @()
    foreach ($Url in $Urls) {
        Remove-Item -LiteralPath $Destination -Force -ErrorAction SilentlyContinue
        Write-Host "  $Url"
        try {
            if (Get-Command curl.exe -ErrorAction SilentlyContinue) {
                & curl.exe --location --fail --silent --show-error --connect-timeout 15 --max-time 120 --output $Destination $Url
                if ($LASTEXITCODE -ne 0) {
                    throw "curl exit code $LASTEXITCODE"
                }
            } else {
                Invoke-WebRequest -Uri $Url -OutFile $Destination -UseBasicParsing -TimeoutSec 180
            }
            Assert-Hash -Path $Destination -Expected $ExpectedSha256
            return
        } catch {
            $errors += "$Url -> $($_.Exception.Message)"
        }
    }
    throw ("Download failed for all mirrors:`n" + ($errors -join "`n"))
}

function Assert-Hash {
    param([string]$Path, [string]$Expected)
    $actual = (Get-FileHash $Path -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $Expected.ToLowerInvariant()) {
        throw "SHA-256 mismatch for $Path (got $actual)"
    }
}

function Expand-ZipToTemp {
    param([string]$ZipPath, [string]$Name)
    $target = Join-Path ([System.IO.Path]::GetTempPath()) ("dji4sim-" + $Name + "-" + [guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Path $target | Out-Null
    Expand-Archive -LiteralPath $ZipPath -DestinationPath $target -Force
    return $target
}

$temp = Join-Path ([System.IO.Path]::GetTempPath()) ("dji4sim-clash-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $temp | Out-Null
try {
    $mihomoZip = Join-Path $temp "mihomo.zip"
    $wintunZip = Join-Path $temp "wintun.zip"
    Write-Host "Downloading mihomo $mihomoVersion..."
    Get-Download -Urls $mihomoUrls -Destination $mihomoZip -ExpectedSha256 $mihomoSha256
    Write-Host "Downloading Wintun $wintunVersion..."
    Get-Download -Urls $wintunUrls -Destination $wintunZip -ExpectedSha256 $wintunSha256

    $mihomoDir = Expand-ZipToTemp -ZipPath $mihomoZip -Name "mihomo"
    $wintunDir = Expand-ZipToTemp -ZipPath $wintunZip -Name "wintun"
    $mihomoExe = Get-ChildItem -Path $mihomoDir -Recurse -Filter "mihomo*.exe" | Select-Object -First 1
    $wintunDll = Get-ChildItem -Path $wintunDir -Recurse -Filter "wintun.dll" |
        Where-Object { $_.FullName -match 'amd64|x64|win64' } |
        Select-Object -First 1
    if (-not $mihomoExe) {
        throw "mihomo executable was not found in the downloaded archive"
    }
    if (-not $wintunDll) {
        throw "amd64 wintun.dll was not found in the downloaded archive"
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    Copy-Item -LiteralPath $mihomoExe.FullName -Destination (Join-Path $InstallDir "mihomo.exe") -Force
    Copy-Item -LiteralPath $wintunDll.FullName -Destination (Join-Path $InstallDir "wintun.dll") -Force
    $mihomoLicense = Get-ChildItem -Path $mihomoDir -Recurse -File |
        Where-Object { $_.Name -match '^(LICENSE|COPYING)' } |
        Select-Object -First 1
    if ($mihomoLicense) {
        Copy-Item -LiteralPath $mihomoLicense.FullName -Destination (Join-Path $InstallDir "LICENSE-mihomo") -Force
    }
    $wintunLicense = Get-ChildItem -Path $wintunDir -Recurse -File |
        Where-Object { $_.Name -match '^(LICENSE|COPYING)' } |
        Select-Object -First 1
    if ($wintunLicense) {
        Copy-Item -LiteralPath $wintunLicense.FullName -Destination (Join-Path $InstallDir "LICENSE-wintun") -Force
    }
    $configPath = Join-Path $InstallDir "config.yaml"
    if (-not (Test-Path $configPath)) {
        $template = Join-Path $PSScriptRoot "..\deploy\clash\config.example.yaml"
        if (Test-Path $template) {
            Copy-Item -LiteralPath $template -Destination $configPath
            Write-Host "Example config installed: $configPath (replace placeholder proxy settings before use)"
        }
    }
    Write-Host "mihomo installed: $InstallDir\mihomo.exe"
    Write-Host "wintun installed: $InstallDir\wintun.dll"
    Write-Host "License files (when present in upstream archives) are copied to the same directory."
    Write-Host "Proxy directory: $InstallDir"
} finally {
    Remove-Item -LiteralPath $temp -Recurse -Force -ErrorAction SilentlyContinue
}
