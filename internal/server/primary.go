package server

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"
)

// PrimaryFile 保存首次同步万象设置时作为基准的设备 ID，位于同步目录中。客户端只读取，由服务端写入。
const PrimaryFile = "wanxiang-primary.txt"

// readPrimary 返回同步目录的基准设备。没有指定，或设备目录已经不存在时返回空。
func (h *Handler) readPrimary(directory string) string {
	file, err := h.root.Open(path.Join(filesDir, directory, PrimaryFile))
	if err != nil {
		return ""
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 1<<10))
	if err != nil {
		return ""
	}
	// 文件可以由任意客户端写入，所以检查是否为设备目录的名称。
	name := strings.TrimSpace(string(data))
	if clean, ok := cleanPath(name); !ok || clean == "" || clean != name || strings.Contains(name, "/") {
		return ""
	}
	if info, err := h.root.Stat(path.Join(filesDir, directory, name)); err != nil || !info.IsDir() {
		return ""
	}
	return name
}

func (h *Handler) writePrimary(directory, device string) error {
	return h.replace(path.Join(filesDir, directory, PrimaryFile), strings.NewReader(device))
}

// ensurePrimary 在没有基准设备时，选择最早上传万象设置的设备。都没有上传过时不指定。
//
// 只知道每份设置最后的更新时间。第一台设备上传时就会记录，所以只有升级前已有多台设备，或基准设备被删除时，才需要按它推断。
func (h *Handler) ensurePrimary(directory string) error {
	h.primary.Lock()
	defer h.primary.Unlock()
	if h.readPrimary(directory) != "" {
		return nil
	}
	folder := path.Join(filesDir, directory)
	entries, err := fs.ReadDir(h.root.FS(), folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var first string
	var earliest time.Time
	for _, entry := range entries {
		info, err := h.root.Stat(path.Join(folder, entry.Name(), SettingsFile))
		if !entry.IsDir() || err != nil || !info.Mode().IsRegular() {
			continue
		}
		if first == "" || info.ModTime().Before(earliest) {
			first, earliest = entry.Name(), info.ModTime()
		}
	}
	if first == "" {
		return nil
	}
	slog.Info("已选择首次同步的基准设备", "path", path.Join(directory, first))
	return h.writePrimary(directory, first)
}

// ensurePrimaries 检查所有同步目录。没有记录不影响其他功能，所以失败时只写日志。
func (u *ui) ensurePrimaries() {
	devices, err := u.devices()
	for _, device := range devices {
		err = errors.Join(err, u.server.ensurePrimary(device.Directory))
	}
	if err != nil {
		slog.Error("选择基准设备失败", "error", err)
	}
}

// setPrimary 指定首次同步时以哪台设备为准。设备可以还没有上传过万象设置。
func (u *ui) setPrimary(w http.ResponseWriter, r *http.Request) {
	var form struct{ Directory, Device string }
	if !decode(w, r, &form) {
		return
	}
	ok, err := u.hasDevice(form.Directory, form.Device)
	if err == nil && !ok {
		http.Error(w, "设备不存在", http.StatusNotFound)
		return
	}
	if err == nil {
		u.server.primary.Lock()
		err = u.server.writePrimary(form.Directory, form.Device)
		u.server.primary.Unlock()
	}
	respond(w, err, "保存失败")
}
