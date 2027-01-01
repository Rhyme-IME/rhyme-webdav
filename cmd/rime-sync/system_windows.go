package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// isPrimary 表示首次同步设置时以本机为准。
const isPrimary = true

func homePath() (string, error) {
	local, err := os.UserCacheDir()
	return filepath.Join(local, "rime-sync"), err
}

// cleanUp 删除卸载时系统中剩余的内容。
func cleanUp() error {
	if err := removeAutostart(); err != nil {
		return fmt.Errorf("删除开机自启：%w", err)
	}
	return nil
}

// removeAutostart 删除桌面程序写入的启动项，名称与 desktop/Autostart.cs 一致。
func removeAutostart() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err == nil {
		defer key.Close()
		err = key.DeleteValue("RimeSync")
	}
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

// lock 避免手动同步与计划任务同时运行。
func lock(string) (func(), error) {
	name, err := windows.UTF16PtrFromString(`Local\rime-sync`)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(handle)
		return nil, errBusy
	}
	if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(handle) }, nil
}

// protect 用 DPAPI 加密密码。
func protect(password string) ([]byte, error) {
	return dpapi([]byte(password), func(in, out *windows.DataBlob) error {
		return windows.CryptProtectData(in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, out)
	})
}

func unprotect(protected []byte) (string, error) {
	plain, err := dpapi(protected, func(in, out *windows.DataBlob) error {
		return windows.CryptUnprotectData(in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, out)
	})
	return string(plain), err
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
