package server

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const user, password = "rime", "test-only-password"

func start(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	data := t.TempDir()
	handler, err := New(Config{DataDir: data, Username: user, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { handler.Close() })
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server, data
}

func send(t *testing.T, method, url string, body io.Reader) (int, string) {
	t.Helper()
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	request.SetBasicAuth(user, password)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, err.Error()
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(data)
}

func expect(t *testing.T, want int, method, url, body string) {
	t.Helper()
	if got, text := send(t, method, url, strings.NewReader(body)); got != want {
		t.Fatalf("%s %s 返回 %d，应为 %d：%s", method, url, got, want, text)
	}
}

func Test登录(t *testing.T) {
	server, _ := start(t)
	for _, account := range [][2]string{{"", ""}, {user, "wrong"}, {"other", password}} {
		request, _ := http.NewRequest("PROPFIND", server.URL+"/", nil)
		request.SetBasicAuth(account[0], account[1])
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized || response.Header.Get("WWW-Authenticate") == "" {
			t.Fatalf("%v 返回 %d", account, response.StatusCode)
		}
	}
	response, err := http.Get(server.URL + HealthPath)
	if err != nil || response.StatusCode != http.StatusNoContent {
		t.Fatal("健康检查不应要求登录", err, response)
	}
}

func Test读写(t *testing.T) {
	server, _ := start(t)
	expect(t, 409, "PUT", server.URL+"/a/b.txt", "x")
	expect(t, 201, "MKCOL", server.URL+"/a/", "")
	expect(t, 405, "MKCOL", server.URL+"/a/", "")
	expect(t, 201, "PUT", server.URL+"/a/b.txt", "一")
	expect(t, 204, "PUT", server.URL+"/a/b.txt", "二")
	if _, body := send(t, "GET", server.URL+"/a/b.txt", nil); body != "二" {
		t.Fatal(body)
	}
	expect(t, 405, "PUT", server.URL+"/a", "x")
}

func Test不能删除或移动(t *testing.T) {
	server, data := start(t)
	expect(t, 201, "PUT", server.URL+"/a.txt", "x")
	for _, method := range []string{"DELETE", "MOVE", "COPY", "PROPPATCH", "LOCK", "POST"} {
		expect(t, 405, method, server.URL+"/a.txt", "")
	}
	if _, err := os.Stat(filepath.Join(data, filesDir, "a.txt")); err != nil {
		t.Fatal(err)
	}
}

func Test拒绝危险路径(t *testing.T) {
	server, data := start(t)
	outside := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(outside, []byte("secret"), 0o644)
	for _, name := range []string{"/%2e%2e/x", "/.hidden", "/a%5Cb", "/a//b", "/a%00b"} {
		expect(t, 400, "PUT", server.URL+name, "x")
		expect(t, 400, "GET", server.URL+name, "")
	}
	os.Symlink(filepath.Dir(outside), filepath.Join(data, filesDir, "link"))
	if status, _ := send(t, "PUT", server.URL+"/link/secret", strings.NewReader("改")); status < 400 {
		t.Fatal("通过符号链接写到了数据目录之外", status)
	}
	if content, _ := os.ReadFile(outside); string(content) != "secret" {
		t.Fatal("目录外的文件被修改")
	}
}

type brokenReader struct{ sent bool }

func (r *brokenReader) Read(p []byte) (int, error) {
	if r.sent {
		return 0, errors.New("网络中断")
	}
	r.sent = true
	return copy(p, "只传了一半"), nil
}

func Test上传中断保留旧文件(t *testing.T) {
	server, data := start(t)
	expect(t, 201, "PUT", server.URL+"/a.txt", "完整的旧词库")
	send(t, "PUT", server.URL+"/a.txt", &brokenReader{})
	if _, body := send(t, "GET", server.URL+"/a.txt", nil); body != "完整的旧词库" {
		t.Fatal(body)
	}
	server.Close()
	if left, _ := os.ReadDir(filepath.Join(data, tempDir)); len(left) != 0 {
		t.Fatal("留下了临时文件", left)
	}
}
