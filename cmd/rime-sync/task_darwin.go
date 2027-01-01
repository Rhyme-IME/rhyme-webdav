package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/Rhyme-IME/rhyme-webdav/internal/mirror"
)

const taskName = "dev.sor85.rime-sync"

// 睡眠期间错过的同步会在唤醒后补上一次。
const taskTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key><array><string>%s</string><string>sync</string></array>
	<key>StartInterval</key><integer>3600</integer>
</dict>
</plist>
`

func taskPath() (string, error) {
	current, err := user.Current()
	if err != nil {
		return "", err
	}
	return filepath.Join(current.HomeDir, "Library", "LaunchAgents", taskName+".plist"), nil
}

func taskDomain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func installTask(string) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	var escaped bytes.Buffer
	if err := xml.EscapeText(&escaped, []byte(program)); err != nil {
		return err
	}
	path, err := taskPath()
	if err != nil {
		return err
	}
	if err := removeTask(); err != nil {
		return err
	}
	if err := mirror.WriteFile(path, fmt.Appendf(nil, taskTemplate, taskName, escaped.String()), 0o644); err != nil {
		return err
	}
	return launchctl("bootstrap", taskDomain(), path)
}

func hasTask() bool {
	return exec.Command("/bin/launchctl", "print", taskDomain()+"/"+taskName).Run() == nil
}

func removeTask() error {
	if hasTask() {
		if err := launchctl("bootout", taskDomain()+"/"+taskName); err != nil {
			return err
		}
	}
	path, err := taskPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func launchctl(arguments ...string) error {
	output, err := exec.Command("/bin/launchctl", arguments...).CombinedOutput()
	if err != nil {
		return errors.Join(err, errors.New(strings.TrimSpace(string(output))))
	}
	return nil
}
