package server

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Rhyme-IME/rhyme-webdav/settings"
)

const (
	// uiPath 以点开头，不会与用户文件冲突。
	uiPath         = "/.ui/"
	sessionCookie  = "rime_session"
	sessionAge     = 30 * 24 * time.Hour
	snapshotSuffix = ".userdb.txt"
	maxEvents      = 30
)

// ui 是网页界面，可以修改账号和设备名称、选择基准设备、删除设备和管理备份。登录凭据只用于这些接口，不能用来访问 WebDAV。
type ui struct {
	server *Handler
	http   http.Handler
	// accountMu 让修改账号的请求依次进行，后一个请求要用新密码验证。
	accountMu sync.Mutex

	mu       sync.Mutex
	sessions map[string]time.Time
	events   []event
}

type event struct {
	Time   time.Time `json:"time"`
	Kind   string    `json:"kind"`
	Path   string    `json:"path"`
	Remote string    `json:"remote"`
	Status int       `json:"status"`
}

type device struct {
	// Name 是 installation_id，也是目录名。
	Name string `json:"name"`
	// Alias 是用户设置的名称，没有设置时为空。
	Alias string `json:"alias"`
	// Directory 是客户端设置中的“同步目录”。
	Directory string     `json:"directory"`
	Snapshots []snapshot `json:"snapshots"`
	// Settings 是设备上传的万象设置，没有上传时为 nil。
	Settings *deviceSettings `json:"settings"`
	// Primary 表示首次同步万象设置时以这台设备为准。
	Primary bool `json:"primary"`
}

type deviceSettings struct {
	Modified time.Time      `json:"modified"`
	Items    settings.Items `json:"items"`
}

type snapshot struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

func newUI(server *Handler, files fs.FS) *ui {
	u := &ui{server: server, sessions: map[string]time.Time{}, events: []event{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+uiPath+"api/login", u.login)
	mux.HandleFunc("POST "+uiPath+"api/logout", u.logout)
	mux.HandleFunc("POST "+uiPath+"api/rename", u.rename)
	mux.HandleFunc("POST "+uiPath+"api/account", u.signedInOnly(u.changeAccount))
	mux.HandleFunc("POST "+uiPath+"api/delete", u.signedInOnly(u.deleteDevice))
	mux.HandleFunc("POST "+uiPath+"api/primary", u.signedInOnly(u.setPrimary))
	mux.HandleFunc("POST "+uiPath+"api/backup", u.signedInOnly(u.createBackup))
	mux.HandleFunc("POST "+uiPath+"api/backup/restore", u.signedInOnly(u.restoreBackup))
	mux.HandleFunc("POST "+uiPath+"api/backup/settings", u.signedInOnly(u.configureBackups))
	mux.HandleFunc("GET "+uiPath+"api/backup/file", u.signedInOnly(u.downloadBackup))
	mux.HandleFunc("GET "+uiPath+"api/status", u.status)
	mux.HandleFunc("GET "+uiPath+"api/entries", u.entries)
	mux.Handle("GET "+uiPath, http.StripPrefix(uiPath, static(files)))
	u.http = http.NewCrossOriginProtection().Handler(mux)
	return u
}

func static(files fs.FS) http.Handler {
	server := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		// Radix 的滚动区域会插入行内样式。
		header.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		// assets 中的文件名带内容摘要，其他文件更新后名称不变。
		if strings.HasPrefix(r.URL.Path, "assets/") {
			header.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			header.Set("Cache-Control", "no-cache")
		}
		server.ServeHTTP(w, r)
	})
}

func (u *ui) login(w http.ResponseWriter, r *http.Request) {
	var account struct{ Username, Password string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&account); err != nil {
		http.Error(w, "请求无效", http.StatusBadRequest)
		return
	}
	if !u.server.matches(account.Username, account.Password) {
		time.Sleep(u.server.config.FailureDelay)
		u.add(r, "denied", "", http.StatusUnauthorized)
		http.Error(w, "用户名或密码错误", http.StatusUnauthorized)
		return
	}
	token, now := rand.Text(), time.Now()
	u.mu.Lock()
	for old, expires := range u.sessions {
		if now.After(expires) {
			delete(u.sessions, old)
		}
	}
	u.sessions[token] = now.Add(sessionAge)
	u.mu.Unlock()
	setSession(w, r, token, int(sessionAge.Seconds()))
	w.WriteHeader(http.StatusNoContent)
}

func (u *ui) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		u.mu.Lock()
		delete(u.sessions, cookie.Value)
		u.mu.Unlock()
	}
	setSession(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func setSession(w http.ResponseWriter, r *http.Request, token string, age int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, MaxAge: age, HttpOnly: true, SameSite: http.SameSiteStrictMode,
		// 局域网内直接用 HTTP 访问时，带 Secure 的 Cookie 会被浏览器丢弃。
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

func (u *ui) signedIn(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return time.Now().Before(u.sessions[cookie.Value])
}

func (u *ui) signedInOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !u.signedIn(r) {
			http.Error(w, "需要登录", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (u *ui) status(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !u.signedIn(r) {
		http.Error(w, "需要登录", http.StatusUnauthorized)
		return
	}
	devices, err := u.devices()
	if err != nil {
		slog.Error("读取词库列表失败", "error", err)
		http.Error(w, "读取词库列表失败", http.StatusInternalServerError)
		return
	}
	backups, err := u.server.backups.status()
	if err != nil {
		slog.Error("读取备份列表失败", "error", err)
		http.Error(w, "读取备份列表失败", http.StatusInternalServerError)
		return
	}
	u.mu.Lock()
	events := slices.Clone(u.events)
	u.mu.Unlock()
	slices.Reverse(events)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{
		"username": u.server.username(), "devices": devices, "events": events, "backups": backups,
	})
}

// devices 按“<同步目录>/<设备>/<词典>.userdb.txt”查找词库，以及同一目录中的万象设置。同步目录由客户端决定，所以检查全部目录。
func (u *ui) devices() ([]device, error) {
	files, err := fs.Sub(u.server.root.FS(), filesDir)
	if err != nil {
		return nil, err
	}
	devices := []device{}
	err = fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		// 查找期间文件可能被新上传的版本替换。
		if errors.Is(err, fs.ErrNotExist) && name != "." {
			return nil
		}
		if err != nil {
			return err
		}
		folder := path.Dir(name)
		isSettings := path.Base(name) == SettingsFile
		if !entry.Type().IsRegular() || !isSettings && !strings.HasSuffix(name, snapshotSuffix) || folder == "." {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		found := device{Name: path.Base(folder), Snapshots: []snapshot{}, Directory: strings.TrimPrefix(path.Dir(folder), ".")}
		index := slices.IndexFunc(devices, func(d device) bool { return d.Name == found.Name && d.Directory == found.Directory })
		if index < 0 {
			index = len(devices)
			found.Alias = readAlias(files, folder)
			found.Primary = u.server.readPrimary(found.Directory) == found.Name
			devices = append(devices, found)
		}
		if isSettings {
			if items := readSettings(files, name); items != nil {
				devices[index].Settings = &deviceSettings{info.ModTime(), items}
			}
			return nil
		}
		devices[index].Snapshots = append(devices[index].Snapshots, snapshot{
			Name: strings.TrimSuffix(path.Base(name), snapshotSuffix), Size: info.Size(), Modified: info.ModTime(),
		})
		return nil
	})
	return devices, err
}

// readSettings 读取设备上传的万象设置。文件可以由任意客户端写入，所以限制大小，无法识别时返回 nil。
func readSettings(files fs.FS, name string) settings.Items {
	file, err := files.Open(name)
	if err != nil {
		return nil
	}
	defer file.Close()
	var document struct{ Items settings.Items }
	if json.NewDecoder(io.LimitReader(file, 64<<10)).Decode(&document) != nil {
		return nil
	}
	return document.Items
}

// record 记录对用户有意义的 WebDAV 请求。
func (u *ui) record(r *http.Request, status int) {
	switch {
	case path.Base(r.URL.Path) == DeviceNameFile && status < http.StatusBadRequest:
		// 电脑端每次同步都会读取设备名称，记录下来会淹没词库的活动。
	case path.Base(r.URL.Path) == PrimaryFile && status < http.StatusBadRequest:
		// 每次同步万象设置都会读取。
	case path.Base(r.URL.Path) == SettingsFile && r.Method == http.MethodGet && status < http.StatusBadRequest:
		// 每次同步都会读取所有设备的设置，只记录修改。
	case isClipboard(r) && status < http.StatusBadRequest:
		// 客户端会不断检查剪贴板。
	case status == http.StatusUnauthorized:
		// 不少客户端先发一次不带账号的请求，收到 401 后才登录，这不是错误。
		if r.Header.Get("Authorization") != "" {
			u.add(r, "denied", "", status)
		}
	case status == http.StatusNotFound, r.Method == "MKCOL" && status == http.StatusMethodNotAllowed:
		// 首次同步时目录还不存在，以及重复创建目录，都是正常流程。
	case status >= http.StatusBadRequest:
		u.add(r, "failed", r.URL.Path, status)
	case r.Method == http.MethodPut:
		u.add(r, "upload", r.URL.Path, status)
	case r.Method == http.MethodGet:
		u.add(r, "download", r.URL.Path, status)
	}
}

func (u *ui) add(r *http.Request, kind, name string, status int) {
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remote = r.RemoteAddr
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.events) == maxEvents {
		u.events = slices.Delete(u.events, 0, 1)
	}
	u.events = append(u.events, event{time.Now(), kind, strings.Trim(name, "/"), remote, status})
}
