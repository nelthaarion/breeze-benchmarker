# Run this ON THE DEVICE UNDER TEST (machine B), on Windows: start the measurement agent and
# PostgreSQL, wait for health, and register the agent with the coordinator when its URL is known.
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
if (-not $env:BENCH_AGENT_TOKEN) { throw "set BENCH_AGENT_TOKEN to a random secret of at least 16 characters" }
if (-not (Get-Command docker -ErrorAction SilentlyContinue)) { throw "docker CLI not found" }

Write-Host "Starting the DUT measurement agent and PostgreSQL ..."
docker compose -f (Join-Path $root "docker-compose.dut.yml") up -d --build
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "Waiting for the agent to become healthy ..."
$healthy = $false
for ($i = 0; $i -lt 60; $i++) {
    try {
        Invoke-RestMethod -Uri "http://127.0.0.1:8100/health" | Out-Null
        $healthy = $true
        break
    } catch { Start-Sleep -Seconds 2 }
}
if (-not $healthy) { throw "agent did not become healthy; check docker compose -f docker-compose.dut.yml logs agent" }
Write-Host "agent is healthy."

if ($env:BENCH_COORDINATOR_URL) {
    if (-not $env:BENCH_API_TOKEN) { throw "registering the DUT needs the coordinator token in BENCH_API_TOKEN" }
    if (-not $env:BENCH_DUT_AGENT_URL) {
        $ip = (Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue |
            Where-Object { $_.IPAddress -notlike "127.*" -and $_.IPAddress -notlike "169.254.*" } |
            Select-Object -First 1).IPAddress
        if (-not $ip) { throw "set BENCH_DUT_AGENT_URL to the address machine A uses for this agent" }
        $env:BENCH_DUT_AGENT_URL = "http://${ip}:8100"
    }
    $confirm = ($env:BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION -eq "1")
    $body = @{ url = $env:BENCH_DUT_AGENT_URL; token = $env:BENCH_AGENT_TOKEN; confirm_isolation = $confirm } |
        ConvertTo-Json -Compress
    Write-Host "Registering $env:BENCH_DUT_AGENT_URL with $env:BENCH_COORDINATOR_URL ..."
    $reg = Invoke-RestMethod -Method Post -Uri "$env:BENCH_COORDINATOR_URL/api/v1/dut/register" `
        -Headers @{ Authorization = "Bearer $env:BENCH_API_TOKEN" } `
        -ContentType "application/json" -Body $body
    Write-Host "DUT registered: $($reg.host) | isolated: $($reg.isolated) | RAPL: $($reg.rapl_available)"
} else {
    Write-Host "BENCH_COORDINATOR_URL is not set: the agent is running. Register it from machine A with"
    Write-Host "  curl -X POST -H `"Authorization: Bearer `$BENCH_API_TOKEN`" -H `"Content-Type: application/json`" -d '{`"url`":`"http://<this-machine>:8100`",`"token`":`"$env:BENCH_AGENT_TOKEN`"}' `$env:BENCH_COORDINATOR_URL/api/v1/dut/register"
}
