// Package logs 读取同步引擎写下的日志，供桌面程序显示。
package logs

import (
	"bufio"
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Entry 是一条日志。
type Entry struct {
	Time time.Time `json:"time"`
	// Source 是来源，与 Read 的参数相同。
	Source string `json:"source"`
	// Problem 表示警告或错误。
	Problem bool   `json:"problem"`
	Text    string `json:"text"`
}

// Read 读取各来源的日志，从新到旧最多返回 limit 条。sources 是来源到文件路径的对应关系。
func Read(sources map[string]string, limit int) ([]Entry, error) {
	entries := []Entry{}
	// 按固定顺序读取，否则时间相同的日志每次刷新时顺序都可能不同。
	for _, source := range slices.Sorted(maps.Keys(sources)) {
		path := sources[source]
		// 日志过大时会换新文件，旧的一份以 .old 结尾。
		for _, name := range []string{path + ".old", path} {
			file, err := os.Open(name)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			scanner := bufio.NewScanner(file)
			scanner.Buffer(nil, 1<<20)
			for scanner.Scan() {
				if entry, ok := parse(scanner.Text()); ok {
					entry.Source = source
					entries = append(entries, entry)
				}
			}
			file.Close()
			if err := scanner.Err(); err != nil {
				return nil, err
			}
		}
	}
	// 先倒序再稳定排序，时间相同时后写入的排在前面。
	slices.Reverse(entries)
	slices.SortStableFunc(entries, func(a, b Entry) int { return b.Time.Compare(a.Time) })
	return entries[:min(len(entries), limit)], nil
}

// Clear 清空日志。剪贴板同步可能正打开着文件，所以截断而不是删除。
func Clear(paths ...string) error {
	var failures error
	for _, path := range paths {
		if err := os.Remove(path + ".old"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failures = errors.Join(failures, err)
		}
		if err := os.Truncate(path, 0); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failures = errors.Join(failures, err)
		}
	}
	return failures
}

// parse 解析 slog.TextHandler 写下的一行。
func parse(line string) (Entry, bool) {
	var entry Entry
	var message, reason string
	var details []string
	for line = strings.TrimSpace(line); line != ""; line = strings.TrimLeft(line, " ") {
		key, rest, ok := token(line, '=')
		if !ok || !strings.HasPrefix(rest, "=") {
			return Entry{}, false
		}
		value, rest, ok := token(rest[1:], ' ')
		if !ok {
			return Entry{}, false
		}
		line = rest
		switch key {
		case "time":
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				return Entry{}, false
			}
			entry.Time = parsed
		case "level":
			entry.Problem = value != "INFO" && value != "DEBUG"
		case "msg":
			message = value
		case "错误", "原因":
			reason = "：" + value
		default:
			details = append(details, key+" "+value)
		}
	}
	if entry.Time.IsZero() || message == "" {
		return Entry{}, false
	}
	entry.Text = message + reason
	if len(details) > 0 {
		entry.Text += "（" + strings.Join(details, "，") + "）"
	}
	return entry, true
}

// token 取出开头的一段文字，含有特殊字符时 slog 会加上引号。
func token(text string, end byte) (value, rest string, ok bool) {
	if strings.HasPrefix(text, `"`) {
		quoted, err := strconv.QuotedPrefix(text)
		if err != nil {
			return "", "", false
		}
		value, err = strconv.Unquote(quoted)
		return value, text[len(quoted):], err == nil
	}
	index := strings.IndexByte(text, end)
	if index < 0 {
		index = len(text)
	}
	return text[:index], text[index:], true
}
