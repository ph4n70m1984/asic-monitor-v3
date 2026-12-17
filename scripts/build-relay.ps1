$ErrorActionPreference = "Stop"

$outDir = "dist\relay"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

$env:CGO_ENABLED = "0"

Write-Host "=== Building relay-server (linux/amd64) ===" -ForegroundColor Cyan
$env:GOOS = "linux"
$env:GOARCH = "amd64"
go build -trimpath -ldflags="-s -w" -o "$outDir\relay-server-linux-amd64" .\cmd\relay-server

Write-Host "=== Building relay-server (windows/amd64) ===" -ForegroundColor Cyan
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -trimpath -ldflags="-s -w" -o "$outDir\relay-server-windows-amd64.exe" .\cmd\relay-server

Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue

Write-Host "`nDone! Artifacts in ${outDir}:" -ForegroundColor Green
Get-ChildItem $outDir | Format-Table Name, @{Name="SizeMB";Expression={[math]::Round($_.Length / 1MB, 2)}} -AutoSize