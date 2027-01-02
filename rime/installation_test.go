package rime

import (
	"os"
	"path/filepath"
	"testing"
)

func Test读取安装信息(t *testing.T) {
	home := t.TempDir()
	custom := filepath.Join(t.TempDir(), "同步")
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(home, "installation.yaml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ReadInstallation(home); err == nil {
		t.Fatal("文件不存在时应报错")
	}
	write("installation_id: \"windows\"\nrime_version: 1.13.1\n")
	if got, err := ReadInstallation(home); err != nil || got != (Installation{"windows", filepath.Join(home, "sync")}) {
		t.Fatal(got, err)
	}
	write("installation_id: windows\nsync_dir: '" + custom + "'\n")
	if got, err := ReadInstallation(home); err != nil || got.SyncDir != custom {
		t.Fatal(got, err)
	}
	write("sync_dir: relative\ninstallation_id: a\n")
	if _, err := ReadInstallation(home); err == nil {
		t.Fatal("应拒绝相对路径")
	}
}
