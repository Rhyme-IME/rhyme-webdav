# 在 GitHub Actions 的 Windows 机器上安装小狼毫，验证词库能双向同步。会改动系统，不要在日常使用的电脑上运行。
$ErrorActionPreference = 'Stop'
if (-not $env:GITHUB_ACTIONS) { throw '只能在 GitHub Actions 中运行' }
$work = Join-Path $env:RUNNER_TEMP 'rime'
New-Item -ItemType Directory -Force "$work\data" | Out-Null

gh release download 0.18.0 -R rime/weasel -p '*installer.exe' -D $work
# Start-Process -Wait 还会等待安装程序启动的小狼毫服务，永远不会返回，所以只等安装程序自身。
$installer = Start-Process -PassThru (Get-Item "$work\*installer.exe").FullName '/S'
if (-not $installer.WaitForExit(180000)) { Get-Process | Where-Object MainWindowTitle | Format-Table Name, MainWindowTitle; throw '安装小狼毫超时' }
$user = "$env:APPDATA\Rime"
foreach ($i in 1..60) { if (Test-Path "$user\installation.yaml") { break }; Start-Sleep 2 }
$id = (Select-String "$user\installation.yaml" -Pattern '^installation_id:\s*"?([^"\s]+)').Matches[0].Groups[1].Value

# 另一台设备的词库先放在服务器上，再在本机建立同名的空词库。
$tab = "`t"
$snapshot = @('# Rime user dictionary', "#@/db_name${tab}luna_pinyin", "#@/db_type${tab}userdb", "#@/tick${tab}1", "#@/user_id${tab}phone",
  "ce shi ci tiao ${tab}测试词条${tab}c=3 d=1 t=1") -join "`n"
$phone = "$work\data\files\Rime\sync\phone"
New-Item -ItemType Directory -Force $phone, "$user\luna_pinyin.userdb" | Out-Null
[IO.File]::WriteAllText("$phone\luna_pinyin.userdb.txt", $snapshot + "`n")

go build -o "$work\server.exe" ./cmd/server
$env:DAV_PASSWORD = [guid]::NewGuid().ToString('N')
$env:DATA_DIR = "$work\data"
$env:LISTEN_ADDR = '127.0.0.1:5005'
$server = Start-Process -PassThru -NoNewWindow "$work\server.exe"
try {
  Start-Sleep 2
  # 按用户的步骤操作窗口。控件的自动化标识就是界面文件中的名称。
  Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, System.Drawing, System.Windows.Forms
  $shots = New-Item -ItemType Directory -Force ./dist/screenshots
  $engine = "$env:LOCALAPPDATA\rime-sync\rime-sync.exe"
  $script:window = $null
  function Find($id) {
    $condition = [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::AutomationIdProperty, $id)
    $script:window.FindFirst('Descendants', $condition)
  }
  function Fill($id, $text) { (Find $id).GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern).SetValue($text) }
  function Press($id) { (Find $id).GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern).Invoke() }
  function Capture($name) {
    Start-Sleep 1
    $r = $script:window.Current.BoundingRectangle
    $image = [Drawing.Bitmap]::new([int]$r.Width, [int]$r.Height)
    [Drawing.Graphics]::FromImage($image).CopyFromScreen([int]$r.X, [int]$r.Y, 0, 0, $image.Size)
    $image.Save("$shots\$name.png")
  }
  function WaitTitle($text) {
    foreach ($i in 1..120) { $title = (Find 'StateTitle').Current.Name; if ($title -eq $text) { return }; Start-Sleep -Milliseconds 500 }
    Capture 'unexpected'
    throw "窗口显示 [$title]，应为 [$text]：$((Find 'StateDetail').Current.Name)"
  }
  function Open-App {
    $process = Start-Process -PassThru ./dist/RimeSync.exe
    foreach ($i in 1..60) {
      Start-Sleep -Milliseconds 500
      $process.Refresh()
      if ($process.HasExited) { throw "程序退出：$($process.ExitCode)" }
      if ($process.MainWindowHandle -ne 0) { break }
    }
    $script:window = [Windows.Automation.AutomationElement]::FromHandle($process.MainWindowHandle)
    $process
  }

  # 小狼毫自己的日志，用来区分安装时已有的错误和同步引起的错误。
  function Show-WeaselErrors($label) {
    "== 小狼毫日志（$label）"
    Get-ChildItem "$env:TEMP\rime.weasel" -File -ErrorAction Ignore | Sort-Object LastWriteTime | ForEach-Object {
      "-- $($_.Name)"
      # 日志文件仍被小狼毫打开，需要允许共享写入。
      $reader = [IO.StreamReader]::new([IO.File]::Open($_.FullName, 'Open', 'Read', 'ReadWrite,Delete'))
      $reader.ReadToEnd() -split "`n" | Where-Object { $_ -match '^[EW]\d|tasks ran|sync|userdb' } | Select-Object -Last 40
      $reader.Dispose()
    }
  }

  Show-WeaselErrors '同步前'
  $app = Open-App
  WaitTitle '未设置服务器'
  Capture '1-首次打开'
  Fill 'ServerBox' 'http://127.0.0.1:5005'
  Fill 'PasswordInput' 'wrong-password'
  Press 'SaveButton'
  foreach ($i in 1..60) { Start-Sleep -Milliseconds 500; if ((Find 'SaveButton').Current.IsEnabled) { break } }
  Capture '2-密码错误'
  if (Test-Path "$env:LOCALAPPDATA\rime-sync\config.json") { throw '密码错误时不应保存设置' }
  Fill 'PasswordInput' $env:DAV_PASSWORD
  Press 'SaveButton'
  WaitTitle '同步完成'
  Capture '3-同步完成'
  Show-WeaselErrors '首次同步后'

  $uploaded = "$work\data\files\Rime\sync\$id\luna_pinyin.userdb.txt"
  if (-not (Select-String -Quiet -Encoding utf8 $uploaded -Pattern '测试词条')) { throw '合并后的词库没有上传' }
  schtasks /Query /TN 'Rime WebDAV 同步'
  if ($LASTEXITCODE) { throw '没有创建计划任务' }
  if (Select-String -Quiet "$env:LOCALAPPDATA\rime-sync\config.json" -SimpleMatch -Pattern $env:DAV_PASSWORD) { throw '密码以明文保存' }

  $toggle = (Find 'ScheduleSwitch').GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern)
  if ($toggle.Current.ToggleState -ne 'On') { throw '自动同步开关没有打开' }
  (Find 'FolderButton') | Out-Null
  $second = Start-Process -PassThru ./dist/RimeSync.exe
  if (-not $second.WaitForExit(20000)) { throw '重复打开时出现了第二个窗口' }

  $log = "$env:LOCALAPPDATA\rime-sync\sync.log"
  $before = (Select-String $log -SimpleMatch -Pattern '同步完成' -Encoding utf8).Count
  schtasks /Run /TN 'Rime WebDAV 同步'
  foreach ($i in 1..30) { Start-Sleep 2; if ((Select-String $log -SimpleMatch -Pattern '同步完成' -Encoding utf8).Count -gt $before) { break } }
  if ((Select-String $log -SimpleMatch -Pattern '同步完成' -Encoding utf8).Count -le $before) { Get-Content $log; throw '计划任务没有完成同步' }

  # 万象设置：只放一份精简的方案，不加入方案列表，验证读写设置和重新部署。
  [IO.File]::WriteAllText("$user\wanxiang.schema.yaml", "schema:`n  schema_id: wanxiang`ntranslator:`n  contextual_suggestions: false`nspeller:`n  algebra:`n    __patch:`n      - wanxiang_algebra:/base/全拼`n")
  [IO.File]::WriteAllText("$user\wanxiang.custom.yaml", "patch:`r`n  # 保留的注释`r`n  translator/contextual_suggestions: false`r`n")
  $settingsFile = "$work\data\files\Rime\sync\$id\wanxiang-settings.json"
  & $engine sync | Out-Default
  if (Test-Path $settingsFile) { throw '开关默认关闭，不应上传万象设置' }
  $settingsToggle = (Find 'SettingsSwitch').GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern)
  if ($settingsToggle.Current.ToggleState -ne 'Off') { throw '万象设置同步应默认关闭' }
  $settingsToggle.Toggle()
  foreach ($i in 1..40) { if ((& $engine status | ConvertFrom-Json).settings) { break }; Start-Sleep -Milliseconds 250 }
  Capture '8-万象设置'
  & $engine sync | Out-Default
  if (-not (Test-Path $settingsFile)) { Get-Content -Encoding utf8 $log; throw '没有上传万象设置' }
  [IO.File]::WriteAllText("$phone\wanxiang-settings.json",
    '{"version":1,"items":{"emoji":{"value":"true","time":1000},"contextual_suggestions":{"value":"true","time":1000},"fuzzy/z_zh":{"value":"true","time":1000}}}')
  $result = & $engine sync | Select-Object -Last 1 | ConvertFrom-Json
  if ($result.settings -ne 3) { Get-Content -Encoding utf8 $log; throw "应更新 3 项设置，实际为 $($result.settings)" }
  $custom = [IO.File]::ReadAllText("$user\wanxiang.custom.yaml")
  if ($custom -notmatch '# 保留的注释' -or $custom -notmatch 'contextual_suggestions: true' -or $custom -notmatch '模糊音_z_zh') { $custom; throw '万象设置没有正确写入' }
  if (-not (Select-String -Quiet "$user\user.yaml" -Pattern 'emoji: true')) { Get-Content "$user\user.yaml"; throw '状态面板的开关没有写入，或被小狼毫覆盖' }
  if ((& $engine sync | Select-Object -Last 1 | ConvertFrom-Json).settings -ne 0) { throw '没有变化时不应再次更新设置' }

  # 修改本机名称后，服务器上的设备目录中应有同样的名称。
  (Find 'DeviceCard').GetCurrentPattern([Windows.Automation.ExpandCollapsePattern]::Pattern).Expand()
  Start-Sleep 1
  Fill 'DeviceBox' '书房电脑'
  Press 'RenameButton'
  $nameFile = "$work\data\files\Rime\sync\$id\device-name.txt"
  foreach ($i in 1..40) { if (Test-Path $nameFile) { break }; Start-Sleep -Milliseconds 250 }
  if (-not (Test-Path $nameFile) -or (Get-Content -Raw -Encoding utf8 $nameFile) -ne '书房电脑') { Capture 'unexpected'; throw '本机名称没有保存到服务器' }
  (Find 'RenameButton').SetFocus()
  Capture '6-本机名称'
  # 模拟在网页中修改，之后的同步应更新到本机。
  [IO.File]::WriteAllText($nameFile, 'web-name')

  # 剪贴板与同步目录中的 clipboard.txt 双向同步，开启之前复制的内容不上传。
  $clipboardFile = "$work\data\files\Rime\sync\clipboard.txt"
  function Wait-Until($message, $check) {
    foreach ($i in 1..60) { if (& $check) { return }; Start-Sleep -Milliseconds 500 }
    Capture 'unexpected'
    throw "$message：$((Find 'ClipboardDetail').Current.Name)"
  }
  Set-Clipboard '开启之前复制的'
  $clipboardToggle = (Find 'ClipboardSwitch').GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern)
  if ($clipboardToggle.Current.ToggleState -ne 'Off') { throw '剪贴板同步应默认关闭' }
  $clipboardToggle.Toggle()
  Start-Sleep 8
  if (Test-Path $clipboardFile) { throw '上传了开启之前复制的内容' }
  Set-Clipboard "来自电脑`r`n第二行"
  Wait-Until '没有上传剪贴板' { (Test-Path $clipboardFile) -and [IO.File]::ReadAllText($clipboardFile) -eq "来自电脑`n第二行" }
  # 像手机一样通过 WebDAV 上传，服务器应立即通知电脑，不用等到下一次定时检查。
  $account = 'Basic ' + [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes("rime:$env:DAV_PASSWORD"))
  $watch = [Diagnostics.Stopwatch]::StartNew()
  Invoke-WebRequest -Method Put 'http://127.0.0.1:5005/Rime/sync/clipboard.txt' -Headers @{ Authorization = $account } `
    -Body ([Text.Encoding]::UTF8.GetBytes("来自手机`n第二行")) | Out-Null
  while ((Get-Clipboard -Raw) -ne "来自手机`r`n第二行" -and $watch.ElapsedMilliseconds -lt 30000) { Start-Sleep -Milliseconds 50 }
  "手机上传后 $($watch.ElapsedMilliseconds) 毫秒写入剪贴板"
  if ($watch.ElapsedMilliseconds -ge 3000) { Capture 'unexpected'; throw "没有实时取回剪贴板：$((Find 'ClipboardDetail').Current.Name)" }
  Capture '7-剪贴板'
  $secret = [Windows.Forms.DataObject]::new()
  $secret.SetText('不应上传的密码')
  $secret.SetData('ExcludeClipboardContentFromMonitorProcessing', [IO.MemoryStream]::new([byte[]](0, 0, 0, 0)))
  [Windows.Forms.Clipboard]::SetDataObject($secret, $true)
  Start-Sleep 3
  if ([IO.File]::ReadAllText($clipboardFile) -match '密码') { throw '上传了标记为保密的内容' }
  $clipboardLog = "$env:LOCALAPPDATA\rime-sync\clipboard.log"
  foreach ($event in '电脑 → 服务器：已上传', '服务器 → 电脑：已写入剪贴板', '内容标记为保密，没有上传') {
    if (-not (Select-String -Quiet $clipboardLog -Encoding utf8 -SimpleMatch -Pattern $event)) { Get-Content -Encoding utf8 $clipboardLog; throw "剪贴板记录缺少：$event" }
  }
  if (Select-String -Quiet "$env:LOCALAPPDATA\rime-sync\*.json", $log, $clipboardLog -Encoding utf8 -SimpleMatch -Pattern '来自', '不应上传') { throw '本机文件中留下了剪贴板内容' }

  # 日志窗口要同时显示同步和剪贴板的日志，清空后仍能继续写入。
  $entries = (& $engine log | ConvertFrom-Json).entries
  foreach ($source in 'sync', 'clipboard') { if (-not ($entries | Where-Object source -eq $source)) { throw "日志中没有来源 $source" } }
  if (-not ($entries | Where-Object { $_.problem -and $_.text -match '保存服务器设置失败' })) { throw '没有记录密码错误' }
  $main = $script:window
  (Find 'LogButton').SetFocus()
  # 打开的是模态窗口，直接调用 Invoke 会一直等到窗口关闭。
  [Windows.Forms.SendKeys]::SendWait(' ')
  $dialog = $null
  foreach ($i in 1..40) {
    $dialog = $main.FindFirst('Children', [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, '日志'))
    if ($dialog) { break }
    Start-Sleep -Milliseconds 250
  }
  if (-not $dialog) { Capture 'unexpected'; throw '没有打开日志窗口' }
  $script:window = $dialog
  Start-Sleep 1
  Capture '9-日志'
  if (-not (Find 'ExportButton').Current.IsEnabled) { throw '日志窗口没有内容' }
  $dialog.GetCurrentPattern([Windows.Automation.WindowPattern]::Pattern).Close()
  $script:window = $main

  # 关闭窗口后留在通知区域，再次双击程序时重新显示。
  function IsShown { $app.Refresh(); $app.MainWindowHandle -ne 0 }
  function Wait-Shown($expected, $message) {
    foreach ($i in 1..40) { if ((IsShown) -eq $expected) { return }; Start-Sleep -Milliseconds 250 }
    throw $message
  }
  $run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
  # 全新的系统里还没有这个注册表键。
  function Get-Autostart { (Get-Item $run -ErrorAction Ignore)?.GetValue('RimeSync') }
  $autostart = (Find 'AutostartSwitch').GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern)
  if ($autostart.Current.ToggleState -ne 'Off' -or (Get-Autostart)) { throw '开机自启应默认关闭' }
  $autostart.Toggle()
  Start-Sleep 1
  $expected = '"' + (Get-Item ./dist/RimeSync.exe).FullName + '" --background'
  if ((Get-Autostart) -ne $expected) { throw "启动项是 [$(Get-Autostart)]，应为 [$expected]" }
  $app.CloseMainWindow() | Out-Null
  Wait-Shown $false '关闭后窗口仍然显示'
  if ($app.HasExited) { throw '关闭窗口后程序退出了' }
  Start-Process ./dist/RimeSync.exe
  Wait-Shown $true '再次打开时没有显示窗口'

  # 新图标默认收在折叠区，改为直接显示在任务栏上，再用鼠标操作。
  Add-Type -Namespace Native -Name Mouse -MemberDefinition @'
[DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
[DllImport("user32.dll")] public static extern void mouse_event(uint flags, uint x, uint y, uint data, UIntPtr extra);
'@
  function Click-At($element, $down, $up) {
    $r = $element.Current.BoundingRectangle
    [Native.Mouse]::SetCursorPos([int]($r.X + $r.Width / 2), [int]($r.Y + $r.Height / 2)) | Out-Null
    Start-Sleep -Milliseconds 300
    [Native.Mouse]::mouse_event($down, 0, 0, 0, [UIntPtr]::Zero)
    [Native.Mouse]::mouse_event($up, 0, 0, 0, [UIntPtr]::Zero)
  }
  function Capture-Screen($name) {
    $bounds = [Windows.Forms.Screen]::PrimaryScreen.Bounds
    $image = [Drawing.Bitmap]::new($bounds.Width, $bounds.Height)
    [Drawing.Graphics]::FromImage($image).CopyFromScreen(0, 0, 0, 0, $image.Size)
    $image.Save("$shots\$name.png")
  }
  function Find-Named($name, $type) {
    $condition = [Windows.Automation.AndCondition]::new(
      [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::NameProperty, $name),
      [Windows.Automation.PropertyCondition]::new([Windows.Automation.AutomationElement]::ControlTypeProperty, $type))
    foreach ($i in 1..20) {
      $found = [Windows.Automation.AutomationElement]::RootElement.FindFirst('Descendants', $condition)
      if ($found) { return $found }
      Start-Sleep -Milliseconds 500
    }
    Capture-Screen 'unexpected'
    throw "屏幕上没有 [$name]"
  }
  Get-ChildItem 'HKCU:\Control Panel\NotifyIconSettings' -ErrorAction Ignore |
    Where-Object { $_.GetValue('ExecutablePath') -like '*RimeSync.exe' } | ForEach-Object { Set-ItemProperty $_.PSPath IsPromoted 1 }
  Start-Sleep 2
  $app.CloseMainWindow() | Out-Null
  Wait-Shown $false '第二次关闭后窗口仍然显示'
  $button = [Windows.Automation.ControlType]::Button
  Click-At (Find-Named 'Rime 词库同步' $button) 0x2 0x4
  Wait-Shown $true '左键点按图标没有打开窗口'
  Click-At (Find-Named 'Rime 词库同步' $button) 0x8 0x10
  $quit = Find-Named '退出' ([Windows.Automation.ControlType]::MenuItem)
  Capture-Screen '5-通知区域'
  Click-At $quit 0x2 0x4
  if (-not $app.WaitForExit(20000)) { throw '从菜单退出后程序仍在运行' }

  # 按启动项的方式运行，只显示图标。
  $app = Start-Process -PassThru ./dist/RimeSync.exe '--background'
  Start-Sleep 8
  if ($app.HasExited) { throw '开机自启后程序退出了' }
  if (IsShown) { throw '开机自启时不应打开窗口' }
  Stop-Process $app
  $app.WaitForExit()

  # 用深色主题重新打开，检查设置已保存。
  Set-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize' AppsUseLightTheme 0
  $app = Open-App
  WaitTitle '同步完成'
  Capture '4-深色'
  Stop-Process $app

  # 用一份很大的词库拖长合并时间，在合并途中模拟按下字母键。
  $lines = foreach ($i in 1..300000) { "ce shi ${tab}词$i${tab}c=1 d=1 t=1" }
  [IO.File]::WriteAllText("$phone\luna_pinyin.userdb.txt", $snapshot + "`n" + ($lines -join "`n") + "`n")
  $hash = (Get-FileHash $uploaded).Hash
  Add-Type -Namespace Native -Name Keyboard -MemberDefinition '[DllImport("user32.dll")] public static extern void keybd_event(byte key, byte scan, uint flags, UIntPtr extra);'
  $sync = Start-Process -PassThru -NoNewWindow $engine sync
  foreach ($i in 1..600) { if (Get-Process WeaselDeployer -ErrorAction Ignore) { break }; Start-Sleep -Milliseconds 50 }
  Start-Sleep 1
  if (-not (Get-Process WeaselDeployer -ErrorAction Ignore)) { throw '合并太快，没有测到中断' }
  $watch = [Diagnostics.Stopwatch]::StartNew()
  [Native.Keyboard]::keybd_event(0x41, 0, 0, [UIntPtr]::Zero)
  Start-Sleep -Milliseconds 60
  [Native.Keyboard]::keybd_event(0x41, 0, 2, [UIntPtr]::Zero)
  while ((Get-Process WeaselDeployer -ErrorAction Ignore) -and $watch.ElapsedMilliseconds -lt 5000) { Start-Sleep -Milliseconds 10 }
  "合并进程在 $($watch.ElapsedMilliseconds) 毫秒内结束"
  if ($watch.ElapsedMilliseconds -ge 5000) { throw '打字没有中断合并' }
  if (-not $sync.WaitForExit(60000)) { throw '中断后程序没有退出' }
  "输入在 $($watch.ElapsedMilliseconds) 毫秒内恢复"
  if (-not (Select-String -Quiet $log -SimpleMatch -Pattern '已中断' -Encoding utf8)) { Get-Content $log; throw '没有记录中断' }
  if (Select-String -Quiet $log -SimpleMatch -Pattern '没有通知小狼毫' -Encoding utf8) { Get-Content $log; throw '没有恢复输入' }
  if (Test-Path "$user\.temp.userdb") { throw '留下了临时词库' }
  if ((Get-FileHash $uploaded).Hash -ne $hash) { throw '中断后上传了不完整的词库' }

  $elapsed = Measure-Command { & $engine sync | Out-Default }
  "30 万条词库完整同步用时 $([int]$elapsed.TotalSeconds) 秒"
  if (-not (Select-String -Quiet -Encoding utf8 $uploaded -SimpleMatch -Pattern '词300000')) { Get-Content $log; throw '中断后没有补全合并' }

  # 同步程序退出后，预热会话应仍在小狼毫中，词库才不会被释放。
  $warm = Select-String $log -SimpleMatch -Pattern '已预热输入法' -Encoding utf8 | Select-Object -Last 1
  if (-not $warm) { Get-Content $log; throw '同步后没有预热输入法' }
  $warm.Line
  $pipe = [IO.Pipes.NamedPipeClientStream]::new('.', "$env:USERNAME\WeaselNamedPipe", [IO.Pipes.PipeDirection]::InOut)
  $pipe.Connect(5000)
  [byte[]]$echo = [BitConverter]::GetBytes([uint32]0x8001) + [BitConverter]::GetBytes([uint32]0) + [BitConverter]::GetBytes([uint32]0x40000001)
  $pipe.Write($echo, 0, 12)
  $reply = [byte[]]::new(4)
  $pipe.Read($reply, 0, 4) | Out-Null
  $pipe.Dispose()
  if ([BitConverter]::ToUInt32($reply, 0) -ne 0x40000001) { throw '预热会话没有保留' }

  if ((& $engine status | ConvertFrom-Json).name -ne 'web-name') { throw '同步后没有更新本机名称' }
  foreach ($i in 1..20) { if (-not (Get-Process rime-sync -ErrorAction Ignore)) { break }; Start-Sleep -Milliseconds 500 }
  if (Get-Process rime-sync -ErrorAction Ignore) { throw '桌面程序结束后剪贴板同步仍在运行' }
  & $engine uninstall
  if ($LASTEXITCODE) { throw '卸载失败' }
  if (Get-Autostart) { throw '卸载后仍有启动项' }
} finally { Stop-Process $server }
