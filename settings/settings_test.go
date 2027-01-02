package settings

import (
	"maps"
	"testing"
)

func anything(string, string) bool { return true }

// peer 模拟一台设备：local 是用户看到的设置，state 是上次同步的结果，同时也是服务器上的内容。
type peer struct {
	id      string
	local   Values
	state   Items
	accepts func(string, string) bool
}

// sync 同步一次，primary 是服务器上记录的基准设备。
func (p *peer) sync(now int64, primary string, others ...*peer) {
	remote := map[string]Items{}
	for _, device := range append(others, p) {
		if items := device.state.Published(); len(items) > 0 {
			remote[device.id] = items
		}
	}
	accepts := p.accepts
	if accepts == nil {
		accepts = anything
	}
	merged, changes := Merge(p.local, p.state, remote, p.id, primary, now, accepts)
	maps.Copy(p.local, changes)
	p.state = merged
}

func (p *peer) want(t *testing.T, step, key, value string) {
	t.Helper()
	if p.local[key] != value {
		t.Fatalf("%s：%s 是 %q，应为 %q", step, key, p.local[key], value)
	}
}

func Test默认以第一个上传的设备为准(t *testing.T) {
	// 没有网页的普通 WebDAV 服务不记录基准设备，结果相同。
	for _, primary := range []string{"", "mac"} {
		windows := &peer{id: "windows", local: Values{"english": "false"}}
		mac := &peer{id: "mac", local: Values{"english": "true"}}
		mac.sync(100, primary, windows)
		if len(mac.state.Published()) != 1 {
			t.Fatal("没有发布初始值", mac.state)
		}
		windows.sync(200, primary, mac)
		windows.want(t, "采用先上传的设置", "english", "true")
		mac.sync(300, primary, windows)
		mac.want(t, "先上传的设备不变", "english", "true")
	}
}

func Test所选设备首次同步时优先于其他初始值(t *testing.T) {
	windows := &peer{id: "windows", local: Values{"english": "false", "emoji": "false"}}
	mac := &peer{id: "mac", local: Values{"english": "true", "emoji": "true"}}
	mac.sync(5000, "windows", windows)
	mac.local["emoji"], mac.state["emoji"] = "true", Item{"true", 5000}
	windows.sync(6000, "windows", mac)
	windows.want(t, "保留自己的初始值", "english", "false")
	windows.want(t, "不覆盖真正的修改", "emoji", "true")
	mac.sync(7000, "windows", windows)
	mac.want(t, "跟随所选设备", "english", "false")
}

func Test切换基准设备不影响已经同步过的设备(t *testing.T) {
	windows := &peer{id: "windows", local: Values{"english": "false"}}
	mac := &peer{id: "mac", local: Values{"english": "true"}}
	windows.sync(5000, "windows", mac)
	mac.sync(5100, "windows", windows)
	mac.local["english"] = "true"
	mac.sync(5200, "windows", windows)
	// windows 还没有取得 mac 的修改，切换后也不能改回去。
	mac.sync(5300, "windows", windows)
	mac.want(t, "修改仍然有效", "english", "true")
	windows.sync(5400, "windows", mac)
	windows.want(t, "以最后修改的为准", "english", "true")

	// 基准设备重新安装后状态丢失，也采用服务器上的设置。
	windows.local["english"] = "false"
	published := windows.state.Published()
	merged, changes := Merge(windows.local, nil, map[string]Items{"windows": published}, "windows", "windows", 5500, anything)
	if changes["english"] != "true" || merged["english"] != published["english"] {
		t.Fatal(merged, changes)
	}
}

func Test同时首次同步时结果一致(t *testing.T) {
	for primary, want := range map[string]string{"windows": "false", "mac": "true", "": "true"} {
		windows := &peer{id: "windows", local: Values{"english": "false"}}
		mac := &peer{id: "mac", local: Values{"english": "true"}}
		// 两台设备都在对方上传之前读取了服务器。
		windows.sync(5000, primary)
		mac.sync(5000, primary)
		for range 2 {
			windows.sync(5100, primary, mac)
			mac.sync(5100, primary, windows)
		}
		windows.want(t, "基准 "+primary, "english", want)
		mac.want(t, "基准 "+primary, "english", want)
	}
}

func Test双向同步取最后的修改(t *testing.T) {
	windows := &peer{id: "windows", local: Values{"emoji": "false", "model": "true"}}
	phone := &peer{id: "phone", local: Values{"emoji": "false", "model": "true"}}
	windows.sync(10100, "windows", phone)
	phone.sync(10110, "windows", windows)

	phone.local["emoji"] = "true"
	windows.local["model"] = "false"
	phone.sync(10200, "windows", windows)
	windows.sync(10210, "windows", phone)
	phone.sync(10220, "windows", windows)
	for _, p := range []*peer{windows, phone} {
		p.want(t, "各改一项", "emoji", "true")
		p.want(t, "各改一项", "model", "false")
	}

	windows.local["emoji"], phone.local["emoji"] = "false", "true"
	windows.sync(10300, "windows", phone)
	phone.sync(10310, "windows", windows)
	phone.want(t, "没有改动的一方跟随", "emoji", "false")
}

func Test时钟偏快的设备不会一直占先(t *testing.T) {
	fast := &peer{id: "fast", local: Values{"emoji": "false"}}
	slow := &peer{id: "slow", local: Values{"emoji": "false"}}
	fast.sync(10001, "windows", slow)
	fast.local["emoji"] = "true"
	fast.sync(19000, "windows", slow)
	slow.sync(10100, "windows", fast)
	slow.want(t, "取得修改", "emoji", "true")
	slow.local["emoji"] = "false"
	slow.sync(10200, "windows", fast)
	fast.sync(19001, "windows", slow)
	fast.want(t, "时钟慢的设备修改后", "emoji", "false")
}

func Test不支持的取值和设置项(t *testing.T) {
	mac := &peer{id: "mac", local: Values{"context": "reorder", "slash": "true"}}
	phone := &peer{id: "phone", local: Values{"context": "reorder"}, accepts: func(_, value string) bool { return value != "post" }}
	mac.sync(10100, "windows", phone)
	phone.sync(10110, "windows", mac)
	mac.local["context"] = "post"
	mac.sync(10200, "windows", phone)
	phone.sync(10210, "windows", mac)
	phone.want(t, "手机不支持的取值", "context", "reorder")
	if _, ok := phone.state["slash"]; ok {
		t.Fatal("收下了本机没有的设置项")
	}
	mac.sync(10220, "windows", phone)
	mac.want(t, "手机不应改回电脑的取值", "context", "post")
}

func Test状态丢失后以服务器为准(t *testing.T) {
	windows := &peer{id: "windows", local: Values{"emoji": "false"}}
	windows.sync(10100, "windows")
	windows.local["emoji"] = "true"
	windows.sync(10200, "windows")
	published := windows.state.Published()
	merged, changes := Merge(Values{"emoji": "false"}, nil, map[string]Items{"windows": published}, "windows", "windows", 10300, anything)
	if changes["emoji"] != "true" || merged["emoji"] != published["emoji"] {
		t.Fatal(merged, changes)
	}
}
