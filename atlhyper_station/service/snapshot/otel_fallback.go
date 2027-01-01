// OTel 快照的逐信号回退
package snapshot

import "AtlHyper/model/cluster"

// restoreFailedFromPrev 这一轮没查到的几路（failed）换成上一份的，别的不动。
//
// 几路查询各自独立，一路失败不该丢弃别的；没查到的那一路沿用上一次的（带着沿用标记），好过让它空着：
// 这一份会进列表缓存，空着的话主控在整个缓存期里都当成数据还没来。
//
// 按「没查到」补，不按「空着」补：查到了、一行都没有也是结论（没有请求了、采集器不再报了），
// 拿上一份盖住它就会一直停在最后一次有数的样子，而且不标沿用。
//
// Freshness 不回退：它说的是数据有多新，必须是这一轮实测的。预聚合时序由 Concentrator 每轮重算，也不回退。
func restoreFailedFromPrev(fresh, prev *cluster.OTelSnapshot, failed map[string]bool) {
	if fresh == nil || prev == nil {
		return
	}
	for _, list := range otelLists {
		if failed[list.name] {
			list.take(fresh, prev)
		}
	}
}

// reuseLists 列表缓存还没过期：各路原样用缓存里的那一份，沿用标记也照带
func reuseLists(fresh, cached *cluster.OTelSnapshot) {
	for _, list := range otelLists {
		list.take(fresh, cached)
	}
	fresh.StaleSignals = cached.StaleSignals
}
