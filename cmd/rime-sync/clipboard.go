//go:build windows || darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/Rhyme-IME/rhyme-webdav/internal/mirror"
)

// clipboardInterval 是服务器不支持等待更新时的检查间隔。
const clipboardInterval = 5 * time.Second

func clipboardPath(home string) string { return filepath.Join(home, "clipboard.json") }

// clipboardLogPath 是剪贴板同步记录，只有时间、方向和结果。与词库同步分开，避免两个进程同时改名。
func clipboardLogPath(home string) string { return filepath.Join(home, "clipboard.log") }

// copiedLine 是桌面程序写入的一行。Event 是读写剪贴板的结果，不为空时没有内容。
type copiedLine struct {
	mirror.Copied
	Event string `json:"event"`
}

// setClipboard 保存开关。开启和关闭时都删除状态，这样不会上传开启之前复制的内容。
func setClipboard(home string, enabled bool) error {
	config, err := loadConfig(home)
	if err != nil {
		return err
	}
	config.Clipboard = enabled
	if err := config.save(home); err != nil {
		return err
	}
	if err := os.Remove(clipboardPath(home)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// runClipboard 持续同步剪贴板，直到标准输入关闭。剪贴板由桌面程序读写，内容只经过标准输入输出。
//
// 输入每行是 mirror.Copied，输出 {"text"} 表示其他设备的新内容，{"problem"} 表示连接状态，为空时正常。
func runClipboard(home string, input io.Reader) error {
	config, err := loadConfig(home)
	if err != nil {
		return err
	}
	client, remote, err := connect(config)
	if err != nil {
		return err
	}
	// 标准输入关闭后立即放弃正在进行的请求，避免关闭同步后又写入状态。
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	file, err := openLog(clipboardLogPath(home))
	if err != nil {
		return err
	}
	defer file.Close()
	logger := slog.New(slog.NewTextHandler(file, nil))
	logger.Info("开始同步")
	defer logger.Info("停止同步")
	copied := make(chan mirror.Copied)
	go func() {
		defer cancel()
		decoder := json.NewDecoder(input)
		for {
			var item copiedLine
			if decoder.Decode(&item) != nil {
				return
			}
			if item.Event != "" {
				logger.Info(item.Event)
				continue
			}
			select {
			case copied <- item.Copied:
			case <-ctx.Done():
				return
			}
		}
	}()
	problem := "未连接"
	clipboard := mirror.Clipboard{Client: client, Remote: remote, StatePath: clipboardPath(home), Log: func(event string, err error) {
		if err != nil {
			logger.Warn(event, "错误", err)
		} else {
			logger.Info(event)
		}
	}}
	clipboard.Run(ctx, clipboardInterval, copied, func(text string) {
		emit(map[string]string{"text": text})
	}, func(err error) {
		latest := ""
		if err != nil {
			latest = err.Error()
		}
		if latest != problem {
			problem = latest
			emit(map[string]string{"problem": problem})
		}
	})
	return nil
}
