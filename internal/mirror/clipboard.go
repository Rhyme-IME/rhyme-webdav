package mirror

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// clipboardFile 与服务端的 ClipboardFile 一致。
	clipboardFile = "clipboard.txt"
	// maxClipboardSize 按 UTF-8 字节计算，更长的文字不同步。
	maxClipboardSize = 256 << 10
	clipboardTimeout = 15 * time.Second
	// clipboardWait 是请求服务器等待更新的时间，要短于反向代理常见的 60 秒超时。
	clipboardWait = 45 * time.Second
)

// Clipboard 通过同步目录中的一个文件与其他设备共用剪贴板，只保留最新一条文字。
//
// 两边都有新内容时以本机为准，不覆盖用户刚复制的文字。规则与 rhyme-ios 的 ClipboardSync 一致。
type Clipboard struct {
	Client *Client
	// Remote 是同步目录在 WebDAV 上的路径。
	Remote []string
	// StatePath 记录上次同步的内容摘要，不保存原文。关闭同步时应删除。
	StatePath string
	// Log 收到同步记录，不包含内容。为 nil 时不记录。
	Log func(event string, err error)

	version string
}

// Copied 是本机剪贴板中的文字。
type Copied struct {
	Text string `json:"text"`
	// Initial 表示启动时剪贴板里已有的内容，不一定是新复制的。
	Initial bool `json:"initial"`
}

type clipboardState struct {
	Target string `json:"target"`
	Digest string `json:"digest"`
}

// Run 持续同步，直到 copied 关闭或 ctx 取消。
//
// 服务器支持等待时，其他设备一上传就能收到；不支持时每隔 interval 检查一次。
// receive 收到其他设备的新内容，report 在每次尝试后收到结果。
func (c *Clipboard) Run(ctx context.Context, interval time.Duration, copied <-chan Copied, receive func(string), report func(error)) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_, known := c.load()
	if !known {
		c.save("")
	}
	var pending *string
	// polling 在检查服务器期间不为 nil，abandon 放弃这次检查。
	var polling chan polled
	abandon := func() {}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	retry := func(err error) {
		if errors.Is(err, ErrUnauthorized) {
			// 密码错误时重试没有意义，还会在服务端留下大量登录失败的记录。
			timer.Reset(6 * interval)
		} else {
			timer.Reset(interval)
		}
	}
	failure := ""
	note := func(err error) {
		// 断网时会不断重试，相同的错误只记一次。
		switch {
		case err == nil && failure != "":
			c.log("连接已恢复", nil)
		case err != nil && err.Error() != failure:
			c.log("连接失败", err)
		}
		failure = ""
		if err != nil {
			failure = err.Error()
		}
		report(err)
	}
	// advance 上传本机的新内容，然后开始等待其他设备的。
	advance := func() {
		timer.Stop()
		if pending != nil {
			err := c.upload(ctx, *pending)
			if ctx.Err() != nil {
				return
			}
			note(err)
			if err != nil {
				retry(err)
				return
			}
			pending = nil
			c.log("电脑 → 服务器：已上传", nil)
		}
		result := make(chan polled, 1)
		pollCtx, stop := context.WithCancel(ctx)
		polling, abandon = result, stop
		version := c.version
		go func() {
			defer stop()
			result <- c.poll(pollCtx, version)
		}()
	}
	started := false
	for {
		select {
		case <-ctx.Done():
			return
		case item, ok := <-copied:
			if !ok {
				return
			}
			text := normalize(item.Text)
			saved, _ := c.load()
			hasNew := true
			switch {
			case text == "" || len(text) > maxClipboardSize || !utf8.ValidString(text):
				hasNew = false
				if text != "" {
					c.log("电脑 → 服务器：内容过长或无法识别，没有上传", nil)
				}
			case item.Initial && (!known || digest(text) == saved.Digest):
				// 开启同步之前复制的内容不上传，没有变化的也不用再传。
				hasNew = false
			default:
				pending = &text
			}
			if hasNew && polling != nil {
				// 以本机为准，即使刚好收到了其他设备的内容也丢弃。
				abandon()
				<-polling
				polling = nil
			}
			if hasNew || !started {
				started = true
				advance()
			}
		case <-timer.C:
			started = true
			advance()
		case result := <-polling:
			polling = nil
			if ctx.Err() != nil {
				// 停止时请求被取消，不是连接失败。
				return
			}
			previous := c.version
			if result.err == nil {
				result.err = c.accept(result, receive)
			}
			note(result.err)
			switch {
			case result.err != nil:
				retry(result.err)
			case !result.waits, c.version == previous && result.elapsed < time.Second:
				// 第二种情况是服务器正在停止，或代理改动了请求，没有真正等待。立即再查会陷入死循环。
				timer.Reset(interval)
			default:
				advance()
			}
		}
	}
}

func (c *Clipboard) log(event string, err error) {
	if c.Log != nil {
		c.Log(event, err)
	}
}

// polled 是一次检查的结果。
type polled struct {
	// found 表示服务器返回了内容，没有变化或文件不存在时为 false。
	found   bool
	data    []byte
	version string
	// waits 表示服务器支持等待更新。
	waits   bool
	elapsed time.Duration
	err     error
}

func (c *Clipboard) poll(ctx context.Context, version string) polled {
	ctx, cancel := context.WithTimeout(ctx, clipboardWait+clipboardTimeout)
	defer cancel()
	header := http.Header{"Prefer": {fmt.Sprintf("wait=%d", int(clipboardWait.Seconds()))}}
	if version != "" {
		header.Set("If-None-Match", version)
	}
	began := time.Now()
	data, response, err := c.Client.exchange(ctx, http.MethodGet, c.Client.url(c.path(), false), nil, header, http.StatusOK)
	result := polled{data: data, version: response.Get("ETag"), waits: response.Get("Preference-Applied") != "", elapsed: time.Since(began)}
	switch {
	case errors.Is(err, errNotModified):
		result.version = version
	case errors.Is(err, ErrNotFound):
		// 文件可能被手工删除，不清空版本的话服务器会认为一直有变化。
		result.version = ""
	case err != nil:
		result.err = err
	default:
		result.found = true
	}
	return result
}

// accept 把其他设备的新内容交给 receive。
func (c *Clipboard) accept(result polled, receive func(string)) error {
	if !result.found {
		c.version = result.version
		return nil
	}
	text := normalize(string(result.data))
	saved, _ := c.load()
	if text != "" && len(text) <= maxClipboardSize && utf8.ValidString(text) && digest(text) != saved.Digest {
		if err := c.save(digest(text)); err != nil {
			return err
		}
		c.log("服务器 → 电脑：已取回", nil)
		receive(text)
	}
	c.version = result.version
	return nil
}

func (c *Clipboard) upload(ctx context.Context, text string) error {
	ctx, cancel := context.WithTimeout(ctx, clipboardTimeout)
	defer cancel()
	path := c.path()
	err := c.Client.Upload(ctx, path, []byte(text))
	if errors.Is(err, ErrNotFound) || errors.Is(err, errConflict) {
		// 还没有设备同步过词库，同步目录不存在。
		for depth := range c.Remote {
			if err := c.Client.MakeDirectory(ctx, c.Remote[:depth+1]); err != nil {
				return err
			}
		}
		err = c.Client.Upload(ctx, path, []byte(text))
	}
	if err != nil {
		return err
	}
	return c.save(digest(text))
}

func (c *Clipboard) path() []string { return append(append([]string(nil), c.Remote...), clipboardFile) }

func (c *Clipboard) target() string { return c.Client.url(c.path(), false).String() }

// load 的第二个返回值表示这个服务器以前同步过。
func (c *Clipboard) load() (clipboardState, bool) {
	var saved clipboardState
	data, err := os.ReadFile(c.StatePath)
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Target != c.target() {
		return clipboardState{}, false
	}
	return saved, true
}

func (c *Clipboard) save(digest string) error {
	data, err := json.Marshal(clipboardState{Target: c.target(), Digest: digest})
	if err != nil {
		return err
	}
	return WriteFile(c.StatePath, data, 0o600)
}

// normalize 统一使用 \n 换行，写入 Windows 剪贴板时再由桌面程序换成 \r\n。
func normalize(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

var (
	errNotModified = errors.New("内容没有变化")
	errConflict    = errors.New("WebDAV 上级目录不存在")
)
