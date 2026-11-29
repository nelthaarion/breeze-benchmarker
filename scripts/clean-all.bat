@echo off
setlocal EnableExtensions
cd /d "%~dp0\.." || exit /b 2

if /I "%~1"=="/y" goto confirmed
if /I "%~1"=="-y" goto confirmed
echo This removes this Compose project's containers, networks, images and named volumes.
echo The bench-data and bench-results volumes (history/results) will be deleted.
set /p "ANSWER=Type DELETE to continue: "
if /I not "%ANSWER%"=="DELETE" (
  echo Cancelled.
  exit /b 1
)

:confirmed
where docker >nul 2>&1 || (echo docker CLI not found 1>&2 & exit /b 1)
docker info >nul 2>&1 || (echo Docker Engine is not reachable 1>&2 & exit /b 1)

docker compose --profile bench --profile api down --remove-orphans --volumes --rmi all
if errorlevel 1 exit /b 1

for /f "usebackq tokens=*" %%C in (`docker ps -aq --filter "label=benchplatform.project=framework-bench" --filter "label=benchplatform.sut=1"`) do docker rm -f %%C >nul
for /f "usebackq tokens=*" %%C in (`docker ps -aq --filter "label=benchplatform.project=framework-bench" --filter "label=benchplatform.temp=1"`) do docker rm -f %%C >nul
for /f "usebackq tokens=*" %%I in (`docker image ls -q --filter "reference=bench-framework-*" --filter "label=benchplatform.project=framework-bench"`) do docker image rm -f %%I >nul
for /f "usebackq tokens=*" %%I in (`docker image ls -q --filter "reference=bench-orm-*" --filter "label=benchplatform.project=framework-bench"`) do docker image rm -f %%I >nul
docker network rm benchnet benchload >nul 2>&1

echo Full cleanup complete. Named history/result volumes and benchmark images were removed.
exit /b 0
