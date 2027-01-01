//go:build windows || darwin

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Rhyme-IME/rhyme-webdav/internal/mirror"
)

type config struct {
	Server    string `json:"server"`
	Username  string `json:"username"`
	Directory string `json:"directory"`
	// Protected 是加密后的密码，只有当前 Windows 用户能解密。macOS 上密码保存在钥匙串中，这里为空。
	Protected []byte `json:"protected,omitempty"`
	// Clipboard 表示同步剪贴板，默认关闭。
	Clipboard bool `json:"clipboard"`
	// Settings 表示同步万象设置，默认关闭。
	Settings bool `json:"settings"`

	password string
}

func configPath(home string) string { return filepath.Join(home, "config.json") }

func loadConfig(home string) (config, error) {
	data, err := os.ReadFile(configPath(home))
	if errors.Is(err, os.ErrNotExist) {
		return config{}, errors.New("还没有设置服务器")
	}
	if err != nil {
		return config{}, err
	}
	var value config
	if err := json.Unmarshal(data, &value); err != nil {
		return config{}, fmt.Errorf("设置文件损坏，需要重新填写：%w", err)
	}
	if value.password, err = unprotect(value.Protected); err != nil {
		return config{}, fmt.Errorf("无法读取保存的密码，需要重新填写：%w", err)
	}
	return value, nil
}

func (c config) save(home string) error {
	protected, err := protect(c.password)
	if err != nil {
		return err
	}
	c.Protected = protected
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return mirror.WriteFile(configPath(home), data, 0o600)
}
