package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Rhyme-IME/rhyme-webdav/typing"
	"github.com/Rhyme-IME/rhyme-webdav/weasel"
	"go.yaml.in/yaml/v3"
	"golang.org/x/sys/windows/registry"
)

const pipeName = "WeaselNamedPipe"

// weaselApp 是本机安装的小狼毫。
type weaselApp struct {
	deployer string
	userDir  string
}

func findWeasel() (weaselApp, error) {
	var result weaselApp
	// 小狼毫的安装信息可能在 32 位或 64 位注册表视图中。
	for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		root := readRegistry(registry.LOCAL_MACHINE, `Software\Rime\Weasel`, "WeaselRoot", view)
		if root == "" {
			continue
		}
		path := filepath.Join(root, "WeaselDeployer.exe")
		if _, err := os.Stat(path); err == nil {
			result.deployer = path
			break
		}
	}
	if result.deployer == "" {
		return result, errors.New("没有找到小狼毫，需要先安装")
	}
	result.userDir = readRegistry(registry.CURRENT_USER, `Software\Rime\Weasel`, "RimeUserDir", 0)
	if result.userDir == "" {
		result.userDir = filepath.Join(os.Getenv("AppData"), "Rime")
	}
	return result, nil
}

func findFrontend() (frontend, error) {
	found, err := findWeasel()
	if err != nil {
		return nil, err
	}
	return found, nil
}

func (w weaselApp) dataDir() string { return w.userDir }

// deploy 重新部署并等待完成，随后重新预热。
func (w weaselApp) deploy(timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(ctx, w.deployer, "/deploy")
	command.Dir = filepath.Dir(w.deployer)
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			w.recover()
			return errors.New("小狼毫没有在规定时间内完成部署")
		}
		return fmt.Errorf("小狼毫部署失败，可能正在执行另一项部署：%w", err)
	}
	w.warmUp()
	return nil
}

func readRegistry(root registry.Key, path, name string, view uint32) string {
	key, err := registry.OpenKey(root, path, registry.QUERY_VALUE|view)
	if err != nil {
		return ""
	}
	defer key.Close()
	value, _, err := key.GetStringValue(name)
	if err != nil {
		return ""
	}
	return value
}

// sync 执行小狼毫的“用户资料同步”，用户开始打字时立即中断。
//
// 中断是安全的：librime 逐条写入词库，重复合并取较大值，不会累加，下次重新合并即可补全。
func (w weaselApp) sync(timeout time.Duration) error {
	stage("wait")
	if !typing.WaitForPause() {
		return errInterrupted
	}
	stage("merge")
	command := exec.Command(w.deployer, "/sync")
	command.Dir = filepath.Dir(w.deployer)
	if err := command.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	ticker := time.NewTicker(typing.Interval)
	defer ticker.Stop()
	expired := time.After(timeout)
	for {
		select {
		case err := <-done:
			if err != nil {
				return fmt.Errorf("小狼毫同步失败，可能正在部署：%w", err)
			}
			w.warmUp()
			return nil
		case <-expired:
			return errors.New("小狼毫没有在规定时间内完成同步，可能有未关闭的提示窗口")
		case <-ticker.C:
			if !typing.IsActive() {
				continue
			}
			command.Process.Kill()
			// 进程可能刚好已经正常结束。
			if <-done == nil {
				return nil
			}
			w.recover()
			return errInterrupted
		}
	}
}

// recover 在合并中断后恢复输入，并清理 librime 留下的临时词库。
func (w weaselApp) recover() {
	if err := endMaintenance(); err != nil {
		// 小狼毫在下次建立输入会话时也会自行恢复。
		slog.Warn("没有通知小狼毫恢复输入", "错误", err)
	}
	// 留下的临时词库会被当成普通词库，下次同步时生成多余的快照。
	if err := os.RemoveAll(filepath.Join(w.userDir, ".temp.userdb")); err != nil {
		slog.Warn("没有清理临时词库", "错误", err)
	}
}

// endMaintenance 通知小狼毫退出维护状态，返回时输入已经恢复。
func endMaintenance() error {
	pipe, err := weasel.Open(pipeName)
	if err != nil {
		return err
	}
	defer pipe.Close()
	_, err = pipe.Send(weasel.EndMaintenance, 0, 0, "")
	return err
}

// warmUp 让小狼毫提前加载词库和语言模型，否则合并后第一次打字时才加载，会卡一下。
// 预热失败只记录日志，不影响同步。
func (w weaselApp) warmUp() {
	if w.globalASCII() {
		// 小狼毫让新会话沿用编号最小的会话的中英文状态，保留预热会话会使它总是中文。
		slog.Info("小狼毫开启了 global_ascii，跳过预热")
		return
	}
	start := time.Now()
	if err := weasel.WarmUp(pipeName, "rime-sync.exe"); err != nil {
		slog.Warn("没有预热输入法", "错误", err)
		return
	}
	slog.Info("已预热输入法", "毫秒", time.Since(start).Milliseconds())
}

// globalASCII 读取部署后的小狼毫设置，判断所有程序是否共用中英文状态。
func (w weaselApp) globalASCII() bool {
	data, err := os.ReadFile(filepath.Join(w.userDir, "build", "weasel.yaml"))
	if err != nil {
		return false
	}
	var config struct {
		GlobalASCII bool `yaml:"global_ascii"`
	}
	return yaml.Unmarshal(data, &config) == nil && config.GlobalASCII
}
