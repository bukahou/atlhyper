// atlhyper_master_v2/processor/apm_readings.go
// 同一份 APM 读数只算一次：服务列表是最近 15 分钟窗口的统计，没有新请求时每轮读到的都是同一批请求
package processor

import "AtlHyper/model_v3/apm"

// apmReadings 上一次处理的那份快照里，一个集群每个服务的最新服务端 span 时间、最近一个慢请求的时间与窗口里的失败数（只在这个集群的接收锁内用）
type apmReadings struct {
	latest map[apm.ServiceRef]int64
	slow   map[apm.ServiceRef]int64
	errors map[apm.ServiceRef]int64
}

// mark 标出与上一次处理的是同一批请求的行（最新 span 时间没往前走）：照样存、照样给页面，
// 但下游不当新读数。不带时间的行（旧版 Agent）不标，与原来一样每轮都算。
// 同时标出新读数里窗口失败数比上一次读到的多的行（NewErrors，判据见字段说明），与没有新的慢请求的行（SlowRepeated）。
// 只记这一轮出现的服务：窗口里已没有请求的服务忘掉，之后再出现时按新读数算（失败数按没读到过，不认新的失败）
func (r *apmReadings) mark(rows []apm.APMService) {
	next := make(map[apm.ServiceRef]int64, len(rows))
	nextSlow := make(map[apm.ServiceRef]int64, len(rows))
	nextErrors := make(map[apm.ServiceRef]int64, len(rows))
	for i := range rows {
		row := &rows[i]
		row.Repeated, row.NewErrors, row.SlowRepeated = false, false, false
		ref := row.Ref() // 一行 =（命名空间，服务名，环境）
		if row.LatestSpanUnixNano > 0 {
			last := r.latest[ref]
			row.Repeated = row.LatestSpanUnixNano <= last
			next[ref] = max(last, row.LatestSpanUnixNano)
		}
		if row.LatestSlowUnixNano > 0 {
			last := r.slow[ref]
			row.SlowRepeated = row.LatestSlowUnixNano <= last
			nextSlow[ref] = max(last, row.LatestSlowUnixNano)
		}
		lastErrors, seen := r.errors[ref]
		row.NewErrors = seen && !row.Repeated && row.ErrorCount > lastErrors
		nextErrors[ref] = row.ErrorCount
	}
	r.latest, r.slow, r.errors = next, nextSlow, nextErrors
}
