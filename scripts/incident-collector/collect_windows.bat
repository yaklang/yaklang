@echo off
setlocal
set "SCRIPT=%~dp0collect_windows.ps1"
powershell.exe -NoLogo -NoProfile -ExecutionPolicy Bypass -File "%SCRIPT%" %*
exit /b %ERRORLEVEL%
