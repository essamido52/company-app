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
      [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
      [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
      public delegate bool EnumProc(IntPtr hWnd, IntPtr lParam);
      [DllImport("user32.dll")] public static extern bool EnumWindows(EnumProc cb, IntPtr lParam);
      [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr hWnd);
      [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassName(IntPtr hWnd, System.Text.StringBuilder sb, int max);
      [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint pid);
      // أي نافذة كونسول ظاهرة مش نافذة البرنامج نفسه: ping/cmd/powershell/conhost.
      // المستخدم مش المفروض يشوف نافذة سودة تطلع لوحدها أثناء البداية ولا أثناء أي فحص.
      public static string[] ConsoleWindows(IntPtr appHwnd) {
          var list = new System.Collections.Generic.List<string>();
          EnumWindows((h, l) => {
              if (h == appHwnd || !IsWindowVisible(h)) { return true; }
              var sb = new System.Text.StringBuilder(256);
              GetClassName(h, sb, 256);
              var cls = sb.ToString();
              if (cls.IndexOf("ConsoleWindowClass", StringComparison.OrdinalIgnoreCase) >= 0 ||
                  cls.IndexOf("CASCADIA_HOSTING_WINDOW_CLASS", StringComparison.OrdinalIgnoreCase) >= 0 ||
                  cls.IndexOf("PseudoConsoleWindow", StringComparison.OrdinalIgnoreCase) >= 0) {
                  uint pid; GetWindowThreadProcessId(h, out pid);
                  string pn = "";
                  try { pn = System.Diagnostics.Process.GetProcessById((int)pid).ProcessName; } catch { }
                  list.Add(cls + "/" + pn);
              }
              return true;
          }, IntPtr.Zero);
          return list.ToArray();
      }
  }
"@
  $http = [System.Net.Http.HttpClient]::new()
  $http.Timeout = [TimeSpan]::FromMilliseconds(700)
  $listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
  $listener.Start()
  $preferred = ([Net.IPEndPoint]$listener.LocalEndpoint).Port
  $listener.Stop()
  $clock = [Diagnostics.Stopwatch]::StartNew()
  # نوافذ الكونسول اللي موجودة قبل ما البرنامج يبدأ (بتاعة الرانر نفسه) مش بتتحسب:
  # بناخد خط أساس، والصف بيعدّ اللي ظهر بعد كده بس.
  # أي نسخة Zaynox قديمة من خطوة قبل كده لازم تتقفل: CopyFromScreen بيصوّر اللي فوق
  # في المكان ده، فنسخة تانية بتقعد في نفس الإحداثيات بتفسد الصورة.
  Get-Process -Name Zaynox, zaynox-backend -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 700
  $cwBase = @([ProofWindow]::ConsoleWindows([IntPtr]::Zero))
  $cwBaseBy = @{}
  foreach ($e0 in $cwBase) { $cwBaseBy[$e0] = 1 + [int]$cwBaseBy[$e0] }
  # نافذة جديدة = عددها بقى أكتر من عددها في خط الأساس (مش مجرد اسم مش متكرر، لأن
  # نافذة تانية بنفس الكلاس/العملية لازم تتحسب).
  $newConsoles = {
    param($list)
    $seen = @{}
    $new = @()
    foreach ($e1 in $list) {
      $seen[$e1] = 1 + [int]$seen[$e1]
      if ($seen[$e1] -gt [int]$cwBaseBy[$e1]) { $new += $e1 }
    }
    return $new
  }
  Write-Host ("console windows before the app started: {0} {1}" -f $cwBase.Count, ($cwBase -join '; '))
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
  # كل عناصر الشجرة مرة واحدة. التنقل بالـid اللاتيني اللي البرنامج نفسه بيحطه لكل
  # صف في القايمة (nav-<slug>) أوثق من النص العربي، ولما نفشل بنكتب الشجرة كلها
  # في uia-dump-<label>.txt بدل ما نرمي استثناء من غير ما نعرف إيه اللي ظاهر.
  $allEls = { try { @($root.FindAll($scope, $cond)) } catch { @() } }
  $dumpUia = {
    param([string]$label)
    $lines = @()
    foreach ($e in (& $allEls)) {
      try {
        $cu = $e.Current
        $r = $cu.BoundingRectangle
        $lines += ("{0} off={1} id='{2}' name='{3}' rect={4},{5} {6}x{7}" -f $cu.ControlType.ProgrammaticName.Replace('ControlType.', ''), $cu.IsOffscreen, $cu.AutomationId, ($cu.Name -replace '\s+', ' '), [int]$r.Left, [int]$r.Top, [int]$r.Width, [int]$r.Height)
      } catch { }
    }
    $lines | Set-Content -Encoding utf8 (Join-Path $shots ("uia-dump-" + $label + ".txt"))
    Write-Host ("UIA DUMP {0}: {1} elements -> uia-dump-{0}.txt" -f $label, $lines.Count)
    return $lines
  }
  $findNav = {
    param([string]$slug, [string]$label)
    $byId = @((& $allEls) | Where-Object { try { $_.Current.AutomationId -eq ("nav-" + $slug) } catch { $false } }) | Select-Object -First 1
    if ($byId) { return $byId }
    return (@((& $allEls) | Where-Object { try { -not $_.Current.IsOffscreen -and $_.Current.Name -match ("^\s*" + [regex]::Escape($label) + "\s*$") } catch { $false } }) | Select-Object -First 1)
  }
  function Snapshot([string]$label) {
    # نتأكد إن نافذتنا هي اللي في المقدمة قبل أي تصوير، وإلا الصورة تطلع لنافذة تانية
    for ($fg = 1; $fg -le 6; $fg++) {
      if ([ProofWindow]::GetForegroundWindow() -eq $h) { break }
      [void][ProofWindow]::SetForegroundWindow($h)
      Start-Sleep -Milliseconds 400
    }
    $fgOk = ([ProofWindow]::GetForegroundWindow() -eq $h)
    # العنوان بيتقرا كل مرة: النافذة ممكن تكون اتحركت أو اترجعت، والصورة تتطلع بيضا.
    $o2 = New-Object ProofWindow+Point
    try { [void][ProofWindow]::ClientToScreen($h, [ref]$o2) } catch { $o2 = $origin }
    $bmp = New-Object System.Drawing.Bitmap $cw, $ch
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    try {
      $g.CopyFromScreen($o2.X, $o2.Y, 0, 0, $bmp.Size)
      $bmp.Save((Join-Path $shots "$label.png"), [System.Drawing.Imaging.ImageFormat]::Png)
    } finally { $g.Dispose(); $bmp.Dispose() }
    Write-Host ("STARTUP {0} t={1}ms client={2}x{3} apiPort={4} version={5} foreground-is-app={6}" -f $label, $clock.ElapsedMilliseconds, $cw, $ch, $apiPort, $apiVersion, $fgOk)
  }
  $sidebarVersion = ''
  $cwStart = @(); $cwAfter = @()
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
  if ($ExpectedVersion -in @('native-win-144j','native-win-144k','native-win-144l','native-win-144m','native-win-144n','native-win-144o','native-win-144p','native-win-144q','native-win-144s','native-win-144t','native-win-144u','native-win-144v','native-win-144w','native-win-144x','native-win-144y','native-win-144z','native-win-144aa','native-win-144ab','native-win-144ac','native-win-145','native-win-146','native-win-147','native-win-148','native-win-149','native-win-150')) {
    $names = @($root.FindAll($scope, $cond) | ForEach-Object { $_.Current.Name })
    $sidebarVersion = @($names | Where-Object { $_ -match 'زينوكس|Zaynox' }) -join "; "
    $wantSidebar = '^زينوكس\s*[—–-]\s*المحرك\s*' + [regex]::Escape($ExpectedVersion) + '$'
    $sidebarOk = @($names | Where-Object { $_.Trim() -match $wantSidebar }).Count -gt 0
    $versionCheck = if ($didReady -and $apiVersion -ceq $ExpectedVersion -and $sidebarOk) { 'PASS' } else { 'FAIL' }
    $rows.Add("| B/sidebar-version | $versionCheck | ZIP=$ExpectedVersion; API=$apiVersion; sidebar='$sidebarVersion'; expected='زينوكس — المحرك $ExpectedVersion' |")
    if ($versionCheck -ne 'PASS') { throw "Sidebar/API version did not match $ExpectedVersion" }
    # W: مفيش نافذة كونسول تطلع للمستخدم أثناء البداية
    $cwStart = @(& $newConsoles @([ProofWindow]::ConsoleWindows($h)))
    $rows.Add("| W/console-windows/startup | $(if ($cwStart.Count -eq 0) {'PASS'} else {'FAIL'}) | visible console windows during startup=$($cwStart.Count) $($cwStart -join '; ') |")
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
      # مفيش باترن على العنصر: ندوس في نصّه هو بالظبط (ده الصف اللي المستخدم بيدوس عليه)،
      # مش في أي مكان تاني في الشاشة.
      try {
        $r0 = $el.Current.BoundingRectangle
        if ($r0.Width -gt 0 -and $r0.Height -gt 0) {
          $cx = [int]($r0.Left + $r0.Width / 2); $cy = [int]($r0.Top + $r0.Height / 2)
          [void][ProofWindow]::SetCursorPos($cx, $cy)
          Start-Sleep -Milliseconds 120
          [ProofWindow]::mouse_event(0x0002, 0, 0, 0, 0)
          [ProofWindow]::mouse_event(0x0004, 0, 0, 0, 0)
          return $true
        }
      } catch { }
      return $false
    }
    [void][ProofWindow]::SetForegroundWindow($h)
    $sett = & $findNav 'settings' 'الإعدادات'
    $navOk = [bool]$sett
    if (-not $sett) {
      $d = & $dumpUia 'nav-missing'
      $rows.Add("| setup | UNMEASURED | nav-settings not found in the UIA tree; $(@($d).Count) elements dumped to uia-dump-nav-missing.txt |")
    } elseif (-not (& $clickSafe $sett)) {
      # العنصر موجود في الشجرة بس من غير باترن ومن غير مستطيل. الصف معروف مكانه في
      # السايدبار (عرضها ثابت 288)، فبندوس عليه زي المستخدم بالظبط، وبنأكد إن صفحة
      # الإعدادات فتحت (مربع البحث عن مزود) قبل ما نعتبره نجح.
      $rx = $cw - 85
      $ry = [int]([Math]::Round(369.0 * $ch / 620.0))
      [void][ProofWindow]::SetCursorPos($origin.X + $rx, $origin.Y + $ry)
      Start-Sleep -Milliseconds 150
      [ProofWindow]::mouse_event(0x0002, 0, 0, 0, 0)
      [ProofWindow]::mouse_event(0x0004, 0, 0, 0, 0)
      Start-Sleep -Milliseconds 1200
      $opened = (& $find '^البحث عن مزود') | Select-Object -First 1
      $navOk = [bool]$opened
      $rows.Add("| setup | $(if ($navOk) {'PASS'} else {'UNMEASURED'}) | nav-settings had no pattern; clicked its sidebar row at client x=$rx y=$ry; settings-search-box=$([bool]$opened) |")
    }
    $searchBox = $null; $wide = @{}; $barButtons = @()
    if ($navOk) {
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
    $provNames = @('Hugging Face','Cloudflare','Puter','Ollama','LM Studio','OpenAI','Anthropic','Google','Groq','OpenRouter','9Router','xAI','Mistral')
    $modelsText = (@($all | Where-Object { $_.Name } | ForEach-Object { $_.Name }) -join ' | ')
    $provFound = @($provNames | Where-Object { $modelsText -match [regex]::Escape($_) })
    $pv = if (-not $searchBox) { 'UNMEASURED' } elseif ($provFound.Count -ge 2) { 'PASS' } else { 'FAIL' }
    $rows.Add("| V/models-providers | $pv | models-page=$([bool]$searchBox); providers-on-screen=$($provFound.Count): $($provFound -join ', ') |")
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
    if (-not $searchBox) { $rows.Add("| V/models-header | UNMEASURED | the models section did not open |"); $rows.Add("| V/models-buttons | UNMEASURED | the models section did not open |") }
    }
  }
  # ---- الشات بعد فشل طلب: رسالة من غير أي حساب، والفقاعة لازم تقول السبب ----
  # Ctrl+J بيفتح الشات ويحط التركيز على صندوق الكتابة (نفس مسار المستخدم)، ولو
  # مافتحش بنجرب تاني وبعدها بندوس على صف الشات نفسه.
  try {
    $composer = $null
    for ($try = 1; $try -le 3 -and -not $composer; $try++) {
      [void][ProofWindow]::ShowWindow($h, 9)
      [void][ProofWindow]::SetForegroundWindow($h)
      Start-Sleep -Milliseconds 600
      [System.Windows.Forms.SendKeys]::SendWait('^j')
      Start-Sleep -Milliseconds 2000
      $composer = @((& $allEls) | Where-Object { try { (-not $_.Current.IsOffscreen) -and ($_.Current.ControlType -eq [Windows.Automation.ControlType]::Edit -or $_.Current.ControlType -eq [Windows.Automation.ControlType]::Document) -and $_.Current.BoundingRectangle.Width -gt 40 } catch { $false } }) | Select-Object -First 1
      if (-not $composer) {
        $chatNav = & $findNav 'chat' 'الشات'
        if ($chatNav) { [void](& $clickSafe $chatNav); Start-Sleep -Milliseconds 2000 }
        $composer = @((& $allEls) | Where-Object { try { (-not $_.Current.IsOffscreen) -and ($_.Current.ControlType -eq [Windows.Automation.ControlType]::Edit -or $_.Current.ControlType -eq [Windows.Automation.ControlType]::Document) -and $_.Current.BoundingRectangle.Width -gt 40 } catch { $false } }) | Select-Object -First 1
      }
    }
    # الصفحة نفسها: صفحات البرنامج التانية فيها Edit كمان، فلو اتكتب في واحد منهم
    # الرسالة مش بتتبعت والشات مابيفتحش. علامة صفحة الشات هي زرار الإرسال أو زرار اختيار مشروع.
    $onChat = [bool](@((& $allEls) | Where-Object { try { -not $_.Current.IsOffscreen -and $_.Current.AutomationId -like '*.composer.sendBtn' } catch { $false } }) | Select-Object -First 1)
    if (-not $onChat) {
      $chatNav3 = & $findNav 'chat' 'الشات'
      if ($chatNav3) { [void](& $clickSafe $chatNav3); Start-Sleep -Milliseconds 2000 }
      $onChat = [bool](@((& $allEls) | Where-Object { try { -not $_.Current.IsOffscreen -and $_.Current.AutomationId -like '*.composer.sendBtn' } catch { $false } }) | Select-Object -First 1)
      $composer = @((& $allEls) | Where-Object { try { (-not $_.Current.IsOffscreen) -and ($_.Current.ControlType -eq [Windows.Automation.ControlType]::Edit -or $_.Current.ControlType -eq [Windows.Automation.ControlType]::Document) -and $_.Current.BoundingRectangle.Width -gt 40 } catch { $false } }) | Select-Object -First 1
    }
    if (-not $onChat) { throw 'the chat page did not open (no send button), so nothing was typed' }
    # مربع الكتابة هو اللي الـid بتاعه composerInput؛ أي Edit تاني في الصفحة (البحث في المحادثة) مش هو.
    $composer = @((& $allEls) | Where-Object { try { -not $_.Current.IsOffscreen -and $_.Current.AutomationId -like '*.composer.composerInput' } catch { $false } }) | Select-Object -First 1
    if (-not $composer) { throw 'no composer input (composerInput) on the chat page' }
    $composer.SetFocus()
    Start-Sleep -Milliseconds 400
    [System.Windows.Forms.SendKeys]::SendWait('smoke test without an account{ENTER}')
    $sent = [Diagnostics.Stopwatch]::StartNew()
    $errText = ''; $visText = ''
    do {
      Start-Sleep -Seconds 2
      $vis = @((& $allEls) | Where-Object { try { -not $_.Current.IsOffscreen } catch { $false } } | ForEach-Object { $_.Current.Name } | Where-Object { $_ })
      $visText = (@($vis) -join ' | ')
      $errText = (@($vis | Where-Object { $_.Length -ge 15 -and $_ -match 'مفتاح|حساب|فشل|خطأ|مزود' }) -join ' / ')
    } until ($errText -or $sent.Elapsed.TotalSeconds -ge 60)
    Start-Sleep -Seconds 1
    [void][ProofWindow]::ShowWindow($h, 9)
    [void][ProofWindow]::SetForegroundWindow($h)
    Start-Sleep -Milliseconds 1200
    Snapshot 'chat-failed-request'
    if ($visText.Length -gt 500) { $visText = $visText.Substring(0, 500) }
    $rows.Add("| C/chat-page-open | PASS | chat page open on the real window: send button visible=$onChat |")
    $verdict = if ($errText) { 'PASS' } else { 'FAIL' }
    $rows.Add("| C/chat-failed-request | $verdict | sent a message with no account; failure text: '$($errText -replace '\s+', ' ')' |")
    $rows.Add("| C/chat-page-text | $(if ($visText) {'PASS'} else {'FAIL'}) | visible text: '$visText' |")
    $cwAfter = @(& $newConsoles @([ProofWindow]::ConsoleWindows($h)))
    $rows.Add("| W/console-windows/after-request | $(if ($cwAfter.Count -eq 0) {'PASS'} else {'FAIL'}) | visible console windows after a real request=$($cwAfter.Count) $($cwAfter -join '; ') |")
  } catch {
    $rows.Add("| C/chat-failed-request | UNMEASURED | $($_.Exception.Message -replace '[|\r\n]', ' ') |")
    & $dumpUia 'chat-failed' | Out-Null
    $cwAfter = @(& $newConsoles @([ProofWindow]::ConsoleWindows($h)))
    $rows.Add("| W/console-windows/after-request | $(if ($cwAfter.Count -eq 0) {'PASS'} else {'FAIL'}) | visible console windows after a real request=$($cwAfter.Count) $($cwAfter -join '; ') |")
  }
  # صور الصفحات بمحرك البرنامج نفسه (--shot --page) اتشالت: المسار ده طلع صور
  # بإصدار تاني (native-win-138) ومقاس تاني (1024x720)، فهو مش دليل على اللي في الـZIP.
  # الدليل بقى من النافذة الحقيقية: startup-settings-models.png و chat-failed-request.png.
  # W: الصف بيوقف التشغيل فعلًا. نافذة كونسول ظاهرة للمستخدم = فشل، مش سطر في تقرير.
  $cwAll = @($cwStart) + @($cwAfter)
  if ($cwAll.Count -gt 0) { throw "a console window is visible to the user: $($cwAll -join '; ')" }
} catch {
  foreach ($id in @('V/home-UIA', 'D17-UIA')) {
    if (-not ($rows | Where-Object { $_.StartsWith("| $id |") })) {
      $rows.Add("| $id | UNMEASURED | Artifact UI Automation did not complete |")
    }
  }
  $rows.Add("| setup | UNMEASURED | $($_.Exception.Message -replace '[|\r\n]', ' ') |")
  if ($ExpectedVersion -in @('native-win-144j','native-win-144k','native-win-144l','native-win-144m','native-win-144n','native-win-144o','native-win-144p','native-win-144q','native-win-144s','native-win-144t','native-win-144u','native-win-144v','native-win-144w','native-win-144x','native-win-144y','native-win-144z','native-win-144aa','native-win-144ab','native-win-144ac','native-win-145','native-win-146','native-win-147','native-win-148','native-win-149','native-win-150')) { throw }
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
