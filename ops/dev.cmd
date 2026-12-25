@echo off
chcp 65001 >nul
rem Dev instance: build and run beside the installed app. See ops\dev.ps1.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0dev.ps1" %*
exit /b %ERRORLEVEL%
