package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type site struct {
	*testing.T
	handler *Handler
	server  *httptest.Server
	client  *http.Client
	data    string
}

// prepare 启动服务并登录，已有 pc 和 phone 两台设备。
func prepare(t *testing.T) site {
	t.Helper()
	data := t.TempDir()
	handler, err := New(Config{DataDir: data, Username: user, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { handler.Close() })
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	for _, name := range []string{"/Rime/", "/Rime/sync/", "/Rime/sync/pc/", "/Rime/sync/phone/"} {
		expect(t, 201, "MKCOL", server.URL+name, "")
	}
	expect(t, 201, "PUT", server.URL+"/Rime/sync/pc/wanxiang.userdb.txt", "pc-1")
	expect(t, 201, "PUT", server.URL+"/Rime/sync/phone/wanxiang.userdb.txt", "phone-1")
	expect(t, 201, "PUT", server.URL+"/Rime/sync/clipboard.txt", "剪贴板")
	s := site{t, handler, server, browser(t), data}
	s.post(204, "login", map[string]string{"username": user, "password": password})
	return s
}

func (s site) post(want int, path string, form any) {
	s.Helper()
	body, _ := json.Marshal(form)
	if got := post(s.T, s.client, s.server.URL+"/.ui/api/"+path, string(body)); got != want {
		s.Fatalf("%s 返回 %d，应为 %d", path, got, want)
	}
}

func (s site) status() backupStatus {
	s.Helper()
	got, err := s.handler.backups.status()
	if err != nil {
		s.Fatal(err)
	}
	return got
}

func (s site) kinds() string {
	s.Helper()
	text := ""
	for _, item := range s.status().Items {
		text += item.Kind + " "
	}
	return text
}

func (s site) read(name string) string {
	data, err := os.ReadFile(filepath.Join(s.data, "files", name))
	if err != nil {
		return ""
	}
	return string(data)
}

func Test备份内容(t *testing.T) {
	s := prepare(t)
	s.post(204, "backup", nil)
	items := s.status().Items
	if len(items) != 1 || items[0].Kind != "manual" || time.Since(items[0].Time).Abs() > time.Minute {
		t.Fatalf("%+v", items)
	}
	response, err := s.client.Get(s.server.URL + "/.ui/api/backup/file?id=" + items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || int64(len(data)) != items[0].Size {
		t.Fatal(response.StatusCode, err)
	}
	var names []string
	for _, file := range archive.File {
		names = append(names, file.Name)
	}
	// 剪贴板可能有密码，不备份。
	if len(names) != 2 || names[0] != "Rime/sync/pc/wanxiang.userdb.txt" {
		t.Fatal(names)
	}
}

func Test备份需要登录且不能通过WebDAV访问(t *testing.T) {
	s := prepare(t)
	s.post(204, "backup", nil)
	id := s.status().Items[0].ID
	s.client = browser(t)
	for _, path := range []string{"backup", "backup/restore", "backup/settings", "delete"} {
		s.post(401, path, map[string]any{})
	}
	response, err := s.client.Get(s.server.URL + "/.ui/api/backup/file?id=" + id)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 401 {
		t.Fatal(response.StatusCode)
	}
	expect(t, 404, "GET", s.server.URL+"/backups/"+id+".zip", "")
}

func Test只保留指定份数(t *testing.T) {
	s := prepare(t)
	if got := s.status(); got.Keep != 10 || !got.Automatic {
		t.Fatalf("%+v", got)
	}
	for range 12 {
		s.post(204, "backup", nil)
	}
	before := s.status().Items
	if len(before) != 10 {
		t.Fatal(len(before))
	}
	for _, keep := range []int{0, 101} {
		s.post(400, "backup/settings", backupSettings{true, keep})
	}
	// 减少份数不会立即删除。
	s.post(204, "backup/settings", backupSettings{false, 3})
	if got := s.status(); len(got.Items) != 10 || got.Keep != 3 {
		t.Fatalf("%+v", got)
	}
	s.post(204, "backup", nil)
	after := s.status().Items
	if len(after) != 3 || after[1].ID != before[0].ID {
		t.Fatalf("应保留最新的：%+v", after)
	}
	// 重启后设置不变。
	again, err := newBackups(s.handler)
	if err != nil || again.config != (backupSettings{false, 3}) {
		t.Fatal(again.config, err)
	}
}

func Test自动备份(t *testing.T) {
	s := prepare(t)
	b, now := s.handler.backups, time.Now()
	b.runIfDue(now)
	b.runIfDue(now.Add(time.Hour))
	if got := s.kinds(); got != "automatic " {
		t.Fatal("一天内只备份一次", got)
	}
	expect(t, 204, "PUT", s.server.URL+"/Rime/sync/clipboard.txt", "新的剪贴板")
	b.runIfDue(now.Add(25 * time.Hour))
	if got := s.kinds(); got != "automatic " {
		t.Fatal("没有变化时不备份", got)
	}
	expect(t, 204, "PUT", s.server.URL+"/Rime/sync/pc/wanxiang.userdb.txt", "pc-22")
	b.runIfDue(now.Add(26 * time.Hour))
	if got := s.kinds(); got != "automatic automatic " {
		t.Fatal("有变化时应备份", got)
	}
	s.post(204, "backup/settings", backupSettings{false, 10})
	expect(t, 204, "PUT", s.server.URL+"/Rime/sync/pc/wanxiang.userdb.txt", "pc-333")
	b.runIfDue(now.Add(99 * time.Hour))
	if got := s.kinds(); got != "automatic automatic " {
		t.Fatal("关闭后不应备份", got)
	}
}

func Test没有文件时不备份(t *testing.T) {
	handler, err := New(Config{DataDir: t.TempDir(), Username: user, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	defer handler.Close()
	handler.backups.runIfDue(time.Now())
	if got, err := handler.backups.status(); err != nil || got.Failure != "" || len(got.Items) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func Test删除设备并还原(t *testing.T) {
	s := prepare(t)
	phone := map[string]string{"directory": "Rime/sync", "device": "phone"}
	s.post(204, "delete", phone)
	if _, err := os.Stat(filepath.Join(s.data, "files/Rime/sync/phone")); err == nil {
		t.Fatal("设备目录仍然存在")
	}
	if s.read("Rime/sync/pc/wanxiang.userdb.txt") != "pc-1" || s.read("Rime/sync/clipboard.txt") != "剪贴板" {
		t.Fatal("不应影响其他文件")
	}
	s.post(404, "delete", phone)
	s.post(404, "delete", map[string]string{"directory": "Rime", "device": "sync"})
	s.post(404, "delete", map[string]string{"directory": "", "device": ".."})

	items := s.status().Items
	if len(items) != 1 || items[0].Kind != "before-delete" {
		t.Fatalf("%+v", items)
	}
	expect(t, 204, "PUT", s.server.URL+"/Rime/sync/pc/wanxiang.userdb.txt", "pc-2")
	expect(t, 201, "PUT", s.server.URL+"/Rime/sync/pc/en.userdb.txt", "en")
	// 只保留 1 份时，还原前的备份不能挤掉正在还原的这一份。
	s.post(204, "backup/settings", backupSettings{true, 1})
	s.post(204, "backup/restore", map[string]string{"id": items[0].ID})
	if s.read("Rime/sync/phone/wanxiang.userdb.txt") != "phone-1" || s.read("Rime/sync/pc/wanxiang.userdb.txt") != "pc-1" {
		t.Fatal("没有还原")
	}
	if s.read("Rime/sync/pc/en.userdb.txt") != "en" {
		t.Fatal("备份之后新增的文件应保留")
	}
	if got := s.kinds(); got != "before-restore " {
		t.Fatal(got)
	}
	for _, id := range []string{items[0].ID, "", "../files/a", "20270101-000000.000-other"} {
		s.post(404, "backup/restore", map[string]string{"id": id})
	}
	// 还原后可以继续上传。
	expect(t, 204, "PUT", s.server.URL+"/Rime/sync/phone/wanxiang.userdb.txt", "phone-2")
}

func Test同步目录中直接放有词库时不删除其他设备(t *testing.T) {
	s := prepare(t)
	expect(t, 201, "PUT", s.server.URL+"/Rime/sync/wanxiang.userdb.txt", "误放")
	s.post(204, "delete", map[string]string{"directory": "Rime", "device": "sync"})
	if s.read("Rime/sync/wanxiang.userdb.txt") != "" || s.read("Rime/sync/pc/wanxiang.userdb.txt") != "pc-1" || s.read("Rime/sync/clipboard.txt") == "" {
		t.Fatal("只应删除直接放在其中的词库")
	}
}

func Test损坏的备份不改动现有文件(t *testing.T) {
	s := prepare(t)
	s.post(204, "backup", nil)
	id := s.status().Items[0].ID
	name := filepath.Join(s.data, "backups", id+".zip")
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(data, []byte("wanxiang.userdb.txt")) + len("wanxiang.userdb.txt") + 12
	data[at] ^= 0xff
	if err := os.WriteFile(name, data, 0o644); err != nil {
		t.Fatal(err)
	}
	expect(t, 204, "PUT", s.server.URL+"/Rime/sync/pc/wanxiang.userdb.txt", "pc-2")
	s.post(500, "backup/restore", map[string]string{"id": id})
	if got := s.read("Rime/sync/pc/wanxiang.userdb.txt"); got != "pc-2" || s.kinds() != "manual " {
		t.Fatal(got, s.kinds())
	}
}
