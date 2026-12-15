@echo off
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0dji4sim-cloud.ps1" %*
exit /b %errorlevel%
