@echo off
setlocal EnableExtensions
rem NETWORK mode on Windows: coordinator + Zrk on this machine, frameworks/ORMs on the DUT.
rem Prerequisites: BENCH_API_TOKEN, BENCH_COORDINATOR_URL, and (to register) BENCH_DUT_AGENT_URL/TOKEN.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0bench-network.ps1" %*
exit /b %ERRORLEVEL%
