REM Build the Windows native bundle on a Windows machine (run in repo root).
REM Produces dist\Zaynox-windows-amd64-native.zip
REM Requires: Go, Python 3.12, "pip install pyinstaller PySide6-Essentials==6.12.1"
setlocal
go build -C src -trimpath -ldflags "-s -w -H windowsgui -X companyapp/app.DefaultRepo=essamido52/company-app -X companyapp/app.NativeUI=1" -o build\zaynox-backend.exe .\cmd\zaynox
mkdir build 2>nul
copy native\zaynox_native.py build\
cd build
pyinstaller --noconfirm --clean --windowed --name Zaynox ^
  --add-binary "zaynox-backend.exe;." ^
  --add-data "..\native\icons;icons" ^
  --icon "..\installer-assets\zaynox.ico" ^
  --exclude-module PySide6.QtWebEngineCore --exclude-module PySide6.QtWebEngineWidgets ^
  --exclude-module PySide6.QtWebEngine --exclude-module PySide6.QtPdf ^
  --exclude-module PySide6.QtQml --exclude-module PySide6.QtQuick ^
  --exclude-module PySide6.Qt3DCore --exclude-module PySide6.QtMultimedia ^
  zaynox_native.py
cd dist\Zaynox\_internal
del /q PySide6\Qt\lib\libQt6Quick* PySide6\Qt\lib\libQt6Qml* PySide6\Qt\lib\libQt6Pdf* PySide6\Qt\lib\libQt6WebEngine* PySide6\Qt\lib\libQt6VirtualKeyboard* 2>nul
del /q libQt6Quick* libQt6Qml* libQt6Pdf* libQt6WebEngine* libQt6VirtualKeyboard* 2>nul
rmdir /s /q PySide6\Qt\translations PySide6\Qt\qml 2>nul
cd ..\..
powershell Compress-Archive -Path Zaynox -DestinationPath %CD%\..\..\dist\Zaynox-windows-amd64-native.zip
cd ..\..
echo Done: dist\Zaynox-windows-amd64-native.zip
