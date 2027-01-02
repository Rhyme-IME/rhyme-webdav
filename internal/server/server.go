// Package server 提供 Rime 词库同步所需的最小 WebDAV 服务。
package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/webdav"
)

const (
	// HealthPath 不需要登录。以点开头的路径不对外开放，所以不会与用户文件冲突。
	HealthPath = "/.healthz"

	filesDir = "files"
	tempDir  = "tmp"
	maxBody  = 256 << 20
)

// Config 是服务的全部设置。
type Config struct {
	DataDir string
	// Username 和 Password 是部署时设置的账号，在网页中修改后不再使用，见 loadAccount。
	Username string
	Password string
	// FailureDelay 是登录失败后的等待时间，用来减慢密码猜测。
	FailureDelay time.Duration
	// UI 是网页界面的静态文件。
	UI fs.FS
}

// Handler 处理 WebDAV 和网页界面的请求，用完后需要关闭。
type Handler struct {
	config Config
	root   *os.Root
	dav    *webdav.Handler
	ui     *ui
	// clipboard 通知等待剪贴板更新的请求。
	clipboard broadcast
	backups   *backups
	// primary 让选择基准设备的操作依次进行，两台设备同时首次上传时只记录一台。
	primary sync.Mutex
	account atomic.Pointer[credentials]
}

// New 准备数据目录并返回 HTTP 处理器。
//
// 上传先写入 tmp 再改名到 files，两者必须在同一个文件系统，所以都放在 DataDir 下。
func New(config Config) (_ *Handler, err error) {
	if config.Username == "" || config.Password == "" {
		return nil, errors.New("用户名和密码不能为空")
	}
	root, err := os.OpenRoot(config.DataDir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			root.Close()
		}
	}()
	// 上次异常退出时可能留下没有传完的文件。
	if err := root.RemoveAll(tempDir); err != nil {
		return nil, err
	}
	for _, dir := range []string{filesDir, tempDir} {
		if err := root.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	handler := &Handler{
		config: config,
		root:   root,
		dav: &webdav.Handler{
			FileSystem: webdav.Dir(filepath.Join(config.DataDir, filesDir)),
			LockSystem: webdav.NewMemLS(),
		},
	}
	account, err := handler.loadAccount()
	if err != nil {
		return nil, err
	}
	handler.account.Store(account)
	if handler.backups, err = newBackups(handler); err != nil {
		return nil, err
	}
	handler.ui = newUI(handler, config.UI)
	// 升级前上传的设置还没有记录基准设备。
	handler.ui.ensurePrimaries()
	return handler, nil
}

// Close 释放数据目录。Windows 上目录被占用时不能删除或移动。
func (h *Handler) Close() error { return h.root.Close() }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == HealthPath {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// WebDAV 客户端不会对目录发 GET，这类请求来自浏览器。相对地址在反向代理的子路径下也有效。
	if r.URL.Path == "/" && r.Method == http.MethodGet {
		w.Header().Set("Location", "."+uiPath)
		w.WriteHeader(http.StatusFound)
		return
	}
	if strings.HasPrefix(r.URL.Path, uiPath) {
		h.ui.http.ServeHTTP(w, r)
		return
	}
	start := time.Now()
	recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	h.serve(recorder, r)
	// 客户端会不断检查剪贴板，正常的检查不写日志。
	if !isClipboard(r) || r.Method != http.MethodGet || recorder.status == http.StatusUnauthorized || recorder.status >= http.StatusInternalServerError {
		slog.Info("请求", "method", r.Method, "path", r.URL.Path, "status", recorder.status,
			"remote", r.RemoteAddr, "ms", time.Since(start).Milliseconds())
	}
	h.ui.record(r, recorder.status)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(r) {
		time.Sleep(h.config.FailureDelay)
		w.Header().Set("WWW-Authenticate", `Basic realm="Rime", charset="UTF-8"`)
		http.Error(w, "需要登录", http.StatusUnauthorized)
		return
	}
	name, ok := cleanPath(r.URL.Path)
	if !ok {
		http.Error(w, "路径无效", http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodPut:
		h.put(w, r, name)
	case http.MethodGet:
		if isClipboard(r) {
			h.waitForClipboard(w, r, name)
		}
		h.dav.ServeHTTP(w, r)
	case http.MethodOptions, http.MethodHead, "PROPFIND", "MKCOL":
		h.dav.ServeHTTP(w, r)
	default:
		// 同步不需要删除和移动。不开放这些操作，客户端出错时也不会丢掉其他设备的词库。删除设备只能在网页中进行。
		w.Header().Set("Allow", "OPTIONS, GET, HEAD, PUT, PROPFIND, MKCOL")
		http.Error(w, "不支持的操作", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) authorized(r *http.Request) bool {
	username, password, ok := r.BasicAuth()
	return h.matches(username, password) && ok
}

func (h *Handler) matches(username, password string) bool {
	return h.account.Load().matches(username, password)
}

// username 返回当前的用户名。
func (h *Handler) username() string { return h.account.Load().username }

// equal 先取摘要再比较，耗时与内容和长度都无关。
func equal(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

// put 写完整个文件后再替换旧文件。
//
// webdav.Handler 会先清空目标文件再写入，手机中途断网会留下半份词库，被其他设备合并。
func (h *Handler) put(w http.ResponseWriter, r *http.Request, name string) {
	if name == "" || strings.HasSuffix(r.URL.Path, "/") {
		http.Error(w, "目标不是文件", http.StatusMethodNotAllowed)
		return
	}
	target := path.Join(filesDir, name)
	if info, err := h.root.Stat(path.Dir(target)); err != nil || !info.IsDir() {
		http.Error(w, "上级目录不存在", http.StatusConflict)
		return
	}
	existing, err := h.root.Stat(target)
	if err == nil && existing.IsDir() {
		http.Error(w, "目标是目录", http.StatusMethodNotAllowed)
		return
	}
	created := err != nil

	if err := h.replace(target, http.MaxBytesReader(w, r.Body, maxBody)); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "文件过大", http.StatusRequestEntityTooLarge)
			return
		}
		slog.Error("写入失败", "path", name, "error", err)
		http.Error(w, "写入失败", http.StatusInternalServerError)
		return
	}
	if isClipboard(r) {
		h.clipboard.send(false)
	}
	if device, file := path.Split(name); file == SettingsFile && device != "" {
		// 设置已经保存，没有记录基准设备不算上传失败，下次上传时会再试。
		if err := h.ensurePrimary(path.Dir(path.Clean(device))); err != nil {
			slog.Error("记录基准设备失败", "path", name, "error", err)
		}
	}
	if created {
		w.WriteHeader(http.StatusCreated)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

// replace 先写临时文件再改名，中断时保留旧文件。
func (h *Handler) replace(target string, body io.Reader) error {
	temp := path.Join(tempDir, rand.Text())
	defer h.root.Remove(temp)
	if err := h.write(temp, body); err != nil {
		return err
	}
	return h.root.Rename(temp, target)
}

func (h *Handler) write(name string, body io.Reader) error {
	file, err := h.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, body)
	return errors.Join(err, func() error {
		if err != nil {
			return nil
		}
		return file.Sync()
	}(), file.Close())
}

// cleanPath 返回不带首尾斜杠的相对路径。隐藏文件、反斜杠和路径穿越一律拒绝。
func cleanPath(raw string) (string, bool) {
	trimmed := strings.Trim(raw, "/")
	if trimmed == "" {
		return "", true
	}
	for part := range strings.SplitSeq(trimmed, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.ContainsAny(part, "\\\x00") {
			return "", false
		}
	}
	return trimmed, true
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
