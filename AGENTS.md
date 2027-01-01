# rime-webdav

Rime 个人词库同步：WebDAV 服务端，以及 Windows 小狼毫的同步程序。手机端在 rime-ios 仓库。

## 目录

- `cmd/server`、`internal/server`：服务端。
- `web`：服务端的网页界面（React + shadcn/ui），构建结果由 `web/embed.go` 嵌入服务端。
- `cmd/rime-sync`：Windows 同步引擎，命令行程序，逐行输出 JSON。计划任务直接运行它。
- `desktop`：Windows 桌面程序（WPF），内嵌同步引擎，只负责界面。图标由 `Assets/icon.py` 生成。
- `internal/mirror`：WebDAV 客户端、快照搬运和剪贴板同步。规则与 rime-ios 的 `Packages/RimeSync` 一致，修改时两边都要检查。
- `unraid`：Unraid 容器模板。

## 验证

`go vet ./... && GOOS=windows go vet ./... && go test -race ./...`。网页在 `web` 中运行 `npm run lint && npm run build`。`scripts/test-weasel.ps1` 会安装小狼毫，只在 GitHub Actions 中运行。

## 约定

- 剪贴板只有 `<同步目录>/clipboard.txt` 一个文件，是下一条规则的唯一例外。桌面程序负责读写系统剪贴板，引擎的 `clipboard run` 负责联网，内容只经过标准输入输出。状态文件和日志只能记录摘要，不能记录原文。同步记录 `clipboard.log` 只写时间、方向和结果，连内容长度也不写；只由引擎写入，桌面程序通过标准输入的 `event` 提交读写剪贴板的结果。
- 剪贴板靠长轮询实时送达：客户端对 `clipboard.txt` 发 GET，带 `If-None-Match` 和 `Prefer: wait=秒数`，服务端等到有新内容才返回，并用 `Preference-Applied` 表明支持等待。没有这个响应头时，客户端按间隔检查。直接改磁盘上的文件不会触发通知。
- 每台设备只写自己的 `installation_id` 目录。服务端不开放删除和移动，客户端也不提供。
- 上传和下载都先写临时文件再改名，中断时不能留下半份词库，否则会被其他设备合并。
- 词频合并只由 librime 完成。只有网页界面会解析词库，仅用于显示，见 `internal/server/entries.go`。
- 合并期间用户一打字就结束 `WeaselDeployer`，再通知小狼毫退出维护状态。中断后不上传，本机快照可能不完整。
- 合并成功后建立一个预热会话并保留，见 `openWarmSession`。不要结束它，否则词库会被释放；也不要改用小狼毫自然分配的编号，否则会被其他程序误用。
- 定时同步只由计划任务负责，桌面程序是否运行、是否开机自启都不影响它。
- 不修改用户的 `installation.yaml`。设备 ID 是服务器上的目录名，修改后旧目录会变成一台多余的设备。显示名称另存在设备目录的 `device-name.txt`，网页和电脑端读写同一个文件。
- 日志不记录密码和词库内容。
- 网页界面除设备名称外只读，路径在 `/.ui/` 下，以点开头所以不会与用户文件冲突。登录后的 Cookie 只能访问网页接口，不能访问 WebDAV。
- 网页中的地址都用相对路径，放在反向代理的子路径下也要能用。
- `web/dist/.gitkeep` 必须保留，否则没有构建网页时 Go 代码无法编译。它由 `web/public/.gitkeep` 在构建时复制过去。
