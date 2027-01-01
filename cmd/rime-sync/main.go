//go:build windows || darwin

// rime-sync 是桌面程序和定时任务共用的同步引擎，让小狼毫和鼠须管通过 WebDAV 与其他设备同步个人词库和万象设置。
//
// 每个命令在标准输出中逐行写 JSON，由桌面程序读取。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Rhyme-IME/rhyme-webdav/internal/mirror"
	"github.com/Rhyme-IME/rhyme-webdav/internal/rime"
	"github.com/Rhyme-IME/rhyme-webdav/logs"
)

const usage = `用法：rime-sync <命令>

  status        输出当前设置和上次同步的结果
  configure     从标准输入读取 JSON 设置，测试连接后保存
  rename        从标准输入读取 JSON，修改本机名称
  sync          立即同步
  schedule on   创建每小时同步一次的定时任务
  schedule off  删除定时任务
  clipboard on|off  打开或关闭剪贴板同步
  clipboard run     持续同步剪贴板，由桌面程序运行
  settings on|off   打开或关闭万象设置同步
  log           输出最近的日志
  log clear     清空日志
  uninstall     删除定时任务、开机自启和保存的账号，不影响词库`

func main() {
	if err := run(os.Args[1:]); err != nil {
		emit(map[string]any{"error": err.Error()})
		os.Exit(1)
	}
}

func run(arguments []string) error {
	home, err := homePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	command := ""
	if len(arguments) > 0 {
		command = arguments[0]
	}
	switch {
	case command == "log" && len(arguments) == 1:
		return showLog(home)
	case command == "log" && len(arguments) == 2 && arguments[1] == "clear":
		return logs.Clear(logPath(home), clipboardLogPath(home))
	case command == "status":
		return emit(readStatus(home))
	case command == "configure":
		return noted(home, "保存服务器设置", configure(home, os.Stdin))
	case command == "rename":
		return noted(home, "修改本机名称", rename(home, os.Stdin))
	case command == "sync":
		return recorded(home)
	case command == "schedule" && len(arguments) == 2 && arguments[1] == "on":
		return noted(home, "打开自动同步", installTask(home))
	case command == "schedule" && len(arguments) == 2 && arguments[1] == "off":
		return noted(home, "关闭自动同步", removeTask())
	case command == "clipboard" && len(arguments) == 2 && (arguments[1] == "on" || arguments[1] == "off"):
		return noted(home, switchName("剪贴板同步", arguments[1]), setClipboard(home, arguments[1] == "on"))
	case command == "clipboard" && len(arguments) == 2 && arguments[1] == "run":
		return runClipboard(home, os.Stdin)
	case command == "settings" && len(arguments) == 2 && (arguments[1] == "on" || arguments[1] == "off"):
		return noted(home, switchName("万象设置同步", arguments[1]), setSettings(home, arguments[1] == "on"))
	case command == "uninstall":
		return uninstall(home)
	default:
		return errors.New(usage)
	}
}

// frontend 是本机安装的输入法。
type frontend interface {
	// dataDir 是 Rime 的用户目录。
	dataDir() string
	// sync 执行“用户资料同步”，返回时词库已经合并并导出。
	sync(timeout time.Duration) error
	// deploy 重新部署，让修改后的设置生效。
	deploy(timeout time.Duration) error
}

// errInterrupted 表示用户正在打字，操作留到下次。
var errInterrupted = errors.New("检测到打字，已中断合并")

func emit(value any) error { return json.NewEncoder(os.Stdout).Encode(value) }

func stage(name string) { emit(map[string]string{"stage": name}) }

// status 是桌面程序显示的全部内容。
type status struct {
	Device string `json:"device"`
	// Name 是上次从服务器读到的显示名称，没有设置时为空。
	Name      string `json:"name"`
	UserDir   string `json:"userDir"`
	SyncDir   string `json:"syncDir"`
	Problem   string `json:"problem"`
	Server    string `json:"server"`
	Username  string `json:"username"`
	Directory string `json:"directory"`
	// Configured 表示已经保存过可用的账号。
	Configured bool     `json:"configured"`
	Scheduled  bool     `json:"scheduled"`
	Clipboard  bool     `json:"clipboard"`
	Settings   bool     `json:"settings"`
	Last       *outcome `json:"last"`
}

// outcome 是一次同步的结果。定时任务在后台运行，桌面程序只能从文件得知结果。
type outcome struct {
	Time       time.Time `json:"time"`
	Result     string    `json:"result"`
	Message    string    `json:"message"`
	Downloaded int       `json:"downloaded"`
	Uploaded   int       `json:"uploaded"`
	// Settings 是从其他设备更新的设置项数。
	Settings int `json:"settings"`
}

const (
	resultDone        = "done"
	resultInterrupted = "interrupted"
	resultFailed      = "failed"
)

func readStatus(home string) status {
	value := status{Username: "rime", Directory: "Rime/sync", Scheduled: hasTask()}
	if engine, err := findFrontend(); err != nil {
		value.Problem = err.Error()
	} else {
		value.UserDir = engine.dataDir()
		if installation, err := rime.ReadInstallation(engine.dataDir()); err != nil {
			value.Problem = err.Error()
		} else {
			value.Device, value.SyncDir = installation.ID, installation.SyncDir
		}
	}
	if config, err := loadConfig(home); err == nil {
		value.Configured, value.Clipboard, value.Settings = true, config.Clipboard, config.Settings
		value.Server, value.Username, value.Directory = config.Server, config.Username, config.Directory
	}
	if data, err := os.ReadFile(namePath(home)); err == nil {
		value.Name = string(data)
	}
	if data, err := os.ReadFile(outcomePath(home)); err == nil {
		var last outcome
		if json.Unmarshal(data, &last) == nil {
			value.Last = &last
		}
	}
	return value
}

func outcomePath(home string) string { return filepath.Join(home, "last.json") }

func namePath(home string) string { return filepath.Join(home, "name.txt") }

func logPath(home string) string { return filepath.Join(home, "sync.log") }

// openLog 打开日志用于追加，超过 1 MB 时先换一个新文件。
func openLog(path string) (*os.File, error) {
	if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
		os.Rename(path, path+".old")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

// maxLogEntries 是界面显示的条数，更早的仍在文件中。
const maxLogEntries = 500

func showLog(home string) error {
	entries, err := logs.Read(map[string]string{"sync": logPath(home), "clipboard": clipboardLogPath(home)}, maxLogEntries)
	if err != nil {
		return err
	}
	return emit(map[string]any{"entries": entries})
}

// noted 把用户的一次操作和结果写入日志，返回原来的错误。写不了日志时不影响操作。
func noted(home, action string, result error) error {
	file, err := openLog(logPath(home))
	if err != nil {
		return result
	}
	defer file.Close()
	logger := slog.New(slog.NewTextHandler(file, nil))
	if result != nil {
		logger.Error(action+"失败", "错误", result)
	} else {
		logger.Info(action)
	}
	return result
}

func switchName(name, state string) string {
	if state == "on" {
		return "打开" + name
	}
	return "关闭" + name
}

var errBusy = errors.New("另一次同步正在进行")

// recorded 执行同步，并把结果写入日志和状态文件。
func recorded(home string) error {
	release, err := lock(home)
	if err != nil {
		return err
	}
	defer release()
	file, err := openLog(logPath(home))
	if err != nil {
		return err
	}
	defer file.Close()
	slog.SetDefault(slog.New(slog.NewTextHandler(file, nil)))

	began := time.Now()
	slog.Info("开始同步")
	result, err := synchronize(home)
	result.Time = time.Now()
	elapsed := time.Since(began).Round(100 * time.Millisecond)
	switch {
	case errors.Is(err, errInterrupted):
		// 本机词库没有合并完整，所以没有上传，下次同步会重新合并。
		slog.Info("检测到打字，已中断", "下载", result.Downloaded, "用时", elapsed)
		result.Result, err = resultInterrupted, nil
	case err != nil:
		slog.Error("同步失败", "错误", err, "用时", elapsed)
		result.Result, result.Message = resultFailed, err.Error()
	default:
		slog.Info("同步完成", "下载", result.Downloaded, "上传", result.Uploaded, "设置", result.Settings, "用时", elapsed)
		result.Result = resultDone
	}
	data, encodeErr := json.Marshal(result)
	if encodeErr == nil {
		encodeErr = mirror.WriteFile(outcomePath(home), data, 0o600)
	}
	if encodeErr != nil {
		slog.Warn("没有保存同步结果", "错误", encodeErr)
	}
	if err != nil {
		return err
	}
	return emit(result)
}

func synchronize(home string) (outcome, error) {
	var result outcome
	config, err := loadConfig(home)
	if err != nil {
		return result, err
	}
	engine, err := findFrontend()
	if err != nil {
		return result, err
	}
	sync, err := newMirror(home, config, engine)
	if err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	stage("download")
	if result.Downloaded, err = sync.Pull(ctx); err != nil {
		return result, fmt.Errorf("下载词库：%w", err)
	}
	// 名称只用于显示，读取失败不影响同步。
	if err := refreshName(ctx, home, sync); err != nil {
		slog.Warn("没有更新本机名称", "错误", err)
	}
	if err := engine.sync(5 * time.Minute); err != nil {
		return result, fmt.Errorf("合并词库：%w", err)
	}
	stage("upload")
	if result.Uploaded, err = sync.Push(ctx); err != nil {
		return result, fmt.Errorf("上传词库：%w", err)
	}
	if !config.Settings {
		return result, nil
	}
	// 合并词库时输入法会结束所有会话，状态面板中的开关这时才全部写入 user.yaml，所以设置放在最后同步。
	stage("settings")
	result.Settings, err = syncSettings(ctx, home, engine, sync)
	if errors.Is(err, errInterrupted) {
		slog.Info("一直在打字，设置留到下次更新")
	} else if err != nil {
		return result, fmt.Errorf("同步设置：%w", err)
	}
	return result, nil
}

func newMirror(home string, config config, engine frontend) (*mirror.Mirror, error) {
	installation, err := rime.ReadInstallation(engine.dataDir())
	if err != nil {
		return nil, err
	}
	client, remote, err := connect(config)
	if err != nil {
		return nil, err
	}
	return &mirror.Mirror{
		Client: client, Remote: remote, Directory: installation.SyncDir, Device: installation.ID,
		StatePath: filepath.Join(home, "state.json"),
	}, nil
}

func connect(config config) (*mirror.Client, []string, error) {
	client, err := mirror.NewClient(config.Server, config.Username, config.password)
	if err != nil {
		return nil, nil, err
	}
	remote, err := mirror.SplitRemote(config.Directory)
	return client, remote, err
}

// configure 测试连接后保存设置。密码留空时沿用已保存的密码。
func configure(home string, input io.Reader) error {
	var form struct{ Server, Username, Password, Directory string }
	if err := json.NewDecoder(input).Decode(&form); err != nil {
		return fmt.Errorf("设置内容无效：%w", err)
	}
	next := config{Server: form.Server, Username: form.Username, Directory: form.Directory, password: form.Password}
	previous, err := loadConfig(home)
	next.Clipboard, next.Settings = previous.Clipboard, previous.Settings
	if next.password == "" {
		if err != nil {
			return errors.New("需要填写密码")
		}
		// 已保存的密码只发给原来的服务器，更换地址时必须重新填写。
		if previous.Server != next.Server {
			return errors.New("更换服务器后需要重新填写密码")
		}
		next.password = previous.password
	}
	engine, err := findFrontend()
	if err != nil {
		return err
	}
	sync, err := newMirror(home, next, engine)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := sync.Client.List(ctx, nil); err != nil {
		return err
	}
	if err := next.save(home); err != nil {
		return err
	}
	if err := refreshName(ctx, home, sync); err != nil {
		slog.Warn("没有更新本机名称", "错误", err)
	}
	return nil
}

// refreshName 保存服务器上的本机名称，显示状态时不需要联网。
func refreshName(ctx context.Context, home string, sync *mirror.Mirror) error {
	name, err := sync.Name(ctx)
	if err != nil {
		return err
	}
	return mirror.WriteFile(namePath(home), []byte(name), 0o600)
}

func rename(home string, input io.Reader) error {
	var form struct{ Name string }
	if err := json.NewDecoder(input).Decode(&form); err != nil {
		return fmt.Errorf("名称无效：%w", err)
	}
	name := strings.TrimSpace(form.Name)
	if utf8.RuneCountInString(name) > 40 || strings.ContainsFunc(name, unicode.IsControl) {
		return errors.New("名称不能超过 40 个字符，也不能换行")
	}
	config, err := loadConfig(home)
	if err != nil {
		return err
	}
	engine, err := findFrontend()
	if err != nil {
		return err
	}
	sync, err := newMirror(home, config, engine)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := sync.SetName(ctx, name); err != nil {
		return err
	}
	return mirror.WriteFile(namePath(home), []byte(name), 0o600)
}

func uninstall(home string) error {
	if err := removeTask(); err != nil {
		return err
	}
	if err := cleanUp(); err != nil {
		return err
	}
	for _, name := range []string{"config.json", "state.json", "settings.json", "last.json", "name.txt", "clipboard.json", "sync.log", "sync.log.old", "clipboard.log", "clipboard.log.old"} {
		if err := os.Remove(filepath.Join(home, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
