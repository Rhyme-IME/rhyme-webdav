package server

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// backupDir 与 files 并列，不能通过 WebDAV 访问。
	backupDir       = "backups"
	backupConfig    = "backup.json"
	backupSuffix    = ".zip"
	backupStamp     = "20060102-150405.000"
	backupInterval  = 24 * time.Hour
	backupCheck     = 10 * time.Minute
	defaultKeep     = 10
	maxKeep         = 100
	kindManual      = "manual"
	kindAutomatic   = "automatic"
	kindBeforeClean = "before-delete"
	kindBeforeBack  = "before-restore"
)

var (
	errNothingToBackUp = errors.New("还没有可以备份的文件")
	errNoBackup        = errors.New("备份不存在")
)

// backups 把 files 中的全部文件压缩成 zip，保留最近几份。不包含剪贴板：其中可能有密码，也没有保留价值。
type backups struct {
	server *Handler

	// mu 让备份、还原和删除设备依次进行。
	mu     sync.Mutex
	config backupSettings
	// failure 是最近一次自动备份失败的原因，成功后清空。
	failure string
}

type backupSettings struct {
	Automatic bool `json:"automatic"`
	// Keep 是保留的份数，减少后到下次备份时才删除多余的。
	Keep int `json:"keep"`
}

type backup struct {
	// ID 是去掉后缀的文件名，由时间和原因组成。
	ID   string    `json:"id"`
	Time time.Time `json:"time"`
	Kind string    `json:"kind"`
	Size int64     `json:"size"`
}

type backupStatus struct {
	backupSettings
	Failure string   `json:"failure"`
	Items   []backup `json:"items"`
}

func newBackups(server *Handler) (*backups, error) {
	if err := server.root.Mkdir(backupDir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	b := &backups{server: server, config: backupSettings{true, defaultKeep}}
	data, err := server.root.ReadFile(backupConfig)
	if errors.Is(err, fs.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	var saved backupSettings
	if json.Unmarshal(data, &saved) != nil || !saved.valid() {
		slog.Warn("无法识别备份设置，使用默认值")
		return b, nil
	}
	b.config = saved
	return b, nil
}

func (s backupSettings) valid() bool { return s.Keep >= 1 && s.Keep <= maxKeep }

// RunBackups 定时自动备份，ctx 取消后返回。
func (h *Handler) RunBackups(ctx context.Context) {
	ticker := time.NewTicker(backupCheck)
	defer ticker.Stop()
	for {
		h.backups.runIfDue(time.Now())
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// runIfDue 在距上次备份满一天、并且文件有变化时备份。没有变化时不重复备份，否则会挤掉较早的版本。
func (b *backups) runIfDue(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.config.Automatic {
		return
	}
	err := func() error {
		items, err := b.list()
		if err != nil {
			return err
		}
		if len(items) > 0 {
			if now.Sub(items[0].Time) < backupInterval {
				return nil
			}
			if changed, err := b.changedSince(items[0].ID); err != nil || !changed {
				return err
			}
		}
		if err := b.create(kindAutomatic, now); err != nil {
			return err
		}
		return b.prune()
	}()
	if errors.Is(err, errNothingToBackUp) {
		err = nil
	}
	b.failure = ""
	if err != nil {
		slog.Error("自动备份失败", "error", err)
		b.failure = err.Error()
	}
}

// list 返回全部备份，新的在前。
func (b *backups) list() ([]backup, error) {
	entries, err := fs.ReadDir(b.server.root.FS(), backupDir)
	if err != nil {
		return nil, err
	}
	items := []backup{}
	for _, entry := range entries {
		id, isZip := strings.CutSuffix(entry.Name(), backupSuffix)
		item, ok := parseBackup(id)
		if !isZip || !ok || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		item.Size = info.Size()
		items = append(items, item)
	}
	slices.SortFunc(items, func(x, y backup) int { return strings.Compare(y.ID, x.ID) })
	return items, nil
}

func parseBackup(id string) (backup, bool) {
	if len(id) <= len(backupStamp)+1 || id[len(backupStamp)] != '-' {
		return backup{}, false
	}
	kind := id[len(backupStamp)+1:]
	stamp, err := time.Parse(backupStamp, id[:len(backupStamp)])
	if err != nil || !slices.Contains([]string{kindManual, kindAutomatic, kindBeforeClean, kindBeforeBack}, kind) {
		return backup{}, false
	}
	return backup{ID: id, Time: stamp, Kind: kind}, true
}

func backupPath(id string) string { return path.Join(backupDir, id+backupSuffix) }

// walk 依次处理需要备份的文件。
func (b *backups) walk(visit func(name string, info fs.FileInfo) error) error {
	files, err := fs.Sub(b.server.root.FS(), filesDir)
	if err != nil {
		return err
	}
	return fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		// 期间文件可能被新上传的版本替换。
		if errors.Is(err, fs.ErrNotExist) && name != "." {
			return nil
		}
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() || path.Base(name) == ClipboardFile {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return visit(name, info)
	})
}

// create 建立一份备份。先写临时文件再改名，中断时不会留下不完整的备份。
func (b *backups) create(kind string, now time.Time) error {
	temp := path.Join(tempDir, rand.Text())
	file, err := b.server.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer b.server.root.Remove(temp)
	archive := zip.NewWriter(file)
	count := 0
	err = b.walk(func(name string, _ fs.FileInfo) error {
		source, err := b.server.root.Open(path.Join(filesDir, name))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer source.Close()
		// 打开之后再读取信息，时间和内容才属于同一个版本。
		info, err := source.Stat()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name, header.Method = name, zip.Deflate
		target, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		count++
		_, err = io.Copy(target, source)
		return err
	})
	if err := errors.Join(err, archive.Close(), file.Sync(), file.Close()); err != nil {
		return err
	}
	if count == 0 {
		return errNothingToBackUp
	}
	for {
		id := now.UTC().Format(backupStamp) + "-" + kind
		if _, err := b.server.root.Stat(backupPath(id)); errors.Is(err, fs.ErrNotExist) {
			slog.Info("已备份", "id", id, "files", count)
			return b.server.root.Rename(temp, backupPath(id))
		}
		now = now.Add(time.Millisecond)
	}
}

// prune 删除超出份数的旧备份。
func (b *backups) prune() error {
	items, err := b.list()
	if err != nil {
		return err
	}
	for _, item := range items[min(len(items), b.config.Keep):] {
		if err := b.server.root.Remove(backupPath(item.ID)); err != nil {
			return err
		}
	}
	return nil
}

func (b *backups) open(id string) (*zip.Reader, io.Closer, error) {
	if _, ok := parseBackup(id); !ok {
		return nil, nil, errNoBackup
	}
	file, err := b.server.root.Open(backupPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, errNoBackup
	}
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	reader, err := zip.NewReader(file, info.Size())
	if err != nil {
		file.Close()
		return nil, nil, fmt.Errorf("备份文件已损坏：%w", err)
	}
	return reader, file, nil
}

// changedSince 比较文件的名称、大小和修改时间，判断备份之后是否有变化。
func (b *backups) changedSince(id string) (bool, error) {
	reader, closer, err := b.open(id)
	if err != nil {
		// 上一份备份无法读取时，更需要重新备份。
		return true, nil
	}
	defer closer.Close()
	type version struct {
		size uint64
		// zip 中的时间精确到秒。
		time int64
	}
	saved := map[string]version{}
	for _, file := range reader.File {
		saved[file.Name] = version{file.UncompressedSize64, file.Modified.Unix()}
	}
	count, changed := 0, false
	err = b.walk(func(name string, info fs.FileInfo) error {
		count++
		old, ok := saved[name]
		changed = changed || !ok || old != version{uint64(info.Size()), info.ModTime().Unix()}
		return nil
	})
	return changed || count != len(saved), err
}

// restore 把备份中的文件写回原处。备份之后新增的文件保留，还原之前先备份现在的内容。
func (b *backups) restore(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	reader, closer, err := b.open(id)
	if err != nil {
		return err
	}
	defer closer.Close()
	// 先完整读一遍，确认没有损坏，再改动现有文件。
	for _, file := range reader.File {
		if name, ok := cleanPath(file.Name); !ok || name != file.Name {
			return errors.New("备份中的文件名无效")
		}
		if err := copyEntry(io.Discard, file); err != nil {
			return fmt.Errorf("备份文件已损坏：%w", err)
		}
	}
	if err := b.create(kindBeforeBack, time.Now()); err != nil && !errors.Is(err, errNothingToBackUp) {
		return err
	}
	for _, file := range reader.File {
		if err := b.restoreFile(file); err != nil {
			return err
		}
	}
	slog.Info("已还原备份", "id", id, "files", len(reader.File))
	return b.prune()
}

func (b *backups) restoreFile(file *zip.File) error {
	root := b.server.root
	target := path.Join(filesDir, file.Name)
	if err := root.MkdirAll(path.Dir(target), 0o755); err != nil {
		return err
	}
	content, err := file.Open()
	if err != nil {
		return err
	}
	defer content.Close()
	temp := path.Join(tempDir, rand.Text())
	defer root.Remove(temp)
	if err := b.server.write(temp, content); err != nil {
		return err
	}
	if err := root.Chtimes(temp, file.Modified, file.Modified); err != nil {
		return err
	}
	return root.Rename(temp, target)
}

func copyEntry(target io.Writer, file *zip.File) error {
	content, err := file.Open()
	if err != nil {
		return err
	}
	defer content.Close()
	_, err = io.Copy(target, content)
	return err
}

// deleteDevice 备份后删除设备目录中的文件。子目录保留：同步目录里直接放有词库时，它也会显示成一台设备。
func (b *backups) deleteDevice(folder string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.create(kindBeforeClean, time.Now()); err != nil {
		return fmt.Errorf("备份失败，没有删除：%w", err)
	}
	root, target := b.server.root, path.Join(filesDir, folder)
	entries, err := fs.ReadDir(root.FS(), target)
	if err != nil {
		return err
	}
	isEmpty := true
	for _, entry := range entries {
		// 剪贴板和基准设备的记录由各设备共用，不属于这台设备。
		if entry.IsDir() || entry.Name() == ClipboardFile || entry.Name() == PrimaryFile {
			isEmpty = false
			continue
		}
		if err := root.Remove(path.Join(target, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if isEmpty {
		// 设备正在上传时目录不为空，下次同步会补全，不算失败。
		if err := root.Remove(target); err != nil {
			slog.Warn("没有删除设备目录", "path", folder, "error", err)
		}
	}
	slog.Info("已删除设备", "path", folder)
	return b.prune()
}

func (b *backups) status() (backupStatus, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	items, err := b.list()
	return backupStatus{b.config, b.failure, items}, err
}

func (u *ui) createBackup(w http.ResponseWriter, _ *http.Request) {
	b := u.server.backups
	b.mu.Lock()
	err := b.create(kindManual, time.Now())
	if err == nil {
		b.failure = ""
		err = b.prune()
	}
	b.mu.Unlock()
	respond(w, err, "备份失败")
}

func (u *ui) restoreBackup(w http.ResponseWriter, r *http.Request) {
	var form struct{ ID string }
	if !decode(w, r, &form) {
		return
	}
	err := u.server.backups.restore(form.ID)
	if err == nil {
		// 较早的备份中没有基准设备的记录。
		u.ensurePrimaries()
	}
	respond(w, err, "还原失败")
}

func (u *ui) configureBackups(w http.ResponseWriter, r *http.Request) {
	var form backupSettings
	if !decode(w, r, &form) {
		return
	}
	if !form.valid() {
		http.Error(w, fmt.Sprintf("保留份数需要在 1 到 %d 之间", maxKeep), http.StatusBadRequest)
		return
	}
	data, err := json.Marshal(form)
	if err == nil {
		b := u.server.backups
		b.mu.Lock()
		if err = u.server.replace(backupConfig, strings.NewReader(string(data))); err == nil {
			b.config = form
			if !form.Automatic {
				b.failure = ""
			}
		}
		b.mu.Unlock()
	}
	respond(w, err, "保存失败")
}

func (u *ui) downloadBackup(w http.ResponseWriter, r *http.Request) {
	item, ok := parseBackup(r.URL.Query().Get("id"))
	if !ok {
		respond(w, errNoBackup, "")
		return
	}
	file, err := u.server.root.Open(backupPath(item.ID))
	if err != nil {
		respond(w, errNoBackup, "")
		return
	}
	defer file.Close()
	header := w.Header()
	header.Set("Content-Type", "application/zip")
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Disposition", `attachment; filename="rhyme-`+item.ID+backupSuffix+`"`)
	http.ServeContent(w, r, "", item.Time, file)
}

// deleteDevice 删除一台设备在服务器上的文件。只接受设备列表中的目录。
func (u *ui) deleteDevice(w http.ResponseWriter, r *http.Request) {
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
		err = u.server.backups.deleteDevice(path.Join(form.Directory, form.Device))
	}
	if err == nil {
		// 删除的是基准设备时，改为其余设备中最早上传的一台。
		u.ensurePrimaries()
	}
	respond(w, err, "删除失败")
}

// hasDevice 判断设备是否在设备列表中。
func (u *ui) hasDevice(directory, name string) (bool, error) {
	devices, err := u.devices()
	return slices.ContainsFunc(devices, func(d device) bool { return d.Name == name && d.Directory == directory }), err
}

func decode(w http.ResponseWriter, r *http.Request, form any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(form); err != nil {
		http.Error(w, "请求无效", http.StatusBadRequest)
		return false
	}
	return true
}

// respond 返回操作结果。页面只显示概要，具体原因写入日志。
func respond(w http.ResponseWriter, err error, summary string) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, errNothingToBackUp):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, errNoBackup):
		http.Error(w, err.Error(), http.StatusNotFound)
	default:
		slog.Error(summary, "error", err)
		http.Error(w, summary+"，具体原因见服务日志", http.StatusInternalServerError)
	}
}
