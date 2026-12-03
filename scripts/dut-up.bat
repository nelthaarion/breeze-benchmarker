@echo off
setlocal EnableExtensions
rem Run ON THE DEVICE UNDER TEST: start the agent + PostgreSQL and register with the coordinator.
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0dut-up.ps1" %*
exit /b %ERRORLEVEL%
