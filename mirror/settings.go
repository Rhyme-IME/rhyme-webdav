package mirror

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"strings"
	"time"

	"github.com/Rhyme-IME/rhyme-webdav/settings"
)

const (
	// settingsFile 保存一台设备的万象设置，位于设备目录中，与服务端的 SettingsFile 一致。
	settingsFile = "wanxiang-settings.json"
	// settingsVersion 在格式不兼容时增加，读到更新的版本时跳过。
	settingsVersion = 1
	// primaryFile 保存首次同步时作为基准的设备 ID，位于同步目录中，与服务端的 PrimaryFile 一致。只由服务端写入。
	primaryFile = "wanxiang-primary.txt"
)

type settingsDocument struct {
	Version int            `json:"version"`
	Items   settings.Items `json:"items"`
}

type settingsState struct {
	Target string         `json:"target"`
	Items  settings.Items `json:"items"`
}

// SyncSettings 与其他设备同步万象设置，返回修改的项数。
//
// local 是本机现在的设置，apply 把其他设备的修改写入本机，没有修改时不调用。
// statePath 记录上次同步的结果，用来判断用户改过哪些。首次同步以谁为准由服务器上的 primaryFile 决定。
//
// ExcludedSettings 中的项不上传，也不接收其他设备的修改，但保留同步状态，重新打开后其间的修改按本机的新修改处理。
//
// 先写入本机再保存状态和上传：写入失败时下次会重试，不会把没有生效的设置当成用户的修改。
func (m *Mirror) SyncSettings(ctx context.Context, statePath string, local settings.Values, apply func(settings.Values) error) (int, error) {
	if !IsSafeName(m.Device) {
		return 0, fmt.Errorf("installation_id 不能用作目录名：%s", m.Device)
	}
	remote, err := m.remoteSettings(ctx)
	if err != nil {
		return 0, err
	}
	primary, err := m.primaryDevice(ctx)
	if err != nil {
		return 0, err
	}
	own := remote[m.Device]
	target := m.Client.url(m.remotePath(m.Device), true).String()
	state := loadSettingsState(statePath, target)
	local = maps.Clone(local)
	for _, key := range m.ExcludedSettings {
		delete(local, key)
	}
	merged, changes := settings.Merge(local, state, remote, m.Device, primary, time.Now().UnixMilli(), settings.Accepts)
	if len(changes) > 0 {
		if err := apply(changes); err != nil {
			return 0, err
		}
	}
	saved := maps.Clone(merged)
	for _, key := range m.ExcludedSettings {
		if item, ok := state[key]; ok {
			saved[key] = item
		}
	}
	data, err := json.Marshal(settingsState{Target: target, Items: saved})
	if err != nil {
		return len(changes), err
	}
	if err := WriteFile(statePath, data, 0o600); err != nil {
		return len(changes), err
	}
	// 本机暂时无法识别的设置项保留原来的记录，不从服务器上消失。
	published := settings.Items{}
	maps.Copy(published, own)
	maps.Copy(published, merged.Published())
	if maps.Equal(published, own) {
		return len(changes), nil
	}
	if data, err = json.MarshalIndent(settingsDocument{settingsVersion, published}, "", "  "); err != nil {
		return len(changes), err
	}
	if err := m.makeOwnDirectory(ctx); err != nil {
		return len(changes), err
	}
	return len(changes), m.Client.Upload(ctx, m.remotePath(m.Device, settingsFile), data)
}

// primaryDevice 读取首次同步时作为基准的设备。没有指定，或服务器不是 rhyme-webdav 时返回空。
func (m *Mirror) primaryDevice(ctx context.Context) (string, error) {
	data, err := m.Client.Download(ctx, m.remotePath(primaryFile))
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return strings.TrimSpace(string(data)), err
}

// remoteSettings 读取所有设备的设置，以设备 ID 为键，包含本机上次上传的。
func (m *Mirror) remoteSettings(ctx context.Context) (map[string]settings.Items, error) {
	devices, err := m.Client.List(ctx, m.Remote)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	all := map[string]settings.Items{}
	for _, device := range devices {
		if !device.IsDir || !IsSafeName(device.Name) || (device.Name != m.Device && strings.EqualFold(device.Name, m.Device)) {
			continue
		}
		data, err := m.Client.Download(ctx, m.remotePath(device.Name, settingsFile))
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var document settingsDocument
		if err := json.Unmarshal(data, &document); err != nil || document.Version != settingsVersion {
			// 一台设备的文件损坏或版本较新，不影响其他设备。
			slog.Warn("跳过无法识别的设置", "设备", device.Name)
			continue
		}
		all[device.Name] = document.Items
	}
	return all, nil
}

func loadSettingsState(path, target string) settings.Items {
	var saved settingsState
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Target != target {
		return nil
	}
	return saved.Items
}
