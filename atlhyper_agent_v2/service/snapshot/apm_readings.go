package snapshot

import "AtlHyper/model_v3/apm"

type apmServiceRef struct{ namespace, name string }

// apmReadingMemory 每个服务上一次进时序时的最新服务端 span 时间。
// 服务列表是最近 15 分钟窗口的统计：没有新请求时每次查到的都是同一批请求，只在第一次进时序
type apmReadingMemory struct {
	latest map[apmServiceRef]int64
}

// newReadings 本轮真查到的服务里，可以当新读数进时序的：最新 span 时间比上次进时序的晚，或不带这个时间。
// 只记本轮出现的服务（窗口里已没有请求的忘掉）
func (m *apmReadingMemory) newReadings(rows []apm.APMService) []apm.APMService {
	next := make(map[apmServiceRef]int64, len(rows))
	fresh := make([]apm.APMService, 0, len(rows))
	for _, row := range rows {
		if row.LatestSpanUnixNano <= 0 {
			fresh = append(fresh, row)
			continue
		}
		ref := apmServiceRef{row.Namespace, row.Name}
		last := m.latest[ref]
		if row.LatestSpanUnixNano > last {
			fresh = append(fresh, row)
		}
		next[ref] = max(last, row.LatestSpanUnixNano)
	}
	m.latest = next
	return fresh
}
