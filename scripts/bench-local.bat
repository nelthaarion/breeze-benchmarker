@echo off
setlocal EnableExtensions
rem LOCAL mode on Windows: orchestrator, Zrk and every implementation share this machine.
rem Energy is published as shared_host_estimate; use bench-network.bat for the two-machine mode.
rem
rem Usage:
rem   scripts\bench-local.bat
rem   scripts\bench-local.bat full
rem   scripts\bench-local.bat single frameworks\go\breeze
rem   scripts\bench-local.bat partial threads=4 rounds=1
if "%~1"=="" (
  set "MODE=partial"
) else (
  set "MODE=%~1"
)
for %%I in ("%~dp0..") do set "ROOT=%%~fI"
cd /d "%ROOT%" || exit /b 2

if /I "%MODE%"=="single" (
  if "%~2"=="" (
    echo Usage: bench-local.bat single frameworks\go\breeze 1>&2
    exit /b 2
  )
  call "%ROOT%\single_run.bat" %2 %3 %4 %5 %6 %7 %8 %9
  exit /b %ERRORLEVEL%
)
if /I not "%MODE%"=="partial" if /I not "%MODE%"=="full" (
  echo Usage: bench-local.bat [partial^|full^|single] [target] [run flags...] 1>&2
  exit /b 2
)

where docker >nul 2>&1 || (echo docker CLI not found 1>&2 & exit /b 1)
docker info >nul 2>&1 || (echo Docker Engine is not reachable 1>&2 & exit /b 1)
docker compose version >nul 2>&1 || (echo Docker Compose v2 is required 1>&2 & exit /b 1)
docker buildx version >nul 2>&1 || (echo Docker Buildx/BuildKit is required 1>&2 & exit /b 1)

set "COMPOSE=-f docker-compose.yml"
if "%BENCH_POWER_OVERRIDE%"=="1" if exist "docker-compose.power.yml" set "COMPOSE=%COMPOSE% -f docker-compose.power.yml"
docker compose %COMPOSE% config --quiet
if errorlevel 1 (echo docker compose config failed; check .env and compose files 1>&2 & exit /b 1)

for /f "tokens=1,2" %%A in ('docker info --format "{{.NCPU}} {{.MemTotal}}"') do (
  set "DOCKER_NCPU=%%A"
  set "DOCKER_MEM=%%B"
)
powershell -NoProfile -ExecutionPolicy Bypass -Command "if ([int]$env:DOCKER_NCPU -lt 8 -or [double]$env:DOCKER_MEM -lt 17179869184) { exit 1 }" >nul 2>&1
if errorlevel 1 (
  echo Docker Engine must expose at least 8 CPUs and 16 GiB RAM. 1>&2
  exit /b 1
)

echo LOCAL mode: orchestrator, Zrk and every implementation share this machine.
echo Energy will be published as shared_host_estimate.
docker compose %COMPOSE% --profile bench run -T --build --rm runner run -mode %MODE% %2 %3 %4 %5 %6 %7 %8 %9
set "RC=%ERRORLEVEL%"
docker compose %COMPOSE% --profile bench stop postgres >nul 2>&1
exit /b %RC%
