package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func Test设备名称(t *testing.T) {
	server, _ := start(t)
	for _, name := range []string{"/Rime/", "/Rime/sync/", "/Rime/sync/pc/"} {
		expect(t, 201, "MKCOL", server.URL+name, "")
	}
	expect(t, 201, "PUT", server.URL+"/Rime/sync/pc/wanxiang.userdb.txt", "1")
	client := browser(t)
	rename := func(directory, device, alias string) int {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"directory": directory, "device": device, "alias": alias})
		return post(t, client, server.URL+"/.ui/api/rename", string(body))
	}
	alias := func() string {
		t.Helper()
		_, got := open(t, client, server)
		if len(got.Devices) != 1 || got.Devices[0].Name != "pc" {
			t.Fatalf("%+v", got.Devices)
		}
		return got.Devices[0].Alias
	}
	if status := rename("Rime/sync", "pc", "书房"); status != 401 {
		t.Fatal("未登录时返回", status)
	}
	post(t, client, server.URL+"/.ui/api/login", account(user, password))
	if got := alias(); got != "" {
		t.Fatal(got)
	}
	if status := rename("Rime/sync", "pc", " 书房电脑 "); status != 204 || alias() != "书房电脑" {
		t.Fatal(status, alias())
	}
	// 电脑端读到的内容与网页一致，写入后网页也会更新。
	file := server.URL + "/Rime/sync/pc/" + DeviceNameFile
	if _, body := send(t, "GET", file, nil); body != "书房电脑" {
		t.Fatal(body)
	}
	expect(t, 204, "PUT", file, "办公室\n")
	if got := alias(); got != "办公室" {
		t.Fatal(got)
	}
	for _, bad := range [][3]string{{"Rime/sync", "pc", strings.Repeat("长", 41)}, {"Rime/sync", "pc", "a\nb"}, {"Rime/sync", "", "x"}, {"../..", "pc", "x"}} {
		if status := rename(bad[0], bad[1], bad[2]); status != 400 {
			t.Error(bad, status)
		}
	}
	if status := rename("Rime/sync", "none", "x"); status != 404 {
		t.Error("设备不存在时返回", status)
	}
	if status := rename("Rime/sync", "pc", ""); status != 204 || alias() != "" {
		t.Error("清空名称", status, alias())
	}
	_, got := open(t, client, server)
	if len(got.Events) != 1 {
		t.Errorf("读写名称不应记入活动：%+v", got.Events)
	}
}
