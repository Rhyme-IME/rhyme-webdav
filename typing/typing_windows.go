package typing

import "golang.org/x/sys/windows"

var getAsyncKeyState = windows.NewLazySystemDLL("user32.dll").NewProc("GetAsyncKeyState")

// IsActive 判断上次调用之后是否按过字母键。只用于决定是否中断，不记录按了哪个键。
// 鼠标、方向键和 Ctrl+C 一类快捷键不需要输入法，不算打字。
func IsActive() bool {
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
