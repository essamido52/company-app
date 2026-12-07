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

# 1b. the microphone (item 144) needs QtMultimedia, and PySide6-Essentials does not always
# carry it. Prove the import works before PyInstaller runs, and name the missing package
# instead of shipping a bundle whose mic button cannot work.
python -c "import PySide6.QtMultimedia" 2>$null
if ($LASTEXITCODE -ne 0) {
    $ver = (python -c "import PySide6; print(PySide6.__version__)").Trim()
    Write-Host "PySide6.QtMultimedia is missing: installing PySide6-Addons==$ver"
    python -m pip install --disable-pip-version-check --no-input "PySide6-Addons==$ver"
    if ($LASTEXITCODE -ne 0) { throw "PySide6-Addons could not be installed: PySide6.QtMultimedia is missing, so the native window would have no microphone" }
    python -c "import PySide6.QtMultimedia"
    if ($LASTEXITCODE -ne 0) { throw "PySide6.QtMultimedia is still missing after PySide6-Addons: the native window would have no microphone" }
}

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
    "--exclude-module", "PySide6.Qt3DCore",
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

# 3b. the microphone (item 144) needs QtMultimedia inside the bundle, not just in the code.
# A bundle without it starts fine and then silently cannot hear, so the build fails here
# instead of shipping a window whose mic button cannot work.
$mm = Get-ChildItem -Path $internal -Recurse -Filter "*Multimedia*" -ErrorAction SilentlyContinue
if (-not $mm) { throw "the bundle has no QtMultimedia: the native window would have no microphone" }
# the capture backend is a plugin, and PyInstaller's plugin folder moved between versions,
# so search the whole bundle instead of trusting one path
$mmPlugins = Get-ChildItem -Path $internal -Recurse -Filter "*mediaplugin.dll" -ErrorAction SilentlyContinue
if (-not $mmPlugins) { throw "the bundle has no multimedia plugin: recording would fail at runtime" }
$mmMB = [math]::Round((($mm | Measure-Object Length -Sum).Sum / 1MB), 2)
$bundleMB = [math]::Round(((Get-ChildItem -Path $bundle -Recurse -File | Measure-Object Length -Sum).Sum / 1MB), 2)
Write-Host ("QtMultimedia in the bundle: " + ($mm | Measure-Object).Count + " files, " + ($mmPlugins | Measure-Object).Count + " plugins, " + $mmMB + " MB of " + $bundleMB + " MB")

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

# 3c. and the zip itself must carry it: that is what the owner installs
Add-Type -AssemblyName System.IO.Compression.FileSystem
$z = [System.IO.Compression.ZipFile]::OpenRead($zip)
try {
    $inZip = @($z.Entries | Where-Object { $_.FullName -like "*Multimedia*" })
    if ($inZip.Count -eq 0) { throw "the zip has no QtMultimedia: the installed build would have no microphone" }
    Write-Host ("QtMultimedia in the zip: " + $inZip.Count + " entries")
} finally { $z.Dispose() }

Write-Host "native build done"
Write-Host "  bundle: $bundle"
Write-Host "  zip:    $zip"
Write-Host "  sha256: $(Get-Content $sum)"
