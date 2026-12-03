# Show the network coordinator's status.
$ErrorActionPreference = "Stop"
if (-not $env:BENCH_API_TOKEN) { throw "set BENCH_API_TOKEN to the coordinator token" }
$coord = if ($env:BENCH_COORDINATOR_URL) { $env:BENCH_COORDINATOR_URL } else { "http://127.0.0.1:8090" }
Invoke-RestMethod -Uri "$coord/api/v1/status" -Headers @{ Authorization = "Bearer $env:BENCH_API_TOKEN" } |
    ConvertTo-Json -Depth 10
