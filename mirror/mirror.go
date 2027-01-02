package mirror

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	snapshotSuffix = ".userdb.txt"
	// nameFile 保存设备的显示名称，与服务端的 DeviceNameFile 一致。
	nameFile = "device-name.txt"
)

// Mirror 搬运词库快照。目录结构是 <同步目录>/<installation_id>/<词典名>.userdb.txt。
//
// 词频合并由 librime 完成，完整流程是 Pull、librime 同步、Push。
// 远端只写本机设备目录，其他设备的目录只读。
type Mirror struct {
	Client *Client
	// Remote 是同步目录在 WebDAV 上的路径。
	Remote []string
	// Directory 是本机 Rime 的 sync_dir。
	Directory string
	// Device 是本机的 installation_id。
	Device string
	// StatePath 记录上次同步的状态，用来跳过没有变化的文件。
	StatePath string
	// ExcludedSettings 是本机不同步的万象设置，默认全部同步。
	ExcludedSettings []string
}

type state struct {
	// Target 是状态对应的服务器和目录。更换后旧状态不再适用。
	Target string `json:"target"`
	// Remote 是相对路径到远端版本的对应关系。
	Remote map[string]string `json:"remote"`
	// Uploaded 是本机文件名到上次上传内容摘要的对应关系。
	Uploaded map[string]string `json:"uploaded"`
}

// SplitRemote 把“Rime/sync”形式的目录拆成路径。
func SplitRemote(directory string) ([]string, error) {
	parts := strings.FieldsFunc(directory, func(r rune) bool { return r == '/' })
	if len(parts) == 0 || slices.ContainsFunc(parts, func(name string) bool { return !IsSafeName(name) }) {
		return nil, errors.New("同步目录不能为空，也不能包含隐藏目录或特殊字符")
	}
	return parts, nil
}

// IsSafeName 判断名称能否用作本地文件名。名称来自服务器，Windows 不允许的字符也要排除。
func IsSafeName(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return false
	}
	if strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) }) {
		return false
	}
	return filepath.IsLocal(name)
}

// Pull 下载有变化的词库快照，返回下载的文件数。
//
// 本机目录也会检查：重装系统后可以找回旧词库。
func (m *Mirror) Pull(ctx context.Context) (int, error) {
	if !IsSafeName(m.Device) {
		return 0, fmt.Errorf("installation_id 不能用作目录名：%s", m.Device)
	}
	devices, err := m.Client.List(ctx, m.Remote)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	state := m.load()
	count := 0
	for _, device := range devices {
		if !device.IsDir {
			continue
		}
		// Windows 的文件名不区分大小写，仅大小写不同的设备会写进同一个目录。
		if !IsSafeName(device.Name) || (device.Name != m.Device && strings.EqualFold(device.Name, m.Device)) {
			slog.Warn("跳过名称无法在本机使用的设备", "设备", device.Name)
			continue
		}
		files, err := m.Client.List(ctx, m.remotePath(device.Name))
		if err != nil {
			return count, err
		}
		for _, file := range files {
			if file.IsDir || !strings.HasSuffix(file.Name, snapshotSuffix) || !IsSafeName(file.Name) {
				continue
			}
			key := device.Name + "/" + file.Name
			local := filepath.Join(m.Directory, device.Name, file.Name)
			if _, err := os.Stat(local); err == nil && state.Remote[key] == file.Version {
				continue
			}
			data, err := m.Client.Download(ctx, m.remotePath(device.Name, file.Name))
			if err != nil {
				return count, err
			}
			if err := WriteFile(local, data, 0o644); err != nil {
				return count, err
			}
			state.Remote[key] = file.Version
			count++
			// 逐个保存，中断后不必重新下载已完成的文件。
			if err := m.save(state); err != nil {
				return count, err
			}
		}
	}
	return count, nil
}

// Push 上传本机有变化的词库快照，返回上传的文件数。
func (m *Mirror) Push(ctx context.Context) (int, error) {
	if !IsSafeName(m.Device) {
		return 0, fmt.Errorf("installation_id 不能用作目录名：%s", m.Device)
	}
	names, err := m.snapshots()
	if err != nil || len(names) == 0 {
		return 0, err
	}
	own := m.remotePath(m.Device)
	if err := m.makeOwnDirectory(ctx); err != nil {
		return 0, err
	}
	remote, err := m.Client.List(ctx, own)
	if err != nil {
		return 0, err
	}
	state := m.load()
	var uploaded []string
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(m.Directory, m.Device, name))
		if err != nil {
			return len(uploaded), err
		}
		sum := sha256.Sum256(data)
		digest := hex.EncodeToString(sum[:])
		exists := slices.ContainsFunc(remote, func(item Item) bool { return item.Name == name })
		if exists && state.Uploaded[name] == digest {
			continue
		}
		if err := m.Client.Upload(ctx, m.remotePath(m.Device, name), data); err != nil {
			return len(uploaded), err
		}
		state.Uploaded[name] = digest
		uploaded = append(uploaded, name)
	}
	if len(uploaded) == 0 {
		return 0, nil
	}
	// 记录上传后的远端版本，下次拉取时不再下载自己的文件。
	if remote, err = m.Client.List(ctx, own); err != nil {
		return len(uploaded), err
	}
	for _, item := range remote {
		if slices.Contains(uploaded, item.Name) {
			state.Remote[m.Device+"/"+item.Name] = item.Version
		}
	}
	return len(uploaded), m.save(state)
}

func (m *Mirror) makeOwnDirectory(ctx context.Context) error {
	own := m.remotePath(m.Device)
	for depth := range own {
		if err := m.Client.MakeDirectory(ctx, own[:depth+1]); err != nil {
			return err
		}
	}
	return nil
}

// Name 返回本机的显示名称，没有设置时为空。名称也可以在服务端的网页中修改。
func (m *Mirror) Name(ctx context.Context) (string, error) {
	data, err := m.Client.Download(ctx, m.remotePath(m.Device, nameFile))
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return strings.TrimSpace(string(data)), err
}

// SetName 修改本机的显示名称，不影响目录名。
func (m *Mirror) SetName(ctx context.Context, name string) error {
	if !IsSafeName(m.Device) {
		return fmt.Errorf("installation_id 不能用作目录名：%s", m.Device)
	}
	if err := m.makeOwnDirectory(ctx); err != nil {
		return err
	}
	return m.Client.Upload(ctx, m.remotePath(m.Device, nameFile), []byte(name))
}

// snapshots 返回本机设备目录中的词库快照文件名。
func (m *Mirror) snapshots() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(m.Directory, m.Device))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), snapshotSuffix) && IsSafeName(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names, err
}

func (m *Mirror) remotePath(names ...string) []string {
	return append(slices.Clone(m.Remote), names...)
}

func (m *Mirror) target() string {
	return m.Client.url(m.remotePath(m.Device), true).String() + " " + m.Directory
}

func (m *Mirror) load() state {
	empty := state{Target: m.target(), Remote: map[string]string{}, Uploaded: map[string]string{}}
	data, err := os.ReadFile(m.StatePath)
	if err != nil {
		return empty
	}
	var saved state
	if json.Unmarshal(data, &saved) != nil || saved.Target != empty.Target || saved.Remote == nil || saved.Uploaded == nil {
		return empty
	}
	return saved
}

func (m *Mirror) save(value state) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return WriteFile(m.StatePath, data, 0o600)
}

// WriteFile 写完整个文件后再替换旧文件，中断时不会留下半份内容。
func WriteFile(path string, data []byte, mode fs.FileMode) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, ".rime-sync-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err := errors.Join(err, file.Chmod(mode), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
