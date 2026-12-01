@echo off
setlocal EnableExtensions
if "%~1"=="" (
  echo Usage: single_run.bat ^<framework-or-orm-directory^> 1>&2
  echo Example: single_run.bat ..\frameworks\go\breeze 1>&2
  exit /b 2
)

for %%I in ("%~1") do set "TARGET=%%~fI"
if not exist "%TARGET%\benchmark.yaml" (
  echo Implementation directory not found or benchmark.yaml is missing: %~1 1>&2
  exit /b 2
)
for %%I in ("%~dp0.") do set "ROOT=%%~fI"

for /f "usebackq tokens=1,2 delims=|" %%A in (`powershell -NoProfile -ExecutionPolicy Bypass -Command "$root=[IO.Path]::GetFullPath($env:ROOT).TrimEnd('\','/'); $p=[IO.Path]::GetFullPath($env:TARGET); $fw=[IO.Path]::GetFullPath((Join-Path $root 'frameworks')).TrimEnd('\','/') + [IO.Path]::DirectorySeparatorChar; $orm=[IO.Path]::GetFullPath((Join-Path $root 'orms')).TrimEnd('\','/') + [IO.Path]::DirectorySeparatorChar; if ($p.StartsWith($fw,[StringComparison]::OrdinalIgnoreCase)) { $s='framework'; $rel=$p.Substring($fw.Length) } elseif ($p.StartsWith($orm,[StringComparison]::OrdinalIgnoreCase)) { $s='orm'; $rel=$p.Substring($orm.Length) } else { exit 2 }; $parts=$rel -split '[\\/]'; if ($parts.Length -ne 2 -or $parts[0].StartsWith('_') -or $parts[1].StartsWith('_')) { exit 2 }; Write-Output ($s + '|' + $parts[0] + '-' + $parts[1])"`) do (
  set "SUITE=%%A"
  set "IMPLEMENTATION_ID=%%B"
)
if not defined IMPLEMENTATION_ID (
  echo Target must be exactly frameworks\^<language^>\^<implementation^> or orms\^<language^>\^<implementation^>. 1>&2
  exit /b 2
)
cd /d "%ROOT%" || exit /b 2

where docker >nul 2>&1 || (echo docker CLI not found 1>&2 & exit /b 1)
docker info >nul 2>&1 || (echo Docker Engine is not reachable 1>&2 & exit /b 1)
docker compose version >nul 2>&1 || (echo Docker Compose v2 is required 1>&2 & exit /b 1)
docker buildx version >nul 2>&1 || (echo Docker Buildx/BuildKit is required 1>&2 & exit /b 1)

rem The base compose file always applies. The power override bind-mounts /sys/class/powercap for host
rem RAPL access; it is only valid on a Linux host, so it is opt-in on Windows (set BENCH_POWER_OVERRIDE=1).
set "COMPOSE=-f docker-compose.yml"
if "%BENCH_POWER_OVERRIDE%"=="1" if exist "docker-compose.power.yml" set "COMPOSE=%COMPOSE% -f docker-compose.power.yml"

docker compose %COMPOSE% config --quiet
if errorlevel 1 (
  echo docker compose config failed; check .env and compose files 1>&2
  exit /b 1
)

for /f "tokens=1,2" %%A in ('docker info --format "{{.NCPU}} {{.MemTotal}}"') do (
  set "DOCKER_NCPU=%%A"
  set "DOCKER_MEM=%%B"
)
powershell -NoProfile -ExecutionPolicy Bypass -Command "if ([int]$env:DOCKER_NCPU -lt 8 -or [double]$env:DOCKER_MEM -lt 17179869184) { exit 1 }" >nul 2>&1
if errorlevel 1 (
  echo Docker Engine must expose at least 8 CPUs and 16 GiB RAM. Increase Docker Desktop/VM resources. 1>&2
  exit /b 1
)

echo Selected target: %SUITE%/%IMPLEMENTATION_ID%
echo Inspecting the saved dataset before the run...
docker compose %COMPOSE% --profile bench run -T --no-deps --build --rm runner plan -kind %SUITE%
if errorlevel 1 exit /b 1

echo.
echo Running only %IMPLEMENTATION_ID% with the dataset's own settings (-inherit-settings).
echo Its measurements replace the stored ones; every other compatible implementation is kept.
if /I "%SUITE%"=="framework" (
  docker compose %COMPOSE% --profile bench run -T --build --rm runner run -mode partial -suites framework -inherit-settings -frameworks %IMPLEMENTATION_ID%
) else (
  docker compose %COMPOSE% --profile bench run -T --build --rm runner run -mode partial -suites orm -inherit-settings -orms %IMPLEMENTATION_ID%
)
if errorlevel 1 (
  set "RC=1"
) else (
  set "RC=0"
)

rem Stop the database: the run is a one-shot job, nothing should keep a container alive afterwards.
docker compose %COMPOSE% --profile bench stop postgres >nul 2>&1

echo.
echo Merged dataset after the run:
rem Informational only: the run above has already been published, so a failure to re-read the dataset
rem must not turn a successful run into a failed one.
docker compose %COMPOSE% --profile bench run -T --no-deps --rm runner plan -kind %SUITE%
if errorlevel 1 echo warning: could not re-read the merged dataset (the run itself succeeded) 1>&2
exit /b %RC%
