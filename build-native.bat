@echo off
REM Windows native bundle. One recipe only: this calls src\scripts\build-native-windows.ps1,
REM which builds the Go backend, the PyInstaller shell, ensures PySide6.QtMultimedia (the
REM microphone, item 144) is installed, and asserts it is inside the bundle and the zip
REM before it says done.
REM Run from the repo root:  build-native.bat
setlocal
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0src\scripts\build-native-windows.ps1" %*
if errorlevel 1 exit /b 1
