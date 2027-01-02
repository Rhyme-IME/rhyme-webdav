// Package settings 在多台设备之间双向同步万象的输入习惯，例如模糊音和上下文调频。
//
// 每台设备只写自己目录中的一份设置，逐项带有修改时间，合并时取最新的一项。规则与 rhyme-ios 的 SettingsSync 一致。
package settings

import (
	"maps"
)

// Values 是设置项到取值的对应关系。取值统一用文字表示，开关是 true 或 false。
type Values map[string]string

// Item 是一项设置和它的修改时间。
type Item struct {
	Value string `json:"value"`
	// Time 是 Unix 毫秒。0 表示从未修改过的初始值，不上传，也不覆盖其他设备。小于 editTime 的是已上传的初始值。
	Time int64 `json:"time"`
}

// Items 是一台设备的全部设置。
type Items map[string]Item

// editTime 以下的时间不是真正的时间，而是初始值的序号，由首次同步的设备补上。序号大的优先，但都比任何一次真正的修改旧。
const editTime = 1000

// Merge 合并本机和其他设备的设置。
//
// local 是本机现在的取值，state 是上次同步后的结果，两者不同说明用户改过。
// remote 是服务器上各设备的设置，以设备 ID 为键，包含本机上次上传的。device 是本机的设备 ID。
// primary 是首次同步时作为基准的设备，没有指定时为空。accepts 判断本机能否使用其他设备的取值。
// 返回合并结果，以及需要写入本机的部分。
func Merge(local Values, state Items, remote map[string]Items, device, primary string, now int64, accepts func(key, value string) bool) (Items, Values) {
	merged, changes := Items{}, Values{}
	for key, value := range local {
		item, known := state[key]
		switch {
		case known && item.Value != value:
			// 其他设备的时钟可能偏快，本机的新修改仍要排在已知的修改之后。
			item = Item{value, max(now, item.Time+1)}
		case item.Time == 0:
			item = Item{value, initialTime(key, remote, device, primary)}
		}
		source := device
		for name, items := range remote {
			other, ok := items[key]
			if ok && isNewer(other, item, name == primary, source == primary) && accepts(key, other.Value) {
				item, source = other, name
			}
		}
		merged[key] = item
		if item.Value != value {
			changes[key] = item.Value
		}
	}
	return merged, changes
}

// initialTime 返回本机初始值的序号，0 表示不上传，采用服务器上已有的。
//
// 服务器上没有这一项时由本机补上。本机是基准并且第一次上传这一项时，排在其他设备的初始值之后，但不覆盖真正的修改。
func initialTime(key string, remote map[string]Items, device, primary string) int64 {
	var latest int64
	for _, items := range remote {
		latest = max(latest, items[key].Time)
	}
	_, uploaded := remote[device][key]
	if latest == 0 || device == primary && !uploaded && latest < editTime {
		return min(latest+1, editTime-1)
	}
	return 0
}

// isNewer 在时间相同时也有确定的结果，保证各设备得到同样的设置。
//
// 两台设备同时首次同步时，初始值的序号相同，以基准设备为准，其余情况比较取值。
func isNewer(a, b Item, aIsPrimary, bIsPrimary bool) bool {
	switch {
	case a.Time != b.Time:
		return a.Time > b.Time
	case a.Time <= 0:
		return false
	case a.Time < editTime && aIsPrimary != bIsPrimary:
		return aIsPrimary
	}
	return a.Value > b.Value
}

// Published 返回可以上传的部分，不包含从未修改过的初始值。
func (items Items) Published() Items {
	result := maps.Clone(items)
	maps.DeleteFunc(result, func(_ string, item Item) bool { return item.Time <= 0 })
	return result
}
