package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const sampleSettings = `{"version":1,"items":{"emoji":{"value":"true","time":1}}}`

func (s site) upload(device string) {
	s.Helper()
	url := s.server.URL + "/Rime/sync/" + device + "/" + SettingsFile
	if status, _ := send(s.T, "GET", url, nil); status == 200 {
		expect(s.T, 204, "PUT", url, sampleSettings)
	} else {
		expect(s.T, 201, "PUT", url, sampleSettings)
	}
}

// primary 返回网页上显示的基准设备，并确认与客户端读到的一致。
func (s site) primary() string {
	s.Helper()
	_, got := open(s.T, s.client, s.server)
	name := ""
	for _, device := range got.Devices {
		if device.Primary {
			name += device.Name
		}
	}
	if file := s.read("Rime/sync/" + PrimaryFile); name != "" && file != name {
		s.Fatalf("网页显示 %q，文件中是 %q", name, file)
	}
	return name
}

func Test默认选择第一个上传设置的设备(t *testing.T) {
	s := prepare(t)
	if got := s.primary(); got != "" {
		t.Fatal("只上传词库时不应选择", got)
	}
	s.upload("phone")
	s.upload("pc")
	s.upload("phone")
	if got := s.primary(); got != "phone" {
		t.Fatal(got)
	}
	if _, got := open(t, s.client, s.server); len(got.Devices) != 2 {
		t.Fatalf("基准设备的记录不应显示成设备：%+v", got.Devices)
	}
}

func Test在网页中选择基准设备(t *testing.T) {
	s := prepare(t)
	s.upload("phone")
	form := func(device string) map[string]string {
		return map[string]string{"directory": "Rime/sync", "device": device}
	}
	if status := post(t, browser(t), s.server.URL+"/.ui/api/primary", `{}`); status != 401 {
		t.Fatal("未登录时返回", status)
	}
	s.post(404, "primary", form("none"))
	s.post(404, "primary", form(""))
	// 可以选择还没有上传过设置的设备，其他设备上传后不改变。
	s.post(204, "primary", form("pc"))
	s.upload("phone")
	if got := s.primary(); got != "pc" {
		t.Fatal(got)
	}
	_, before := open(t, s.client, s.server)
	expect(t, 200, "GET", s.server.URL+"/Rime/sync/"+PrimaryFile, "")
	if _, after := open(t, s.client, s.server); len(after.Events) != len(before.Events) {
		t.Fatal("读取基准设备不应记入活动")
	}
}

func Test基准设备被删除后重新选择(t *testing.T) {
	s := prepare(t)
	s.upload("phone")
	s.upload("pc")
	id := func() string { return s.status().Items[0].ID }
	s.post(204, "delete", map[string]string{"directory": "Rime/sync", "device": "phone"})
	if got := s.primary(); got != "pc" {
		t.Fatal(got)
	}
	// 还原删除前的备份时，基准设备一起恢复。
	s.post(204, "backup/restore", map[string]string{"id": id()})
	if got := s.primary(); got != "phone" {
		t.Fatal(got)
	}
}

func Test升级后按已有的设置选择(t *testing.T) {
	data := t.TempDir()
	for index, device := range []string{"a-new", "z-old"} {
		folder := filepath.Join(data, "files", device)
		name := filepath.Join(folder, SettingsFile)
		modified := time.Now().Add(-time.Duration(index+1) * time.Hour)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(sampleSettings), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(name, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	handler, err := New(Config{DataDir: data, Username: user, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	defer handler.Close()
	// 这里的同步目录是服务器的根目录。
	if got := handler.readPrimary(""); got != "z-old" {
		t.Fatal(got)
	}
	for _, bad := range []string{"none", "../files", "", ".hidden"} {
		if err := handler.writePrimary("", bad); err != nil {
			t.Fatal(err)
		}
		if got := handler.readPrimary(""); got != "" {
			t.Errorf("%q 被当成基准设备 %q", bad, got)
		}
	}
}
