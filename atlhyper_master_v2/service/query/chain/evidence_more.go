package chain

import (
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/truncate"
	"AtlHyper/model_v3/apm"
	logmodel "AtlHyper/model_v3/log"
)

// 依赖一环：慢的调用最多列几个；同一时刻的日志最多几条、正文截到多少字、取起点前后多久
const (
	maxSlowCalls    = 3
	MaxOnsetLogs    = 5
	maxLogBodyRunes = 200
	LogsBeforeOnset = time.Minute
	LogsAfterOnset  = 2 * time.Minute
)

// SlowCallsSection 依赖一环：数据库按语句（db 是调用方的语句统计，按「系统:库名」对上这个下游）、服务按接口
// （ops 是各服务的接口统计，traced 是下游在链路里的名字，按这一环的命名空间筛），按 P99 取最慢的几个、带错误率。外部下游没有这类统计，ok 为假
func SlowCallsSection(lane *model.ChainLane, db []apm.DBOperationStats, ops []apm.OperationStats, err error, traced string) (model.EvidenceSection, bool) {
	sec := list(insight.CodeEvidenceSlowCalls)
	if lane.Entity.Kind != "database" && lane.Entity.Kind != "service" {
		return sec, false
	}
	if err != nil {
		return withItem(sec, model.ToneWarn, insight.CodeEvidenceQueryFailed, nil), true
	}
	type call struct {
		params map[string]any
		code   string
		p99    float64
		errPct float64
	}
	var calls []call
	if lane.Entity.Kind == "database" {
		for _, s := range db {
			if s.DBSystem+":"+s.DBName == lane.Entity.Name {
				calls = append(calls, call{code: insight.CodeEvidenceDBCall, p99: s.P99Ms, errPct: round1(s.ErrorRate * 100),
					params: map[string]any{"operation": s.Operation, "table": s.Table}})
			}
		}
	} else {
		// 只取这个命名空间里的（两个命名空间里同名的服务各算各的；旧版 Agent 的行不带命名空间，按服务名认）
		for _, o := range apm.OperationsOf(ops, traced, apm.ServiceScope{Namespace: lane.Entity.Namespace}) {
			calls = append(calls, call{code: insight.CodeEvidenceOpCall, p99: o.P99Ms, errPct: round1((1 - o.SuccessRate) * 100),
				params: map[string]any{"operation": o.OperationName}})
		}
	}
	if len(calls) == 0 {
		return withItem(sec, model.ToneOK, insight.CodeEvidenceNoData, nil), true
	}
	sort.SliceStable(calls, func(i, j int) bool { return calls[i].p99 > calls[j].p99 })
	for i, c := range calls {
		if i == maxSlowCalls {
			break
		}
		c.params["p99Ms"], c.params["errorPct"] = c.p99, c.errPct
		tone := model.ToneOK
		if c.errPct > 0 {
			tone = model.ToneWarn
		}
		sec = withItem(sec, tone, c.code, c.params)
	}
	return sec, true
}

// LogsSection 依赖一环：调用方服务在这起事件最早出问题前后的日志（新的在前）。日志正文属内容级，要 logs.read
func LogsSection(logs []logmodel.Entry, err error, allowed bool) model.EvidenceSection {
	if !allowed {
		return locked(model.EvidenceKindList, insight.CodeEvidenceLogsAtOnset, model.EvidencePermLogs)
	}
	sec := list(insight.CodeEvidenceLogsAtOnset)
	switch {
	case err != nil:
		return withItem(sec, model.ToneWarn, insight.CodeEvidenceQueryFailed, nil)
	case len(logs) == 0:
		return withItem(sec, model.ToneOK, insight.CodeEvidenceNoData, nil)
	}
	for i, l := range logs {
		if i == MaxOnsetLogs {
			break
		}
		tone := model.ToneOK
		switch logmodel.LevelOf(l.Severity) { // 什么算错误 / 警告：model_v3/log 的级别类别表（与 Agent 的计数、筛选同一份）
		case logmodel.LevelError:
			tone = model.ToneCrit
		case logmodel.LevelWarn:
			tone = model.ToneWarn
		}
		sub := model.NewPhrase(insight.CodeEvidenceLogAt, map[string]any{"at": l.Timestamp.UTC().Format(time.RFC3339), "level": l.Severity})
		sec.Items = append(sec.Items, model.EvidenceItem{Tone: tone, Text: model.NewPhrase(insight.CodeEvidenceLogLine, map[string]any{"body": truncate.Runes(l.Body, maxLogBodyRunes, "…")}), Sub: &sub})
	}
	return sec
}

// PodKilled 这一环在时间轴里被终止过（有终止的标记）：证据才要取「被终止时的值」
func PodKilled(lane *model.ChainLane) bool {
	for _, m := range lane.Marks {
		if m.Kind == "oom_killed" || m.Kind == "killed" {
			return true
		}
	}
	return false
}

// PodMemorySection Pod 一环：最后一次被终止那一格的内存（times 是故障链的时间轴，view 是这个 Pod 的内存曲线）、
// 实际用量与估算需要多少（item 是容量模块对它所属工作负载的「申请的和实际用的」；没有建议时说明）
func PodMemorySection(lane *model.ChainLane, times []string, view *model.PodSeriesView, viewErr error, item *model.RightsizingItem, itemErr error) model.EvidenceSection {
	sec := list(insight.CodeEvidencePodMemory)
	killAt := -1
	for _, m := range lane.Marks {
		if (m.Kind == "oom_killed" || m.Kind == "killed") && m.Index > killAt {
			killAt = m.Index
		}
	}
	if killAt >= 0 && killAt < len(times) { // 这段时间里被终止过才有「被终止时的值」
		var at *model.PodSeriesPoint
		if view != nil {
			for i := range view.Points {
				if view.Points[i].At == times[killAt] {
					at = &view.Points[i]
				}
			}
		}
		switch {
		case viewErr != nil:
			sec = withItem(sec, model.ToneWarn, insight.CodeEvidenceQueryFailed, nil)
		case at == nil:
			sec = withItem(sec, model.ToneOK, insight.CodeEvidenceMemoryNoSeries, nil)
		default:
			sec = withItem(sec, model.ToneCrit, insight.CodeEvidenceMemoryAtKill, map[string]any{"atKillBytes": at.Max, "at": at.At})
		}
	}
	switch {
	case itemErr != nil:
		return withItem(sec, model.ToneWarn, insight.CodeEvidenceQueryFailed, nil)
	case item == nil:
		return withItem(sec, model.ToneOK, insight.CodeEvidenceMemoryNoEstimate, nil)
	}
	for i, c := range item.Containers {
		if i == maxContainers {
			break
		}
		if c.Memory.P95 != nil && c.Memory.Max != nil {
			sec = withItem(sec, model.ToneOK, insight.CodeEvidenceMemoryUsage, map[string]any{"container": c.Name, "p95Bytes": *c.Memory.P95, "maxBytes": *c.Memory.Max})
		}
	}
	if s := item.Suggestion; s != nil && s.Resource == "memory" {
		sec = withItem(sec, model.ToneWarn, insight.CodeEvidenceMemorySuggest, map[string]any{"container": s.Container, "toBytes": s.To})
	}
	return sec
}

// HardwareSection 节点一环：这个节点要注意的硬件项（与节点页同一份判定）；都正常时说全部通过；没有它的读数时说没有数据
func HardwareSection(node string, h *model.HardwareHealthResponse, err error) model.EvidenceSection {
	sec := list(insight.CodeEvidenceHardware)
	if err != nil {
		return withItem(sec, model.ToneWarn, insight.CodeEvidenceQueryFailed, nil)
	}
	known := false
	if h != nil {
		for _, r := range h.Rows {
			known = known || r.NodeName == node
		}
		for _, i := range h.Issues {
			if i.NodeName != node {
				continue
			}
			tone := model.ToneWarn
			if i.Status == model.HardwareCrit {
				tone = model.ToneCrit
			}
			sec = withItem(sec, tone, insight.CodeNodeHardware, map[string]any{"part": i.Part})
		}
	}
	switch {
	case len(sec.Items) > 0:
		return sec
	case known:
		return withItem(sec, model.ToneOK, insight.CodeNodeHardwareOK, nil)
	}
	return withItem(sec, model.ToneOK, insight.CodeEvidenceNoData, nil)
}
