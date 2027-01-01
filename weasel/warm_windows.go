package weasel

import (
	"errors"
	"time"
)

const (
	// warmAnchor 用来固定预热会话的编号。小狼毫自己分配的编号最高位都是 1，不会与它重复。
	warmAnchor   = 0x40000000
	warmTimeout  = 10 * time.Second
	warmAttempts = 3
)

// ErrInUse 表示已有程序抢先建立会话，资源由它加载，不需要预热。
var ErrInUse = errors.New("已有程序在使用输入法")

// WarmUp 让输入法提前加载词库和语言模型，否则部署或合并后第一次打字时才加载，会卡一下。
//
// app 是会话中记录的程序名。开启了 global_ascii 时不能调用：新会话沿用编号最小的会话的中英文状态，
// 保留预热会话会使它总是中文。
func WarmUp(pipe, app string) error {
	done := make(chan error, 1)
	go func() { done <- openWarmSession(pipe, app) }()
	select {
	case err := <-done:
		return err
	case <-time.After(warmTimeout):
		return errors.New("输入法没有响应")
	}
}

// openWarmSession 建立一个输入会话并试打一个字母。
//
// 会话有意不结束：librime 在最后一个会话结束时释放词库。下次合并会清空所有会话，所以最多只有一个。
func openWarmSession(pipeName, app string) error {
	pipe, err := Open("WeaselNamedPipe")
	if err != nil {
		return err
	}
	defer pipe.Close()
	var id uint32
	for range warmAttempts {
		if id, err = startWarmSession(pipe, app); err != nil || id == warmAnchor+1 {
			break
		}
		// 编号不对的会话可能与其他程序的旧编号重复，不能保留。
		if id != 0 {
			if _, err = pipe.Send(EndSession, 0, id, ""); err != nil {
				break
			}
		}
	}
	if err != nil {
		return err
	}
	if id == 0 {
		return errors.New("小狼毫没有建立输入会话")
	}
	if id != warmAnchor+1 {
		// 已有程序抢先建立会话，资源由它加载。
		return ErrInUse
	}
	// 词库按需读入内存，查询一次才算加载。随后清空，不上屏，也不影响词频。
	_, err = pipe.Send(ProcessKey, 'n', id, "")
	_, clearErr := pipe.Send(ClearComposition, 0, id, "")
	return errors.Join(err, clearErr)
}

// startWarmSession 建立会话并返回编号，编号不是 warmAnchor+1 时不能使用。
//
// 合并后编号从头分配，而各程序还记着旧编号，直接建立的会话会被某个程序当成自己的。
// 小狼毫查询编号时会把它记入会话表，新会话的编号是表中最大的加一，所以先查询一次。
// 0.18 在合并后会重新部署，之后保持停用，不处理查询，到建立会话时才恢复，因此第一次得到的编号不对。
func startWarmSession(pipe Pipe, app string) (uint32, error) {
	if _, err := pipe.Send(Echo, 0, warmAnchor, ""); err != nil {
		return 0, err
	}
	// 小狼毫会跳过正文的前 6 个字符，第一行不能省略。类型不是 tsf 时 0.17 会自己显示候选框。
	return pipe.Send(StartSession, 0, 0,
		"action=session\nsession.client_app="+app+"\nsession.client_type=tsf\n.\n")
}
