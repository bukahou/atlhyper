package observe

import (
	"time"

	"AtlHyper/model/command"
	logmodel "AtlHyper/model/log"
)

// logsPage 日志列表的一页：Agent 的结果，加上这一页取的哪段时间、下一页从第几条起
type logsPage struct {
	logmodel.QueryResult
	// Window 这一页取的哪段时间（绝对时刻）：页面暂停刷新、往前翻时按它固定住；按链路查、不带时间窗时为 null
	Window *logsWindow `json:"window"`
	// NextOffset 下一页的 offset；没有更早的、或已到 MaxRows 时为 null
	NextOffset *int `json:"nextOffset"`
	// MaxRows 最多往前翻到第几条
	MaxRows int `json:"maxRows"`
}

type logsWindow struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// fieldsOrEmpty 一条日志的字段；站点给的是 null 时换成空的，写进响应是 {}（规格里这两项一定有）
func fieldsOrEmpty(fields map[string]string) map[string]string {
	if fields == nil {
		return map[string]string{}
	}
	return fields
}

// pinLogsWindow 日志列表的时间窗定成绝对的起止：给了起止照用；给了 since（或都没给、默认 logmodel.DefaultWindow）换成「now 往前多久 → now」；
// 按链路查、不带时间窗时不加时间条件（返回 nil）
func pinLogsWindow(p *command.QueryLogsParams, now time.Time) (*logsWindow, string) {
	if p.TraceID != "" && p.Since == "" && p.StartTime == "" && p.EndTime == "" {
		return nil, ""
	}
	return pinWindow(&p.TimeWindow, now)
}

// pinWindow 同上，一定有时间窗的
func pinWindow(p *command.TimeWindow, now time.Time) (*logsWindow, string) {
	if p.StartTime != "" || p.EndTime != "" {
		from, err1 := time.Parse(time.RFC3339Nano, p.StartTime)
		to, err2 := time.Parse(time.RFC3339Nano, p.EndTime)
		if err1 != nil || err2 != nil || to.Before(from) {
			return nil, "start_time / end_time 要成对、是 RFC 3339 时间，且起点不晚于终点"
		}
		p.Since = ""
		return &logsWindow{From: from.UTC(), To: to.UTC()}, ""
	}
	since := p.Since
	if since == "" {
		since = defaultLogsSince()
	}
	m, ok := parseTimeRangeMinutes(since)
	if !ok {
		return nil, "since 格式不合法（如 15m、1h、24h）"
	}
	to := now.UTC().Truncate(time.Millisecond)
	from := to.Add(-time.Duration(m) * time.Minute)
	p.Since, p.StartTime, p.EndTime = "", from.Format(time.RFC3339Nano), to.Format(time.RFC3339Nano)
	return &logsWindow{From: from, To: to}, ""
}
