@echo off
setlocal EnableExtensions
set "ROOT=%~dp0"
call :contains "frameworks\v\_platform\Dockerfile" "sha256sum -c -" || exit /b 1
call :contains "frameworks\nim\_platform\Dockerfile" "export NOSSL=1 NOREMOTEUPDATE=1" || exit /b 1
call :contains "frameworks\nim\caprese\server.nim" "addEchoIdHeader" || exit /b 1
call :contains "frameworks\dart\_platform\Dockerfile" "ARG DART_IMAGE=dart:3.14.1" || exit /b 1
call :contains "frameworks\dart\_platform\Dockerfile" "jet_server-0.3.0.tar.gz" || exit /b 1
call :contains "frameworks\node\_platform\Dockerfile" "--legacy-peer-deps" || exit /b 1
call :contains "frameworks\rust\ruvel\main.rs" "app.serve(listener)" || exit /b 1
call :contains "frameworks\java\activej\Main.java" "RoutingServlet.builder(reactor)" || exit /b 1
if not exist "%ROOT%frameworks\nim\_disabled-hashi" (echo FAIL: missing disabled Hashi directory & exit /b 1)
if not exist "%ROOT%frameworks\c\_disabled-apex" (echo FAIL: missing disabled Apex directory & exit /b 1)
if exist "%ROOT%frameworks\nim\hashi" (echo FAIL: legacy active Hashi directory exists & exit /b 1)
if exist "%ROOT%frameworks\c\apex" (echo FAIL: legacy active Apex directory exists & exit /b 1)
echo PASS: fixed benchmark checkout markers found in %ROOT%
exit /b 0

:contains
findstr /L /C:%2 "%ROOT%%~1" >nul
if errorlevel 1 (echo FAIL: %~1 is missing expected marker: %~2 & exit /b 1)
exit /b 0
