// atlhyper_master_v2/aiops/enricher/context_builder.go
// 将结构化事件数据转换为 LLM 可理解的文本描述
package enricher

import (
	slomodel "AtlHyper/model_v3/slo"
	"fmt"
	"math"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/prompts"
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

// BuildIncidentContext 从结构化数据构建 LLM 上下文
func BuildIncidentContext(
	incident *database.AIOpsIncident,
	entities []*database.AIOpsIncidentEntity,
	timeline []*database.AIOpsIncidentTimeline,
	historical []*database.AIOpsIncident,
) *prompts.IncidentPromptContext {
	return &prompts.IncidentPromptContext{
		IncidentSummary:   buildSummary(incident, timeline),
		RootCauseEntity:   buildRootCause(entities),
		AffectedEntities:  buildEntities(entities),
		TimelineText:      buildTimeline(timeline),
		HistoricalContext: buildHistorical(historical),
	}
}

// buildSummary 构建事件概要
// 异常时长与恢复观察期分开写：recovery 要观察 48h 才关闭，DurationS 一直累计到当前时刻，
// 曾被模型当成持续时间（18 分钟的异常写成「约 2.4 小时」）。
// 复发过的写明最早什么时候开始、现在第几段、这一段从什么时候开始、前几段各自的起止：
// 只给最早那次时，模型把这一段之前不久的变更当成「比事件开始晚几个小时」排除掉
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
		aiops.IncidentStateLabel(inc.State), aiops.SeverityLabel(inc.Severity),
		inc.ClusterID,
		describeStart(inc, timeline),
		describeActivePeriod(inc, timeline),
		peakRiskText(inc), inc.Recurrence,
	)
}

const summaryTime = "2006-01-02 15:04:05"

// describeStart 「开始时间」一行；复发过的按段写
func describeStart(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) string {
	segments := segmentsOf(inc, timeline)
	if len(segments) <= 1 {
		return "开始时间: " + inc.StartedAt.Format(summaryTime)
	}
	cur := segments[len(segments)-1]
	var b strings.Builder
	fmt.Fprintf(&b, "最早开始: %s（这起事件第一次出问题）\n", inc.StartedAt.Format(summaryTime))
	fmt.Fprintf(&b, "  现在是第 %d 段（恢复观察中又出问题算同一起事件的下一段）\n", len(segments))
	fmt.Fprintf(&b, "  这一段开始: %s（判断这一段什么时候开始、哪些变更与作业在它之前，以这一段的开始为准）\n", cur.StartedAt.In(inc.StartedAt.Location()).Format(summaryTime))
	b.WriteString("  前几段:")
	for i, seg := range segments[:len(segments)-1] {
		start := seg.StartedAt.In(inc.StartedAt.Location())
		if seg.EndedAt == nil {
			fmt.Fprintf(&b, "\n    第 %d 段: %s → 没记下恢复", i+1, start.Format("15:04:05"))
			continue
		}
		end := seg.EndedAt.In(inc.StartedAt.Location())
		fmt.Fprintf(&b, "\n    第 %d 段: %s → %s（%s）", i+1, start.Format("15:04:05"), end.Format("15:04:05"), formatDuration(int64(end.Sub(start)/time.Second)))
	}
	return b.String()
}

// segmentsOf 事件出问题的各段（与事件页同一个算法：incident.SegmentsOf）
func segmentsOf(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) []incident.Segment {
	return incident.SegmentsOf(aiops.Incident{State: aiops.EntityState(inc.State), Recurrence: inc.Recurrence, StartedAt: inc.StartedAt,
		DurationS: inc.DurationS, ResolvedAt: inc.ResolvedAt}, timeline)
}

// segmentStart 这一段（最后一段）的开始；没复发过就是事件的开始。按时间关联的证据窗口从它算
func segmentStart(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) time.Time {
	segments := segmentsOf(inc, timeline)
	return segments[len(segments)-1].StartedAt
}

// peakRiskText 峰值风险那一格：条件与自带检测开的事件按严重度定级，风险是换算的常数，不写数
func peakRiskText(inc *database.AIOpsIncident) string {
	if aiops.RiskBasisOf(inc.Source) == aiops.RiskBasisSeverity {
		return "无（这起事件由告警条件或自带检测开立，按严重度定级，没有引擎打分）"
	}
	return riskScore(inc.PeakRisk) + "（0-100）"
}

// describeActivePeriod 「异常持续」一行 + 恢复后的当前阶段
func describeActivePeriod(inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline) string {
	end, recovered := incident.ActiveWindow(timeline)
	inRecoveryPhase := inc.State == string(aiops.StateRecovery) || inc.State == string(aiops.StateStable)

	start := inc.StartedAt
	label := "异常持续"
	if inc.Recurrence > 0 {
		start, label = segmentStart(inc, timeline).In(inc.StartedAt.Location()), "这一段异常持续"
	}
	switch {
	case recovered:
		active := fmt.Sprintf("%s: %s（%s → %s）", label,
			formatDuration(int64(end.Sub(start).Seconds())),
			start.Format("15:04:05"), end.Format("15:04:05"))
		if inc.ResolvedAt != nil {
			return active + fmt.Sprintf("\n  当前: 已关闭（%s）", inc.ResolvedAt.Format("2006-01-02 15:04"))
		}
		return active + fmt.Sprintf("\n  当前: 恢复观察期（距开始 %s；48h 内无复发才关闭）", formatDuration(inc.DurationS))
	case inRecoveryPhase:
		return "异常持续: 未记录（时间线中没有恢复时刻）"
	case inc.Recurrence > 0:
		return fmt.Sprintf("%s: %s（进行中，从 %s 起）", label, formatDuration(int64(time.Since(start)/time.Second)), start.Format("15:04:05"))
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

// buildEntities 构建受影响实体列表（上限 MaxEntityEntries）
func buildEntities(entities []*database.AIOpsIncidentEntity) string {
	if len(entities) == 0 {
		return "受影响实体: 无"
	}

	total := len(entities)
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
	if total > MaxEntityEntries {
		b.WriteString(fmt.Sprintf("  ... 省略 %d 个实体\n", total-MaxEntityEntries))
	}
	return b.String()
}

// buildTimeline 构建时间线描述（上限 MaxTimelineEntries，保留最新的）
func buildTimeline(timeline []*database.AIOpsIncidentTimeline) string {
	if len(timeline) == 0 {
		return "时间线: 无记录"
	}

	total := len(timeline)
	entries := timeline
	if len(entries) > MaxTimelineEntries {
		// 保留最新的条目（时间线按时间排序，尾部更新）
		entries = entries[total-MaxTimelineEntries:]
	}

	var b strings.Builder
	b.WriteString("时间线:\n")
	if total > MaxTimelineEntries {
		b.WriteString(fmt.Sprintf("  ... 省略前 %d 条记录\n", total-MaxTimelineEntries))
	}
	for _, t := range entries {
		b.WriteString(fmt.Sprintf("  %s %s：%s\n", t.Timestamp.Format("01-02 15:04:05"), aiops.DescribeEntity(t.EntityKey), timelineText(t)))
	}
	return b.String()
}

// buildHistorical 构建历史事件描述（上限 MaxHistoricalEntries，保留最近的）
func buildHistorical(incidents []*database.AIOpsIncident) string {
	if len(incidents) == 0 {
		return "历史相似事件: 无"
	}

	total := len(incidents)
	entries := incidents
	if len(entries) > MaxHistoricalEntries {
		entries = entries[:MaxHistoricalEntries]
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("历史相似事件 (%d 个):\n", total))
	for i, inc := range entries {
		duration := formatDuration(inc.DurationS)
		b.WriteString(fmt.Sprintf("  %d. %s (%s) — %s, 持续 %s\n",
			i+1, inc.ID, inc.StartedAt.Format("2006-01-02"), aiops.DescribeEntity(inc.RootCause), duration))
	}
	if total > MaxHistoricalEntries {
		b.WriteString(fmt.Sprintf("  ... 省略 %d 个事件\n", total-MaxHistoricalEntries))
	}
	return b.String()
}

// buildOTelContext 从 OTelSnapshot 过滤受影响服务的错误 Traces 与入口 SLO（日志不进快照，模型要看用 query_logs 工具）
func buildOTelContext(otel *cluster.OTelSnapshot, entities []*database.AIOpsIncidentEntity, loc *time.Location) (traces, sloCtx string) {
	if otel == nil {
		return "", ""
	}

	// 提取受影响的服务名列表
	affectedServices := extractAffectedServices(entities)
	if len(affectedServices) == 0 {
		return "", ""
	}

	// 1. 错误 Traces（Top 5）
	var traceLines []string
	count := 0
	for _, t := range otel.RecentTraces {
		if count >= 5 {
			break
		}
		if t.HasError && containsService(affectedServices, t.RootService) {
			traceLines = append(traceLines, fmt.Sprintf(
				"- [%s] %s %s · 耗时 %.0f 毫秒 · %d 段 · 错误：%s",
				t.Timestamp.In(loc).Format("15:04:05"),
				t.RootService, t.RootOperation,
				t.DurationMs, t.SpanCount, t.ErrorMessage,
			))
			count++
		}
	}
	if len(traceLines) > 0 {
		traces = strings.Join(traceLines, "\n")
	}

	// 3. SLO 摘要
	// 入口数据按服务标识（namespace/service）上报：与事件里服务 / 入口实体的命名空间 + 名称对上才算
	var sloLines []string
	affectedEntrances := affectedServiceKeys(entities)
	for _, s := range otel.SLOIngress {
		if affectedEntrances[s.ServiceKey] {
			// SuccessRate / ErrorRate 已是百分数（0-100）
			sloLines = append(sloLines, fmt.Sprintf(
				"- %s：成功率 %.2f%% · 错误率 %.4f%% · P99 %.1f 毫秒 · 每秒 %.1f 个请求",
				s.ServiceKey, s.SuccessRate, s.ErrorRate, s.P99Ms, s.RPS,
			))
		}
	}
	if len(sloLines) > 0 {
		sloCtx = strings.Join(sloLines, "\n")
	}

	return traces, sloCtx
}

// extractAffectedServices 从事件实体中提取服务名列表
func extractAffectedServices(entities []*database.AIOpsIncidentEntity) []string {
	seen := make(map[string]bool)
	var services []string
	for _, e := range entities {
		// entityKey 格式: "type:namespace/name" 或 "type:name"
		name := extractServiceName(e.EntityKey)
		if name != "" && !seen[name] {
			seen[name] = true
			services = append(services, name)
		}
	}
	return services
}

// extractServiceName 从实体键（namespace/type/name）取名称；键格式认不出时为空
func extractServiceName(entityKey string) string {
	if _, entityType, name := aiops.SplitEntityKey(entityKey); entityType != "" {
		return name
	}
	return ""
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

// containsService 检查服务名是否在列表中（支持前缀匹配）
func containsService(services []string, target string) bool {
	for _, s := range services {
		if s == target || strings.HasPrefix(target, s) || strings.HasPrefix(s, target) {
			return true
		}
	}
	return false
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
