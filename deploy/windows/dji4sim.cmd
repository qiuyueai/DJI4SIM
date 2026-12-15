@echo off
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0dji4sim.ps1" %*
exit /b %errorlevel%
