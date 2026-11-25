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

echo Selected target: %SUITE%/%IMPLEMENTATION_ID%
echo Inspecting current saved endpoint data before the run...
docker compose --profile bench run --no-deps --build --rm runner plan -kind %SUITE% -id %IMPLEMENTATION_ID%
if errorlevel 1 exit /b %ERRORLEVEL%

echo Running only %IMPLEMENTATION_ID% in partial mode; compatible endpoint measurements will be retained.
if /I "%SUITE%"=="framework" (
  docker compose --profile bench run --build --rm runner run -mode partial -threads 4 -suites framework -frameworks %IMPLEMENTATION_ID%
) else (
  docker compose --profile bench run --build --rm runner run -mode partial -threads 4 -suites orm -orms %IMPLEMENTATION_ID%
)
set "RC=%ERRORLEVEL%"
docker compose --profile bench stop postgres >nul 2>&1
exit /b %RC%
