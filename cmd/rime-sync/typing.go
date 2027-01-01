//go:build windows || darwin

package main

import "time"

const (
	typingInterval = 20 * time.Millisecond
	// typingPause 是开始合并前需要的停顿。合并会清空正在输入的拼音，不能在一个词打到一半时开始。
	typingPause = 3 * time.Second
	// typingWait 是等待停顿的最长时间。
	typingWait = 10 * time.Minute
)

// waitForPause 等到打字停顿，一直没有停顿时返回 false。
func waitForPause() bool {
	isTyping()
	start := time.Now()
	last := start
	for time.Since(last) < typingPause {
		if time.Since(start) > typingWait {
			return false
		}
		time.Sleep(typingInterval)
		if isTyping() {
			last = time.Now()
		}
	}
	return true
}
