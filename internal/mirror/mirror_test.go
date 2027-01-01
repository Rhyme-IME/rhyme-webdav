package mirror

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/Rhyme-IME/rhyme-webdav/internal/server"
)

const user, password = "rime", "test-only-password"

func start(t *testing.T) string {
	t.Helper()
	handler, err := server.New(server.Config{DataDir: t.TempDir(), Username: user, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { handler.Close() })
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	return s.URL
}

func device(t *testing.T, address, id string) *Mirror {
	t.Helper()
	client, err := NewClient(address, user, password)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	return &Mirror{Client: client, Remote: []string{"同步 目录", "sync"}, Device: id,
		Directory: filepath.Join(home, "sync"), StatePath: filepath.Join(home, "state.json")}
}

func (m *Mirror) write(t *testing.T, device, name, text string) {
	t.Helper()
	if err := WriteFile(filepath.Join(m.Directory, device, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (m *Mirror) read(device, name string) string {
	data, _ := os.ReadFile(filepath.Join(m.Directory, device, name))
	return string(data)
}

func expect(t *testing.T, step string, want int, call func(context.Context) (int, error)) {
	t.Helper()
	if got, err := call(context.Background()); err != nil || got != want {
		t.Fatalf("%s：处理了 %d 个文件，应为 %d，错误：%v", step, got, want, err)
	}
}

const dict = "wanxiang.userdb.txt"

func Test两台设备互相取得词库(t *testing.T) {
	address := start(t)
	pc, phone := device(t, address, "windows"), device(t, address, "iPhone 小明")
	expect(t, "空目录", 0, phone.Pull)
	pc.write(t, "windows", dict, "电脑词库")
	phone.write(t, "iPhone 小明", dict, "手机词库")
	expect(t, "电脑上传", 1, pc.Push)
	expect(t, "手机上传", 1, phone.Push)
	expect(t, "电脑下载", 1, pc.Pull)
	expect(t, "手机下载", 1, phone.Pull)
	if pc.read("iPhone 小明", dict) != "手机词库" || phone.read("windows", dict) != "电脑词库" {
		t.Fatal("内容不一致")
	}
	expect(t, "没有变化时上传", 0, pc.Push)
	expect(t, "没有变化时下载", 0, pc.Pull)
	phone.write(t, "iPhone 小明", dict, "手机词库有新词")
	expect(t, "手机再次上传", 1, phone.Push)
	expect(t, "电脑再次下载", 1, pc.Pull)
	if pc.read("iPhone 小明", dict) != "手机词库有新词" {
		t.Fatal("没有更新")
	}
}

func Test只搬运本机词库快照(t *testing.T) {
	address := start(t)
	pc, phone := device(t, address, "windows"), device(t, address, "iphone")
	pc.write(t, "windows", dict, "原始")
	pc.write(t, "windows", "default.custom.yaml", "patch:")
	pc.write(t, "windows", ".temp.userdb.txt", "临时词库")
	expect(t, "上传", 1, pc.Push)
	phone.write(t, "windows", dict, "被改过")
	phone.write(t, "iphone", dict, "本机")
	expect(t, "手机上传", 1, phone.Push)
	data, err := pc.Client.Download(context.Background(), pc.remotePath("windows", dict))
	if err != nil || string(data) != "原始" {
		t.Fatal("其他设备的词库被改动", string(data), err)
	}
}

func Test重装后找回本机词库(t *testing.T) {
	address := start(t)
	old := device(t, address, "windows")
	old.write(t, "windows", dict, "旧词库")
	expect(t, "上传", 1, old.Push)
	fresh := device(t, address, "windows")
	expect(t, "下载", 1, fresh.Pull)
	if fresh.read("windows", dict) != "旧词库" {
		t.Fatal("没有找回")
	}
}

func Test更换服务器后重新上传(t *testing.T) {
	pc := device(t, start(t), "windows")
	pc.write(t, "windows", dict, "词库")
	expect(t, "上传", 1, pc.Push)
	pc.Client = device(t, start(t), "windows").Client
	expect(t, "上传到新服务器", 1, pc.Push)
}

func Test密码错误(t *testing.T) {
	client, _ := NewClient(start(t), user, "wrong")
	if _, err := client.List(context.Background(), nil); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
}

func Test名称检查(t *testing.T) {
	for _, name := range []string{"", ".", "..", ".a", "a/b", `a\b`, "C:", "a:b", "a.", "a ", "a\x00", "a?"} {
		if IsSafeName(name) {
			t.Errorf("应拒绝 %q", name)
		}
	}
	for _, name := range []string{"windows", "iPhone 小明", dict, "9f0c-1"} {
		if !IsSafeName(name) {
			t.Errorf("应接受 %q", name)
		}
	}
	if _, err := SplitRemote("a/../b"); err == nil {
		t.Error("应拒绝路径穿越")
	}
}

func Test解析其他服务器的响应(t *testing.T) {
	base, _ := url.Parse("https://dav.example.com/dav/sync/")
	items, err := parse([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:">
<D:response><D:href>/dav/sync/</D:href></D:response>
<D:response><D:href>https://dav.example.com/dav/sync/%E7%94%B5%E8%84%91/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop></D:propstat></D:response>
<D:response><D:href>/dav/sync/a.userdb.txt</D:href><D:propstat><D:prop><D:resourcetype/><D:getetag>W/"1"</D:getetag></D:prop></D:propstat></D:response>
<D:response><D:href>/dav/sync/b.userdb.txt</D:href><D:propstat><D:prop><D:getlastmodified>Mon</D:getlastmodified><D:getcontentlength>5</D:getcontentlength></D:prop></D:propstat></D:response>
</D:multistatus>`), base)
	if err != nil || len(items) != 3 {
		t.Fatal(items, err)
	}
	if items[0] != (Item{"电脑", true, "|"}) || items[1].Version != `"1"` || items[2].Version != "Mon|5" {
		t.Fatal(items)
	}
	if _, err := parse([]byte("<html></html>"), base); err == nil {
		t.Fatal("网页被当成了空目录")
	}
}

func Test设备名称(t *testing.T) {
	pc := device(t, start(t), "windows")
	ctx := context.Background()
	if name, err := pc.Name(ctx); err != nil || name != "" {
		t.Fatal("没有设置时", name, err)
	}
	if err := pc.SetName(ctx, "书房电脑"); err != nil {
		t.Fatal(err)
	}
	if name, err := pc.Name(ctx); err != nil || name != "书房电脑" {
		t.Fatal(name, err)
	}
	expect(t, "名称不是词库，不应下载", 0, pc.Pull)
}
