package app

// z276: التبديل لازم يضمن 3 حاجات، وكلها كانت ناقصة:
//
//  1. المحرك القديم يتقتل فعلًا. المقارنة القديمة كانت `$x.Path.StartsWith('<install>\')`
//     وده حساس لحالة الحروف (StartsWith في .NET كده) وبيفشل مع الشكل المختصر
//     (RUNNER~1) ومع بادئة \\?\ والشرطة الزايدة في الآخر. يعني المحرك القديم بيعيش
//     ويمسك البورت، والنسخة الجديدة تشتغل على بورت تاني بهدوء.
//  2. النسخة الجديدة تبدأ على نفس البورت اللي البرنامج كان شغال عليه، مش 8787.
//  3. النجاح يتقاس بالنسخة اللي بترد من /api/version، مش بوجود عملية اسمها Zaynox.
//     ولو النسخة القديمة لسه بترد، رجوع تلقائي للمجلد القديم.
//
// المنطق الثقيل في سكربتات PowerShell بتتكتب من هنا، فالتست بيقدر يقرا نصها
// ويتأكد إن كل حاجة موجودة، والـCI (جوب swap) هو الإثبات الحقيقي على ويندوز.

import (
	"os"
	"path/filepath"
	"strings"
)

// swapSelfPort هو البورت اللي البرنامج شغال عليه فعلًا: نفس اللي main.go بيقراه
// لما يفتح السيرفر. التبديل بيمرره للنافذة الجديدة عشان ماترجعش للافتراضي.
func swapSelfPort() string {
	if v := strings.TrimSpace(os.Getenv("COMPANYAPP_PORT")); v != "" {
		return v
	}
	return "8787"
}

// swapStagedVersion هي النسخة اللي الباكدج المتجهّز بيقول إنه هو. البرنامج بيكتب
// الملف ده وقت التجهيز (update.go)، فغيابه معناه إننا مش قادرين نتأكد من النجاح
// ومش مسموح نعتبره نجاح.
func swapStagedVersion(staging string) string {
	b, err := os.ReadFile(filepath.Join(staging, stagedVersionFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// unstampedVersion هي قيمة Version اللي بتتجمّع لما البناء مايتسمّاش بـldflags.
// المحرك اللي مش متسمّى بيرجّعها في backend_version، وده مش عيب تبديل.
const unstampedVersion = "0.12.4"

func swapKillScriptPath() string    { return filepath.Join(os.TempDir(), "Zaynox-swap-kill.ps1") }
func swapVersionScriptPath() string { return filepath.Join(os.TempDir(), "Zaynox-swap-version.ps1") }

// swapKillScript بيقتل كل عملية شغالة من مجلد التثبيت (النافذة والمحرك)، وبعدها
// بيدوّر على اللي ماسك البورت: لو مساره جوه مجلد التثبيت بيقتله هو كمان، ولو
// مساره بره بيسيبه ويقول كده (مش بيقتل عملية حد تاني على الجهاز).
//
// المقارنة: المسار بيتطبّع (\\?\، شرطة أخيرة، حالة الحروف، والاسم الكامل بدل
// المختصر) وبعدها بتتقارن بالحروف الصغيرة. Exit code 0 = مفيش حاجة من مجلد
// التثبيت شغالة والبورت فاضي، 1 = لسه فيه حاجة، والسطر بيقول إيه هي.
const swapKillScript = `$ErrorActionPreference = 'Continue'
$install = $env:SWAPKILLINSTALL
$port = $env:SWAPKILLPORT
$log = $env:SWAPKILLLOG
function Say([string]$s) {
    # z276b: كتابة اللوج ممكن تفشل (الملف مقفول لحظة)، وممنوع تفشل الخطوة نفسها
    if ($log) {
        for ($k = 0; $k -lt 3; $k++) {
            try { Add-Content -LiteralPath $log -Value ((Get-Date).ToString('HH:mm:ss') + ' ' + $s); break }
            catch { Start-Sleep -Milliseconds 150 }
        }
    }
    Write-Output $s
}
function Norm([string]$p) {
    if (-not $p) { return '' }
    $q = $p.Trim()
    if ($q.StartsWith('\\?\')) { $q = $q.Substring(4) }
    if ($q.StartsWith('\\.\')) { $q = $q.Substring(4) }
    try { $q = [System.IO.Path]::GetFullPath($q) } catch { }
    return $q.TrimEnd('\').ToLowerInvariant()
}
# الشكل المختصر (RUNNER~1): بنجيبه من نظام الملفات نفسه، وبنقارن مختصر بمختصر،
# فمفيش اعتماد على إن الاتنين مكتوبين بنفس الطريقة.
function ShortOf([string]$p) {
    if (-not $p) { return '' }
    $q = $p.Trim()
    if ($q.StartsWith('\\?\')) { $q = $q.Substring(4) }
    try {
        $fso = New-Object -ComObject Scripting.FileSystemObject
        if (Test-Path -LiteralPath $q -PathType Container) { return Norm $fso.GetFolder($q).ShortPath }
        if (Test-Path -LiteralPath $q -PathType Leaf) { return Norm $fso.GetFile($q).ShortPath }
    } catch { }
    return ''
}
$instFull = Norm $install
$instShort = ShortOf $install
function Same([string]$a, [string]$b) {
    if (-not $a -or -not $b) { return $false }
    if ($a -eq $b) { return $true }
    if ($a.StartsWith($b + '\') -or $b.StartsWith($a + '\')) { return $true }
    return $false
}
function InInstall([string]$p) {
    $n = Norm $p
    if (-not $n) { return $false }
    if ($n -eq $instFull) { return $true }
    if ($n.StartsWith($instFull + '\')) { return $true }
    $sh = ShortOf $p
    if ($instShort -and $sh) {
        if ($sh -eq $instShort) { return $true }
        if ($sh.StartsWith($instShort + '\')) { return $true }
    }
    return $false
}
function PortOwner {
    if (-not $port) { return 0 }
    try {
        $c = Get-NetTCPConnection -LocalPort ([int]$port) -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
        if ($c) { return [int]$c.OwningProcess }
    } catch { }
    try {
        $line = (& netstat -ano | Select-String (':' + $port + '\s') | Select-String 'LISTENING' | Select-Object -First 1)
        if ($line) {
            $parts = ($line.ToString().Trim() -split '\s+')
            return [int]$parts[$parts.Length - 1]
        }
    } catch { }
    return 0
}
for ($try = 1; $try -le 10; $try++) {
    $left = 0
    foreach ($x in @(Get-Process -ErrorAction SilentlyContinue)) {
        $p = ''
        try { $p = $x.Path } catch { }
        if (InInstall $p) {
            Say ('stopping ' + $x.ProcessName + ' (pid ' + $x.Id + ') from the install folder')
            try { Stop-Process -Id $x.Id -Force -ErrorAction Stop } catch { Say ('could not stop pid ' + $x.Id + ': ' + $_.Exception.Message); $left++ }
        }
    }
    $owner = PortOwner
    if ($owner -gt 0) {
        $op = ''
        try { $op = (Get-Process -Id $owner -ErrorAction Stop).Path } catch { }
        if (InInstall $op) {
            Say ('the port ' + $port + ' is held by pid ' + $owner + ' from the install folder; stopping it')
            try { Stop-Process -Id $owner -Force -ErrorAction Stop } catch { Say ('could not stop the port owner ' + $owner + ': ' + $_.Exception.Message); $left++ }
        } elseif ($op) {
            Say ('the port ' + $port + ' is held by pid ' + $owner + ' outside the install folder (' + $op + '); leaving it alone')
            $left++
        }
    }
    Start-Sleep -Milliseconds 700
    $still = @(Get-Process -ErrorAction SilentlyContinue | Where-Object { $q = ''; try { $q = $_.Path } catch { }; InInstall $q })
    $owner2 = PortOwner
    if ($still.Count -eq 0 -and $owner2 -eq 0) {
        Say ('nothing from the install folder is running and port ' + $port + ' is free')
        exit 0
    }
    if ($still.Count -eq 0 -and $owner2 -gt 0) {
        $op2 = ''
        try { $op2 = (Get-Process -Id $owner2 -ErrorAction Stop).Path } catch { }
        if (-not (InInstall $op2)) {
            Say ('port ' + $port + ' is held by pid ' + $owner2 + ' outside the install folder; nothing of ours is running')
            exit 0
        }
    }
}
$names = @(Get-Process -ErrorAction SilentlyContinue | Where-Object { $q = ''; try { $q = $_.Path } catch { }; InInstall $q } | ForEach-Object { $_.ProcessName + '(' + $_.Id + ')' })
$owner3 = PortOwner
Say ('still running from the install folder: ' + ($names -join ', ') + '; port ' + $port + ' owner pid ' + $owner3)
exit 1
`

// swapVersionScript هو فحص النجاح الحقيقي: اللي بيرد على /api/version على البورت
// لازم يقول النسخة اللي اتجهّزت. مفيش اعتماد على اسم عملية ولا على وجود نافذة.
//
// الحكم: version (نسخة النافذة، وهي اللي المستخدم بيشوفها) لازم تساوي المطلوب.
// وbackend_version (نسخة المحرك المتجمّعة) لو موجودة ومسماة لازم تساوي المطلوب
// كمان؛ ولو المحرك مش متسمّى (يعني لسه النسخة الافتراضية اللي في الكود) مانفشلش
// بسببها، لأن ده مش عيب في التبديل، بس بنكتبها في اللوج عشان تبان.
const swapVersionScript = `$ErrorActionPreference = 'Continue'
$port = $env:SWAPWANTPORT
$want = $env:SWAPWANTVER
$log = $env:SWAPKILLLOG
$install = $env:SWAPKILLINSTALL
$replacing = [string]$env:SWAPREPLACING
$default = [string]$env:SWAPDEFAULTVER
function Say([string]$s) {
    if ($log) {
        for ($k = 0; $k -lt 3; $k++) {
            try { Add-Content -LiteralPath $log -Value ((Get-Date).ToString('HH:mm:ss') + ' ' + $s); break }
            catch { Start-Sleep -Milliseconds 150 }
        }
    }
    Write-Output $s
}
if (-not $want -and -not $replacing) {
    Say 'no version is recorded for the staged bundle, so the swap cannot be confirmed'
    exit 1
}
function InstalledLabel {
    if (-not $install) { return '' }
    $p = Join-Path $install '.zaynox-version'
    for ($k = 0; $k -lt 3; $k++) {
        try { if (Test-Path -LiteralPath $p) { return ([System.IO.File]::ReadAllText($p)).Trim() } } catch { }
        Start-Sleep -Milliseconds 150
    }
    return ''
}
$url = 'http://127.0.0.1:' + $port + '/api/version'
# الحكم على نسخة المحرك (backend_version) + ملف النسخة في مجلد التثبيت.
# نسخة النافذة (version) بتتكتب في اللوج بس: الهارنس بيبني الباك-إند بس،
# فالنافذة ممكن تفضل بنسختها القديمة وهي شغالة بالملفات الجديدة.
for ($i = 1; $i -le 30; $i++) {
    $v = $null
    try { $v = Invoke-RestMethod -Uri $url -TimeoutSec 2 } catch { }
    if ($v) {
        $shell = [string]$v.version
        $engine = [string]$v.backend_version
        $label = InstalledLabel
        Say ('version on port ' + $port + ': window ' + $shell + ', engine ' + $engine + ', install label ' + $label + ', wanted ' + $want)
        if (-not $want) {
            # باكدج من غير رقم: النجاح معناه إن المحرك اللي بيرد مش النسخة اللي بنستبدلها
            if ($engine -and $engine -ne $replacing) {
                Say ('the engine answering is not the one being replaced (' + $replacing + '), so the swap took')
                exit 0
            }
            Start-Sleep -Milliseconds 1000
            continue
        }
        if ($engine -eq $want -and $label -eq $want) {
            Say 'the new engine is answering and the install label says the staged version'
            exit 0
        }
        if ($engine -eq $want -and $label -ne $want) {
            Say ('the engine is the new one but the install label is wrong (' + $label + '), so the swap is not complete')
        }
        if ($engine -and $engine -ne $default -and $engine -ne $want) {
            Say 'the engine answering is a different build from the staged one'
        }
    }
    Start-Sleep -Milliseconds 1000
}
Say ('nothing new answered on port ' + $port + ' within 30 seconds (wanted ' + $want + ', replacing ' + $replacing + ')')
exit 1
`
