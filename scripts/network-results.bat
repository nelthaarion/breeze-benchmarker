@echo off
setlocal EnableExtensions
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0network-results.ps1" %*
exit /b %ERRORLEVEL%
