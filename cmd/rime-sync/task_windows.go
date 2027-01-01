package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/Rhyme-IME/rhyme-webdav/internal/mirror"
)

const taskName = "Rime WebDAV 同步"

// 错过的任务会在开机后补上，使用电池时也会运行。conhost --headless 用来隐藏控制台窗口。
const taskTemplate = `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers><TimeTrigger><Repetition><Interval>PT1H</Interval></Repetition><StartBoundary>%s</StartBoundary></TimeTrigger></Triggers>
  <Principals><Principal id="Author"><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT1H</ExecutionTimeLimit>
  </Settings>
  <Actions Context="Author"><Exec><Command>conhost.exe</Command><Arguments>--headless "%s" sync</Arguments></Exec></Actions>
</Task>`

func installTask(home string) error {
	program, err := os.Executable()
	if err != nil {
		return err
	}
	var escaped bytes.Buffer
	if err := xml.EscapeText(&escaped, []byte(program)); err != nil {
		return err
	}
	text := fmt.Sprintf(taskTemplate, time.Now().Add(time.Hour).Format("2006-01-02T15:04:05"), escaped.String())
	definition := filepath.Join(home, "task.xml")
	if err := mirror.WriteFile(definition, encodeUTF16(text), 0o600); err != nil {
		return err
	}
	defer os.Remove(definition)
	return schtasks("/Create", "/F", "/TN", taskName, "/XML", definition)
}

func hasTask() bool {
	return exec.Command("schtasks.exe", "/Query", "/TN", taskName).Run() == nil
}

func removeTask() error {
	if !hasTask() {
		return nil
	}
	return schtasks("/Delete", "/F", "/TN", taskName)
}

func schtasks(arguments ...string) error {
	output, err := exec.Command("schtasks.exe", arguments...).CombinedOutput()
	if err != nil {
		return errors.Join(err, errors.New(strings.TrimSpace(string(output))))
	}
	return nil
}

// encodeUTF16 返回带 BOM 的 UTF-16 LE，schtasks 只可靠支持这种编码。
func encodeUTF16(text string) []byte {
	var buffer bytes.Buffer
	binary.Write(&buffer, binary.LittleEndian, append([]uint16{0xfeff}, utf16.Encode([]rune(text))...))
	return buffer.Bytes()
}
