package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const changedUser, changedPassword = "新用户", "changed-password"

// dav 用指定的账号访问 WebDAV，返回状态码。
func (s site) dav(name, secret string) int {
	s.Helper()
	request, err := http.NewRequest("PROPFIND", s.server.URL+"/Rime/", nil)
	if err != nil {
		s.Fatal(err)
	}
	request.Header.Set("Depth", "0")
	request.SetBasicAuth(name, secret)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		s.Fatal(err)
	}
	response.Body.Close()
	return response.StatusCode
}

func change(name, current, secret string) map[string]string {
	return map[string]string{"username": name, "current": current, "password": secret}
}

func Test在网页中修改账号(t *testing.T) {
	s := prepare(t)
	other := browser(t)
	if status := post(t, other, s.server.URL+"/.ui/api/account", `{}`); status != 401 {
		t.Fatal("未登录时返回", status)
	}
	post(t, other, s.server.URL+"/.ui/api/login", account(user, password))

	s.post(403, "account", change(changedUser, "wrong", changedPassword))
	for _, bad := range [][2]string{{"", changedPassword}, {"a:b", changedPassword}, {"a\nb", changedPassword}, {changedUser, "short"},
		{strings.Repeat("长", 129), ""}, {changedUser, strings.Repeat("a", 129)}} {
		s.post(400, "account", change(bad[0], password, bad[1]))
	}
	if got := s.dav(user, password); got != 207 {
		t.Fatal("修改失败后原来的账号返回", got)
	}

	s.post(204, "account", change(" "+changedUser+" ", password, changedPassword))
	// 第二次使用内存中的结果。
	for range 2 {
		if got := s.dav(changedUser, changedPassword); got != 207 {
			t.Fatal("新账号返回", got)
		}
	}
	for _, old := range [][2]string{{user, password}, {changedUser, password}, {user, changedPassword}, {changedUser, ""}} {
		if got := s.dav(old[0], old[1]); got != 401 {
			t.Fatal(old, "返回", got)
		}
	}
	if status, got := open(t, s.client, s.server); status != 200 || got.Username != changedUser {
		t.Fatal("当前浏览器应保持登录", status, got.Username)
	}
	if status, _ := open(t, other, s.server); status != 401 {
		t.Fatal("其他浏览器应重新登录", status)
	}
	// 只改用户名，密码不变。
	s.post(204, "account", change("rime", changedPassword, ""))
	if got := s.dav("rime", changedPassword); got != 207 {
		t.Fatal("只改用户名后返回", got)
	}

	path := filepath.Join(s.data, accountFile)
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), changedPassword) || strings.Contains(string(data), password) {
		t.Fatal("文件中不应有密码", err, string(data))
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatal("其他用户可以读取", info.Mode(), err)
	}
}

func Test重新启动后的账号(t *testing.T) {
	s := prepare(t)
	s.post(204, "account", change(changedUser, password, changedPassword))
	restart := func(name, secret string) site {
		t.Helper()
		handler, err := New(Config{DataDir: s.data, Username: name, Password: secret})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { handler.Close() })
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		return site{t, handler, server, browser(t), s.data}
	}
	same := restart(user, password)
	if same.dav(changedUser, changedPassword) != 207 || same.dav(user, password) != 401 {
		t.Fatal("部署参数没有变化时，应继续使用网页中修改的账号")
	}
	reset := restart(user, "another-password")
	if reset.dav(user, "another-password") != 207 || reset.dav(changedUser, changedPassword) != 401 {
		t.Fatal("部署参数有变化时，应改用部署参数中的账号")
	}
	// 改回原来的部署参数时，已经停用的账号不能重新生效。
	back := restart(user, password)
	if back.dav(user, password) != 207 || back.dav(changedUser, changedPassword) != 401 {
		t.Fatal("停用的账号重新生效")
	}
	if err := os.WriteFile(filepath.Join(s.data, accountFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Config{DataDir: s.data, Username: user, Password: password}); err == nil {
		t.Fatal("账号文件损坏时不应启动")
	}
}
