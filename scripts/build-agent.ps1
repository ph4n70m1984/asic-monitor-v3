$ErrorActionPreference = "Stop"

$outDir = "dist\agent"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

$root = (Get-Location).Path
$libDir = "$root\third_party\asic-rs\target\aarch64-unknown-linux-musl\release"

Write-Host "=== Building site-agent (OpenWrt ARMv8 / linux/arm64) ===" -ForegroundColor Cyan

$env:CGO_ENABLED = "1"
$env:GOOS = "linux"
$env:GOARCH = "arm64"
$env:CC = "aarch64-linux-gnu-gcc"
$env:CGO_LDFLAGS = "-L$libDir -lasic_rs_ffi -lm -ldl -lpthread"

go build -trimpath -ldflags="-s -w" -o "$outDir\site-agent-linux-arm64" .\cmd\site-agent
if ($LASTEXITCODE -ne 0) {
    Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH, Env:CC, Env:CGO_LDFLAGS -ErrorAction SilentlyContinue
    Write-Host "ERROR: go build failed with exit code $LASTEXITCODE" -ForegroundColor Red
    exit $LASTEXITCODE
}

Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH, Env:CC, Env:CGO_LDFLAGS -ErrorAction SilentlyContinue

Write-Host "`nDone! Artifacts in ${outDir}:" -ForegroundColor Green
Get-ChildItem $outDir | Format-Table Name, LastWriteTime, @{Name="SizeMB";Expression={[math]::Round($_.Length / 1MB, 2)}} -AutoSize