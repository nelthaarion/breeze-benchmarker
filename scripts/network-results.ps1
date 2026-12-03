# Fetch the last published results.json from the network coordinator.
param([string]$Out = "")
$ErrorActionPreference = "Stop"
if (-not $env:BENCH_API_TOKEN) { throw "set BENCH_API_TOKEN to the coordinator token" }
$coord = if ($env:BENCH_COORDINATOR_URL) { $env:BENCH_COORDINATOR_URL } else { "http://127.0.0.1:8090" }
$root = Split-Path -Parent $PSScriptRoot
if (-not $Out) { $Out = Join-Path $root "results\network-results.json" }
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $Out) | Out-Null
Invoke-RestMethod -Uri "$coord/api/v1/results" -Headers @{ Authorization = "Bearer $env:BENCH_API_TOKEN" } -OutFile $Out
Write-Host "wrote $Out"
