# 韵 WebDAV（rhyme-webdav）

Rime 个人词库和万象设置同步：WebDAV 服务端，以及各同步程序共用的 Go 公共包。手机端在 rhyme-ios 仓库，电脑上的输入法在 rhyme-mac 和 rhyme-windows，小狼毫和鼠须管的同步程序在 [Sor85/RimeSync](https://github.com/Sor85/RimeSync)。

`settings`、`logs`、`weasel`、`rime`、`typing`、`mirror` 都由 RimeSync 和 rhyme-windows 引用，修改导出的名称和签名会影响这两个仓库。它们引用的是已推送的提交，推送后要通知对方更新。

## 目录

- `cmd/server`、`internal/server`：服务端。
- `web`：服务端的网页界面（React + shadcn/ui），构建结果由 `web/embed.go` 嵌入服务端。
- `settings`：万象设置的读写和合并规则。设置项的名称和取值与 rhyme-ios 的 `Shared/WanxiangOptions.swift` 一致，合并规则与 `SettingsSync.swift` 一致，修改时两边都要检查。
- `logs`：读取和清空同步程序的日志。
- `weasel`：与小狼毫服务的管道通信。
- `rime`：读取安装信息。
- `typing`：判断是否正在打字，用来避开合并和部署的时机。
- `mirror`：WebDAV 客户端、快照搬运和剪贴板同步。规则与 rhyme-ios 的 `Packages/RimeSync` 一致，修改时两边都要检查。
- `unraid`：Unraid 容器模板。

## 验证

`go vet ./... && GOOS=windows go vet ./... && go test -race ./...`。`typing` 在 macOS 上使用 cgo，不能在其他系统上编译。网页在 `web` 中运行 `npm run lint && npm run build`。这里没有真实输入法的测试，改了 `weasel`、`mirror` 或 `settings` 后，要在 RimeSync 中更新引用，由它的 GitHub Actions 用真实的小狼毫验证。

## 约定

- 剪贴板只有 `<同步目录>/clipboard.txt` 一个文件，是下一条规则的唯一例外。状态文件和日志只能记录摘要，不能记录原文。同步记录只写时间、方向和结果，连内容长度也不写。
- 剪贴板靠长轮询实时送达：客户端对 `clipboard.txt` 发 GET，带 `If-None-Match` 和 `Prefer: wait=秒数`，服务端等到有新内容才返回，并用 `Preference-Applied` 表明支持等待。没有这个响应头时，客户端按间隔检查。直接改磁盘上的文件不会触发通知。
- 每台设备只写自己的 `installation_id` 目录。WebDAV 接口不开放删除和移动，客户端也不提供；删除设备只能在网页中进行，删除前必须先备份成功。
- 上传和下载都先写临时文件再改名，中断时不能留下半份词库，否则会被其他设备合并。
- 万象设置保存在各设备目录的 `wanxiang-settings.json`，逐项带修改时间，取最新的一项。时间为 0 是从未修改过的初始值，不能上传，否则新设备会用默认值覆盖其他设备。
- 首次同步不区分平台：服务器上没有的项由本机补上，其余采用服务器上的。补上的初始值用小于 `editTime`（1000）的序号作时间，真正的修改都比它新。基准设备记录在 `<同步目录>/wanxiang-primary.txt`，内容是设备 ID，只由服务端写入，默认是第一个上传设置的设备，见 `internal/server/primary.go`；客户端只读取，没有这个文件时按先上传的为准。基准设备第一次上传某项时，序号排在其他初始值之后；已经上传过的不再改变，所以在网页中切换不影响同步过的设备。
- 万象设置同步在三端都有开关，默认关闭，关闭时不读写任何设置。关闭时不删除同步状态，重新打开后其间的修改仍按本机的新修改处理。单独关闭某一项时规则相同，见 `Mirror.ExcludedSettings` 和 rhyme-ios 的 `syncSettings(excluded:)`。
- `wanxiang.custom.yaml` 是用户手写的文件，只改对应的行，不能解析后整份重写。遇到无法识别的写法时跳过该项，不猜测。
- 设置在合并词库之后同步：状态面板的开关保存在输入法的内存中，合并时会话结束才会全部写入 `user.yaml`。
- 词频合并只由 librime 完成。只有网页界面会解析词库，仅用于显示，见 `internal/server/entries.go`。
- 合并成功后建立一个预热会话并保留，见 `openWarmSession`。不要结束它，否则词库会被释放；也不要改用小狼毫自然分配的编号，否则会被其他程序误用。
- 不修改用户的 `installation.yaml`。设备 ID 是服务器上的目录名，修改后旧目录会变成一台多余的设备。显示名称另存在设备目录的 `device-name.txt`，网页和电脑端读写同一个文件。
- 日志不记录密码和词库内容。清空时截断而不是删除，因为写日志的进程一直打开着文件。
- 网页界面可以修改账号和设备名称、选择首次同步的基准设备、删除设备和管理备份，不能修改词库内容。路径在 `/.ui/` 下，以点开头所以不会与用户文件冲突。登录后的 Cookie 只能访问网页接口，不能访问 WebDAV。
- 网页中的地址都用相对路径，放在反向代理的子路径下也要能用。
- `web/dist/.gitkeep` 必须保留，否则没有构建网页时 Go 代码无法编译。它由 `web/public/.gitkeep` 在构建时复制过去。
- 仓库和镜像已改名为 `rhyme-webdav`，部署时的数据目录 `rime-webdav` 仍用原名，修改会让已有的部署找不到数据。
- 账号默认取自 `DAV_USERNAME` 和 `DAV_PASSWORD`，在网页中修改后保存到数据目录的 `account.json`，只存 PBKDF2 摘要，不进入备份，见 `internal/server/account.go`。其中也记录修改时部署参数的摘要，部署参数之后有变化就删除这个文件，用户忘记密码时靠它恢复。文件损坏时拒绝启动，不能退回部署参数，否则停用的密码会重新生效。
- 备份在数据目录的 `backups` 中，与 `files` 并列，设置在 `backup.json`，见 `internal/server/backup.go`。不备份剪贴板，其中可能有密码。自动备份在内容没有变化时跳过，否则会挤掉较早的版本。
