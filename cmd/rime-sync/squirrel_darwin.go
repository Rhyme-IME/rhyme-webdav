package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/Rhyme-IME/rhyme-webdav/rime"
	"github.com/Rhyme-IME/rhyme-webdav/typing"
)

const (
	squirrelApp     = "/Library/Input Methods/Squirrel.app"
	squirrelProgram = squirrelApp + "/Contents/MacOS/Squirrel"

	userdbSuffix  = ".userdb"
	squirrelCheck = 200 * time.Millisecond
	// snapshotSettled 是词库文件不再变化多久后视为写完。
	snapshotSettled = time.Second
)

// squirrel 是本机安装的鼠须管。
//
// 鼠须管只接受“同步”和“重新部署”两个通知，不返回结果，所以通过文件的变化判断是否完成。
type squirrel struct{ userDir string }

func findFrontend() (frontend, error) {
	if _, err := os.Stat(squirrelProgram); err != nil {
		return nil, errors.New("没有找到鼠须管，需要先安装")
	}
	// 鼠须管按账户信息取得用户目录，不看环境变量 HOME。
	current, err := user.Current()
	if err != nil {
		return nil, err
	}
	return squirrel{filepath.Join(current.HomeDir, "Library", "Rime")}, nil
}

func (s squirrel) dataDir() string { return s.userDir }

// sync 让鼠须管合并并导出词库。合并在鼠须管进程内进行，不能中途停止，所以只在打字停顿后开始。
func (s squirrel) sync(timeout time.Duration) error {
	stage("wait")
	if !typing.WaitForPause() {
		return errInterrupted
	}
	stage("merge")
	installation, err := rime.ReadInstallation(s.userDir)
	if err != nil {
		return err
	}
	if err := s.start(); err != nil {
		return err
	}
	if err := s.prepare(installation); err != nil {
		return err
	}
	names, err := s.dictionaries()
	if err != nil || len(names) == 0 {
		return err
	}
	directory := filepath.Join(installation.SyncDir, installation.ID)
	began := time.Now()
	if err := s.notify("--sync"); err != nil {
		return err
	}
	previous, changed := "", began
	for time.Since(began) < timeout {
		time.Sleep(squirrelCheck)
		current, ok := exported(directory, names, began)
		if current != previous {
			previous, changed = current, time.Now()
		}
		if ok && time.Since(changed) >= snapshotSettled {
			return nil
		}
	}
	return errors.New("鼠须管没有在规定时间内完成同步")
}

// exported 判断所有词库是否都在 since 之后重新导出，并返回文件状态，用来判断是否还在写入。
func exported(directory string, names []string, since time.Time) (string, bool) {
	var state strings.Builder
	complete := true
	for _, name := range names {
		info, err := os.Stat(filepath.Join(directory, name+userdbSuffix+".txt"))
		if err != nil || info.ModTime().Before(since) {
			complete = false
			continue
		}
		fmt.Fprintln(&state, name, info.Size(), info.ModTime().UnixNano())
	}
	return state.String(), complete
}

// prepare 为其他设备已有的万象词库建立空词库。librime 只合并本机已有的词库，新装的电脑否则收不到。
func (s squirrel) prepare(installation rime.Installation) error {
	for _, name := range []string{"wanxiang", "predict", "en"} {
		found, err := filepath.Glob(filepath.Join(escapeGlob(installation.SyncDir), "*", name+userdbSuffix+".txt"))
		if err != nil {
			return err
		}
		if len(found) == 0 {
			continue
		}
		if err := os.Mkdir(filepath.Join(s.userDir, name+userdbSuffix), 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}

func escapeGlob(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}

func (s squirrel) dictionaries() ([]string, error) {
	entries, err := os.ReadDir(s.userDir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), userdbSuffix)
		if ok && entry.IsDir() && !strings.HasPrefix(name, ".") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// deploy 重新部署并等待完成。没有运行时不需要处理，鼠须管启动时会自己发现修改。
func (s squirrel) deploy(timeout time.Duration) error {
	if !s.isRunning() {
		return nil
	}
	began := time.Now()
	if err := s.notify("--reload"); err != nil {
		return err
	}
	for time.Since(began) < timeout {
		time.Sleep(squirrelCheck)
		if s.lastBuild() >= began.Unix() {
			return nil
		}
	}
	return errors.New("鼠须管没有在规定时间内完成部署")
}

// lastBuild 是上次部署完成的时间，由 librime 写入 user.yaml。
func (s squirrel) lastBuild() int64 {
	data, err := os.ReadFile(filepath.Join(s.userDir, "user.yaml"))
	if err != nil {
		return 0
	}
	var content struct {
		Var struct {
			LastBuild int64 `yaml:"last_build_time"`
		} `yaml:"var"`
	}
	if yaml.Unmarshal(data, &content) != nil {
		return 0
	}
	return content.Var.LastBuild
}

func (s squirrel) isRunning() bool {
	return exec.Command("/usr/bin/pgrep", "-x", "-U", strconv.Itoa(os.Getuid()), "Squirrel").Run() == nil
}

// start 启动鼠须管。没有用过输入法时它不会运行，也就收不到通知。
func (s squirrel) start() error {
	if s.isRunning() {
		return nil
	}
	if err := exec.Command("/usr/bin/open", "-g", squirrelApp).Run(); err != nil {
		return fmt.Errorf("无法启动鼠须管：%w", err)
	}
	for range 50 {
		time.Sleep(squirrelCheck)
		if s.isRunning() {
			// 进程出现后还要完成初始化才会接收通知。
			time.Sleep(3 * time.Second)
			return nil
		}
	}
	return errors.New("鼠须管没有启动")
}

func (s squirrel) notify(action string) error {
	if output, err := exec.Command(squirrelProgram, action).CombinedOutput(); err != nil {
		return fmt.Errorf("无法通知鼠须管：%w %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
