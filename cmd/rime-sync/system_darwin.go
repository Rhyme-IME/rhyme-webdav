package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// isPrimary 表示首次同步设置时以本机为准。Mac 首次同步时采用其他设备的设置。
const isPrimary = false

// homePath 不放在 Caches 中，系统会清理那里的文件。
func homePath() (string, error) {
	support, err := os.UserConfigDir()
	return filepath.Join(support, "rime-sync"), err
}

// cleanUp 删除卸载时系统中剩余的内容。
func cleanUp() error {
	if err := removeAutostart(); err != nil {
		return fmt.Errorf("删除登录时打开：%w", err)
	}
	output, err := exec.Command("/usr/bin/security", "delete-generic-password", "-a", keychainAccount, "-s", keychainService).CombinedOutput()
	if err != nil && !isMissing(err) {
		return fmt.Errorf("删除钥匙串中的密码：%w %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// removeAutostart 删除菜单栏程序写入的启动项，名称与 mac/LoginItem.swift 一致。
func removeAutostart() error {
	path, err := taskPath()
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(filepath.Dir(path), "dev.sor85.rime-sync.app.plist")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// lock 避免手动同步与定时任务同时运行。进程退出时系统会自动释放。
func lock(home string) (func(), error) {
	file, err := os.OpenFile(filepath.Join(home, "sync.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errBusy
		}
		return nil, err
	}
	return func() { file.Close() }, nil
}

const (
	keychainAccount = "webdav"
	keychainService = "dev.sor85.rime-sync"
)

// protect 把密码存入钥匙串。通过系统的 security 读写，更换程序版本后不会再次询问授权。
//
// 命令从标准输入传入，密码不会出现在进程参数中。编码成 Base64 后不需要处理引号和空格。
func protect(password string) ([]byte, error) {
	if password == "" {
		return nil, errors.New("密码为空")
	}
	command := exec.Command("/usr/bin/security", "-i")
	command.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -a %s -s %s -w %s\n",
		keychainAccount, keychainService, base64.StdEncoding.EncodeToString([]byte(password))))
	if err := command.Run(); err != nil {
		return nil, errors.New("无法写入钥匙串，需要在 Mac 的桌面上解锁登录钥匙串")
	}
	// security -i 在部分版本中不返回失败，读一次确认已经写入。
	if saved, err := unprotect(nil); err != nil || saved != password {
		return nil, errors.New("密码没有写入钥匙串")
	}
	return nil, nil
}

func unprotect([]byte) (string, error) {
	output, err := exec.Command("/usr/bin/security", "find-generic-password", "-a", keychainAccount, "-s", keychainService, "-w").Output()
	if err != nil {
		if isMissing(err) {
			return "", errors.New("钥匙串中没有密码")
		}
		return "", errors.New("无法读取钥匙串，可能没有解锁")
	}
	password, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(output)))
	return string(password), err
}

// isMissing 判断 security 是否因为找不到条目而失败。
func isMissing(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 44
}
