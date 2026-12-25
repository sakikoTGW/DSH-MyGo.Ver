@echo off
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0..\tools\genui-compare\start.ps1" %*
exit /b %errorlevel%
