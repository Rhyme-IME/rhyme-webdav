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
	// Time 是 Unix 毫秒。0 表示从未修改过的初始值，不上传，也不覆盖其他设备。
	Time int64 `json:"time"`
}

// Items 是一台设备的全部设置。
type Items map[string]Item

// primaryTime 是主设备初始值的时间。它比其他设备的初始值新，但比任何一次真正的修改旧。
const primaryTime = 1

// Merge 合并本机和其他设备的设置。
//
// local 是本机现在的取值，state 是上次同步后的结果，两者不同说明用户改过。
// primary 表示首次同步时以本机为准。accepts 判断本机能否使用其他设备的取值。
// 返回合并结果，以及需要写入本机的部分。
func Merge(local Values, state Items, remote []Items, now int64, primary bool, accepts func(key, value string) bool) (Items, Values) {
	merged, changes := Items{}, Values{}
	for key, value := range local {
		item, known := state[key]
		switch {
		case !known && primary:
			item = Item{value, primaryTime}
		case !known:
			item = Item{value, 0}
		case item.Value != value:
			// 其他设备的时钟可能偏快，本机的新修改仍要排在已知的修改之后。
			item = Item{value, max(now, item.Time+1)}
		}
		for _, items := range remote {
			other, ok := items[key]
			if ok && isNewer(other, item) && accepts(key, other.Value) {
				item = other
			}
		}
		merged[key] = item
		if item.Value != value {
			changes[key] = item.Value
		}
	}
	return merged, changes
}

// isNewer 在时间相同时比较取值，保证各设备得到同样的结果。
func isNewer(a, b Item) bool {
	return a.Time > b.Time || a.Time == b.Time && a.Time > 0 && a.Value > b.Value
}

// Published 返回可以上传的部分，不包含从未修改过的初始值。
func (items Items) Published() Items {
	result := maps.Clone(items)
	maps.DeleteFunc(result, func(_ string, item Item) bool { return item.Time <= 0 })
	return result
}
