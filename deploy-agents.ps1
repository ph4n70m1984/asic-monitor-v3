$ErrorActionPreference = "Continue"

$LocalBin    = Join-Path $PSScriptRoot "bin\site-agent-linux-arm64"
$RelayUrl    = "http://95.30.250.247:8899"
$SshUser     = "root"
$PollSec     = "90"
$ScanMins    = "5"
$Concurrency = "2"

$SshOpts = @("-o", "StrictHostKeyChecking=accept-new", "-o", "ConnectTimeout=10")
$ScpOpts = @("-O") + $SshOpts

if (-not (Test-Path $LocalBin)) {
    Write-Error "Binary not found: $LocalBin"
    exit 1
}

$hosts = @(
    @{ IP="10.10.0.7";  Tag="A_237"; Key="supersecret237";              Cidr="192.168.237.0/24"; Name="site_237"; Wl="0" }
    @{ IP="10.10.0.38"; Tag="S_230"; Key="supersecret230";              Cidr="192.168.230.0/24"; Name="site_230"; Wl="0" }
    @{ IP="10.10.0.8";  Tag="A_240"; Key="rel_a240_9f4c8a2e71b6d305"; Cidr="192.168.240.0/24"; Name="site_240"; Wl="0" }
    @{ IP="10.10.0.10"; Tag="A_239"; Key="rel_a239_4d8b17e63a9c52f0"; Cidr="192.168.239.0/24"; Name="site_239"; Wl="0" }
    @{ IP="10.10.0.9";  Tag="A_241"; Key="rel_a241_c72e50a98b1463d2"; Cidr="192.168.241.0/24"; Name="site_241"; Wl="0" }
    @{ IP="10.10.0.13"; Tag="A_234"; Key="rel_a234_6e1b94d27c853a0f"; Cidr="192.168.234.0/24"; Name="site_234"; Wl="0" }
    @{ IP="10.10.0.11"; Tag="A_235"; Key="rel_a235_2f9c63e81a475b0d"; Cidr="192.168.235.0/24"; Name="site_235"; Wl="0" }
    @{ IP="10.10.0.12"; Tag="A_244"; Key="rel_a244_5b7d28a46f193c8e"; Cidr="192.168.244.0/24"; Name="site_244"; Wl="0" }
)

foreach ($h in $hosts) {
    Write-Host ""
    Write-Host "=========================================="
    Write-Host ">>> [$($h.Name)] $($h.IP) (tag=$($h.Tag), cidr=$($h.Cidr), wl=$($h.Wl))"
    Write-Host "=========================================="

    $initContent = @"
#!/bin/sh /etc/rc.common

START=99
STOP=10
USE_PROCD=1

start_service() {
    procd_open_instance
    procd_set_param command /usr/bin/site-agent
    procd_set_param env \
        RELAY_URL="$RelayUrl" \
        SITE_TAG="$($h.Tag)" \
        API_KEY="$($h.Key)" \
        SITE_CIDR="$($h.Cidr)" \
        POLL_SEC="$PollSec" \
        SCAN_MINS="$ScanMins" \
        CONCURRENCY="$Concurrency" \
        CHECK_WHITELIST="$($h.Wl)"
    procd_set_param respawn
    procd_set_param stdout 1
    procd_set_param stderr 1
    procd_close_instance
}
"@ -replace "`r`n", "`n"

    $tmpInit = Join-Path $env:TEMP "asic-agent-$($h.Tag)"
    [System.IO.File]::WriteAllText($tmpInit, $initContent, [System.Text.UTF8Encoding]::new($false))

    ssh @SshOpts "$SshUser@$($h.IP)" "/etc/init.d/asic-agent stop 2>/dev/null || true; killall site-agent 2>/dev/null || true"
    if ($LASTEXITCODE -ne 0) {
        Write-Warning "SSH failed for $($h.Name) ($($h.IP)) - skipping"
        Remove-Item $tmpInit -Force -ErrorAction SilentlyContinue
        continue
    }

    scp @ScpOpts $LocalBin "$SshUser@$($h.IP):/usr/bin/site-agent"
    scp @ScpOpts $tmpInit   "$SshUser@$($h.IP):/etc/init.d/asic-agent"

    ssh @SshOpts "$SshUser@$($h.IP)" "sed -i 's/\r$//' /etc/init.d/asic-agent && chmod +x /usr/bin/site-agent /etc/init.d/asic-agent && /etc/init.d/asic-agent enable && /etc/init.d/asic-agent start"
    Remove-Item $tmpInit -Force -ErrorAction SilentlyContinue

    Write-Host ">>> [$($h.Name)] DONE"
}