param([Parameter(Mandatory)][string]$Exe, [Parameter(Mandatory)][string]$ExpectedVersion)
$ErrorActionPreference = 'Stop'
$env:COMPANYAPP_HOME = Join-Path $env:RUNNER_TEMP 'uia-proof-home'
$null = New-Item -ItemType Directory -Force $env:COMPANYAPP_HOME
Remove-Item Env:COMPANYAPP_PORT -ErrorAction SilentlyContinue
$env:QT_ACCESSIBILITY = '1'
$shots = Join-Path $env:RUNNER_TEMP 'shots'
$null = New-Item -ItemType Directory -Force $shots
$rows = [System.Collections.Generic.List[string]]::new()
$p = $null
try {
  Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, System.Drawing, System.Windows.Forms
  Add-Type @"
  using System;
  using System.Runtime.InteropServices;
  public class ProofWindow {
      [StructLayout(LayoutKind.Sequential)] public struct Rect { public int Left, Top, Right, Bottom; }
      [StructLayout(LayoutKind.Sequential)] public struct Point { public int X, Y; }
      [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out Rect r);
      [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr h, out Rect r);
      [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr h, ref Point p);
      [DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr h, IntPtr a, int x, int y, int w, int v, uint flags);
      [DllImport("user32.dll")] public static extern bool ShowWindow(IntPtr h, int mode);
      [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
      [DllImport("user32.dll")] public static extern void mouse_event(uint f, int x, int y, int d, int e);
  }
"@
  $http = [System.Net.Http.HttpClient]::new()
  $http.Timeout = [TimeSpan]::FromMilliseconds(700)
  $listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
  $listener.Start()
  $preferred = ([Net.IPEndPoint]$listener.LocalEndpoint).Port
  $listener.Stop()
  $clock = [Diagnostics.Stopwatch]::StartNew()
  $p = Start-Process $exe -WorkingDirectory (Split-Path $exe) -PassThru -ArgumentList @('--port', "$preferred")
  do {
    Start-Sleep -Milliseconds 300
    $p.Refresh()
    if ($p.HasExited) { throw 'The artifact exited before exposing a window' }
    $h = $p.MainWindowHandle
  } until ($h -ne [IntPtr]::Zero -or $clock.Elapsed.TotalSeconds -gt 100)
  if ($h -eq [IntPtr]::Zero) { throw 'The artifact exposed no window within 100s' }
  if ($p.MainWindowTitle -match 'Unhandled exception|Fatal error|Traceback') { throw 'The artifact opened an error dialog' }
  [void][ProofWindow]::ShowWindow($h, 9)
  $c = New-Object ProofWindow+Rect
  $w = New-Object ProofWindow+Rect
  if (-not [ProofWindow]::GetClientRect($h, [ref]$c) -or -not [ProofWindow]::GetWindowRect($h, [ref]$w)) { throw 'Cannot read window geometry' }
  $ow = 900 + ($w.Right - $w.Left) - ($c.Right - $c.Left)
  $oh = 620 + ($w.Bottom - $w.Top) - ($c.Bottom - $c.Top)
  if (-not [ProofWindow]::SetWindowPos($h, [IntPtr]::Zero, 10, 10, $ow, $oh, 0x0004)) { throw 'Cannot resize the artifact window' }
  $origin = New-Object ProofWindow+Point
  if (-not [ProofWindow]::ClientToScreen($h, [ref]$origin)) { throw 'Cannot locate client origin' }
  if (-not [ProofWindow]::GetClientRect($h, [ref]$c)) { throw 'Cannot read resized client rectangle' }
  $cw = $c.Right - $c.Left; $ch = $c.Bottom - $c.Top
  $root = [Windows.Automation.AutomationElement]::FromHandle($h)
  $cond = [Windows.Automation.Condition]::TrueCondition
  $scope = [Windows.Automation.TreeScope]::Descendants
  function Snapshot([string]$label) {
    $bmp = New-Object System.Drawing.Bitmap $cw, $ch
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    try {
      $g.CopyFromScreen($origin.X, $origin.Y, 0, 0, $bmp.Size)
      $bmp.Save((Join-Path $shots "$label.png"), [System.Drawing.Imaging.ImageFormat]::Png)
    } finally { $g.Dispose(); $bmp.Dispose() }
    Write-Host ("STARTUP {0} t={1}ms client={2}x{3} apiPort={4} version={5}" -f $label, $clock.ElapsedMilliseconds, $cw, $ch, $apiPort, $apiVersion)
  }
  $sidebarVersion = ''
  $apiPort = 0; $apiVersion = ''; $apiAt = 0; $uiAt = 0
  $did2 = $false; $did10 = $false; $didReady = $false; $didReadyPlus3 = $false
  $lo = $preferred; $hi = [Math]::Min(65535, $preferred + 9)
  $log = Join-Path (Split-Path $exe) 'zaynox-native.log'
  $pending = [System.Collections.Generic.Dictionary[int,object]]::new()
  $lastProbe = -1000
  do {
    $ms = $clock.ElapsedMilliseconds
    if (-not $did2 -and $ms -ge 2000) { Snapshot 'startup-t02'; $did2 = $true }
    if (-not $did10 -and $ms -ge 10000) { Snapshot 'startup-t10'; $did10 = $true }
    if (-not $apiPort) {
      if ($pending.Count -eq 0 -and ($ms - $lastProbe) -ge 500) {
        foreach ($pt in $lo..$hi) {
          $pending[$pt] = $http.GetStringAsync("http://127.0.0.1:$pt/api/version")
        }
        $lastProbe = $ms
      }
      foreach ($pt in @($pending.Keys)) {
        $req = $pending[$pt]
        if (-not $req.IsCompleted) { continue }
        $null = $pending.Remove($pt)
        if ($req.Status -ne [System.Threading.Tasks.TaskStatus]::RanToCompletion) { continue }
        $v0 = $req.Result | ConvertFrom-Json -ErrorAction SilentlyContinue
        if ($v0.version -cne $ExpectedVersion) { continue }
        $apiPort = $pt; $apiVersion = [string]$v0.version; $apiAt = $clock.ElapsedMilliseconds
        Write-Host "STARTUP API first matching reply t=${apiAt}ms port=$apiPort version=$apiVersion"
        Snapshot 'startup-api-first'
        break
      }
    }
    if ($apiPort -and -not $didReady) {
      $ui = @(foreach ($el in $root.FindAll($scope, $cond)) { $el.Current })
      $uiNames = @($ui | Where-Object { -not $_.IsOffscreen } | ForEach-Object Name)
      $readyLog = if (Test-Path $log) { @(Select-String -Path $log -SimpleMatch 'backend ready:').Count -gt 0 } else { $false }
      $uiReady = $readyLog -and -not ($uiNames -match 'بيجهز المحرك') -and ($uiNames -match [regex]::Escape($apiVersion))
      if ($uiReady) {
        $uiAt = $clock.ElapsedMilliseconds
        Snapshot 'startup-ui-ready'
        $didReady = $true
      }
    }
    if ($didReady -and -not $didReadyPlus3 -and ($clock.ElapsedMilliseconds - $uiAt) -ge 3000) {
      Snapshot 'startup-ui-ready-plus3'
      $didReadyPlus3 = $true
    }
    Start-Sleep -Milliseconds 75
  } until (($didReadyPlus3 -and $did10) -or $clock.Elapsed.TotalSeconds -ge 50)
  if (Test-Path $log) {
    Copy-Item $log (Join-Path $shots 'startup-native.log') -Force
    Select-String -Path $log -Pattern 'backend ready:|backend start:|/api/version' | Select-Object -First 12 | ForEach-Object { Write-Host $_.Line }
  }
  if (-not $didReady) { Write-Host "STARTUP UI-ready image not measured within 45s (api t=${apiAt}ms port=$apiPort)" }
  $homeButtons = @('مشروع جديد +', 'استورد فولدر')
  $renderClock = [Diagnostics.Stopwatch]::StartNew()
  $last = ''; $stable = 0
  do {
    $items = @(foreach ($el in $root.FindAll($scope, $cond)) { $el.Current })
    $names = @($items | Where-Object { -not $_.IsOffscreen } | ForEach-Object Name)
    $fingerprint = ($items | ForEach-Object { "$($_.Name):$($_.IsOffscreen):$($_.BoundingRectangle)" }) -join ';'
    $hasHome = @($homeButtons | Where-Object { $names -cnotcontains $_ }).Count -eq 0
    if ($hasHome -and $fingerprint -ceq $last) { $stable++ } else { $stable = 0 }
    $last = $fingerprint
    if ($stable -lt 2) { Start-Sleep -Milliseconds 100 }
  } until ($stable -ge 2 -or $renderClock.Elapsed.TotalSeconds -gt 15)
  $good = $didReady -and $hasHome -and $stable -ge 2
  $buttons = @($items | Where-Object { -not $_.IsOffscreen -and $_.ControlType -eq [Windows.Automation.ControlType]::Button })
  $outside = @()
  foreach ($b in $buttons) {
    $r = $b.BoundingRectangle
    if ($r.IsEmpty -or $r.Width -le 0 -or $r.Height -le 0 -or $r.Left -lt $origin.X -or $r.Top -lt $origin.Y -or $r.Right -gt ($origin.X + $cw) -or $r.Bottom -gt ($origin.Y + $ch)) {
      $outside += "$($b.Name): $r"
    }
  }
  $v = if (-not $good) { 'UNMEASURED' } elseif ($cw -eq 900 -and $ch -eq 620 -and $buttons.Count -gt 0 -and $outside.Count -eq 0) { 'PASS' } else { 'FAIL' }
  $rows.Add("| V/home-UIA | $v | client ${cw}x${ch}; UIA visible buttons=$($buttons.Count); outside=$($outside.Count) $($outside -join '; ') |")
  $onboarding = @($items | Where-Object { -not $_.IsOffscreen -and $_.ControlType -eq [Windows.Automation.ControlType]::Text } | ForEach-Object Name)
  $hint = @($onboarding | Where-Object { $_ -match 'مفتاح' -and $_ -match 'الموديلات|الحسابات' })
  $d = if (-not $good -or $onboarding.Count -eq 0) { 'UNMEASURED' } elseif ($hint.Count -gt 0) { 'PASS' } else { 'FAIL' }
  $rows.Add("| D17-UIA | $d | UIA visible text nodes=$($onboarding.Count); matching onboarding hint=$($hint.Count) |")
  Write-Host ('UIA home buttons: ' + (($buttons | ForEach-Object Name) -join '; '))
  Write-Host ('UIA home text: ' + ($onboarding -join '; '))
  $bmp = New-Object System.Drawing.Bitmap $cw, $ch
  $g = [System.Drawing.Graphics]::FromImage($bmp)
  try {
    $g.CopyFromScreen($origin.X, $origin.Y, 0, 0, $bmp.Size)
    $bmp.Save((Join-Path $shots 'uia-home-client.png'), [System.Drawing.Imaging.ImageFormat]::Png)
  } finally { $g.Dispose(); $bmp.Dispose() }
  if ($ExpectedVersion -in @('native-win-144j','native-win-144k','native-win-144l','native-win-144m','native-win-144n','native-win-144o','native-win-144p','native-win-144q','native-win-144s')) {
    $names = @($root.FindAll($scope, $cond) | ForEach-Object { $_.Current.Name })
    $sidebarVersion = @($names | Where-Object { $_ -match 'زينوكس|Zaynox' }) -join "; "
    $wantSidebar = '^زينوكس\s*[—–-]\s*المحرك\s*' + [regex]::Escape($ExpectedVersion) + '$'
    $sidebarOk = @($names | Where-Object { $_.Trim() -match $wantSidebar }).Count -gt 0
    $versionCheck = if ($didReady -and $apiVersion -ceq $ExpectedVersion -and $sidebarOk) { 'PASS' } else { 'FAIL' }
    $rows.Add("| B/sidebar-version | $versionCheck | ZIP=$ExpectedVersion; API=$apiVersion; sidebar='$sidebarVersion'; expected='زينوكس — المحرك $ExpectedVersion' |")
    if ($versionCheck -ne 'PASS') { throw "Sidebar/API version did not match $ExpectedVersion" }
    $find = { param($rx) @($root.FindAll($scope, $cond) | Where-Object { -not $_.Current.IsOffscreen -and $_.Current.Name -match $rx }) }
    # كليك بالباترن بس: الكليك بالإحداثيات داس قبل كده على زرار اختبار الاتصال في الإعدادات
    # وفتح كونسول فوق البرنامج، فالصورة طلعت مش صالحة.
    $btnTypes = @([Windows.Automation.ControlType]::Button, [Windows.Automation.ControlType]::ListItem,
                  [Windows.Automation.ControlType]::TabItem, [Windows.Automation.ControlType]::MenuItem)
    $clickSafe = {
      param($el)
      if (-not $el) { return $false }
      if ($btnTypes -notcontains $el.Current.ControlType) { return $false }
      foreach ($pat in @($el.GetSupportedPatterns())) {
        if ($pat -eq [Windows.Automation.SelectionItemPattern]::Pattern) { $el.GetCurrentPattern($pat).Select(); return $true }
        if ($pat -eq [Windows.Automation.InvokePattern]::Pattern) { $el.GetCurrentPattern($pat).Invoke(); return $true }
      }
      return $false
    }
    [void][ProofWindow]::SetForegroundWindow($h)
    $sett = (& $find '^الإعدادات$') | Where-Object { $btnTypes -contains $_.Current.ControlType } | Select-Object -First 1
    if (-not $sett) { throw 'Settings element not found among buttons/tabs' }
    if (-not (& $clickSafe $sett)) { throw 'Settings element offered no select/invoke pattern' }
    $settClock = [Diagnostics.Stopwatch]::StartNew()
    $searchBox = $null
    do {
      Start-Sleep -Milliseconds 250
      $searchBox = (& $find '^البحث عن مزود') | Select-Object -First 1
    } until ($searchBox -or $settClock.Elapsed.TotalSeconds -ge 8)
    if (-not $searchBox) {
      $modelsNav = (& $find '^الموديلات$') | Where-Object { $btnTypes -contains $_.Current.ControlType } | Select-Object -First 1
      if ($modelsNav) { [void](& $clickSafe $modelsNav) }
      $settClock.Restart()
      do {
        Start-Sleep -Milliseconds 250
        $searchBox = (& $find '^البحث عن مزود') | Select-Object -First 1
      } until ($searchBox -or $settClock.Elapsed.TotalSeconds -ge 8)
    }
    Start-Sleep -Milliseconds 400
    Snapshot 'startup-settings-models'
    $all = @($root.FindAll($scope, $cond) | Where-Object { -not $_.Current.IsOffscreen } | ForEach-Object { $_.Current })
    $desc = @($all | Where-Object { $_.Name -match 'الحالة' }) | Select-Object -First 1
    $title = @($all | Where-Object { $_.Name -match '^الموديلات' } | Sort-Object { $_.BoundingRectangle.Left } -Descending) | Select-Object -First 1
    $barButtons = @()
    if ($desc) {
      $dr = $desc.BoundingRectangle
      $barButtons = @($all | Where-Object {
          $_.ControlType -eq [Windows.Automation.ControlType]::Button -and
          $_.BoundingRectangle.Top -ge ($dr.Top - 2) -and $_.BoundingRectangle.Top -le ($dr.Bottom + 120) })
    }
    $descH = if ($desc) { [int]$desc.BoundingRectangle.Height } else { 0 }
    $lineH = if ($title) { [int]$title.BoundingRectangle.Height } else { 0 }
    $oneLine = ($desc -and $lineH -gt 0 -and $descH -le [int]($lineH * 1.6))
    $below = ($barButtons.Count -gt 0) -and (@($barButtons | Where-Object { $_.BoundingRectangle.Top -lt ($desc.BoundingRectangle.Bottom - 2) }).Count -eq 0)
    $headerVerdict = if (-not ($searchBox -and $desc -and $barButtons.Count -gt 0)) { 'UNMEASURED' } elseif ($oneLine -and $below) { 'PASS' } else { 'FAIL' }
    $descText = if ($desc) { ($desc.Name -replace '\s+', ' ').Substring(0, [Math]::Min(70, ($desc.Name -replace '\s+', ' ').Length)) } else { '' }
    $rows.Add("| V/models-header | $headerVerdict | models-page=$([bool]$searchBox); desc='$descText' h=$descH; one-line(<=1.6x title h=$lineH)=$oneLine; buttons-below-desc=$below; buttons=$($barButtons.Count) |")
    $outside = @()
    foreach ($b in $barButtons) {
      $r = $b.BoundingRectangle
      $l = [int]($r.Left - $origin.X); $t = [int]($r.Top - $origin.Y)
      $rr = $l + [int]$r.Width; $bb = $t + [int]$r.Height
      if ($l -lt 0 -or $t -lt 0 -or $rr -gt $cw -or $bb -gt $ch) {
        $outside += "$($b.Name.Trim()): x=$l..$rr y=$t..$bb"
      }
    }
    $btnVerdict = if (-not ($searchBox -and $barButtons.Count -gt 0)) { 'UNMEASURED' } elseif ($outside.Count -eq 0) { 'PASS' } else { 'FAIL' }
    $rows.Add("| V/models-buttons | $btnVerdict | client ${cw}x${ch}; bar-buttons=$($barButtons.Count); outside=$($outside.Count) $($outside -join '; ') |")
    # 156: مسار الخطأ في الستريم على الـEXE نفسه. طلب واحد من غير أي حساب، ونتأكد إن
    # نص اللي بيوصل المستخدم (delta أو error) مش فيه جسم JSON خام.
    $sse = ''
    try {
      $payload = '{"project":"","text":"اختبار مسار الخطأ"}'
      $resp = Invoke-WebRequest -Uri ("http://127.0.0.1:$apiPort/api/chat/stream") -Method Post `
        -Body ([Text.Encoding]::UTF8.GetBytes($payload)) -ContentType 'application/json; charset=utf-8' `
        -TimeoutSec 90 -UseBasicParsing
      $sse = [string]$resp.Content
    } catch {
      $sse = ''
      $streamErr = $_.Exception.Message
    }
    $texts = @()
    foreach ($d in @([regex]::Matches($sse, '(?m)^data:\s*(.+)$') | ForEach-Object { $_.Groups[1].Value })) {
      if ($d.Trim() -eq '[DONE]') { continue }
      try { $o = $d | ConvertFrom-Json } catch { continue }
      if ($o.error) { $texts += [string]$o.error }
      if ($o.reply) { $texts += [string]$o.reply }
      foreach ($c in @($o.choices)) { if ($c.delta.content) { $texts += [string]$c.delta.content } }
    }
    $joined = ($texts -join ' ').Trim()
    $rawJson = $joined -match '\{\s*"|"error"\s*:'
    $errEvents = @([regex]::Matches($sse, '(?m)^event: error\s*$')).Count
    $shown = $joined -replace '\s+', ' '
    if ($shown.Length -gt 140) { $shown = $shown.Substring(0, 140) }
    $eVerdict = if (-not $sse) { 'UNMEASURED' } elseif ($joined -and -not $rawJson) { 'PASS' } else { 'FAIL' }
    $rows.Add("| E/stream-error | $eVerdict | request with no accounts; data-texts=$($texts.Count); error-events=$errEvents; raw-json=$rawJson; text='$shown' |")
    # أضيق عرض توصل له النافذة: نصغّرها تحت الحد وQt بيرجّعها لأقصى تصغير مسموح.
    # نص الزرار مايتقطعش لو عرضه فضل زي عرضه على 900.
    $wide = @{}
    foreach ($b in $barButtons) { $wide[$b.Name.Trim()] = [int]$b.BoundingRectangle.Width }
    [void][ProofWindow]::SetWindowPos($h, [IntPtr]::Zero, $origin.X, $origin.Y, 420, ($ch + 60), 0x0014)
    Start-Sleep -Milliseconds 700
    $c2 = New-Object ProofWindow+Rect
    [void][ProofWindow]::GetClientRect($h, [ref]$c2)
    $nw = [int]$c2.Right; $nh = [int]$c2.Bottom
    $all2 = @($root.FindAll($scope, $cond) | Where-Object { -not $_.Current.IsOffscreen } | ForEach-Object { $_.Current })
    $narrowBad = @()
    foreach ($b in @($all2 | Where-Object { $_.ControlType -eq [Windows.Automation.ControlType]::Button })) {
      $nm = $b.Name.Trim()
      if (-not $wide.ContainsKey($nm)) { continue }
      $w2 = [int]$b.BoundingRectangle.Width
      if ($w2 -lt ($wide[$nm] - 2)) { $narrowBad += "${nm}: $($wide[$nm])->$w2" }
    }
    $nv = if (-not ($searchBox -and $wide.Count -gt 0)) { 'UNMEASURED' } elseif ($narrowBad.Count -eq 0) { 'PASS' } else { 'FAIL' }
    $rows.Add("| V/models-buttons/narrow | $nv | client ${nw}x${nh}; bar-buttons=$($wide.Count); narrower=$($narrowBad.Count) $($narrowBad -join '; ') |")
    if (-not $searchBox) { throw 'Models section could not be verified on the settings page' }
  }
} catch {
  foreach ($id in @('V/home-UIA', 'D17-UIA')) {
    if (-not ($rows | Where-Object { $_.StartsWith("| $id |") })) {
      $rows.Add("| $id | UNMEASURED | Artifact UI Automation did not complete |")
    }
  }
  $rows.Add("| setup | UNMEASURED | $($_.Exception.Message -replace '[|\r\n]', ' ') |")
  if ($ExpectedVersion -in @('native-win-144j','native-win-144k','native-win-144l','native-win-144m','native-win-144n','native-win-144o','native-win-144p','native-win-144q','native-win-144s')) { throw }
} finally {
  $table = @('## على الأرتيفاكت', "Artifact run: $env:GITHUB_RUN_ID; version: $ExpectedVersion", '| ID | Result | Evidence |', '|---|---|---|') + $rows.ToArray()
  $table | Set-Content -Encoding utf8 (Join-Path $shots 'uia-proof.md')
  $table | ForEach-Object { Write-Host $_ }
  if ($http) { $http.Dispose() }
  if ($p -and -not $p.HasExited) {
    & taskkill.exe /T /F /PID $p.Id | Out-Null
    $null = $p.WaitForExit(10000)
  }
}
