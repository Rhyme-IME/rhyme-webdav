package server

import (
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// DeviceNameFile 保存用户设置的设备名称，位于设备目录中。电脑端通过 WebDAV 读写同一个文件。
	DeviceNameFile = "device-name.txt"
	// SettingsFile 保存设备的万象设置，位于设备目录中，由各设备的同步程序读写。
	SettingsFile   = "wanxiang-settings.json"
	maxAliasLength = 40
)

// rename 修改设备的显示名称，不改变目录名。名称留空表示恢复为设备 ID。
func (u *ui) rename(w http.ResponseWriter, r *http.Request) {
	if !u.signedIn(r) {
		http.Error(w, "需要登录", http.StatusUnauthorized)
		return
	}
	var form struct{ Directory, Device, Alias string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&form); err != nil {
		http.Error(w, "请求无效", http.StatusBadRequest)
		return
	}
	alias := strings.TrimSpace(form.Alias)
	if utf8.RuneCountInString(alias) > maxAliasLength || strings.ContainsFunc(alias, unicode.IsControl) {
		http.Error(w, "名称不能超过 40 个字符，也不能换行", http.StatusBadRequest)
		return
	}
	folder, ok := cleanPath(form.Directory + "/" + form.Device)
	if !ok || form.Device == "" {
		http.Error(w, "请求无效", http.StatusBadRequest)
		return
	}
	if info, err := u.server.root.Stat(path.Join(filesDir, folder)); err != nil || !info.IsDir() {
		http.Error(w, "设备不存在", http.StatusNotFound)
		return
	}
	if err := u.server.replace(path.Join(filesDir, folder, DeviceNameFile), strings.NewReader(alias)); err != nil {
		slog.Error("保存设备名称失败", "path", folder, "error", err)
		http.Error(w, "保存失败", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readAlias 读取设备名称。文件可以由任意客户端写入，所以限制长度并去掉控制字符。
func readAlias(files fs.FS, folder string) string {
	file, err := files.Open(path.Join(folder, DeviceNameFile))
	if err != nil {
		return ""
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 1<<10))
	if err != nil {
		return ""
	}
	text := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, string(data))))
	return string(text[:min(len(text), maxAliasLength)])
}
