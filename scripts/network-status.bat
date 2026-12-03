@echo off
setlocal EnableExtensions
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0network-status.ps1" %*
exit /b %ERRORLEVEL%
