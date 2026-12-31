package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/registry"
)

// weasel 是本机安装的小狼毫。
type weasel struct {
	deployer string
	userDir  string
}

func findWeasel() (weasel, error) {
	var result weasel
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

// sync 执行小狼毫的“用户资料同步”。
//
// 超时后不结束进程：它让输入法进入维护状态，强行结束会使输入法无法恢复。
func (w weasel) sync(timeout time.Duration) error {
	command := exec.Command(w.deployer, "/sync")
	command.Dir = filepath.Dir(w.deployer)
	if err := command.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("小狼毫同步失败，可能正在部署：%w", err)
		}
		return nil
	case <-time.After(timeout):
		return errors.New("小狼毫没有在规定时间内完成同步，可能有未关闭的提示窗口")
	}
}
