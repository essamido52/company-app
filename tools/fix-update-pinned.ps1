# Zaynox - إصلاح يدوي مرة واحدة لنسخة معيّنة بالحرف (مش "آخر إصدار").
#
# الاستخدام: الصق السطر ده في cmd أو في PowerShell (مش محتاج admin، ومفيش أي سؤال):
#   powershell -NoProfile -ExecutionPolicy Bypass -Command "irm https://raw.githubusercontent.com/essamido52/company-app/<COMMIT>/tools/fix-update-pinned.ps1 | iex"
#
# الفرق عن tools/fix-update.ps1: ده مش بيدوّر على أحدث إصدار. التاج واسم الملف
# والـ sha256 مكتوبين جوه السكربت بالحرف، فكل جهاز بيثبّت نفس النسخة بالظبط.
# لو الإصدار مش منشور، أو الأصل مش موجود، أو الهاش مش مطابق، السكربت بيرفض
# ويقول السبب ومش بيلمس أي ملف. ولو النسخة اللي ردّت بعد التشغيل مش النسخة
# المثبّتة، بيعتبر ده فشل ويقوله بصراحة.
#
# متغيرات للتجربة فقط (المستخدم العادي مش محتاجها):
#   ZAYNOX_FIX_DRYRUN=1        يعرض اللي هيتعمل من غير ما يغيّر أي ملف
#   ZAYNOX_FIX_INSTALL=<path>  يستخدم المسار ده بدل ما يدوّر
#   ZAYNOX_FIX_ASSET_URL=<x>   ينزّل من رابط أو ملف محلي بدل GitHub (الهاش لسه بيتفحص)

$ErrorActionPreference = 'Stop'
try { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 } catch { }

$ScriptVersion = '1'
$Repo       = 'essamido52/company-app'
$PinTag     = 'native-win-94'
$PinAsset   = 'Zaynox-windows-amd64-native.zip'
$PinSha256  = '9307a7d59bcb369b19561c9c8900273cd7d183e4f45f5c77f87c0661abd7f744'
$PinVersion = 'native-win-94'

$DryRun   = ($env:ZAYNOX_FIX_DRYRUN -eq '1')
$ForceDir = $env:ZAYNOX_FIX_INSTALL
$ForceUrl = $env:ZAYNOX_FIX_ASSET_URL
$Stamp    = Get-Date -Format 'yyyyMMdd-HHmmss'

function Say($m) { Write-Host $m }

# Get-FileHash مش موجود على كل نسخ PowerShell 5.1 (على بعض الأجهزة مش موجودة
# خالص)، فبنحسب الهاش بـ .NET نفسه وده موجود في كل نسخة.
function Get-Sha256($path) {
  $sha = [System.Security.Cryptography.SHA256]::Create()
  $fs = [System.IO.File]::OpenRead($path)
  try { $bytes = $sha.ComputeHash($fs) } finally { $fs.Dispose(); $sha.Dispose() }
  return ([System.BitConverter]::ToString($bytes) -replace '-', '').ToLower()
}

function Test-InstallDir($dir) {
  if (-not $dir) { return $false }
  if (-not (Test-Path -LiteralPath (Join-Path $dir 'Zaynox.exe'))) { return $false }
  if (-not (Test-Path -LiteralPath (Join-Path $dir '_internal\zaynox-backend.exe'))) { return $false }
  return $true
}

function Find-InstallDirs {
  $roots = @()
  foreach ($r in @('D:\', 'C:\')) { if (Test-Path -LiteralPath $r) { $roots += $r } }
  if ($env:USERPROFILE) {
    foreach ($n in @('Desktop', 'Downloads')) {
      $p = Join-Path $env:USERPROFILE $n
      if (Test-Path -LiteralPath $p) { $roots += $p }
    }
  }
  $dirs = New-Object System.Collections.ArrayList
  foreach ($root in $roots) {
    Say ('بدور في: ' + $root)
    # C:\Windows مش مكان لتثبيت البرنامج، وفيه مئات الآلاف من الملفات
    $found = @(Get-ChildItem -LiteralPath $root -Filter 'Zaynox.exe' -File -Recurse -Depth 3 -ErrorAction SilentlyContinue |
               Where-Object { $_.FullName -notlike 'C:\Windows\*' })
    foreach ($f in $found) {
      if (Test-InstallDir $f.DirectoryName) {
        if (-not $dirs.Contains($f.DirectoryName)) { [void]$dirs.Add($f.DirectoryName) }
      }
    }
  }
  return $dirs
}

Say ('=== إصلاح تحديث Zaynox - نسخة مثبّتة - سكربت إصدار ' + $ScriptVersion + ' ===')
Say ('النسخة المثبّتة: ' + $PinVersion)
Say ('الأصل: ' + $PinAsset + ' من الإصدار ' + $PinTag)
Say ('الـ sha256 المتوقع: ' + $PinSha256)
if ($DryRun) { Say 'وضع التجربة: مفيش أي ملف هيتغير.' }

# 1) مجلد التثبيت (قراءة بس لحد هنا)
$Install = ''
if ($ForceDir) {
  if (-not (Test-InstallDir $ForceDir)) {
    Say ('المسار اللي اتحدد مش مجلد تثبيت Zaynox (لازم يكون فيه Zaynox.exe و _internal\zaynox-backend.exe): ' + $ForceDir)
    exit 1
  }
  $Install = $ForceDir
  Say ('بستخدم المسار المحدد: ' + $Install)
} else {
  $dirs = @(Find-InstallDirs)
  if ($dirs.Count -eq 0) {
    Say 'مش لاقي مجلد تثبيت Zaynox على الجهاز (دورت في D:\ و C:\ وسطح المكتب و Downloads).'
    Say 'ابعتلي مسار المجلد اللي فيه Zaynox.exe، وأنا أكمّل عليه.'
    exit 1
  }
  if ($dirs.Count -eq 1) {
    $Install = $dirs[0]
    Say ('لقيت مجلد التثبيت: ' + $Install)
  } else {
    Say 'لقيت أكتر من مجلد تثبيت:'
    foreach ($d in $dirs) {
      $t = ''
      try { $t = (Get-Item -LiteralPath (Join-Path $d 'Zaynox.exe')).LastWriteTime.ToString('yyyy-MM-dd HH:mm') } catch { }
      Say ('  ' + $d + '   (آخر تعديل: ' + $t + ')')
    }
    $best = $dirs | Sort-Object { (Get-Item -LiteralPath (Join-Path $_ 'Zaynox.exe')).LastWriteTime } -Descending | Select-Object -First 1
    $Install = $best
    Say ('هستخدم الأحدث: ' + $Install)
  }
}

# 2) النسخة المثبّتة من GitHub: الأصل بالحرف، والهاش هو الحكم
$Tmp = Join-Path $env:TEMP ('zaynox-fix-pinned-' + $Stamp)
New-Item -ItemType Directory -Force -Path $Tmp | Out-Null
$Zip = Join-Path $Tmp $PinAsset

if ($ForceUrl) {
  Say ('بستخدم مصدر التجربة: ' + $ForceUrl)
  if ($ForceUrl -like 'http*') {
    Invoke-WebRequest -Uri $ForceUrl -OutFile $Zip -UseBasicParsing
  } else {
    Copy-Item -LiteralPath $ForceUrl -Destination $Zip -Force
  }
} else {
  $headers = @{ 'User-Agent' = 'Zaynox-fix-update-pinned'; 'Accept' = 'application/vnd.github+json' }
  $rel = $null
  try {
    $rel = Invoke-RestMethod -Uri ('https://api.github.com/repos/' + $Repo + '/releases/tags/' + $PinTag) -Headers $headers
  } catch {
    $code = 0
    try { $code = [int]$_.Exception.Response.StatusCode } catch { }
    if ($code -eq 404) {
      Say ('الإصدار ' + $PinTag + ' مش منشور على GitHub لحد الآن — مش هلمس أي حاجة.')
      exit 1
    }
    Say ('مقدرتش أوصل لـ GitHub: ' + $_.Exception.Message)
    exit 1
  }
  $asset = $null
  foreach ($a in $rel.assets) { if ($a.name -eq $PinAsset) { $asset = $a } }
  if (-not $asset) {
    Say ('الإصدار ' + $PinTag + ' موجود بس مفيهوش الأصل ' + $PinAsset + ' — مش هلمس أي حاجة.')
    exit 1
  }
  Say ('هنزّل: ' + $PinAsset + ' من ' + $PinTag + ' (' + [math]::Round($asset.size / 1MB, 1) + ' MB)')
  Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $Zip -UseBasicParsing
}

if (-not (Test-Path -LiteralPath $Zip)) {
  Say 'الملف مانزلش — مش هلمس أي حاجة.'
  exit 1
}
Say ('الملف اللي نزل: ' + $Zip + ' (' + (Get-Item -LiteralPath $Zip).Length + ' بايت)')

$actual = Get-Sha256 $Zip
if ($actual -ne $PinSha256.ToLower()) {
  Say ''
  Say 'مش هلمس أي حاجة: الملف اللي نزل مش هو النسخة المثبّتة في السكربت.'
  Say ('  المتوقع: ' + $PinSha256.ToLower())
  Say ('  اللي عندنا: ' + $actual)
  exit 1
}
Say ('sha256 ok ' + $actual)

# 3) نفك ونلاقي جوه الزيب المكان اللي فيه Zaynox.exe
$Extract = Join-Path $Tmp 'extract'
# Expand-Archive with -Force asks for a .NET overload that Windows PowerShell 5.1
# does not have when the script is run through irm | iex, so the zip is opened directly
Add-Type -AssemblyName System.IO.Compression.FileSystem -ErrorAction SilentlyContinue
[System.IO.Compression.ZipFile]::ExtractToDirectory($Zip, $Extract)
$exeHit = @(Get-ChildItem -LiteralPath $Extract -Filter 'Zaynox.exe' -File -Recurse -ErrorAction SilentlyContinue) | Select-Object -First 1
if (-not $exeHit) {
  Say 'الملف اللي نزل مش فيه Zaynox.exe — مش هلمس أي حاجة.'
  exit 1
}
$Src = $exeHit.DirectoryName
if (-not (Test-InstallDir $Src)) {
  Say 'الإصدار اللي نزل مش نسخة native كاملة (مفيش _internal\zaynox-backend.exe جنب Zaynox.exe) — مش هلمس أي حاجة.'
  exit 1
}
Say ('جوه الزيب: ' + $Src)

$newCount = @(Get-ChildItem -LiteralPath $Src -Recurse -File -ErrorAction SilentlyContinue).Count
$oldCount = @(Get-ChildItem -LiteralPath $Install -Recurse -File -ErrorAction SilentlyContinue).Count
Say ('ملفات النسخة المثبّتة: ' + $newCount + ' | ملفات التثبيت الحالية: ' + $oldCount)

if ($DryRun) {
  Say ''
  Say 'تجربة بدون تغيير:'
  Say '  هيتقفل: Zaynox.exe و zaynox-backend.exe'
  Say ('  الباك أب: ' + $Install + '.old-' + $Stamp)
  Say ('  هتنسخ ' + $newCount + ' ملف فوق: ' + $Install)
  Say ('  وبعدها يتشغّل: ' + (Join-Path $Install 'Zaynox.exe'))
  Say 'مفيش أي ملف اتغير.'
  exit 0
}

# 4) نقفل البرنامج
Say 'بقفل البرنامج...'
foreach ($n in @('Zaynox', 'zaynox-backend')) {
  Get-Process -Name $n -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
}
$deadline = (Get-Date).AddSeconds(20)
while ((Get-Date) -lt $deadline) {
  $alive = @(Get-Process -Name Zaynox, zaynox-backend -ErrorAction SilentlyContinue)
  if ($alive.Count -eq 0) { break }
  Start-Sleep -Milliseconds 500
}
$still = @(Get-Process -Name Zaynox, zaynox-backend -ErrorAction SilentlyContinue)
if ($still.Count -gt 0) {
  Say 'البرنامج لسه شغال ومقدرتش أقفله — اقفله من الـ taskbar وشغّل الأمر تاني.'
  exit 1
}

# 5) باك أب جنب المجلد
$Backup = $Install + '.old-' + $Stamp
Say ('بعمل باك أب في: ' + $Backup)
robocopy $Install $Backup /E /R:1 /W:1 /NFL /NDL /NJH /NJS | Out-Null
if ($LASTEXITCODE -ge 8) {
  Say 'الباك أب فشل — مش هغيّر أي ملف.'
  exit 1
}

# 6) ننسخ الجديد فوق القديم
Say 'بنسخ النسخة المثبّتة فوق القديمة...'
robocopy $Src $Install /E /R:2 /W:1 /NFL /NDL /NJH /NJS | Out-Null
if ($LASTEXITCODE -ge 8) {
  Say ('النسخ فشل. الباك أب موجود في: ' + $Backup)
  Say 'اقفل البرنامج (أو أي برنامج بيمسك الملفات) وشغّل الأمر تاني.'
  exit 1
}

# 7) الملفات اللي في التثبيت لازم تكون هي الملفات المثبّتة بالحرف: الهاش هو الدليل،
#    مش رقم نسخة النافذة بتقوله
$instBackend = Join-Path $Install '_internal\zaynox-backend.exe'
$srcBackend  = Join-Path $Src '_internal\zaynox-backend.exe'
$instHash = Get-Sha256 $instBackend
$srcHash  = Get-Sha256 $srcBackend
Say ('installed backend ' + $instHash)
Say ('staged backend    ' + $srcHash)
if ($instHash -ne $srcHash) {
  Say ''
  Say 'فشل: الملفات اللي في مجلد التثبيت مش هي الملفات المثبّتة — النسخ مكملش.'
  Say ('الباك أب موجود في: ' + $Backup)
  Say ('FILES MISMATCH installed ' + $instHash + ' staged ' + $srcHash)
  exit 1
}
Say ('FILES OK ' + $instHash)

# 8) نشيل أي علامة نسخة قديمة قبل التشغيل، عشان البرنامج يقول النسخة اللي شغالة
#    فعلًا، مش علامة سايبها تثبيت أقدم
Remove-Item -Force (Join-Path $Install '.zaynox-version') -ErrorAction SilentlyContinue

# 9) نشغّل البرنامج ونتأكد إن النسخة اللي ردّت هي المثبّتة
$Exe = Join-Path $Install 'Zaynox.exe'
Say ('بشغّل: ' + $Exe)
Start-Process -FilePath $Exe -WorkingDirectory $Install | Out-Null
# البرنامج بيبدأ على 8787 وبينتقل لبورت تاني لو ده مشغول، فبنسأل الأربعة
$ver = ''
$portUsed = 0
$deadline = (Get-Date).AddSeconds(90)
while ((Get-Date) -lt $deadline) {
  foreach ($port in 8787, 8788, 8789, 8790) {
    try {
      $r = Invoke-RestMethod -Uri ('http://127.0.0.1:' + $port + '/api/version') -TimeoutSec 2
      if ($r.version) { $ver = [string]$r.version; $portUsed = $port; break }
    } catch { }
  }
  if ($ver) { break }
  Start-Sleep -Seconds 2
}

Say ''
$got = $ver
if (-not $got) { $got = 'مفيش رد' }
if ($ver) { Say ('البرنامج شغال دلوقتي على: ' + $ver + ' (بورت ' + $portUsed + ')') }
else { Say 'البرنامج اتشغّل بس ماردش على /api/version على 8787 أو 8788 أو 8789 أو 8790.' }

if ($got -ne $PinVersion) {
  Say ''
  Say ('فشل: بعد التثبيت المفروض البرنامج يقول ' + $PinVersion + '، واللي رد فعلاً: ' + $got + '.')
  Say ('الملفات الجديدة اتحطت، بس النسخة اللي بترد مش هي المطلوبة. الباك أب موجود في: ' + $Backup)
  Say ('VERSION MISMATCH got ' + $got + ' want ' + $PinVersion)
  exit 1
}

Say ''
# 10) نسيب علامة النسخة جنب Zaynox.exe زي ما مساعد التبديل بيعمل بعد أي تبديل
Set-Content -Path (Join-Path $Install '.zaynox-version') -Value $PinVersion -NoNewline -Encoding ascii
Say ('تم: البرنامج دلوقتي على ' + $PinVersion + ' (بورت ' + $portUsed + ').')
Say ('الباك أب لو حبيت ترجع: ' + $Backup)
Say ('VERSION OK ' + $PinVersion)
exit 0
