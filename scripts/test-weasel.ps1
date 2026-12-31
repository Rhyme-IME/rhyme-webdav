# 在 GitHub Actions 的 Windows 机器上安装小狼毫，验证词库能双向同步。会改动系统，不要在日常使用的电脑上运行。
$ErrorActionPreference = 'Stop'
if (-not $env:GITHUB_ACTIONS) { throw '只能在 GitHub Actions 中运行' }
$work = Join-Path $env:RUNNER_TEMP 'rime'
New-Item -ItemType Directory -Force "$work\data" | Out-Null

gh release download 0.18.0 -R rime/weasel -p '*installer.exe' -D $work
Start-Process -Wait (Get-Item "$work\*installer.exe").FullName '/S'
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
  if (Select-String -Quiet "$env:LOCALAPPDATA\rime-sync\config.json" -SimpleMatch $env:DAV_PASSWORD) { throw '密码以明文保存' }

  $log = "$env:LOCALAPPDATA\rime-sync\sync.log"
  $before = (Select-String $log -SimpleMatch '同步完成' -Encoding utf8).Count
  schtasks /Run /TN 'Rime WebDAV 同步'
  foreach ($i in 1..30) { Start-Sleep 2; if ((Select-String $log -SimpleMatch '同步完成' -Encoding utf8).Count -gt $before) { break } }
  if ((Select-String $log -SimpleMatch '同步完成' -Encoding utf8).Count -le $before) { Get-Content $log; throw '计划任务没有完成同步' }

  ./dist/rime-sync.exe uninstall
  if ($LASTEXITCODE) { throw '卸载失败' }
} finally { Stop-Process $server }
