// Package weasel 与小狼毫的服务通信，也用于由它改名而来的输入法。
package weasel

import (
	"encoding/binary"
	"errors"
	"os"
	"os/user"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// 进程间命令，取自小狼毫源码的 WeaselIPC.h，0.14.3 至 0.18.0 相同。
const (
	Echo             = 0x8000 + 1
	StartSession     = 0x8000 + 2
	EndSession       = 0x8000 + 3
	ProcessKey       = 0x8000 + 4
	StartMaintenance = 0x8000 + 9
	EndMaintenance   = 0x8000 + 10
	ClearComposition = 0x8000 + 12
)

// Pipe 是与服务的连接。
type Pipe struct{ *os.File }

// Open 连接当前用户的服务。小狼毫的管道名是 WeaselNamedPipe。
func Open(pipe string) (Pipe, error) {
	current, err := user.Current()
	if err != nil {
		return Pipe{}, err
	}
	name := current.Username[strings.LastIndex(current.Username, `\`)+1:]
	file, err := os.OpenFile(`\\.\pipe\`+name+`\`+pipe, os.O_RDWR, 0)
	if err != nil {
		return Pipe{}, err
	}
	// 按消息读取，一次读完整条回复，剩余内容不会混入下一条。
	mode := uint32(windows.PIPE_READMODE_MESSAGE)
	if err := windows.SetNamedPipeHandleState(windows.Handle(file.Fd()), &mode, nil, nil); err != nil {
		file.Close()
		return Pipe{}, err
	}
	return Pipe{file}, nil
}

// Send 发送一条命令并等待结果。正文是 UTF-16 文本，必须与命令在同一次写入中。
func (p Pipe) Send(command, wParam, lParam uint32, body string) (uint32, error) {
	var message []byte
	for _, value := range []uint32{command, wParam, lParam} {
		message = binary.LittleEndian.AppendUint32(message, value)
	}
	for _, unit := range utf16.Encode([]rune(body)) {
		message = binary.LittleEndian.AppendUint16(message, unit)
	}
	if _, err := p.Write(message); err != nil {
		return 0, err
	}
	// 回复最长 64 KB，开头 4 字节是结果。
	reply := make([]byte, 64*1024)
	n, err := p.Read(reply)
	if err != nil {
		return 0, err
	}
	if n < 4 {
		return 0, errors.New("输入法的回复不完整")
	}
	return binary.LittleEndian.Uint32(reply), nil
}
