package main

/*
#cgo LDFLAGS: -framework CoreGraphics
#include <CoreGraphics/CoreGraphics.h>

static double secondsSinceKey(void) {
	return CGEventSourceSecondsSinceLastEventType(kCGEventSourceStateCombinedSessionState, kCGEventKeyDown);
}
*/
import "C"

// isTyping 判断刚刚是否按过键。系统只提供距上次按键的时间，不需要授权，也不知道按了哪个键。
func isTyping() bool {
	return float64(C.secondsSinceKey()) < 2*typingInterval.Seconds()
}
