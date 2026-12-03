# NETWORK mode on Windows: register the DUT (when its coordinates are known), start a run through
# the Breeze coordinator, poll progress, and save results.json.
#
#   powershell -ExecutionPolicy Bypass -File scripts\bench-network.ps1 partial
#   powershell -ExecutionPolicy Bypass -File scripts\bench-network.ps1 single frameworks\go\breeze
#   powershell -ExecutionPolicy Bypass -File scripts\bench-network.ps1 partial threads=4 rounds=1
param(
    [string]$Mode = "partial",
    [Parameter(ValueFromRemainingArguments = $true)][string[]]$Rest
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$coord = if ($env:BENCH_COORDINATOR_URL) { $env:BENCH_COORDINATOR_URL } else { "http://127.0.0.1:8090" }
if (-not $env:BENCH_API_TOKEN) { throw "set BENCH_API_TOKEN to the coordinator token" }
$headers = @{ Authorization = "Bearer $env:BENCH_API_TOKEN" }

function Post-Json($url, $body) {
    $json = $body | ConvertTo-Json -Depth 12 -Compress
    Invoke-RestMethod -Method Post -Uri $url -Headers $headers -ContentType "application/json" -Body $json
}

Invoke-RestMethod -Uri "$coord/api/v1/status" -Headers $headers | Out-Null

if ($env:BENCH_DUT_AGENT_URL -and $env:BENCH_DUT_AGENT_TOKEN) {
    $confirm = ($env:BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION -eq "1")
    Write-Host "Registering DUT agent $env:BENCH_DUT_AGENT_URL ..."
    $reg = Post-Json "$coord/api/v1/dut/register" @{
        url = $env:BENCH_DUT_AGENT_URL
        token = $env:BENCH_DUT_AGENT_TOKEN
        confirm_isolation = $confirm
    }
    Write-Host "DUT registered: $($reg.host) | isolated: $($reg.isolated) | RAPL: $($reg.rapl_available)"
}

$config = @{ mode = $Mode }
if ($Mode -eq "single") {
    if ($Rest.Length -lt 1) { throw "single needs a target: frameworks\go\breeze or orms\go\gorm" }
    $target = $Rest[0]
    $full = [IO.Path]::GetFullPath((Join-Path $root $target))
    $fw = [IO.Path]::GetFullPath((Join-Path $root "frameworks")).TrimEnd('\') + '\'
    $orm = [IO.Path]::GetFullPath((Join-Path $root "orms")).TrimEnd('\') + '\'
    if ($full.StartsWith($fw, [StringComparison]::OrdinalIgnoreCase)) {
        $suite = "framework"; $rel = $full.Substring($fw.Length)
    } elseif ($full.StartsWith($orm, [StringComparison]::OrdinalIgnoreCase)) {
        $suite = "orm"; $rel = $full.Substring($orm.Length)
    } else { throw "target must live under frameworks\ or orms\: $target" }
    $parts = $rel -split '[\\/]'
    if ($parts.Length -ne 2) { throw "target must be exactly frameworks\language\name or orms\language\name" }
    $id = "$($parts[0])-$($parts[1])"
    $config.suites = @($suite)
    if ($suite -eq "framework") { $config.frameworks = @($id) } else { $config.orms = @($id) }
    $config.inherit_settings = $true
    $Rest = @($Rest | Select-Object -Skip 1)
}
foreach ($arg in $Rest) {
    if ($arg -notmatch '^([^=]+)=(.*)$') { throw "expected key=value, got '$arg'" }
    $key = $Matches[1]; $raw = $Matches[2]
    try { $config[$key] = ConvertFrom-Json $raw } catch { $config[$key] = $raw }
}

Write-Host "Starting $Mode run ..."
$run = Post-Json "$coord/api/v1/runs" $config
$runId = $run.id
Write-Host "Run $runId started. Polling every 10 s ..."
while ($true) {
    $s = Invoke-RestMethod -Uri "$coord/api/v1/runs/$runId/status" -Headers $headers
    $p = $s.progress
    Write-Host ("  {0,-10} {1}/{2} {3}" -f $s.status, $p.done, $p.total, $p.current)
    if ($s.status -eq "completed") { break }
    if ($s.status -in @("failed", "canceled", "interrupted")) {
        Write-Error "run error: $($s.error)"
        exit 1
    }
    Start-Sleep -Seconds 10
}
$out = Join-Path $root "results\network-results.json"
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $out) | Out-Null
Invoke-RestMethod -Uri "$coord/api/v1/results" -Headers $headers -OutFile $out
Write-Host "Wrote $out"
