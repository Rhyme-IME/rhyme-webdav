package settings

import (
	"maps"
	"testing"
)

func anything(string, string) bool { return true }

// peer 模拟一台设备：local 是用户看到的设置，state 是上次同步的结果，同时也是服务器上的内容。
type peer struct {
	local   Values
	state   Items
	primary bool
	accepts func(string, string) bool
}

func (p *peer) sync(now int64, others ...*peer) {
	remote := []Items{p.state.Published()}
	for _, other := range others {
		remote = append(remote, other.state.Published())
	}
	accepts := p.accepts
	if accepts == nil {
		accepts = anything
	}
	merged, changes := Merge(p.local, p.state, remote, now, p.primary, accepts)
	maps.Copy(p.local, changes)
	p.state = merged
}

func (p *peer) want(t *testing.T, step, key, value string) {
	t.Helper()
	if p.local[key] != value {
		t.Fatalf("%s：%s 是 %q，应为 %q", step, key, p.local[key], value)
	}
}

func Test首次同步以主设备为准(t *testing.T) {
	windows := &peer{local: Values{"english": "false"}, primary: true}
	mac := &peer{local: Values{"english": "true"}}
	// 其他设备先同步时不能抢先发布自己的初始值。
	mac.sync(100, windows)
	if len(mac.state.Published()) != 0 {
		t.Fatal("发布了初始值", mac.state)
	}
	windows.sync(200, mac)
	windows.want(t, "电脑首次同步", "english", "false")
	mac.sync(300, windows)
	mac.want(t, "取得电脑的设置", "english", "false")
}

func Test双向同步取最后的修改(t *testing.T) {
	windows := &peer{local: Values{"emoji": "false", "model": "true"}, primary: true}
	phone := &peer{local: Values{"emoji": "false", "model": "true"}}
	windows.sync(100, phone)
	phone.sync(110, windows)

	phone.local["emoji"] = "true"
	windows.local["model"] = "false"
	phone.sync(200, windows)
	windows.sync(210, phone)
	phone.sync(220, windows)
	for _, p := range []*peer{windows, phone} {
		p.want(t, "各改一项", "emoji", "true")
		p.want(t, "各改一项", "model", "false")
	}

	windows.local["emoji"], phone.local["emoji"] = "false", "true"
	windows.sync(300, phone)
	phone.sync(310, windows)
	phone.want(t, "没有改动的一方跟随", "emoji", "false")
}

func Test时钟偏快的设备不会一直占先(t *testing.T) {
	fast := &peer{local: Values{"emoji": "false"}, primary: true}
	slow := &peer{local: Values{"emoji": "false"}}
	fast.sync(1, slow)
	fast.local["emoji"] = "true"
	fast.sync(9000, slow)
	slow.sync(100, fast)
	slow.want(t, "取得修改", "emoji", "true")
	slow.local["emoji"] = "false"
	slow.sync(200, fast)
	fast.sync(9001, slow)
	fast.want(t, "时钟慢的设备修改后", "emoji", "false")
}

func Test不支持的取值和设置项(t *testing.T) {
	mac := &peer{local: Values{"context": "reorder", "slash": "true"}, primary: true}
	phone := &peer{local: Values{"context": "reorder"}, accepts: func(_, value string) bool { return value != "post" }}
	mac.sync(100, phone)
	phone.sync(110, mac)
	mac.local["context"] = "post"
	mac.sync(200, phone)
	phone.sync(210, mac)
	phone.want(t, "手机不支持的取值", "context", "reorder")
	if _, ok := phone.state["slash"]; ok {
		t.Fatal("收下了本机没有的设置项")
	}
	mac.sync(220, phone)
	mac.want(t, "手机不应改回电脑的取值", "context", "post")
}

func Test状态丢失后以服务器为准(t *testing.T) {
	windows := &peer{local: Values{"emoji": "false"}, primary: true}
	windows.sync(100)
	windows.local["emoji"] = "true"
	windows.sync(200)
	published := windows.state.Published()
	merged, changes := Merge(Values{"emoji": "false"}, nil, []Items{published}, 300, true, anything)
	if changes["emoji"] != "true" || merged["emoji"] != published["emoji"] {
		t.Fatal(merged, changes)
	}
}
