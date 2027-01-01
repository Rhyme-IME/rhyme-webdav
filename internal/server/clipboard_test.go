package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type reply struct {
	status  int
	etag    string
	applied string
	elapsed time.Duration
}

func get(t *testing.T, url, etag, prefer string) reply {
	t.Helper()
	request, _ := http.NewRequest("GET", url, nil)
	request.SetBasicAuth(user, password)
	if etag != "" {
		request.Header.Set("If-None-Match", etag)
	}
	if prefer != "" {
		request.Header.Set("Prefer", prefer)
	}
	began := time.Now()
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Error(err)
		return reply{}
	}
	response.Body.Close()
	return reply{response.StatusCode, response.Header.Get("ETag"), response.Header.Get("Preference-Applied"), time.Since(began)}
}

// during 在请求等待期间执行 action，返回请求的结果。
func during(t *testing.T, url, etag string, action func()) reply {
	t.Helper()
	result := make(chan reply, 1)
	go func() { result <- get(t, url, etag, "wait=30") }()
	select {
	case got := <-result:
		t.Fatalf("没有等待更新：%+v", got)
	case <-time.After(200 * time.Millisecond):
	}
	action()
	select {
	case got := <-result:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("更新后没有返回")
		return reply{}
	}
}

func Test等待剪贴板更新(t *testing.T) {
	server, _ := start(t)
	url := server.URL + "/clipboard.txt"
	first := during(t, url, "", func() { expect(t, 201, "PUT", url, "一") })
	if first.status != 200 || first.etag == "" || first.applied != "wait=30" {
		t.Fatalf("%+v", first)
	}
	second := during(t, url, "W/"+first.etag, func() { expect(t, 204, "PUT", url, "二") })
	if second.status != 200 || second.etag == first.etag {
		t.Fatalf("%+v", second)
	}
	// 已经有新内容时不等待。
	if got := get(t, url, first.etag, "wait=30"); got.status != 200 || got.elapsed > 2*time.Second {
		t.Fatalf("%+v", got)
	}
	if got := get(t, url, second.etag, "wait=1"); got.status != 304 || got.elapsed < 900*time.Millisecond || got.applied == "" {
		t.Fatalf("超时后应返回没有变化：%+v", got)
	}
	// 没有要求等待的请求和其他文件不受影响。
	for _, prefer := range []string{"", "wait=", "wait=-1", "wait=x"} {
		if got := get(t, url, second.etag, prefer); got.status != 304 || got.applied != "" {
			t.Fatalf("%q：%+v", prefer, got)
		}
	}
	expect(t, 201, "PUT", server.URL+"/a.txt", "x")
	other := get(t, server.URL+"/a.txt", "", "")
	if got := get(t, server.URL+"/a.txt", other.etag, "wait=30"); got.applied != "" || got.elapsed > 2*time.Second {
		t.Fatalf("%+v", got)
	}
}

func Test停止服务时结束等待(t *testing.T) {
	handler, err := New(Config{DataDir: t.TempDir(), Username: user, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	defer handler.Close()
	server := httptest.NewServer(handler)
	defer server.Close()
	url := server.URL + "/clipboard.txt"
	if got := during(t, url, "", handler.StopWaiting); got.status != 404 {
		t.Fatalf("%+v", got)
	}
	if got := get(t, url, "", "wait=30"); got.elapsed > 2*time.Second {
		t.Fatalf("停止后仍在等待：%+v", got)
	}
	if status, _ := send(t, "PUT", url, strings.NewReader("x")); status != 201 {
		t.Fatal(status)
	}
}
