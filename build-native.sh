#!/bin/sh
# usage: ./build-native.sh
#   -> dist/Zaynox-linux-amd64-native.tar.xz  (PySide6 GUI + bundled Go backend)
# Windows: run build-native.bat on a Windows machine (PyInstaller cannot cross-build).
set -e
cd "$(dirname "$0")"
go build -C src -trimpath -ldflags "-s -w -X companyapp/app.DefaultRepo=essamido52/company-app -X companyapp/app.NativeUI=1" -o /tmp/n4build/zaynox-backend ./cmd/zaynox
mkdir -p /tmp/n4build
GOOS=linux GOARCH=amd64 go build -C src -trimpath -ldflags "-s -w -X companyapp/app.DefaultRepo=essamido52/company-app -X companyapp/app.NativeUI=1" -o /tmp/n4build/zaynox-backend ./cmd/zaynox
cp native/zaynox_native.py /tmp/n4build/
cd /tmp/n4build
pyinstaller --noconfirm --clean --windowed --name Zaynox \
  --add-binary "zaynox-backend:." \
  --add-data "$OLDPWD/native/icons:icons" \
  --icon "$OLDPWD/installer-assets/zaynox.ico" \
  --exclude-module PySide6.QtWebEngineCore --exclude-module PySide6.QtWebEngineWidgets \
  --exclude-module PySide6.QtWebEngine --exclude-module PySide6.QtPdf \
  --exclude-module PySide6.QtQml --exclude-module PySide6.QtQuick \
  --exclude-module PySide6.Qt3DCore --exclude-module PySide6.QtMultimedia \
  zaynox_native.py
cd dist/Zaynox/_internal
rm -f PySide6/Qt/lib/libQt6Quick* PySide6/Qt/lib/libQt6Qml* PySide6/Qt/lib/libQt6Pdf* PySide6/Qt/lib/libQt6WebEngine* PySide6/Qt/lib/libQt6VirtualKeyboard* 2>/dev/null || true
rm -f libQt6Quick* libQt6Qml* libQt6Pdf* libQt6WebEngine* libQt6VirtualKeyboard* 2>/dev/null || true
rm -rf PySide6/Qt/translations PySide6/Qt/qml 2>/dev/null || true
cd /tmp/n4build/dist
mkdir -p "$OLDPWD/dist"
tar -cJf "$OLDPWD/dist/Zaynox-linux-amd64-native.tar.xz" Zaynox
ls -la "$OLDPWD/dist/Zaynox-linux-amd64-native.tar.xz"
