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

	"github.com/Sor85/rime-webdav/internal/settings"
)

const (
	// settingsFile 保存一台设备的万象设置，位于设备目录中，与服务端的 SettingsFile 一致。
	settingsFile = "wanxiang-settings.json"
	// settingsVersion 在格式不兼容时增加，读到更新的版本时跳过。
	settingsVersion = 1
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
// statePath 记录上次同步的结果，用来判断用户改过哪些。primary 表示首次同步时以本机为准。
//
// 先写入本机再保存状态和上传：写入失败时下次会重试，不会把没有生效的设置当成用户的修改。
func (m *Mirror) SyncSettings(ctx context.Context, statePath string, local settings.Values, primary bool, apply func(settings.Values) error) (int, error) {
	if !IsSafeName(m.Device) {
		return 0, fmt.Errorf("installation_id 不能用作目录名：%s", m.Device)
	}
	remote, own, err := m.remoteSettings(ctx)
	if err != nil {
		return 0, err
	}
	target := m.Client.url(m.remotePath(m.Device), true).String()
	merged, changes := settings.Merge(local, loadSettingsState(statePath, target), remote, time.Now().UnixMilli(), primary, settings.Accepts)
	if len(changes) > 0 {
		if err := apply(changes); err != nil {
			return 0, err
		}
	}
	data, err := json.Marshal(settingsState{Target: target, Items: merged})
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

// remoteSettings 读取所有设备的设置，第二个返回值是本机上次上传的。
func (m *Mirror) remoteSettings(ctx context.Context) ([]settings.Items, settings.Items, error) {
	devices, err := m.Client.List(ctx, m.Remote)
	if errors.Is(err, ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var all []settings.Items
	var own settings.Items
	for _, device := range devices {
		if !device.IsDir || !IsSafeName(device.Name) || (device.Name != m.Device && strings.EqualFold(device.Name, m.Device)) {
			continue
		}
		data, err := m.Client.Download(ctx, m.remotePath(device.Name, settingsFile))
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		var document settingsDocument
		if err := json.Unmarshal(data, &document); err != nil || document.Version != settingsVersion {
			// 一台设备的文件损坏或版本较新，不影响其他设备。
			slog.Warn("跳过无法识别的设置", "设备", device.Name)
			continue
		}
		all = append(all, document.Items)
		if device.Name == m.Device {
			own = document.Items
		}
	}
	return all, own, nil
}

func loadSettingsState(path, target string) settings.Items {
	var saved settingsState
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Target != target {
		return nil
	}
	return saved.Items
}
