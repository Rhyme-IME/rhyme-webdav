package main

import (
	"context"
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
	"unicode/utf16"

	"go.yaml.in/yaml/v3"
	"golang.org/x/sys/windows"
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

func findFrontend() (frontend, error) {
	found, err := findWeasel()
	if err != nil {
		return nil, err
	}
	return found, nil
}

func (w weasel) dataDir() string { return w.userDir }

// deploy 重新部署并等待完成，随后重新预热。
func (w weasel) deploy(timeout time.Duration) error {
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
			w.warmUp()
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

// 小狼毫的进程间命令，取自源码的 WeaselIPC.h，0.14.3 至 0.18.0 相同。
const (
	ipcEcho             = 0x8000 + 1
	ipcStartSession     = 0x8000 + 2
	ipcEndSession       = 0x8000 + 3
	ipcProcessKey       = 0x8000 + 4
	ipcEndMaintenance   = 0x8000 + 10
	ipcClearComposition = 0x8000 + 12
)

// endMaintenance 通知小狼毫退出维护状态，返回时输入已经恢复。
func endMaintenance() error {
	pipe, err := openPipe()
	if err != nil {
		return err
	}
	defer pipe.Close()
	_, err = pipe.send(ipcEndMaintenance, 0, 0, "")
	return err
}

const (
	// warmAnchor 用来固定预热会话的编号。小狼毫自己分配的编号最高位都是 1，不会与它重复。
	warmAnchor   = 0x40000000
	warmTimeout  = 10 * time.Second
	warmAttempts = 3
)

// warmUp 让小狼毫提前加载词库和语言模型，否则合并后第一次打字时才加载，会卡一下。
// 预热失败只记录日志，不影响同步。
func (w weasel) warmUp() {
	if w.globalASCII() {
		// 小狼毫让新会话沿用编号最小的会话的中英文状态，保留预热会话会使它总是中文。
		slog.Info("小狼毫开启了 global_ascii，跳过预热")
		return
	}
	start := time.Now()
	done := make(chan error, 1)
	go func() { done <- openWarmSession() }()
	select {
	case err := <-done:
		if err != nil {
			slog.Warn("没有预热输入法", "错误", err)
			return
		}
		slog.Info("已预热输入法", "毫秒", time.Since(start).Milliseconds())
	case <-time.After(warmTimeout):
		slog.Warn("没有预热输入法", "错误", "小狼毫没有响应")
	}
}

// globalASCII 读取部署后的小狼毫设置，判断所有程序是否共用中英文状态。
func (w weasel) globalASCII() bool {
	data, err := os.ReadFile(filepath.Join(w.userDir, "build", "weasel.yaml"))
	if err != nil {
		return false
	}
	var config struct {
		GlobalASCII bool `yaml:"global_ascii"`
	}
	return yaml.Unmarshal(data, &config) == nil && config.GlobalASCII
}

// openWarmSession 建立一个输入会话并试打一个字母。
//
// 会话有意不结束：librime 在最后一个会话结束时释放词库。下次合并会清空所有会话，所以最多只有一个。
func openWarmSession() error {
	pipe, err := openPipe()
	if err != nil {
		return err
	}
	defer pipe.Close()
	var id uint32
	for range warmAttempts {
		if id, err = startWarmSession(pipe); err != nil || id == warmAnchor+1 {
			break
		}
		// 编号不对的会话可能与其他程序的旧编号重复，不能保留。
		if id != 0 {
			if _, err = pipe.send(ipcEndSession, 0, id, ""); err != nil {
				break
			}
		}
	}
	if err != nil {
		return err
	}
	if id == 0 {
		return errors.New("小狼毫没有建立输入会话")
	}
	if id != warmAnchor+1 {
		// 已有程序抢先建立会话，资源由它加载。
		return errors.New("已有程序在使用输入法")
	}
	// 词库按需读入内存，查询一次才算加载。随后清空，不上屏，也不影响词频。
	_, err = pipe.send(ipcProcessKey, 'n', id, "")
	_, clearErr := pipe.send(ipcClearComposition, 0, id, "")
	return errors.Join(err, clearErr)
}

// startWarmSession 建立会话并返回编号，编号不是 warmAnchor+1 时不能使用。
//
// 合并后编号从头分配，而各程序还记着旧编号，直接建立的会话会被某个程序当成自己的。
// 小狼毫查询编号时会把它记入会话表，新会话的编号是表中最大的加一，所以先查询一次。
// 0.18 在合并后会重新部署，之后保持停用，不处理查询，到建立会话时才恢复，因此第一次得到的编号不对。
func startWarmSession(pipe weaselPipe) (uint32, error) {
	if _, err := pipe.send(ipcEcho, 0, warmAnchor, ""); err != nil {
		return 0, err
	}
	// 小狼毫会跳过正文的前 6 个字符，第一行不能省略。类型不是 tsf 时 0.17 会自己显示候选框。
	return pipe.send(ipcStartSession, 0, 0,
		"action=session\nsession.client_app=rime-sync.exe\nsession.client_type=tsf\n.\n")
}

// weaselPipe 是与小狼毫服务的连接。
type weaselPipe struct{ *os.File }

func openPipe() (weaselPipe, error) {
	current, err := user.Current()
	if err != nil {
		return weaselPipe{}, err
	}
	name := current.Username[strings.LastIndex(current.Username, `\`)+1:]
	file, err := os.OpenFile(`\\.\pipe\`+name+`\WeaselNamedPipe`, os.O_RDWR, 0)
	if err != nil {
		return weaselPipe{}, err
	}
	// 按消息读取，一次读完整条回复，剩余内容不会混入下一条。
	mode := uint32(windows.PIPE_READMODE_MESSAGE)
	if err := windows.SetNamedPipeHandleState(windows.Handle(file.Fd()), &mode, nil, nil); err != nil {
		file.Close()
		return weaselPipe{}, err
	}
	return weaselPipe{file}, nil
}

// send 发送一条命令并等待结果。正文是 UTF-16 文本，必须与命令在同一次写入中。
func (p weaselPipe) send(command, wParam, lParam uint32, body string) (uint32, error) {
	var message []byte
	for _, value := range []uint32{command, wParam, lParam} {
		message = binary.LittleEndian.AppendUint32(message, value)
	}
	for _, unit := range utf16.Encode([]rune(body)) {
		message = binary.LittleEndian.AppendUint16(message, unit)
	}
	if _, err := p.Write(message); err != nil {
		return 0, err
	}
	// 小狼毫的回复最长 64 KB，开头 4 字节是结果。
	reply := make([]byte, 64*1024)
	n, err := p.Read(reply)
	if err != nil {
		return 0, err
	}
	if n < 4 {
		return 0, errors.New("小狼毫的回复不完整")
	}
	return binary.LittleEndian.Uint32(reply), nil
}
