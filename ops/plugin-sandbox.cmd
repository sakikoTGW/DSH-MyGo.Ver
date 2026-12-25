@echo off
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0..\scripts\plugin-sandbox.ps1" %*
