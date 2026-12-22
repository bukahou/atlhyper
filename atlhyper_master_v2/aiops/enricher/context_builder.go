// atlhyper_master_v2/aiops/enricher/context_builder.go
// 将结构化事件数据转换为 LLM 可理解的文本描述
package enricher

import (
	slomodel "AtlHyper/model_v3/slo"
	"fmt"
	"math"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/modeltime"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
)

// 条目上限常量 — 防止超长 Prompt
const (
	MaxTimelineEntries   = 30 // 时间线最多 30 条
	MaxHistoricalEntries = 10 // 历史事件最多 10 条
	MaxEntityEntries     = 50 // 受影响实体最多 50 个
)

// buildSummary 构建事件概要
// 异常时长与恢复观察期分开写：recovery 要观察 48h 才关闭，DurationS 一直累计到当前时刻，
// 曾被模型当成持续时间（18 分钟的异常写成「约 2.4 小时」）。
// 复发过的写明最早什么时候开始、这一轮从什么时候开始（第几段到第几段）、最后一段什么时候开始、各段的起止：
// 只给最早那次时，模型把这一轮之前不久的变更当成「比事件开始晚几个小时」排除掉；只给最后一段时又看不到这一轮第一次变坏之前的变更
func buildSummary(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) string {
	if inc == nil {
		return "事件概要: 无数据"
	}

	return fmt.Sprintf(`事件概要:
  ID: %s
  状态: %s | 严重度: %s
  集群: %s
  %s
  %s
  峰值风险: %s | 复发次数: %d`,
		inc.ID,
		incidentStateText(inc), aiops.SeverityLabel(inc.Severity),
		inc.ClusterID,
		describeStart(inc, timeline),
		describeActivePeriod(inc, timeline),
		peakRiskText(inc), inc.Recurrence,
	)
}

// stamp 交给模型的时刻（modeltime.Stamp）：证据里的时间已在 localized 里换到显示时区，按它自己的时区写、带偏移
func stamp(t time.Time) string { return modeltime.Stamp(t, t.Location()) }

// peakRiskText 峰值风险那一格：条件与自带检测开的事件按严重度定级，风险是换算的常数，不写数
func peakRiskText(inc *database.AIOpsIncident) string {
	if aiops.RiskBasisOf(inc.Source) == aiops.RiskBasisSeverity {
		return "无（这起事件由告警条件或自带检测开立，按严重度定级，没有引擎打分）"
	}
	return riskScore(inc.PeakRisk) + "（0-100）"
}

// incidentStateText 概要里的状态：失联关闭的不写「已恢复」（aiops.ClosedLost）
func incidentStateText(inc *database.AIOpsIncident) string {
	if aiops.ClosedLost(inc.CloseReason) {
		return "因失联关闭"
	}
	return aiops.IncidentStateLabel(inc.State)
}

// lostClosedText 失联关闭的事件交给模型的写法：关闭时刻不是恢复时刻
func lostClosedText(at time.Time) string {
	return fmt.Sprintf("因失联关闭于 %s（主体长时间没有数据：对象已删除或 Agent 断连），实际何时恢复不知道", stamp(at))
}

// describeActivePeriod 「异常持续」一行 + 恢复后的当前阶段；失联关闭的不写恢复时刻
func describeActivePeriod(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) string {
	if aiops.ClosedLost(inc.CloseReason) && inc.ResolvedAt != nil {
		return "异常持续: 不知道，" + lostClosedText(*inc.ResolvedAt)
	}
	end, recovered := incident.AnomalyEnd(timeline)
	inRecoveryPhase := inc.State == string(aiops.StateRecovery) || inc.State == string(aiops.StateStable)

	start := inc.StartedAt
	if inc.Recurrence > 0 {
		return describeRecurredDurations(inc, timeline, time.Now())
	}
	switch {
	case recovered:
		active := fmt.Sprintf("异常持续: %s（%s → %s）",
			formatDuration(int64(end.Sub(start).Seconds())),
			stamp(start), modeltime.Stamp(end, start.Location()))
		if inc.ResolvedAt != nil {
			return active + fmt.Sprintf("\n  当前: 已关闭（%s）", stamp(*inc.ResolvedAt))
		}
		return active + fmt.Sprintf("\n  当前: 恢复观察期（距开始 %s；%s 内无复发才关闭）", formatDuration(inc.DurationS), observationPeriodText(inc))
	case inRecoveryPhase:
		return "异常持续: 未记录（时间线中没有恢复时刻）"
	default:
		return fmt.Sprintf("异常持续: %s（进行中）", formatDuration(inc.DurationS))
	}
}

// buildRootCause 构建根因实体描述
func buildRootCause(entities []*database.AIOpsIncidentEntity) string {
	for _, e := range entities {
		if e.Role == "root_cause" {
			return fmt.Sprintf(`根因实体:
  %s（角色：%s）
  自身风险分 %s | 传播后风险分 %s（0-100）`,
				aiops.DescribeEntity(e.EntityKey), aiops.MemberRoleLabel(e.Role), riskScore(e.RLocal), riskScore(e.RFinal))
		}
	}
	return "根因实体: 未识别"
}

// omittedForLength 一节因材料太长一条都没列时的写法：写明共几条，不写成「无」
func omittedForLength(what string, total int) string {
	return fmt.Sprintf("%s: 共 %d 条，材料太长没有列出（不是没有）", what, total)
}

// buildEntities 构建受影响实体列表（上限 MaxEntityEntries）；total = 截断前的个数
func buildEntities(entities []*database.AIOpsIncidentEntity, total int) string {
	switch {
	case total == 0:
		return "受影响实体: 无"
	case len(entities) == 0:
		return omittedForLength("受影响实体", total)
	}

	truncated := entities
	if len(truncated) > MaxEntityEntries {
		truncated = truncated[:MaxEntityEntries]
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("受影响实体 (%d 个):\n", total))
	for i, e := range truncated {
		b.WriteString(fmt.Sprintf("  %d. %s · %s · 风险分 %s\n",
			i+1, aiops.DescribeEntity(e.EntityKey), aiops.MemberRoleLabel(e.Role), riskScore(e.RFinal)))
	}
	if omitted := total - len(truncated); omitted > 0 {
		b.WriteString(fmt.Sprintf("  ... 省略 %d 个实体\n", omitted))
	}
	return b.String()
}

// buildTimeline 构建时间线描述（上限 MaxTimelineEntries，保留最新的）；timeline 按时间从早到晚，total = 截断前的条数
func buildTimeline(timeline []*database.AIOpsIncidentTimeline, total int) string {
	switch {
	case total == 0:
		return "时间线: 无记录"
	case len(timeline) == 0:
		return omittedForLength("时间线", total)
	}

	entries := timeline[max(0, len(timeline)-MaxTimelineEntries):] // 尾部更新

	var b strings.Builder
	b.WriteString("时间线:\n")
	if omitted := total - len(entries); omitted > 0 {
		b.WriteString(fmt.Sprintf("  ... 省略前 %d 条记录\n", omitted))
	}
	for _, t := range entries {
		b.WriteString(fmt.Sprintf("  %s %s：%s\n", stamp(t.Timestamp), aiops.DescribeEntity(t.EntityKey), timelineText(t)))
	}
	return b.String()
}

// buildHistorical 构建历史事件描述（上限 MaxHistoricalEntries，保留最近的）；total = 截断前的条数
func buildHistorical(incidents []*database.AIOpsIncident, total int) string {
	switch {
	case total == 0:
		return "历史相似事件: 无"
	case len(incidents) == 0:
		return omittedForLength("历史相似事件", total)
	}

	entries := incidents
	if len(entries) > MaxHistoricalEntries {
		entries = entries[:MaxHistoricalEntries]
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("历史相似事件 (%d 个):\n", total))
	for i, inc := range entries {
		duration := "持续 " + formatDuration(inc.DurationS)
		if aiops.ClosedLost(inc.CloseReason) {
			duration = "因失联关闭，持续多久不知道"
		}
		b.WriteString(fmt.Sprintf("  %d. %s (%s) — %s, %s\n",
			i+1, inc.ID, stamp(inc.StartedAt), aiops.DescribeEntity(inc.RootCause), duration))
	}
	if omitted := total - len(entries); omitted > 0 {
		b.WriteString(fmt.Sprintf("  ... 省略 %d 个事件\n", omitted))
	}
	return b.String()
}

// buildSLOContext 事件里的服务与入口在入口数据里的摘要：入口数据按服务标识（namespace/service）上报，命名空间 + 名称对上才算
func buildSLOContext(otel *cluster.OTelSnapshot, entities []*database.AIOpsIncidentEntity) string {
	if otel == nil {
		return ""
	}
	var lines []string
	affected := affectedServiceKeys(entities)
	for _, s := range otel.SLOIngress {
		if affected[s.ServiceKey] {
			// SuccessRate / ErrorRate 已是百分数（0-100）
			lines = append(lines, fmt.Sprintf("- %s：成功率 %.2f%% · 错误率 %.4f%% · P99 %.1f 毫秒 · 每秒 %.1f 个请求",
				s.ServiceKey, s.SuccessRate, s.ErrorRate, s.P99Ms, s.RPS))
		}
	}
	return strings.Join(lines, "\n")
}

// affectedServiceKeys 事件里的服务与入口实体 → 入口数据的服务标识集合（model_v3/slo.ServiceKey）
func affectedServiceKeys(entities []*database.AIOpsIncidentEntity) map[string]bool {
	keys := make(map[string]bool)
	for _, e := range entities {
		ns, entityType, name := aiops.SplitEntityKey(e.EntityKey)
		if entityType == "service" || entityType == "ingress" {
			keys[slomodel.ServiceKey(ns, name)] = true
		}
	}
	return keys
}

// formatDuration 格式化持续时间（秒 → 人类可读）
func formatDuration(seconds int64) string {
	if seconds <= 0 {
		return "进行中"
	}
	d := time.Duration(seconds) * time.Second
	if d < time.Minute {
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	}
	return fmt.Sprintf("%.1f 小时", d.Hours())
}

// riskScore 把核心层 [0,1] 风险换成界面同款 [0,100] 整数
// 提示词必须与用户在界面上看到的刻度一致，否则模型会写出与页面矛盾的数字
// （刻度约定见 gateway/handler/aiops/scale_risk.go）
func riskScore(v float64) string {
	return fmt.Sprintf("%.0f", math.Round(v*100))
}
