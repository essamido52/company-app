# Zaynox - إصلاح يدوي مرة واحدة للنسخة اللي مش قادرة تحدّث نفسها.
#
# الاستخدام: الصق السطر ده في PowerShell أو في cmd (مش محتاج admin، ومفيش أي سؤال):
#   powershell -NoProfile -ExecutionPolicy Bypass -Command "irm https://raw.githubusercontent.com/essamido52/company-app/main/tools/fix-update.ps1 | iex"
#
# اللي بيعمله: بيلاقي مجلد التثبيت، بيقفل البرنامج، بياخد باك أب، بينزّل آخر نسخة
# من GitHub، بيفكها فوق المجلد، وبيشغّل البرنامج ويقول النسخة اللي اتثبتت.
#
# متغيرات للتجربة فقط (المستخدم العادي مش محتاجها):
#   ZAYNOX_FIX_DRYRUN=1        يعرض اللي هيتعمل من غير ما يغيّر أي ملف
#   ZAYNOX_FIX_INSTALL=<path>  يستخدم المسار ده بدل ما يدوّر
#   ZAYNOX_FIX_ASSET_URL=<x>   ينزّل من رابط أو ملف محلي بدل آخر release

$ErrorActionPreference = 'Stop'
try { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 } catch { }

$ScriptVersion = '2'
$Repo     = 'essamido52/company-app'
$ZipName  = 'Zaynox-windows-amd64-native.zip'
$DryRun   = ($env:ZAYNOX_FIX_DRYRUN -eq '1')
$ForceDir = $env:ZAYNOX_FIX_INSTALL
$ForceUrl = $env:ZAYNOX_FIX_ASSET_URL
$Stamp    = Get-Date -Format 'yyyyMMdd-HHmmss'

function Say($m) { Write-Host $m }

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

# نفس قاعدة البرنامج نفسه في التحديث: اسم الأصل بالحرف
# Zaynox-windows-amd64-native.zip ولازم يكون جنبه ملف الـ sha256 بتاعه،
# والأحدث هو أعلى رقم native-win-N. البرنامج بيقرا قائمة الإصدارات مش
# releases/latest، والسكربت بيعمل نفس الحاجة.
function Get-NativeRelease {
  $headers = @{ 'User-Agent' = 'Zaynox-fix-update'; 'Accept' = 'application/vnd.github+json' }
  $rels = Invoke-RestMethod -Uri ('https://api.github.com/repos/' + $Repo + '/releases?per_page=30') -Headers $headers
  $cands = @()
  foreach ($r in $rels) {
    if ($r.draft) { continue }
    $zip = $null
    $sum = $null
    foreach ($a in $r.assets) {
      if ($a.name -eq $ZipName) { $zip = $a }
      elseif ($a.name -eq ($ZipName + '.sha256')) { $sum = $a }
    }
    if ($zip -and $sum) {
      $cands += [pscustomobject]@{ Tag = $r.tag_name; ZipUrl = $zip.browser_download_url; SumUrl = $sum.browser_download_url; Size = $zip.size; When = $r.created_at }
    }
  }
  if ($cands.Count -eq 0) { return $null }
  $numbered = @($cands | Where-Object { $_.Tag -match '^native-win-(\d+)$' })
  if ($numbered.Count -gt 0) {
    return ($numbered | Sort-Object { [int]($_.Tag -replace '^native-win-', '') } -Descending | Select-Object -First 1)
  }
  return ($cands | Sort-Object When -Descending | Select-Object -First 1)
}

Say ('=== إصلاح تحديث Zaynox (مرة واحدة) - سكربت إصدار ' + $ScriptVersion + ' ===')
if ($DryRun) { Say 'وضع التجربة: مفيش أي ملف هيتغير.' }

# 1) مجلد التثبيت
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

# 2) آخر نسخة native من GitHub
$AssetTag = ''
$Tmp = Join-Path $env:TEMP ('zaynox-fix-' + $Stamp)
New-Item -ItemType Directory -Force -Path $Tmp | Out-Null
$Zip = Join-Path $Tmp $ZipName

if ($ForceUrl) {
  Say ('بستخدم مصدر التجربة: ' + $ForceUrl)
  if ($ForceUrl -like 'http*') {
    Invoke-WebRequest -Uri $ForceUrl -OutFile $Zip -UseBasicParsing
  } else {
    Copy-Item -LiteralPath $ForceUrl -Destination $Zip -Force
  }
  $AssetTag = 'تجربة'
} else {
  Say 'بدور على آخر إصدار على GitHub...'
  $rel = $null
  try { $rel = Get-NativeRelease } catch {
    Say ('مقدرتش أوصل لـ GitHub: ' + $_.Exception.Message)
    exit 1
  }
  if (-not $rel) {
    Say ('مفيش إصدار فيه ملف ' + $ZipName + ' وملف الـ sha256 بتاعه على GitHub لحد الآن.')
    Say 'لما النسخة تتنشر، شغّل الأمر ده تاني وهيلاقيها.'
    exit 1
  }
  Say ('هنزّل: ' + $ZipName + ' من ' + $rel.Tag + ' (' + [math]::Round($rel.Size / 1MB, 1) + ' MB)')
  Invoke-WebRequest -Uri $rel.ZipUrl -OutFile $Zip -UseBasicParsing
  # الملف بيتنزّل على القرص وبيتقري كنص: Invoke-WebRequest بيرجّع Content كمصفوفة
  # بايتات لملفات مش HTML، وقراءته كنص هي الطريقة اللي بتشتغل على كل نسخ PowerShell
  $sumFile = Join-Path $Tmp ($ZipName + '.sha256')
  Invoke-WebRequest -Uri $rel.SumUrl -OutFile $sumFile -UseBasicParsing
  $sumText = [System.IO.File]::ReadAllText($sumFile)
  $expected = (($sumText -split '\s+') | Where-Object { $_ } | Select-Object -First 1)
  $actual = (Get-FileHash -LiteralPath $Zip -Algorithm SHA256).Hash
  if (-not $expected -or ($expected.ToLower() -ne $actual.ToLower())) {
    Say ('الملف اللي نزل مش مطابق للـ sha256 اللي على GitHub — مش هلمس حاجة.')
    Say ('  المتوقع: ' + $expected)
    Say ('  اللي عندنا: ' + $actual)
    exit 1
  }
  Say ('الـ sha256 مطابق: ' + $actual)
  $AssetTag = $rel.Tag
}
Say ('اتنزّل في: ' + $Zip + ' (' + [math]::Round((Get-Item -LiteralPath $Zip).Length / 1MB, 1) + ' MB)')

# 3) نفك ونلاقي جوه الزيب المكان اللي فيه Zaynox.exe
$Extract = Join-Path $Tmp 'extract'
# Expand-Archive with -Force asks for a .NET overload that Windows PowerShell 5.1
# does not have when the script is run through irm | iex, so the zip is opened directly
Add-Type -AssemblyName System.IO.Compression.FileSystem -ErrorAction SilentlyContinue
[System.IO.Compression.ZipFile]::ExtractToDirectory($Zip, $Extract)
$exeHit = @(Get-ChildItem -LiteralPath $Extract -Filter 'Zaynox.exe' -File -Recurse -ErrorAction SilentlyContinue) | Select-Object -First 1
if (-not $exeHit) {
  Say 'الملف اللي نزل مش فيه Zaynox.exe — مش هلمس حاجة.'
  exit 1
}
$Src = $exeHit.DirectoryName
if (-not (Test-InstallDir $Src)) {
  Say 'الإصدار اللي نزل مش نسخة native كاملة (مفيش _internal\zaynox-backend.exe جنب Zaynox.exe) — مش هلمس حاجة.'
  exit 1
}
Say ('جوه الزيب: ' + $Src)

$newCount = @(Get-ChildItem -LiteralPath $Src -Recurse -File -ErrorAction SilentlyContinue).Count
$oldCount = @(Get-ChildItem -LiteralPath $Install -Recurse -File -ErrorAction SilentlyContinue).Count
Say ('ملفات النسخة الجديدة: ' + $newCount + ' | ملفات التثبيت الحالية: ' + $oldCount)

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
Say 'بنسخ النسخة الجديدة فوق القديمة...'
robocopy $Src $Install /E /R:2 /W:1 /NFL /NDL /NJH /NJS | Out-Null
if ($LASTEXITCODE -ge 8) {
  Say ('النسخ فشل. الباك أب موجود في: ' + $Backup)
  Say 'اقفل البرنامج (أو أي برنامج بيمسك الملفات) وشغّل الأمر تاني.'
  exit 1
}

# 7) نشغّل البرنامج ونطبع النسخة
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
Say '=== خلص ==='
if ($AssetTag -and $AssetTag -ne 'تجربة') { Say ('الإصدار اللي نزل: ' + $AssetTag) }
if ($ver) {
  Say ('البرنامج شغال دلوقتي على: ' + $ver + ' (بورت ' + $portUsed + ')')
} else {
  Say 'البرنامج اتشغّل بس لسه ماردش على /api/version على 8787 أو 8788 — افتحه وشوف الإصدار في الإعدادات.'
}
Say ('الباك أب لو حبيت ترجع: ' + $Backup)
exit 0
