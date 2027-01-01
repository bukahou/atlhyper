package sloview

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// 数据还不满目标窗口（刚装好，或保留期比目标窗口短）：照判，但写明只有多久的数据；太少时不下结论。
// 数据够长的集群不受影响

const (
	// spanSlack 差多少以内仍算满：采样有间隔，长窗口的结果在 Agent 里缓存着，按天删旧数据的边界也不齐
	spanSlack = time.Hour
	// minJudgeSpan 至少有多久的数据才下结论：燃烧率最短的一档就是 1 小时，不满它连「现在烧得快不快」都说不了；
	// 刚装好时应用自己也多半刚启动，头几个 5xx 说明不了平时
	minJudgeSpan = time.Hour
)

// partialSpan 这一档窗口的数据实际有多久；够长、或说不准时 ok = false。
// 窗口开头正好断过一阵的不算：平台最早的数据够久，就不是刚开始收
func partialSpan(otel *cluster.OTelSnapshot, days int) (span time.Duration, ok bool) {
	key, known := slomodel.TargetWindow(days)
	if !known || otel == nil || otel.SLOWindows[key] == nil {
		return 0, false
	}
	cov := otel.SLOWindows[key].Coverage
	if cov == nil || cov.FirstAt == nil || cov.LastAt == nil {
		return 0, false
	}
	if slomodel.IsLongWindow(key) { // 主控合的：中间断过的不算在内
		return cov.Held, cov.Held < slomodel.WindowDuration(key)-slo.FullSpanSlack
	}
	full := slomodel.WindowDuration(key) - spanSlack
	if span = cov.LastAt.Sub(*cov.FirstAt); span >= full {
		return 0, false
	}
	if f := otel.Freshness; f != nil && !f.EarliestAt.IsZero() && cov.LastAt.Sub(f.EarliestAt) >= full {
		return 0, false
	}
	return max(span, 0), true
}

// tooFewToJudge 数据还太少：不到 minJudgeSpan，或请求少到一次失败就能定成没达标
func tooFewToJudge(span time.Duration, cur *model.SLOMetrics, target *model.SLOTargetSpec) bool {
	return span < minJudgeSpan || (cur.BadRequests == 1 && slo.CalculateErrorBudget(cur.TotalRequests, cur.BadRequests, target.Availability).AllowedEvents < 1)
}

// withPartialData 入口判完之后：数据不满目标窗口时写明有多久，太少的把结论收回（读数照给）
func withPartialData(d *model.DomainSLOResponseV2, otel *cluster.OTelSnapshot) {
	span, partial := partialSpan(otel, d.Target.WindowDays)
	if !partial {
		return
	}
	d.PartialData = &model.SLOPartialData{SpanSeconds: int64(span / time.Second)}
	if d.TargetSummary == nil {
		return
	}
	d.Status = statusUnknown
	for i := range d.Services {
		s := &d.Services[i]
		if s.TargetSummary == nil {
			continue
		}
		if tooFewToJudge(span, s.TargetSummary, d.Target) {
			s.Status, s.ErrorBudget, s.Budget = statusUnknown, nil, nil
			continue
		}
		d.Status = worseStatus(d.Status, s.Status)
	}
	d.PartialData.Enough = d.Status != statusUnknown && !tooFewToJudge(span, d.TargetSummary, d.Target)
	if !d.PartialData.Enough {
		d.Status, d.ErrorBudgetRemaining, d.Budget = statusUnknown, nil, nil
	}
}
