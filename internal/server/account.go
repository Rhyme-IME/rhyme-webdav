package server

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// MinPasswordLength 是密码的最短长度。
	MinPasswordLength = 8

	maxAccountLength = 128
	// accountFile 保存在网页中修改过的账号，与 files 并列，不能通过 WebDAV 访问，也不进入备份。
	accountFile = "account.json"
	// hashIterations 只影响新保存的账号，已有的文件使用其中记录的次数。
	hashIterations = 600_000
)

// credentials 是当前的用户名和密码。修改账号时整个替换，不改动已有的内容。
type credentials struct {
	username string
	// saved 是保存过的密码摘要，使用部署参数中的账号时为 nil。
	saved *savedAccount

	// known 是已知正确的密码的 SHA-256，只在内存中。WebDAV 每次请求都带密码，不能每次都重新计算 PBKDF2。
	known atomic.Pointer[[sha256.Size]byte]
	// mu 让 PBKDF2 依次计算，大量错误的密码最多占用一个处理器核心。
	mu sync.Mutex
}

type savedAccount struct {
	Username   string `json:"username"`
	Salt       []byte `json:"salt"`
	Iterations int    `json:"iterations"`
	Hash       []byte `json:"hash"`
	// Deployed 是保存时部署参数中的账号的摘要。之后部署参数有变化，说明用户要改用新的部署参数。
	Deployed []byte `json:"deployed"`
}

func deployedAccount(config Config) *credentials {
	known := sha256.Sum256([]byte(config.Password))
	current := &credentials{username: config.Username}
	current.known.Store(&known)
	return current
}

func (s *savedAccount) derive(text string) ([]byte, error) {
	return pbkdf2.Key(sha256.New, text, s.Salt, s.Iterations, sha256.Size)
}

// deployedText 把部署参数中的账号合并成一段文字，用来计算摘要。
func deployedText(config Config) string { return config.Username + "\x00" + config.Password }

// loadAccount 读取在网页中修改过的账号。没有修改过，或修改之后部署参数有变化时，使用部署参数中的账号。
func (h *Handler) loadAccount() (*credentials, error) {
	data, err := h.root.ReadFile(accountFile)
	if errors.Is(err, fs.ErrNotExist) {
		return deployedAccount(h.config), nil
	}
	if err != nil {
		return nil, err
	}
	var saved savedAccount
	if json.Unmarshal(data, &saved) != nil || saved.Username == "" || len(saved.Salt) == 0 || saved.Iterations < 1 || len(saved.Hash) != sha256.Size {
		// 不能退回部署参数中的账号，否则已经停用的密码会重新生效。
		return nil, fmt.Errorf("无法识别 %s，删除后恢复为部署时设置的账号", accountFile)
	}
	deployed, err := saved.derive(deployedText(h.config))
	if err != nil {
		return nil, err
	}
	if !equal(string(deployed), string(saved.Deployed)) {
		slog.Info("部署参数中的账号有变化，不再使用网页中修改的账号")
		return deployedAccount(h.config), h.root.Remove(accountFile)
	}
	return &credentials{username: saved.Username, saved: &saved}, nil
}

func (a *credentials) matches(username, password string) bool {
	userOK := equal(username, a.username)
	digest := sha256.Sum256([]byte(password))
	// 已经验证过的密码不等待 mu，有人不断尝试错误的密码时，不影响正常同步。
	isKnown := func() bool {
		known := a.known.Load()
		return known != nil && equal(string(digest[:]), string(known[:]))
	}
	if isKnown() {
		return userOK
	}
	if a.saved == nil || password == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if isKnown() {
		return userOK
	}
	hash, err := a.saved.derive(password)
	if err != nil || !equal(string(hash), string(a.saved.Hash)) {
		return false
	}
	a.known.Store(&digest)
	return userOK
}

// changeAccount 保存新账号并立即生效。
func (h *Handler) changeAccount(username, password string) error {
	saved := savedAccount{Username: username, Salt: make([]byte, 16), Iterations: hashIterations}
	rand.Read(saved.Salt)
	var err error
	if saved.Hash, err = saved.derive(password); err != nil {
		return err
	}
	if saved.Deployed, err = saved.derive(deployedText(h.config)); err != nil {
		return err
	}
	data, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	temp := path.Join(tempDir, rand.Text())
	defer h.root.Remove(temp)
	if err := h.write(temp, strings.NewReader(string(data))); err != nil {
		return err
	}
	if err := h.root.Chmod(temp, 0o600); err != nil {
		return err
	}
	if err := h.root.Rename(temp, accountFile); err != nil {
		return err
	}
	h.account.Store(&credentials{username: username, saved: &saved})
	slog.Info("已在网页中修改账号")
	return nil
}

// changeAccount 修改用户名和密码，新密码留空时不变。需要当前密码，之后其他浏览器都要重新登录。
func (u *ui) changeAccount(w http.ResponseWriter, r *http.Request) {
	var form struct{ Username, Current, Password string }
	if !decode(w, r, &form) {
		return
	}
	u.accountMu.Lock()
	defer u.accountMu.Unlock()
	if !u.server.matches(u.server.username(), form.Current) {
		time.Sleep(u.server.config.FailureDelay)
		u.add(r, "denied", "", http.StatusForbidden)
		http.Error(w, "当前密码错误", http.StatusForbidden)
		return
	}
	username, password := strings.TrimSpace(form.Username), form.Password
	if password == "" {
		password = form.Current
	}
	if message := checkAccount(username, form.Password); message != "" {
		http.Error(w, message, http.StatusBadRequest)
		return
	}
	err := u.server.changeAccount(username, password)
	if err == nil {
		u.keepOnlySession(r)
	}
	respond(w, err, "保存失败")
}

// checkAccount 返回账号不能使用的原因，可以使用时为空。password 为空表示不修改。
func checkAccount(username, password string) string {
	switch {
	case username == "":
		return "用户名不能为空"
	case strings.Contains(username, ":"):
		// HTTP 基本认证用冒号分隔用户名和密码。
		return "用户名不能包含冒号"
	case utf8.RuneCountInString(username) > maxAccountLength || utf8.RuneCountInString(password) > maxAccountLength:
		return fmt.Sprintf("用户名和密码不能超过 %d 个字符", maxAccountLength)
	case strings.ContainsFunc(username+password, unicode.IsControl):
		return "用户名和密码不能包含换行等控制字符"
	case password != "" && utf8.RuneCountInString(password) < MinPasswordLength:
		return fmt.Sprintf("新密码至少需要 %d 个字符", MinPasswordLength)
	}
	return ""
}

// keepOnlySession 让当前浏览器以外的登录全部失效。
func (u *ui) keepOnlySession(r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)
	u.mu.Lock()
	defer u.mu.Unlock()
	for token := range u.sessions {
		if err != nil || token != cookie.Value {
			delete(u.sessions, token)
		}
	}
}
