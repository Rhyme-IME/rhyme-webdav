// rime-sync 让 Windows 上的小狼毫通过 WebDAV 与其他设备同步个人词库。
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/term"

	"github.com/Sor85/rime-webdav/internal/mirror"
	"github.com/Sor85/rime-webdav/internal/rime"
)

const usage = `用法：rime-sync [命令]

  setup      填写服务器和账号，并创建每小时同步一次的计划任务
  sync       立即同步
  uninstall  删除计划任务和保存的账号，不影响词库

不带命令时：首次运行执行 setup，之后执行 sync。`

func main() {
	command, interactive := "", len(os.Args) < 2
	if !interactive {
		command = os.Args[1]
	}
	err := run(command)
	if err != nil {
		fmt.Fprintln(os.Stderr, "失败：", err)
	}
	if interactive {
		// 双击运行时窗口会随程序关闭，需要停下来显示结果。
		fmt.Print("按回车键关闭窗口。")
		bufio.NewReader(os.Stdin).ReadString('\n')
	}
	if err != nil {
		os.Exit(1)
	}
}

func run(command string) error {
	home, err := homeDirectory()
	if err != nil {
		return err
	}
	if command == "" {
		command = "sync"
		if _, err := os.Stat(configPath(home)); errors.Is(err, os.ErrNotExist) {
			command = "setup"
		}
	}
	switch command {
	case "setup":
		return setup(home)
	case "sync":
		return logged(home, func() error { return synchronize(home) })
	case "uninstall":
		return uninstall(home)
	default:
		fmt.Println(usage)
		return fmt.Errorf("未知命令：%s", command)
	}
}

// homeDirectory 是程序自己的目录，存放账号、状态和日志。
func homeDirectory() (string, error) {
	local, err := os.UserCacheDir()
	return filepath.Join(local, "rime-sync"), err
}

// logged 把计划任务的结果写入日志。后台运行时没有窗口，出错只能从日志查看。
func logged(home string, body func() error) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	path := filepath.Join(home, "sync.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
		os.Rename(path, path+".old")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	slog.SetDefault(slog.New(slog.NewTextHandler(file, nil)))
	if err := body(); err != nil {
		slog.Error("同步失败", "错误", err)
		return err
	}
	return nil
}

func synchronize(home string) error {
	release, err := lock()
	if err != nil {
		return err
	}
	defer release()
	config, err := loadConfig(home)
	if err != nil {
		return err
	}
	weasel, err := findWeasel()
	if err != nil {
		return err
	}
	sync, err := newMirror(home, config, weasel)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	downloaded, err := sync.Pull(ctx)
	if err != nil {
		return fmt.Errorf("下载词库：%w", err)
	}
	err = weasel.sync(5 * time.Minute)
	if errors.Is(err, errInterrupted) {
		// 本机词库没有合并完整，这时不上传。
		slog.Info("检测到打字，已中断", "下载", downloaded)
		fmt.Println("检测到打字，已中断同步。词库没有损坏，下次同步会重新合并。")
		return nil
	}
	if err != nil {
		return fmt.Errorf("合并词库：%w", err)
	}
	uploaded, err := sync.Push(ctx)
	if err != nil {
		return fmt.Errorf("上传词库：%w", err)
	}
	slog.Info("同步完成", "下载", downloaded, "上传", uploaded)
	fmt.Printf("同步完成：下载 %d 个词库，上传 %d 个词库。\n", downloaded, uploaded)
	return nil
}

func newMirror(home string, config config, weasel weasel) (*mirror.Mirror, error) {
	installation, err := rime.ReadInstallation(weasel.userDir)
	if err != nil {
		return nil, err
	}
	client, err := mirror.NewClient(config.Server, config.Username, config.password)
	if err != nil {
		return nil, err
	}
	remote, err := mirror.SplitRemote(config.Directory)
	if err != nil {
		return nil, err
	}
	return &mirror.Mirror{
		Client: client, Remote: remote, Directory: installation.SyncDir, Device: installation.ID,
		StatePath: filepath.Join(home, "state.json"),
	}, nil
}

func setup(home string) error {
	weasel, err := findWeasel()
	if err != nil {
		return err
	}
	installation, err := rime.ReadInstallation(weasel.userDir)
	if err != nil {
		return err
	}
	fmt.Printf("用户目录：%s\n本机名称：%s\n同步文件夹：%s\n\n", weasel.userDir, installation.ID, installation.SyncDir)

	previous, _ := loadConfig(home)
	input := bufio.NewReader(os.Stdin)
	next := config{
		Server:    ask(input, "服务器地址", previous.Server),
		Username:  ask(input, "用户名", fallback(previous.Username, "rime")),
		Directory: ask(input, "同步目录", fallback(previous.Directory, "Rime/sync")),
	}
	if next.password, err = askPassword(input); err != nil {
		return err
	}
	if next.password == "" {
		next.password = previous.password
	}
	sync, err := newMirror(home, next, weasel)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := sync.Client.List(ctx, nil); err != nil {
		return fmt.Errorf("连接测试：%w", err)
	}
	if err := next.save(home); err != nil {
		return err
	}
	if err := installTask(home); err != nil {
		return fmt.Errorf("创建计划任务：%w", err)
	}
	fmt.Println("设置已保存，每小时自动同步一次。正在进行首次同步。")
	return logged(home, func() error { return synchronize(home) })
}

func uninstall(home string) error {
	if err := removeTask(); err != nil {
		return fmt.Errorf("删除计划任务：%w", err)
	}
	for _, name := range []string{"config.json", "state.json", "sync.log", "sync.log.old", programName} {
		// 正在运行的程序不能删除自己，留下的文件不影响使用。
		if err := os.Remove(filepath.Join(home, name)); err != nil && !errors.Is(err, os.ErrNotExist) && name != programName {
			return err
		}
	}
	fmt.Println("已删除计划任务和保存的账号，词库没有改动。")
	return nil
}

func ask(input *bufio.Reader, label, current string) string {
	if current != "" {
		label += "（直接回车使用 " + current + "）"
	}
	fmt.Print(label + "：")
	line, _ := input.ReadString('\n')
	return fallback(strings.TrimSpace(line), current)
}

func askPassword(input *bufio.Reader) (string, error) {
	fmt.Print("密码（输入时不显示）：")
	defer fmt.Println()
	if handle := int(os.Stdin.Fd()); term.IsTerminal(handle) {
		value, err := term.ReadPassword(handle)
		return string(value), err
	}
	line, _ := input.ReadString('\n')
	return strings.TrimSpace(line), nil
}

func fallback(value, other string) string {
	if value == "" {
		return other
	}
	return value
}

// lock 避免手动同步与计划任务同时运行。
func lock() (func(), error) {
	name, err := windows.UTF16PtrFromString(`Local\rime-sync`)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(handle)
		return nil, errors.New("另一次同步正在进行")
	}
	if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(handle) }, nil
}
