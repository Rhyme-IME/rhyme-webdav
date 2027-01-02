//go:build windows || darwin

package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Rhyme-IME/rhyme-webdav/mirror"
	"github.com/Rhyme-IME/rhyme-webdav/settings"
	"github.com/Rhyme-IME/rhyme-webdav/typing"
)

func settingsPath(home string) string { return filepath.Join(home, "settings.json") }

// setSettings 保存开关。关闭时保留同步状态，重新打开后仍能判断其间改过哪些设置。
func setSettings(home string, enabled bool) error {
	config, err := loadConfig(home)
	if err != nil {
		return err
	}
	config.Settings = enabled
	return config.save(home)
}

// syncSettings 同步万象设置，返回从其他设备更新的项数。没有安装万象标准版时跳过。
func syncSettings(ctx context.Context, home string, engine frontend, sync *mirror.Mirror) (int, error) {
	config, err := settings.Load(engine.dataDir(), engine.dataDir())
	if errors.Is(err, settings.ErrNotInstalled) {
		slog.Info("跳过设置", "原因", err)
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return sync.SyncSettings(ctx, settingsPath(home), config.Values(), isPrimary, func(changes settings.Values) error {
		return applySettings(home, engine, changes)
	})
}

// applySettings 写入其他设备的修改并重新部署。部署失败时恢复原来的文件。
func applySettings(home string, engine frontend, changes settings.Values) error {
	stage("wait")
	// 部署期间不能输入中文，所以也要等打字停顿。
	if !typing.WaitForPause() {
		return errInterrupted
	}
	stage("deploy")
	config, err := settings.Load(engine.dataDir(), engine.dataDir())
	if err != nil {
		return err
	}
	files, err := config.Apply(changes)
	if err != nil {
		return err
	}
	originals := map[string][]byte{}
	for name := range files {
		data, err := os.ReadFile(filepath.Join(engine.dataDir(), name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		originals[name] = data
		// 保留修改前的最后一份，方便用户手动找回。
		if err := mirror.WriteFile(filepath.Join(home, "backup", name), data, 0o600); err != nil {
			return err
		}
	}
	err = func() error {
		for name, data := range files {
			if err := mirror.WriteFile(filepath.Join(engine.dataDir(), name), data, 0o644); err != nil {
				return err
			}
		}
		return engine.deploy(5 * time.Minute)
	}()
	if err != nil {
		for name := range files {
			path := filepath.Join(engine.dataDir(), name)
			if data, ok := originals[name]; ok {
				err = errors.Join(err, mirror.WriteFile(path, data, 0o644))
			} else {
				err = errors.Join(err, os.Remove(path))
			}
		}
		return err
	}
	slog.Info("已更新设置", "项目", slices.Sorted(maps.Keys(changes)))
	return nil
}
