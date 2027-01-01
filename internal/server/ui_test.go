package server

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type page struct {
	Username string
	Devices  []device
	Events   []event
}

func browser(t *testing.T) *http.Client {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

func post(t *testing.T, client *http.Client, url, body string) int {
	t.Helper()
	response, err := client.Post(url, "text/plain", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	return response.StatusCode
}

func open(t *testing.T, client *http.Client, server *httptest.Server) (int, page) {
	t.Helper()
	response, err := client.Get(server.URL + "/.ui/api/status")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var result page
	if response.StatusCode == http.StatusOK {
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
	}
	return response.StatusCode, result
}

func account(name, secret string) string {
	data, _ := json.Marshal(map[string]string{"username": name, "password": secret})
	return string(data)
}

func Test网页登录(t *testing.T) {
	server, _ := start(t)
	client := browser(t)
	login := server.URL + "/.ui/api/login"
	if status, _ := open(t, client, server); status != 401 {
		t.Fatal("未登录时返回", status)
	}
	if status := post(t, client, login, account(user, "wrong")); status != 401 {
		t.Fatal("密码错误时返回", status)
	}
	if status := post(t, client, login, account(user, password)); status != 204 {
		t.Fatal("登录返回", status)
	}
	if status, got := open(t, client, server); status != 200 || got.Username != user || got.Devices == nil {
		t.Fatal(status, got)
	}
	// 网页的登录状态不能用来读写词库。
	response, err := client.Get(server.URL + "/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 401 {
		t.Fatal("Cookie 可以访问 WebDAV", response.StatusCode)
	}
	if status := post(t, client, server.URL+"/.ui/api/logout", ""); status != 204 {
		t.Fatal("退出返回", status)
	}
	if status, _ := open(t, client, server); status != 401 {
		t.Fatal("退出后返回", status)
	}
}

func Test网页拒绝跨站请求(t *testing.T) {
	server, _ := start(t)
	request, _ := http.NewRequest("POST", server.URL+"/.ui/api/login", strings.NewReader(account(user, password)))
	request.Header.Set("Origin", "http://other.example")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 403 {
		t.Fatal(response.StatusCode)
	}
}

func Test网页内容(t *testing.T) {
	server, _ := start(t)
	for _, name := range []string{"/Rime/", "/Rime/sync/", "/Rime/sync/iphone/", "/Rime/sync/windows/"} {
		expect(t, 201, "MKCOL", server.URL+name, "")
	}
	expect(t, 405, "MKCOL", server.URL+"/Rime/", "")
	expect(t, 201, "PUT", server.URL+"/Rime/sync/iphone/wanxiang.userdb.txt", "12345")
	expect(t, 201, "PUT", server.URL+"/Rime/sync/windows/wanxiang.userdb.txt", "1")
	expect(t, 201, "PUT", server.URL+"/Rime/sync/windows/note.txt", "1")
	expect(t, 200, "GET", server.URL+"/Rime/sync/iphone/wanxiang.userdb.txt", "")
	expect(t, 404, "GET", server.URL+"/none", "")

	client := browser(t)
	post(t, client, server.URL+"/.ui/api/login", account(user, password))
	_, got := open(t, client, server)
	if len(got.Devices) != 2 || got.Devices[0].Name != "iphone" || got.Devices[0].Directory != "Rime/sync" ||
		len(got.Devices[1].Snapshots) != 1 || got.Devices[0].Snapshots[0].Name != "wanxiang" || got.Devices[0].Snapshots[0].Size != 5 {
		t.Fatalf("%+v", got.Devices)
	}
	var kinds []string
	for _, event := range got.Events {
		kinds = append(kinds, event.Kind)
	}
	// 新的在前。重复创建目录和文件不存在不算失败。
	if strings.Join(kinds, " ") != "download upload upload upload" || got.Events[0].Remote != "127.0.0.1" {
		t.Fatalf("%+v", got.Events)
	}
	expect(t, 201, "PUT", server.URL+"/Rime/sync/clipboard.txt", "剪贴板")
	expect(t, 200, "GET", server.URL+"/Rime/sync/clipboard.txt", "")
	if _, after := open(t, client, server); len(after.Events) != len(got.Events) || len(after.Devices) != 2 {
		t.Fatalf("剪贴板不应显示在网页中：%+v", after)
	}
	expect(t, 201, "PUT", server.URL+"/Rime/sync/windows/wanxiang-settings.json", `{"version":1,"items":{"emoji":{"value":"true","time":5}}}`)
	expect(t, 200, "GET", server.URL+"/Rime/sync/windows/wanxiang-settings.json", "")
	if _, after := open(t, client, server); len(after.Events) != len(got.Events)+1 || after.Events[0].Kind != "upload" || len(after.Devices) != 2 {
		t.Fatalf("设置只应记录上传：%+v", after)
	} else if after.Devices[0].Settings != nil || after.Devices[1].Settings == nil || after.Devices[1].Settings.Items["emoji"].Value != "true" {
		t.Fatalf("没有显示万象设置：%+v", after.Devices)
	}
	expect(t, 204, "PUT", server.URL+"/Rime/sync/windows/wanxiang-settings.json", "{")
	if _, after := open(t, client, server); len(after.Devices) != 2 || after.Devices[1].Settings != nil {
		t.Fatalf("损坏的设置不应显示：%+v", after.Devices)
	}
	for range maxEvents + 5 {
		expect(t, 204, "PUT", server.URL+"/Rime/sync/windows/note.txt", "2")
	}
	if _, got = open(t, client, server); len(got.Events) != maxEvents {
		t.Fatal(len(got.Events))
	}
}

func Test网页文件(t *testing.T) {
	handler, err := New(Config{DataDir: t.TempDir(), Username: user, Password: password, UI: fstest.MapFS{
		"index.html": {Data: []byte("首页")}, "assets/a.js": {Data: []byte("脚本")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer handler.Close()
	get := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		return recorder
	}
	if got := get("/"); got.Code != 302 || got.Header().Get("Location") != "./.ui/" {
		t.Fatal(got.Code, got.Header())
	}
	if got := get("/.ui/"); got.Body.String() != "首页" || got.Header().Get("Cache-Control") != "no-cache" || got.Header().Get("Content-Security-Policy") == "" {
		t.Fatal(got.Code, got.Header())
	}
	if got := get("/.ui/assets/a.js"); got.Code != 200 || !strings.Contains(got.Header().Get("Cache-Control"), "immutable") {
		t.Fatal(got.Code, got.Header())
	}
}
