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

  # 用深色主题重新打开，检查设置已保存。
  $app.CloseMainWindow() | Out-Null
  if (-not $app.WaitForExit(20000)) { throw '关闭窗口后程序没有退出' }
  Set-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize' AppsUseLightTheme 0
  $app = Open-App
  WaitTitle '同步完成'
  Capture '4-深色'
  $app.CloseMainWindow() | Out-Null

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

  & $engine uninstall
  if ($LASTEXITCODE) { throw '卸载失败' }
} finally { Stop-Process $server }
