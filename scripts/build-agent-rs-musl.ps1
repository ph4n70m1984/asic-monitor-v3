param(
    [ValidateSet("arm64", "amd64")]
    [string]$Arch = "arm64",
    [switch]$Upx
)

$ErrorActionPreference = "Stop"

$RootDir = Split-Path -Parent $PSScriptRoot
$AgentDir = Join-Path $RootDir "asic-site-agent-rs"
$OutDir = Join-Path $RootDir "dist\agent"

if ($Arch -eq "arm64") {
    $Target = "aarch64-unknown-linux-musl"
    $OutName = "site-agent-rs-linux-arm64"
} else {
    $Target = "x86_64-unknown-linux-musl"
    $OutName = "site-agent-rs-linux-amd64"
}

$OutBin = Join-Path $OutDir $OutName

Write-Host "=== Проверка зависимостей ===" -ForegroundColor Cyan
foreach ($cmd in @("zig", "cargo", "rustup", "cargo-zigbuild")) {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
        throw "Не найдена команда: $cmd"
    }
}

Write-Host "=== Установка Rust target: $Target ===" -ForegroundColor Cyan
rustup target add $Target

Write-Host "=== Сборка $OutName ($Target) ===" -ForegroundColor Cyan
Push-Location $AgentDir
try {
    cargo zigbuild --release --target $Target
} finally {
    Pop-Location
}

$BuiltBin = Join-Path $AgentDir "target\$Target\release\asic-site-agent-rs"
if (-not (Test-Path $BuiltBin)) {
    throw "Собранный бинарник не найден: $BuiltBin"
}

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
Copy-Item -Force $BuiltBin $OutBin

if ($Upx) {
    $UpxCmd = (Get-Command "upx" -ErrorAction SilentlyContinue).Source
    if (-not $UpxCmd) {
        $Candidates = @(
            (Join-Path (Get-Location) "upx.exe"),
            (Join-Path $PSScriptRoot "upx.exe"),
            (Join-Path $RootDir "upx.exe")
        )
        $UpxCmd = $Candidates | Where-Object { Test-Path $_ } | Select-Object -First 1
    }

    if ($UpxCmd) {
        Write-Host "=== Сжатие UPX ($UpxCmd) ===" -ForegroundColor Cyan
        & $UpxCmd --best --lzma $OutBin
        if ($LASTEXITCODE -ne 0) {
            & $UpxCmd --best $OutBin
        }
    } else {
        Write-Host "WARN: upx не найден, пропускаем сжатие" -ForegroundColor Yellow
    }
}

$Item = Get-Item $OutBin
$SizeMB = [math]::Round($Item.Length / 1MB, 2)
Write-Host ""
Write-Host "=== Готово ===" -ForegroundColor Green
Write-Host "Файл: $($Item.FullName) ($SizeMB MB)"