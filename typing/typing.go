//go:build windows || darwin

// Package typing 判断用户是否正在打字，用来避开合并词库和部署的时机。不记录按了哪个键。
package typing

import "time"

const (
	// Interval 是检查的间隔。
	Interval = 20 * time.Millisecond
	// pause 是开始合并前需要的停顿。合并会清空正在输入的拼音，不能在一个词打到一半时开始。
	pause = 3 * time.Second
	// limit 是等待停顿的最长时间。
	limit = 10 * time.Minute
)

// WaitForPause 等到打字停顿，一直没有停顿时返回 false。
func WaitForPause() bool {
	IsActive()
	start := time.Now()
	last := start
	for time.Since(last) < pause {
		if time.Since(start) > limit {
			return false
		}
		time.Sleep(Interval)
		if IsActive() {
			last = time.Now()
		}
	}
	return true
}
