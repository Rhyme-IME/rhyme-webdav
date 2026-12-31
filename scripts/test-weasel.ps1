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
  "http://127.0.0.1:5005`n`n`n$env:DAV_PASSWORD`n" | ./dist/rime-sync.exe setup
  if ($LASTEXITCODE) { Get-Content "$env:LOCALAPPDATA\rime-sync\sync.log"; throw '首次同步失败' }
  $uploaded = "$work\data\files\Rime\sync\$id\luna_pinyin.userdb.txt"
  if (-not (Select-String -Quiet -Encoding utf8 $uploaded -Pattern '测试词条')) { throw '合并后的词库没有上传' }
  schtasks /Query /TN 'Rime WebDAV 同步'
  if ($LASTEXITCODE) { throw '没有创建计划任务' }
  if (Select-String -Quiet "$env:LOCALAPPDATA\rime-sync\config.json" -SimpleMatch -Pattern $env:DAV_PASSWORD) { throw '密码以明文保存' }

  $log = "$env:LOCALAPPDATA\rime-sync\sync.log"
  $before = (Select-String $log -SimpleMatch -Pattern '同步完成' -Encoding utf8).Count
  schtasks /Run /TN 'Rime WebDAV 同步'
  foreach ($i in 1..30) { Start-Sleep 2; if ((Select-String $log -SimpleMatch -Pattern '同步完成' -Encoding utf8).Count -gt $before) { break } }
  if ((Select-String $log -SimpleMatch -Pattern '同步完成' -Encoding utf8).Count -le $before) { Get-Content $log; throw '计划任务没有完成同步' }

  # 用一份很大的词库拖长合并时间，在合并途中模拟按下字母键。
  $lines = foreach ($i in 1..300000) { "ce shi ${tab}词$i${tab}c=1 d=1 t=1" }
  [IO.File]::WriteAllText("$phone\luna_pinyin.userdb.txt", $snapshot + "`n" + ($lines -join "`n") + "`n")
  $hash = (Get-FileHash $uploaded).Hash
  Add-Type -Namespace Native -Name Keyboard -MemberDefinition '[DllImport("user32.dll")] public static extern void keybd_event(byte key, byte scan, uint flags, UIntPtr extra);'
  $sync = Start-Process -PassThru -NoNewWindow ./dist/rime-sync.exe sync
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

  $elapsed = Measure-Command { ./dist/rime-sync.exe sync | Out-Default }
  "30 万条词库完整同步用时 $([int]$elapsed.TotalSeconds) 秒"
  if (-not (Select-String -Quiet -Encoding utf8 $uploaded -SimpleMatch -Pattern '词300000')) { Get-Content $log; throw '中断后没有补全合并' }

  ./dist/rime-sync.exe uninstall
  if ($LASTEXITCODE) { throw '卸载失败' }
} finally { Stop-Process $server }
