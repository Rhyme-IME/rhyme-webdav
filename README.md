# rime-webdav

在手机与电脑之间同步 Rime 个人词库。包含两部分：

- **服务端**：部署在服务器上的 WebDAV 服务，保存各设备的词库快照，带有查看同步情况的网页。
- **`RimeSync.exe`**：Windows 桌面程序，让小狼毫定时与服务端同步。

两端还可以共用剪贴板中最新复制的一条文字，默认关闭。

手机端使用 [rime-ios](https://github.com/Sor85/rime-ios)，它自带 WebDAV 同步。

## 同步方式

小狼毫只读写本地文件夹，所以由 `RimeSync` 依次执行三步：下载其他设备的词库，调用小狼毫的“用户资料同步”合并，上传本机词库。词频由 librime 合并，不会互相覆盖。每台设备只写自己的目录，服务端不提供删除和移动操作。

词库同步的内容是 `*.userdb.txt` 快照，包括自造词和词频。`*.custom.yaml` 等配置文件不同步。语法模型也不同步，需要在两端各自安装。

电脑上使用原版小狼毫即可，但两端的方案和词典名必须相同。rime-ios 内置万象拼音标准版（Base）v18.4.3，词典名为 `wanxiang`，电脑上也需要使用标准版。增强版（Pro）和朙月拼音等其他方案的词库不能与它互通。

## 部署服务端

### Unraid

1. 建立数据目录并设置所有者：

   ```bash
   mkdir -p /mnt/user/System/appdata/rime-webdav
   chown 99:100 /mnt/user/System/appdata/rime-webdav
   ```

2. 把 [`unraid/rime-webdav.xml`](unraid/rime-webdav.xml) 放到 `/boot/config/plugins/dockerMan/templates-user/my-rime-webdav.xml`。
3. 在“Docker → 添加容器”中选择 `rime-webdav` 模板，填写至少 8 个字符的密码后应用。

### 其他 Docker 环境

```bash
docker run -d --name rime-webdav --restart unless-stopped \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  -p 5005:8080 -v /path/to/data:/data \
  -e DAV_USERNAME=rime -e DAV_PASSWORD='至少 8 个字符的密码' \
  ghcr.io/sor85/rime-webdav:latest
```

数据目录需要允许 UID 99、GID 100 写入，也可以用 `--user` 换成其他用户。

### 查看同步情况

用浏览器打开 `http://<服务器地址>:5005`，以部署时设置的用户名和密码登录。页面列出各设备上传的词库、大小和更新时间，以及最近的上传、下载和登录失败记录，每 10 秒刷新一次。

点按词库旁的“查看”可以浏览其中的词、编码和使用次数，按词或拼音搜索，拼音不需要输入声调。用户删除过的词不显示。万象拼音的词库显示中文名，其中“上下文记录”（`predict`）列出的是上文和随后输入的词，可以按上文搜索。

点按设备名称旁的铅笔图标可以修改设备名称，方便辨认。在 Windows 程序的“本机信息”中修改的是同一个名称，网页中的修改在电脑下次同步后显示。

页面不能修改或删除词库。活动记录只保存在内存中，服务重启后清空，登录状态也会失效。

### 外网访问

服务使用 HTTP，账号和词库以明文传输，只适合局域网。需要在外网使用时，应放在提供 HTTPS 的反向代理或 VPN 之后。

剪贴板的实时同步会让请求最长等待 50 秒，反向代理的读取超时不能短于 60 秒。

## 设置手机

打开 Rime App 的“WebDAV 同步”：

| 项目 | 内容 |
| --- | --- |
| 服务器 | `http://<服务器地址>:5005` |
| 用户名、密码 | 部署时设置的账号 |
| 同步目录 | `Rime/sync` |

App 在打开时自动同步，也可以点按“立即同步”。只使用键盘打字不会触发同步。

## 设置 Windows

1. 在[最近一次成功的构建](../../actions/workflows/build.yml)中下载 `rime-sync-windows`，解压后打开 `RimeSync.exe`。支持 64 位的 Windows 10 和 11，不需要安装其他运行环境。
2. 填写与手机相同的服务器、账号和同步目录，点按“测试并保存”。

连接成功后会立即同步一次，并打开“自动同步”，每小时在后台运行，退出程序也不受影响。需要立即同步时，打开程序点按“立即同步”。不需要修改小狼毫的设置，也不需要手动执行“用户资料同步”。

首次使用时依次在电脑、手机、电脑上各同步一次，两端的词库就会一致。

- 设备 ID 和同步文件夹取自小狼毫用户目录中的 `installation.yaml`，程序不修改该文件。“本机名称”只用于显示，不改变设备 ID 和服务器上的目录名。
- 关闭窗口后，程序留在任务栏右侧的通知区域。左键点按图标打开窗口，右键点按后可以退出。
- “同步剪贴板”默认关闭。打开后，电脑上复制的文字立即上传，手机上传的文字也会立即写入电脑的剪贴板。服务端是旧版本或其他 WebDAV 服务时，改为每 5 秒检查一次。手机端也需要在 App 中打开同名开关，手机只在 Rime 键盘弹出期间同步。程序退出后停止，需要长期使用时应同时打开“开机自启”。
- 剪贴板只同步文字，不超过 256 KB，不保留历史。最新一条以明文保存在同步目录的 `clipboard.txt` 中，复制的密码也可能被上传；密码管理器标记为保密的内容不上传。关闭开关后，服务器上的最后一条仍然保留。
- “开机自启”默认关闭。打开后，登录 Windows 时只显示图标，不打开窗口。移动 `RimeSync.exe` 后需要重新打开一次，启动路径才会更新。
- 更换新版本前，先从图标的右键菜单退出旧版本。
- 密码用 Windows DPAPI 加密，只有当前用户能解密。
- 设置和日志在 `%LOCALAPPDATA%\rime-sync`。
- 合并词库时小狼毫会暂停中文输入，这是它自身的机制。合并在打字停顿 3 秒后开始，其间一旦按下字母键，立即中断并恢复输入，本次不上传，下次同步重新合并。触发中断的前几个字母可能直接以英文上屏。
- 合并完成后会让小狼毫提前加载词库和语言模型，减少同步后第一次打字的卡顿，用时记录在日志中。小狼毫设置了 `global_ascii: true` 时不预热，否则会影响中英文状态。
- 检测打字只在合并前后进行，只判断是否按过字母键，不记录内容。
- 卸载时先退出程序，再在终端运行 `%LOCALAPPDATA%\rime-sync\rime-sync.exe uninstall`，会删除计划任务、开机自启和保存的账号，不影响词库。之后可以删除该目录和 `RimeSync.exe`。

## 开发

```bash
npm --prefix web ci && npm --prefix web run build                           # 网页，会嵌入服务端
go test ./...
GOOS=windows GOARCH=amd64 go build -o dist/rime-sync.exe ./cmd/rime-sync   # 同步引擎，会嵌入桌面程序
dotnet build desktop -c Release                                            # 需要 .NET SDK 10
```

## 许可

[MIT](LICENSE)
