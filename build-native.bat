@echo off
REM Windows native bundle. One recipe only: this calls src\scripts\build-native-windows.ps1,
REM which builds the Go backend, the PyInstaller shell, ensures PySide6.QtMultimedia (the
REM microphone, item 144) is installed, and asserts it is inside the bundle and the zip
REM before it says done.
REM Run from the repo root:  build-native.bat
setlocal
REM 155: نسخة البرنامج مطلوبة، وبتتطبع جوه الحزمة (zaynox_buildver.py) وبتتختم على
REM الباك-إند، وبها النافذة تعرف نسختها بدل ما تعتمد على ملف .zaynox-version.
if "%~1"=="" (
  echo native build: version is required, e.g. build-native.bat native-win-155 1>&2
  exit /b 1
)
echo native build: version=%~1
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0src\scripts\build-native-windows.ps1" %*
if errorlevel 1 exit /b 1
