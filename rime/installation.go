// Package rime 读取 PC 端 Rime 的安装信息。
package rime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// Installation 是同步需要的安装信息。只读取，不修改 installation.yaml。
type Installation struct {
	ID      string
	SyncDir string
}

// ReadInstallation 读取用户目录下的 installation.yaml。没有设置 sync_dir 时，librime 使用用户目录下的 sync。
func ReadInstallation(userDir string) (Installation, error) {
	data, err := os.ReadFile(filepath.Join(userDir, "installation.yaml"))
	if err != nil {
		return Installation{}, fmt.Errorf("读不到 installation.yaml，需要先部署一次输入法：%w", err)
	}
	var content struct {
		ID      string `yaml:"installation_id"`
		SyncDir string `yaml:"sync_dir"`
	}
	if err := yaml.Unmarshal(data, &content); err != nil {
		return Installation{}, fmt.Errorf("installation.yaml 格式错误：%w", err)
	}
	if content.ID == "" {
		return Installation{}, errors.New("installation.yaml 中没有 installation_id")
	}
	if content.SyncDir == "" {
		content.SyncDir = filepath.Join(userDir, "sync")
	}
	if !filepath.IsAbs(content.SyncDir) {
		return Installation{}, fmt.Errorf("installation.yaml 中的 sync_dir 必须是绝对路径：%s", content.SyncDir)
	}
	return Installation{ID: content.ID, SyncDir: filepath.Clean(content.SyncDir)}, nil
}
