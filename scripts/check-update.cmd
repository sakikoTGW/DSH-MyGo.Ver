@echo off
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0check-update.ps1" %*
