@echo off
setlocal EnableExtensions
cd /d "%~dp0\.." || exit /b 2

where docker >nul 2>&1 || (echo docker CLI not found 1>&2 & exit /b 1)
docker info >nul 2>&1 || (echo Docker Engine is not reachable 1>&2 & exit /b 1)
docker compose version >nul 2>&1 || (echo Docker Compose v2 is required 1>&2 & exit /b 1)
docker buildx version >nul 2>&1 || (echo Docker Buildx/BuildKit is required 1>&2 & exit /b 1)
docker compose config --quiet
if errorlevel 1 (echo docker compose config failed; check .env and compose files 1>&2 & exit /b 1)

for /f "tokens=1,2" %%A in ('docker info --format "{{.NCPU}} {{.MemTotal}}"') do (
  set "DOCKER_NCPU=%%A"
  set "DOCKER_MEM=%%B"
)
powershell -NoProfile -ExecutionPolicy Bypass -Command "if ([int]$env:DOCKER_NCPU -lt 8 -or [double]$env:DOCKER_MEM -lt 17179869184) { exit 1 }" >nul 2>&1
if errorlevel 1 (
  echo Docker Engine must expose at least 8 CPUs and 16 GiB RAM. Increase Docker Desktop/VM resources. 1>&2
  exit /b 1
)

echo Inspecting saved benchmark coverage (snapshot is authoritative; results.json is a dashboard projection).
docker compose --profile bench run --no-deps --build --rm runner plan
if errorlevel 1 exit /b %ERRORLEVEL%

echo Starting PARTIAL benchmark (Zrk load generator; 4 runner threads on an 8-CPU Docker VM).
docker compose --profile bench run --build --rm runner run -mode partial -threads 4 %*
set "RC=%ERRORLEVEL%"
docker compose --profile bench stop postgres >nul 2>&1
exit /b %RC%
