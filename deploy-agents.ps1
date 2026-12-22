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
    @{ IP="10.10.0.27"; Tag="R_120"; Key="supersecret120"; Cidr="192.168.120.0/24"; Name="roma_120"; Wl="1" }
    @{ IP="10.10.0.22"; Tag="R_122"; Key="supersecret122"; Cidr="192.168.122.0/24"; Name="roma_122"; Wl="1" }
    @{ IP="10.10.0.28"; Tag="R_123"; Key="supersecret123"; Cidr="192.168.123.0/24"; Name="roma_123"; Wl="1" }
    @{ IP="10.10.0.23"; Tag="R_124"; Key="supersecret124"; Cidr="192.168.124.0/24"; Name="roma_124"; Wl="1" }
    @{ IP="10.10.0.30"; Tag="R_125"; Key="supersecret125"; Cidr="192.168.125.0/24"; Name="roma_125"; Wl="1" }
    @{ IP="10.10.0.25"; Tag="R_126"; Key="supersecret126"; Cidr="192.168.126.0/24"; Name="roma_126"; Wl="1" }
    @{ IP="10.10.0.24"; Tag="R_127"; Key="supersecret127"; Cidr="192.168.2.0/24";   Name="roma_127"; Wl="1" }
    @{ IP="10.10.0.26"; Tag="R_128"; Key="supersecret128"; Cidr="192.168.2.0/24";   Name="roma_128"; Wl="1" }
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