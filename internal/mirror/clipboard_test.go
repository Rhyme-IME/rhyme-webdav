package mirror

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rhyme-IME/rhyme-webdav/internal/server"
)

// computer 是一台正在同步剪贴板的电脑。
type computer struct {
	copied   chan Copied
	received chan string
	results  chan error
	stop     func()
}

func run(t *testing.T, address, state string) *computer {
	t.Helper()
	return runEvery(t, address, state, 20*time.Millisecond)
}

func runEvery(t *testing.T, address, state string, interval time.Duration) *computer {
	t.Helper()
	client, err := NewClient(address, user, password)
	if err != nil {
		t.Fatal(err)
	}
	c := &computer{copied: make(chan Copied), received: make(chan string, 100), results: make(chan error, 1000)}
	done := make(chan struct{})
	clipboard := Clipboard{Client: client, Remote: []string{"同步 目录", "sync"}, StatePath: state}
	go func() {
		defer close(done)
		clipboard.Run(context.Background(), interval, c.copied, func(text string) { c.received <- text }, func(err error) {
			select {
			case c.results <- err:
			default:
			}
		})
	}()
	stopped := false
	c.stop = func() {
		if !stopped {
			stopped = true
			close(c.copied)
			<-done
		}
	}
	t.Cleanup(c.stop)
	return c
}

func (c *computer) expect(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-c.received:
		if got != want {
			t.Fatalf("收到 %q，应为 %q", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("没有收到 %q", want)
	}
}

func (c *computer) expectNothing(t *testing.T) {
	t.Helper()
	select {
	case got := <-c.received:
		t.Fatalf("不应收到 %q", got)
	case <-time.After(200 * time.Millisecond):
	}
}

func statePath(t *testing.T) string { return filepath.Join(t.TempDir(), "clipboard.json") }

func Test剪贴板互传(t *testing.T) {
	address, state := start(t), statePath(t)
	a, b := run(t, address, state), run(t, address, statePath(t))
	a.copied <- Copied{Text: "你好\r\n第二行 👍🏽"}
	b.expect(t, "你好\n第二行 👍🏽")
	b.copied <- Copied{Text: "回复"}
	a.expect(t, "回复")
	a.expectNothing(t)
	b.expectNothing(t)
	if data, _ := os.ReadFile(state); len(data) == 0 || strings.Contains(string(data), "回复") {
		t.Fatal("状态文件不应包含原文", string(data))
	}
}

func Test剪贴板启动时的内容(t *testing.T) {
	address, state := start(t), statePath(t)
	a, b := run(t, address, state), run(t, address, statePath(t))
	a.copied <- Copied{Text: "开启之前复制的", Initial: true}
	b.expectNothing(t)
	a.copied <- Copied{Text: "一"}
	b.expect(t, "一")
	a.stop()
	// 程序没有运行时复制的内容，启动后补传，不会被服务器上的旧内容覆盖。
	a = run(t, address, state)
	a.copied <- Copied{Text: "二", Initial: true}
	b.expect(t, "二")
	a.expectNothing(t)
	a.stop()
	b.copied <- Copied{Text: "三"}
	time.Sleep(100 * time.Millisecond)
	a = run(t, address, state)
	a.copied <- Copied{Text: "二", Initial: true}
	a.expect(t, "三")
}

func Test剪贴板不同步空白和过长的内容(t *testing.T) {
	address := start(t)
	a, b := run(t, address, statePath(t)), run(t, address, statePath(t))
	for _, text := range []string{"", strings.Repeat("a", maxClipboardSize+1)} {
		a.copied <- Copied{Text: text}
	}
	b.expectNothing(t)
	a.copied <- Copied{Text: strings.Repeat("a", maxClipboardSize)}
	b.expect(t, strings.Repeat("a", maxClipboardSize))
}

func Test剪贴板报告连接失败(t *testing.T) {
	a := run(t, "http://127.0.0.1:1", statePath(t))
	a.copied <- Copied{Text: "内容"}
	select {
	case err := <-a.results:
		if err == nil {
			t.Fatal("没有报告错误")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("没有结果")
	}
}

// 检查间隔设为一小时，只有服务器主动通知才能及时收到。
func Test剪贴板实时送达(t *testing.T) {
	address := start(t)
	a, b := runEvery(t, address, statePath(t), time.Hour), runEvery(t, address, statePath(t), time.Hour)
	a.copied <- Copied{Initial: true}
	b.copied <- Copied{Initial: true}
	time.Sleep(200 * time.Millisecond)
	for _, text := range []string{"一", "二", "三"} {
		began := time.Now()
		a.copied <- Copied{Text: text}
		b.expect(t, text)
		t.Logf("送达用时 %v", time.Since(began))
		if time.Since(began) > time.Second {
			t.Fatal("没有实时送达")
		}
		b.copied <- Copied{Text: "回复" + text}
		a.expect(t, "回复"+text)
	}
	a.expectNothing(t)
	b.expectNothing(t)
}

// 旧版服务端和其他 WebDAV 服务会忽略 Prefer，这时按间隔检查，不能连续请求。
func Test剪贴板在不支持等待的服务器上定时检查(t *testing.T) {
	target, _ := url.Parse(start(t))
	proxy := httputil.NewSingleHostReverseProxy(target)
	var requests atomic.Int32
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		r.Header.Del("Prefer")
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(old.Close)
	a := runEvery(t, old.URL, statePath(t), 100*time.Millisecond)
	a.copied <- Copied{Initial: true}
	b := run(t, old.URL, statePath(t))
	b.copied <- Copied{Text: "内容"}
	a.expect(t, "内容")
	b.stop()
	time.Sleep(150 * time.Millisecond)
	requests.Store(0)
	time.Sleep(time.Second)
	if count := requests.Load(); count < 5 || count > 12 {
		t.Fatalf("一秒内请求了 %d 次", count)
	}
}

func Test剪贴板文件被删除后继续等待(t *testing.T) {
	data := t.TempDir()
	handler, err := server.New(server.Config{DataDir: data, Username: user, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { handler.Close() })
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	a, b := runEvery(t, s.URL, statePath(t), time.Hour), runEvery(t, s.URL, statePath(t), time.Hour)
	b.copied <- Copied{Initial: true}
	a.copied <- Copied{Text: "一"}
	b.expect(t, "一")
	time.Sleep(100 * time.Millisecond)
	if err := os.Remove(filepath.Join(data, "files", "同步 目录", "sync", clipboardFile)); err != nil {
		t.Fatal(err)
	}
	// 唤醒等待中的请求，让它们发现文件已经不在。
	client, _ := NewClient(s.URL, user, password)
	if err := client.Upload(context.Background(), []string{clipboardFile}, []byte("x")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	requests.Store(0)
	time.Sleep(500 * time.Millisecond)
	if count := requests.Load(); count > 0 {
		t.Fatalf("文件删除后又请求了 %d 次", count)
	}
	a.copied <- Copied{Text: "二"}
	b.expect(t, "二")
}

func Test剪贴板同步记录(t *testing.T) {
	address := start(t)
	events := make(chan string, 100)
	watch := func(address string) (chan Copied, func()) {
		client, err := NewClient(address, user, password)
		if err != nil {
			t.Fatal(err)
		}
		copied, done := make(chan Copied), make(chan struct{})
		clipboard := Clipboard{Client: client, Remote: []string{"sync"}, StatePath: statePath(t), Log: func(event string, err error) { events <- event }}
		go func() {
			defer close(done)
			clipboard.Run(context.Background(), 20*time.Millisecond, copied, func(string) {}, func(error) {})
		}()
		return copied, func() { close(copied); <-done }
	}
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-events:
			if got != want {
				t.Fatalf("记录为 %q，应为 %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("没有记录 %q", want)
		}
	}
	a, stopA := watch(address)
	a <- Copied{Text: "内容"}
	expect("电脑 → 服务器：已上传")
	_, stopB := watch(address)
	expect("服务器 → 电脑：已取回")
	stopA()
	stopB()
	// 反复重试时相同的错误只记一次，停止时取消的请求不算失败。
	c, stopC := watch("http://127.0.0.1:1")
	c <- Copied{Text: "内容"}
	expect("连接失败")
	time.Sleep(200 * time.Millisecond)
	stopC()
	if len(events) != 0 {
		t.Fatalf("多余的记录 %q", <-events)
	}
}
