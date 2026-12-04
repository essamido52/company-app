# Builds the Windows native bundle: the Go backend, the PyInstaller shell around it, the
# trimmed tree, and the release zip written by cmd/nativezip (forward slashes, no directory
# entries). Every path is absolute and every folder is created here, so no caller can get a
# relative path or a missing directory wrong. Used by ci.yml for the shipping build and by
# the update-transition job for the second hop, so there is one code path, not two.
param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$Dist = ""
)

$ErrorActionPreference = "Stop"

$root = $env:GITHUB_WORKSPACE
if (-not $root) { $root = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path }
$root = (Resolve-Path $root).Path
if (-not $Dist) { $Dist = Join-Path $root "build\dist" }
$work = Join-Path $root "build\pyi-work"
$src = Join-Path $root "src"
$nat = Join-Path $root "native"

New-Item -ItemType Directory -Force -Path $Dist, $work | Out-Null

Write-Host "native build: version=$Version root=$root dist=$Dist"

# 1. the Go backend, stamped with the version the updater compares
$backend = Join-Path $work "zaynox-backend.exe"
Push-Location $src
try {
    go build -trimpath -ldflags "-s -w -H windowsgui -X companyapp/app.DefaultRepo=essamido52/company-app -X companyapp/app.NativeUI=1 -X companyapp/app.Version=$Version" -o $backend ./cmd/zaynox
    if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }
} finally { Pop-Location }
if (-not (Test-Path $backend)) { throw "the backend was not built at $backend" }

# 2. the PyInstaller shell
Copy-Item (Join-Path $nat "zaynox_native.py") $work -Force
$icon = Join-Path $root "installer-assets\zaynox.ico"
$pyiArgs = @(
    "--noconfirm", "--clean", "--windowed", "--name", "Zaynox",
    "--distpath", $Dist,
    "--workpath", (Join-Path $work "pyinstaller"),
    "--specpath", $work,
    "--add-binary", "$backend;.",
    "--add-data", "$(Join-Path $nat 'icons');icons",
    "--add-data", "$(Join-Path $nat 'fonts');fonts"
)
if (Test-Path $icon) { $pyiArgs += @("--icon", $icon) }
$pyiArgs += @(
    "--exclude-module", "PySide6.QtWebEngineCore", "--exclude-module", "PySide6.QtWebEngineWidgets",
    "--exclude-module", "PySide6.QtWebEngine", "--exclude-module", "PySide6.QtPdf",
    "--exclude-module", "PySide6.QtQml", "--exclude-module", "PySide6.QtQuick",
    "--exclude-module", "PySide6.Qt3DCore", "--exclude-module", "PySide6.QtMultimedia",
    (Join-Path $work "zaynox_native.py")
)
Push-Location $work
try {
    python -m PyInstaller @pyiArgs
    if ($LASTEXITCODE -ne 0) { throw "PyInstaller failed with exit code $LASTEXITCODE" }
} finally { Pop-Location }

$bundle = Join-Path $Dist "Zaynox"
$internal = Join-Path $bundle "_internal"
if (-not (Test-Path (Join-Path $internal "zaynox-backend.exe"))) { throw "the bundle has no _internal\zaynox-backend.exe" }
if (-not (Test-Path (Join-Path $bundle "Zaynox.exe"))) { throw "the bundle has no Zaynox.exe" }

# 3. drop the Qt parts the app never loads
$patterns = @(
    "PySide6\Qt\lib\libQt6Quick*", "PySide6\Qt\lib\libQt6Qml*", "PySide6\Qt\lib\libQt6Pdf*",
    "PySide6\Qt\lib\libQt6WebEngine*", "PySide6\Qt\lib\libQt6VirtualKeyboard*",
    "libQt6Quick*", "libQt6Qml*", "libQt6Pdf*", "libQt6WebEngine*", "libQt6VirtualKeyboard*"
)
foreach ($p in $patterns) {
    Get-ChildItem -Path (Join-Path $internal $p) -ErrorAction SilentlyContinue |
        Remove-Item -Recurse -Force -ErrorAction SilentlyContinue
}
foreach ($d in @("PySide6\Qt\translations", "PySide6\Qt\qml")) {
    Remove-Item -Recurse -Force -Path (Join-Path $internal $d) -ErrorAction SilentlyContinue
}

# 4. the release zip, in the shape every installed build can extract
$zip = Join-Path $Dist "Zaynox-windows-amd64-native.zip"
$sum = "$zip.sha256"
Push-Location $src
try {
    go run ./cmd/nativezip -dir $bundle -out $zip -sum $sum
    if ($LASTEXITCODE -ne 0) { throw "nativezip failed with exit code $LASTEXITCODE" }
} finally { Pop-Location }
if (-not (Test-Path $zip)) { throw "no zip at $zip" }
if (-not (Test-Path $sum)) { throw "no checksum at $sum" }

Write-Host "native build done"
Write-Host "  bundle: $bundle"
Write-Host "  zip:    $zip"
Write-Host "  sha256: $(Get-Content $sum)"
