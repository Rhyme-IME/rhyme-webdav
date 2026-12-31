package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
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

// errInterrupted 表示用户开始打字，合并已中断。
var errInterrupted = errors.New("检测到打字，已中断合并")

// sync 执行小狼毫的“用户资料同步”，用户开始打字时立即中断。
//
// 中断是安全的：librime 逐条写入词库，重复合并取较大值，不会累加，下次重新合并即可补全。
func (w weasel) sync(timeout time.Duration) error {
	stage("wait")
	if !waitForPause() {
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
	ticker := time.NewTicker(typingInterval)
	defer ticker.Stop()
	expired := time.After(timeout)
	for {
		select {
		case err := <-done:
			if err != nil {
				return fmt.Errorf("小狼毫同步失败，可能正在部署：%w", err)
			}
			return nil
		case <-expired:
			return errors.New("小狼毫没有在规定时间内完成同步，可能有未关闭的提示窗口")
		case <-ticker.C:
			if !isTyping() {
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
func (w weasel) recover() {
	if err := endMaintenance(); err != nil {
		// 小狼毫在下次建立输入会话时也会自行恢复。
		slog.Warn("没有通知小狼毫恢复输入", "错误", err)
	}
	// 留下的临时词库会被当成普通词库，下次同步时生成多余的快照。
	if err := os.RemoveAll(filepath.Join(w.userDir, ".temp.userdb")); err != nil {
		slog.Warn("没有清理临时词库", "错误", err)
	}
}

// endMaintenance 通知小狼毫退出维护状态。
//
// 管道名称和消息格式取自小狼毫源码的 WeaselIPC.h，0.14.3 至 0.18.0 相同。
func endMaintenance() error {
	current, err := user.Current()
	if err != nil {
		return err
	}
	name := current.Username[strings.LastIndex(current.Username, `\`)+1:]
	pipe, err := os.OpenFile(`\\.\pipe\`+name+`\WeaselNamedPipe`, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer pipe.Close()
	// WEASEL_IPC_END_MAINTENANCE 是 WM_APP 之后的第 10 个命令，后面是两个不使用的参数。
	const command = 0x8000 + 10
	message := binary.LittleEndian.AppendUint32(nil, command)
	message = append(message, make([]byte, 8)...)
	if _, err := pipe.Write(message); err != nil {
		return err
	}
	// 收到回复时输入已经恢复。
	_, err = pipe.Read(make([]byte, 4))
	return err
}
