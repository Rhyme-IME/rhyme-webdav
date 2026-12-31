package main

import (
	"time"

	"golang.org/x/sys/windows"
)

const (
	typingInterval = 20 * time.Millisecond
	// typingPause 是开始合并前需要的停顿。合并会清空正在输入的拼音，不能在一个词打到一半时开始。
	typingPause = 3 * time.Second
	// typingWait 是等待停顿的最长时间。
	typingWait = 10 * time.Minute
)

var getAsyncKeyState = windows.NewLazySystemDLL("user32.dll").NewProc("GetAsyncKeyState")

// isTyping 判断上次调用之后是否按过字母键。只用于决定是否中断，不记录按了哪个键。
// 鼠标、方向键和 Ctrl+C 一类快捷键不需要输入法，不算打字。
func isTyping() bool {
	pressed := false
	for key := 'A'; key <= 'Z'; key++ {
		// 每个键都要查询一遍，才能清除“上次查询后按过”的标记。
		state, _, _ := getAsyncKeyState.Call(uintptr(key))
		pressed = pressed || state&0x8001 != 0
	}
	if !pressed {
		return false
	}
	for _, modifier := range []uintptr{windows.VK_CONTROL, windows.VK_MENU, windows.VK_LWIN, windows.VK_RWIN} {
		if state, _, _ := getAsyncKeyState.Call(modifier); state&0x8000 != 0 {
			return false
		}
	}
	return true
}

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
