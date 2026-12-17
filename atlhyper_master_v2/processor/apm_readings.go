// atlhyper_master_v2/processor/apm_readings.go
// 同一份 APM 读数只算一次：服务列表是最近 15 分钟窗口的统计，没有新请求时每轮读到的都是同一批请求
package processor

import "AtlHyper/model_v3/apm"

type apmServiceRef struct{ namespace, name string }

// apmReadings 一个集群每个服务上一次收到的最新服务端 span 时间（只在这个集群的接收锁内用）
type apmReadings struct {
	latest map[apmServiceRef]int64
}

// mark 标出与上一次收到的是同一批请求的行（最新 span 时间没往前走）：照样存、照样给页面，
// 但下游不当新读数。不带时间的行（旧版 Agent）不标，与原来一样每轮都算。
// 只记这一轮出现的服务：窗口里已没有请求的服务忘掉，之后再出现时按新读数算
func (r *apmReadings) mark(rows []apm.APMService) {
	next := make(map[apmServiceRef]int64, len(rows))
	for i := range rows {
		row := &rows[i]
		row.Repeated = false
		if row.LatestSpanUnixNano <= 0 {
			continue
		}
		ref := apmServiceRef{row.Namespace, row.Name}
		last := r.latest[ref]
		row.Repeated = row.LatestSpanUnixNano <= last
		next[ref] = max(last, row.LatestSpanUnixNano)
	}
	r.latest = next
}
