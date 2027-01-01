package server

import (
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// ClipboardFile 保存各设备共用的最新一条剪贴板文字，位于同步目录中。
	ClipboardFile = "clipboard.txt"
	// maxWait 要短于反向代理常见的 60 秒超时。
	maxWait = 50 * time.Second
)

func isClipboard(r *http.Request) bool { return path.Base(r.URL.Path) == ClipboardFile }

// broadcast 在剪贴板更新或服务停止时，唤醒所有等待中的请求。
type broadcast struct {
	mu      sync.Mutex
	changed chan struct{}
	stopped bool
}

// next 返回下一次更新时关闭的通道。服务停止后返回 nil。
func (b *broadcast) next() <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped {
		return nil
	}
	if b.changed == nil {
		b.changed = make(chan struct{})
	}
	return b.changed
}

func (b *broadcast) send(stop bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopped = b.stopped || stop
	if b.changed != nil {
		close(b.changed)
		b.changed = nil
	}
}

// StopWaiting 让等待剪贴板更新的请求立即返回，否则停止服务时要等它们超时。
func (h *Handler) StopWaiting() { h.clipboard.send(true) }

// waitForClipboard 在内容与 If-None-Match 相同时等待更新，最长等待 Prefer: wait=秒数（RFC 7240）。
//
// 文件不存在且没有 If-None-Match 时也会等待。之后按普通的 GET 处理，超时的结果是 304 或 404。
// 客户端靠 Preference-Applied 判断服务器是否支持等待，不支持时改为定时检查。
func (h *Handler) waitForClipboard(w http.ResponseWriter, r *http.Request, name string) {
	text, ok := strings.CutPrefix(r.Header.Get("Prefer"), "wait=")
	seconds, err := strconv.Atoi(text)
	if !ok || err != nil || seconds <= 0 {
		return
	}
	limit := min(time.Duration(min(seconds, 3600))*time.Second, maxWait)
	w.Header().Set("Preference-Applied", fmt.Sprintf("wait=%d", int(limit.Seconds())))
	known := strings.TrimPrefix(r.Header.Get("If-None-Match"), "W/")
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	for {
		// 先取得通道再检查，两者之间的更新不会漏掉。
		changed := h.clipboard.next()
		if changed == nil || h.etag(name) != known {
			return
		}
		select {
		case <-changed:
		case <-timeout.C:
			return
		case <-r.Context().Done():
			return
		}
	}
}

// etag 与 webdav.Handler 返回的 ETag 相同，文件不存在时为空。
func (h *Handler) etag(name string) string {
	info, err := h.root.Stat(path.Join(filesDir, name))
	if err != nil {
		return ""
	}
	return fmt.Sprintf(`"%x%x"`, info.ModTime().UnixNano(), info.Size())
}
