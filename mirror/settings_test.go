package mirror

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"testing"

	"github.com/Rhyme-IME/rhyme-webdav/settings"
)

// syncSettings 同步一次，并像真实设备一样把修改写回 local。
func (m *Mirror) syncSettings(t *testing.T, step string, local settings.Values, want int) {
	t.Helper()
	got, err := m.SyncSettings(context.Background(), filepath.Join(filepath.Dir(m.StatePath), "settings.json"), local,
		func(changes settings.Values) error { maps.Copy(local, changes); return nil })
	if err != nil || got != want {
		t.Fatalf("%s：修改了 %d 项，应为 %d，错误：%v", step, got, want, err)
	}
}

func Test设置在设备之间双向同步(t *testing.T) {
	address := start(t)
	pc, mac := device(t, address, "windows"), device(t, address, "mac")
	pcValues := settings.Values{"english": "false", "slash_commit": "true"}
	macValues := settings.Values{"english": "true", "slash_commit": "false"}

	pc.syncSettings(t, "电脑先同步", pcValues, 0)
	mac.syncSettings(t, "取得先上传的设置", macValues, 2)
	if !maps.Equal(pcValues, macValues) {
		t.Fatal(pcValues, macValues)
	}
	macValues["english"] = "true"
	mac.syncSettings(t, "在 Mac 上修改", macValues, 0)
	pc.syncSettings(t, "电脑跟随", pcValues, 1)
	pc.syncSettings(t, "没有变化", pcValues, 0)
	if pcValues["english"] != "true" || pcValues["slash_commit"] != "true" {
		t.Fatal(pcValues)
	}
	expect(t, "设置不是词库，不应下载", 0, pc.Pull)
}

func Test关闭的项不同步且保留状态(t *testing.T) {
	address := start(t)
	pc, mac := device(t, address, "windows"), device(t, address, "mac")
	pcValues := settings.Values{"emoji": "false", "english": "true"}
	macValues := maps.Clone(pcValues)
	pc.syncSettings(t, "电脑首次同步", pcValues, 0)
	mac.syncSettings(t, "Mac 首次同步", macValues, 0)

	mac.ExcludedSettings = []string{"emoji"}
	pcValues["emoji"], pcValues["english"] = "true", "false"
	pc.syncSettings(t, "在电脑上修改两项", pcValues, 0)
	mac.syncSettings(t, "只接收没有关闭的项", macValues, 1)
	if macValues["emoji"] != "false" || macValues["english"] != "false" {
		t.Fatal(macValues)
	}
	mac.ExcludedSettings = nil
	mac.syncSettings(t, "重新打开后取得其他设备的修改", macValues, 1)

	mac.ExcludedSettings = []string{"emoji"}
	macValues["emoji"] = "false"
	mac.syncSettings(t, "关闭后修改", macValues, 0)
	pc.syncSettings(t, "不上传关闭的项", pcValues, 0)
	mac.ExcludedSettings = nil
	mac.syncSettings(t, "重新打开后上传其间的修改", macValues, 0)
	pc.syncSettings(t, "电脑跟随", pcValues, 1)
	if pcValues["emoji"] != "false" {
		t.Fatal(pcValues)
	}
}

func Test写入失败时下次重试(t *testing.T) {
	address := start(t)
	pc, mac := device(t, address, "windows"), device(t, address, "mac")
	pc.syncSettings(t, "电脑", settings.Values{"emoji": "true"}, 0)
	values := settings.Values{"emoji": "false"}
	failure := errors.New("部署失败")
	_, err := mac.SyncSettings(context.Background(), filepath.Join(filepath.Dir(mac.StatePath), "settings.json"), values,
		func(settings.Values) error { return failure })
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	mac.syncSettings(t, "重试", values, 1)
	if values["emoji"] != "true" {
		t.Fatal(values)
	}
}

func Test跳过损坏和版本较新的设置(t *testing.T) {
	address := start(t)
	pc, mac := device(t, address, "windows"), device(t, address, "mac")
	ctx := context.Background()
	for id, text := range map[string]string{"broken": "{", "future": `{"version":2,"items":{"emoji":{"value":"true","time":9}}}`} {
		other := device(t, address, id)
		if err := other.makeOwnDirectory(ctx); err != nil {
			t.Fatal(err)
		}
		if err := other.Client.Upload(ctx, other.remotePath(id, settingsFile), []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	pc.syncSettings(t, "电脑", settings.Values{"emoji": "false"}, 0)
	mac.syncSettings(t, "Mac", settings.Values{"emoji": "true"}, 1)
}

func Test暂时无法识别的设置仍保留在服务器上(t *testing.T) {
	address := start(t)
	pc, mac := device(t, address, "windows"), device(t, address, "mac")
	pc.syncSettings(t, "电脑", settings.Values{"emoji": "true", "english": "false"}, 0)
	pc.syncSettings(t, "英文候选的写法无法识别", settings.Values{"emoji": "true"}, 0)
	values := settings.Values{"emoji": "true", "english": "true"}
	mac.syncSettings(t, "Mac 仍能取得", values, 1)
	if values["english"] != "false" {
		t.Fatal(values)
	}
}

func Test按服务器上的记录选择基准设备(t *testing.T) {
	address := start(t)
	ctx := context.Background()
	pc, mac := device(t, address, "windows"), device(t, address, "mac")
	pcValues, macValues := settings.Values{"english": "false"}, settings.Values{"english": "true"}
	mac.syncSettings(t, "Mac 先同步", macValues, 0)
	if primary, err := pc.primaryDevice(ctx); err != nil || primary != "mac" {
		t.Fatal("服务端没有记录第一个上传的设备", primary, err)
	}
	if err := pc.Client.Upload(ctx, pc.remotePath(primaryFile), []byte("windows\n")); err != nil {
		t.Fatal(err)
	}
	pc.syncSettings(t, "所选设备首次同步", pcValues, 0)
	mac.syncSettings(t, "跟随所选设备", macValues, 1)
	if macValues["english"] != "false" {
		t.Fatal(macValues)
	}
}
