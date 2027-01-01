package logs

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path string, log func(*slog.Logger)) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	log(slog.New(slog.NewTextHandler(file, nil)))
}

func Test读取并合并日志(t *testing.T) {
	directory := t.TempDir()
	sync, clipboard := filepath.Join(directory, "sync.log"), filepath.Join(directory, "clipboard.log")
	sources := map[string]string{"sync": sync, "clipboard": clipboard}
	if entries, err := Read(sources, 10); err != nil || len(entries) != 0 {
		t.Fatal("没有日志时", entries, err)
	}
	write(t, sync+".old", func(l *slog.Logger) { l.Info("较早的一条") })
	write(t, sync, func(l *slog.Logger) { l.Info("同步完成", "下载", 12, "设置", []string{"a b", "c"}) })
	write(t, clipboard, func(l *slog.Logger) { l.Warn("连接失败", "错误", errors.New("无法连接 \"a=b\"\n第二行")) })
	// 写到一半的行和其他格式不影响显示。
	if err := os.WriteFile(filepath.Join(directory, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	file, _ := os.OpenFile(sync, os.O_APPEND|os.O_WRONLY, 0o600)
	file.WriteString("乱码\ntime=2027-01-01T0")
	file.Close()

	entries, err := Read(sources, 10)
	if err != nil || len(entries) != 3 {
		t.Fatal(entries, err)
	}
	want := []Entry{
		{Source: "clipboard", Problem: true, Text: "连接失败：无法连接 \"a=b\"\n第二行"},
		{Source: "sync", Text: "同步完成（下载 12，设置 [a b c]）"},
		{Source: "sync", Text: "较早的一条"},
	}
	for i, entry := range entries {
		entry.Time = want[i].Time
		if entry != want[i] {
			t.Errorf("第 %d 条是 %+v，应为 %+v", i, entry, want[i])
		}
	}
	if entries, _ := Read(sources, 2); len(entries) != 2 || entries[0].Source != "clipboard" {
		t.Error("数量限制应保留较新的", entries)
	}
}

func Test清空后继续写入(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clipboard.log")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	logger := slog.New(slog.NewTextHandler(file, nil))
	logger.Info("清空前")
	write(t, path+".old", func(l *slog.Logger) { l.Info("更早") })
	if err := Clear(path, path+"-none"); err != nil {
		t.Fatal(err)
	}
	logger.Info("清空后")
	entries, err := Read(map[string]string{"clipboard": path}, 10)
	if err != nil || len(entries) != 1 || entries[0].Text != "清空后" {
		t.Fatal(entries, err)
	}
}
