// window.go 一次查询要哪几份、哪段时间，存着的小时够不够用、还差哪几段。

package hourstats

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
	logmodel "AtlHyper/model_v3/log"
)

const (
	// minWindow 多长的时间范围才由各小时合：短的现查本来就快，合的话头尾现查的占大头
	minWindow = 12 * time.Hour
	// maxLive 没有存下的合计最多多长：再长就整段现查（刚装上、停了很久之后，后台还没备齐时）
	maxLive = 6 * time.Hour
	// maxWindow 相对时间窗的上限，与 Agent 现查时相同
	maxWindow = 30 * 24 * time.Hour
	// anchorStep 「现在」按这么细取整：一页同时来的几个查询落在同一个时刻，差的那几段只查一次
	anchorStep = 10 * time.Second
)

// 存的几份：链路的三份、日志的一份，机器与网址各一份（history.PartMachines、history.PartSites）
const partLogs = "logs"

var traceParts = []string{apm.HourPartServices, apm.HourPartOperations, apm.HourPartCalls}

// schemeOf 这一份现在是哪一版取法
func schemeOf(part string) int {
	switch part {
	case partLogs:
		return logmodel.HourStatsScheme
	case history.PartMachines, history.PartSites:
		return history.Scheme
	}
	return apm.HourStatsScheme
}

// span 一段 [from, to)
type span struct{ from, to time.Time }

func (s span) seconds() int64 { return int64(s.to.Sub(s.from).Seconds()) }

// question 一次能由各小时合出来的查询：哪段时间、要哪几份、怎么合
type question struct {
	span
	parts  []string
	answer func(h *gathered) (any, error)
}

// questionOf 认出能由各小时合出来的查询；认不出、太短、格宽不是整小时的为 nil
func questionOf(req *model.CreateCommandRequest, now time.Time) *question {
	switch req.Action {
	case command.ActionQueryTraces:
		var p command.QueryTracesParams
		if command.ParseParams(req.Params, &p) != nil {
			return nil
		}
		return traceQuestion(p, now)
	case command.ActionQueryLogs:
		var p command.QueryLogsParams
		if command.ParseParams(req.Params, &p) != nil {
			return nil
		}
		return logQuestion(p, now)
	}
	return nil
}

func traceQuestion(p command.QueryTracesParams, now time.Time) *question {
	w, ok := windowOf(p.TimeWindow, now)
	if !ok {
		return nil
	}
	q := &question{span: w, parts: []string{apm.HourPartServices}}
	switch p.Action() {
	case command.TraceListServices:
		q.answer = func(h *gathered) (any, error) { return servicesOf(h, w) }
	case command.TraceServicesSeries:
		step := apm.ListSeriesStep(w.seconds())
		if step%3600 != 0 {
			return nil
		}
		q.answer = func(h *gathered) (any, error) { return servicesSeriesOf(h, w, step) }
	case command.TraceServiceSeries:
		step := int64(p.StepSeconds)
		if step == 0 {
			step = apm.DetailSeriesStep(w.seconds())
		}
		if step%3600 != 0 {
			return nil
		}
		q.answer = func(h *gathered) (any, error) { return serviceSeriesOf(h, w, step, p.Service, p.Scope()) }
	case command.TraceListOperations:
		q.parts = []string{apm.HourPartOperations}
		q.answer = func(h *gathered) (any, error) { return operationsOf(h, w) }
	case command.TraceOperationLatency:
		q.parts = []string{apm.HourPartOperations}
		q.answer = func(h *gathered) (any, error) { return operationLatencyOf(h, p), nil }
	case command.TraceTopology:
		q.parts = []string{apm.HourPartServices, apm.HourPartCalls}
		q.answer = func(h *gathered) (any, error) { return topologyOf(h, w) }
	default:
		return nil
	}
	return q
}

// logQuestion 日志的柱图与分布；按正文搜、按 scope 或链路筛的只能现查
func logQuestion(p command.QueryLogsParams, now time.Time) *question {
	if p.SubAction != command.LogsHistogram || p.Query != "" || p.Scope != "" || p.TraceID != "" || p.SpanID != "" {
		return nil
	}
	w, ok := windowOf(p.TimeWindow, now)
	step := logmodel.HistogramStep(w.seconds())
	if !ok || step%3600 != 0 {
		return nil
	}
	return &question{span: w, parts: []string{partLogs}, answer: func(h *gathered) (any, error) { return histogramOf(h, step, p), nil }}
}

// windowOf 查询的时间窗；没有给时间、起止写法不对、短于 minWindow 时 ok 为假
func windowOf(w command.TimeWindow, now time.Time) (span, bool) {
	var s span
	if w.StartTime != "" && w.EndTime != "" {
		from, err1 := time.Parse(time.RFC3339Nano, w.StartTime)
		to, err2 := time.Parse(time.RFC3339Nano, w.EndTime)
		if err1 != nil || err2 != nil {
			return s, false
		}
		s = span{from.UTC(), to.UTC()}
	} else {
		d := min(w.SinceOr(0), maxWindow)
		to := now.UTC().Truncate(anchorStep)
		s = span{to.Add(-d), to}
	}
	return s, s.to.Sub(s.from) >= minWindow
}

// uncovered 这段时间里没有存下的几段（从早到晚），have 说某个整点存着没有。一个整点都没用上时 ok 为假
func (s span) uncovered(have func(hour int64) bool) (gaps []command.HourRange, ok bool) {
	at := s.from
	for hour := ceilHour(s.from); !hour.Add(time.Hour).After(s.to); hour = hour.Add(time.Hour) {
		if !have(hour.Unix()) {
			continue
		}
		if at.Before(hour) {
			gaps = append(gaps, command.HourRange{From: at, To: hour})
		}
		at, ok = hour.Add(time.Hour), true
	}
	if at.Before(s.to) {
		gaps = append(gaps, command.HourRange{From: at, To: s.to})
	}
	return gaps, ok
}

// affordable 差的几段现查得起
func affordable(gaps []command.HourRange) bool {
	var total time.Duration
	for _, g := range gaps {
		total += g.To.Sub(g.From)
	}
	return len(gaps) <= command.MaxHourRanges && total <= maxLive
}

func ceilHour(t time.Time) time.Time {
	h := t.UTC().Truncate(time.Hour)
	if h.Before(t) {
		h = h.Add(time.Hour)
	}
	return h
}
