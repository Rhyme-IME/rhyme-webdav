package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/Sor85/rime-webdav/internal/mirror"
)

type config struct {
	Server    string `json:"server"`
	Username  string `json:"username"`
	Directory string `json:"directory"`
	// Protected 是用 DPAPI 加密的密码，只有当前 Windows 用户能解密。
	Protected []byte `json:"protected"`
	// Clipboard 表示同步剪贴板，默认关闭。
	Clipboard bool `json:"clipboard"`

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
	plain, err := dpapi(value.Protected, func(in, out *windows.DataBlob) error {
		return windows.CryptUnprotectData(in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, out)
	})
	if err != nil {
		return config{}, fmt.Errorf("无法解密保存的密码，需要重新填写：%w", err)
	}
	value.password = string(plain)
	return value, nil
}

func (c config) save(home string) error {
	protected, err := dpapi([]byte(c.password), func(in, out *windows.DataBlob) error {
		return windows.CryptProtectData(in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, out)
	})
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

func dpapi(input []byte, call func(in, out *windows.DataBlob) error) ([]byte, error) {
	if len(input) == 0 {
		return nil, errors.New("密码为空")
	}
	in := windows.DataBlob{Size: uint32(len(input)), Data: &input[0]}
	var out windows.DataBlob
	if err := call(&in, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
