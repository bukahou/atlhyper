// atlhyper_master_v2/aiops/enricher/timeline_text.go
// 时间线、同时段事件写成给人读的话：库里的原文带状态码（incident、critical）与 JSON（认领、方案），
// 原样给模型会被抄进调查与复盘的正文
package investigation

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/budget"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/untrusted"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/truncate"
)

// timelineText 时间线一条写成一句话（按结构化读回的种类写；检测记录用给模型的原文：K8s 原因名原样、自己的码带说法）
func timelineText(row *database.AIOpsIncidentTimeline) string {
	if row.EventType == aiops.TimelineAnomalyDetected {
		return "发现异常：" + truncate.Runes(row.DetailForModel(), 200, "...")
	}
	it := incident.TimelineItemOf(row)
	risk := ""
	if it.Risk != nil {
		risk = fmt.Sprintf("（风险分 %d）", *it.Risk)
	}
	switch it.Kind {
	case aiops.TimelineItemCreated:
		return "开立事件"
	case aiops.TimelineItemEscalated:
		return "升级为事件中" + risk
	case aiops.TimelineItemSeverityRaised:
		return "严重度升到 " + aiops.SeverityLabel(it.Severity) + risk
	case aiops.TimelineItemRecoveryStarted:
		if it.Reason == incident.TimelineReasonSubjectDeleted {
			return "对象已删除，进入恢复观察"
		}
		return "风险回落，进入恢复观察" + risk
	case aiops.TimelineItemRiskCleared:
		return "风险降到门槛以下，这一段异常到此结束（之后保持一段时间没回升才进入恢复观察）"
	case aiops.TimelineItemRecurred:
		return "复发" + risk
	case aiops.TimelineItemClosed:
		return "恢复观察期满，事件关闭"
	case aiops.TimelineItemClosedStale:
		return "主体长时间没有数据（对象已删除或 Station 断连），事件关闭"
	case aiops.TimelineItemNewUsual:
		return who(it.Actor) + " 把现在的水平认作新的平时（" + aiops.LevelsText(it.NewUsual) + "），这一起到此结束；不是恢复"
	case aiops.TimelineItemNewUsualUndone:
		return who(it.Actor) + " 撤回了「认作新的平时」（" + aiops.LevelsText(it.NewUsual) + "），之后照原来的平时判"
	case aiops.TimelineItemClaimed:
		return who(it.Actor) + " 认领了这起事件"
	case aiops.TimelineItemHandedOff:
		text := who(it.Actor) + " 把事件转给 " + who(it.Target)
		if it.Note != "" {
			text += "（留言：" + untrusted.Line(it.Note) + "）"
		}
		return text
	case aiops.TimelineItemReleased:
		return who(it.Actor) + " 放手了这起事件"
	case aiops.TimelineItemFollowedBy:
		if f := it.FollowedBy; f != nil {
			return fmt.Sprintf("恢复后稳定了 %s 又出问题（超过 %s 算新的一起），另开了一起事件 %s，这一起到此结束",
				formatDuration(f.StableSeconds), formatDuration(int64(f.RecurWithinSeconds)), f.NextIncidentID)
		}
	case aiops.TimelineItemExpectedOverdue:
		if x := it.Expected; x != nil {
			return aiops.ExpectedOverdueText(*x)
		}
	case aiops.TimelineItemInvestigationSkipped:
		if it.Skip != nil && it.Skip.Reason == aiops.InvestigationSkipExpected {
			return "这一起是计划内的中断，没有自动调查；到点没恢复转成正常故障后照常自动调查"
		}
		if it.Skip != nil && it.Skip.Reason == aiops.InvestigationSkipGrouped {
			return groupedSkipText(it.Skip)
		}
		if it.Skip != nil && it.Skip.Reason == aiops.InvestigationSkipLinked {
			return fmt.Sprintf("这一起按依赖路径归到源头 %s 下，没有另外自动调查：调查与复盘见源头", it.Skip.RootIncidentID)
		}
		if it.Skip != nil && it.Skip.Reason == aiops.InvestigationSkipWeakSignal {
			return "开立时只有一个弱信号（低流量服务的一次失败这一类），开立时没有自动调查；升级时照常自动调查"
		}
		if it.Skip != nil && it.Skip.Reason == aiops.InvestigationSkipQuickRecovery {
			return fmt.Sprintf("开立后等了 %s，那时风险已回落、累计异常 %s，不到 %s（很快自己恢复），没有自动做深度分析（摘要照常）",
				formatDuration(int64(it.Skip.WaitSeconds)), formatDuration(it.Skip.ActiveSeconds), formatDuration(int64(it.Skip.LimitSeconds)))
		}
		if it.Skip != nil {
			if text, ok := queueSkipTexts[it.Skip.Reason]; ok {
				return text
			}
		}
		if it.Skip != nil && it.Skip.Reason == aiops.InvestigationSkipFreshConclusion {
			return fmt.Sprintf("%s时没有再自动查一遍：沿用 %s 那份结论（把握 %d%%），那之后没有新的情况",
				triggerWords[it.Skip.Trigger], it.Skip.LastAt.UTC().Format(time.RFC3339), it.Skip.ConfidencePct)
		}
		if it.Skip != nil && it.Skip.Reason == aiops.InvestigationSkipTestTool {
			return "按设置这一起不自动调查（可以手动调查）"
		}
		if it.Skip != nil && it.Skip.Reason == aiops.InvestigationSkipSameTrigger {
			return fmt.Sprintf("这次%s没有再自动调查：同一种触发 %s 内刚自动调查过（上次在 %s）",
				triggerWords[it.Skip.Trigger], formatDuration(int64(it.Skip.AfterSeconds)), it.Skip.LastAt.UTC().Format(time.RFC3339))
		}
		if it.Skip != nil && it.Skip.Reason == aiops.InvestigationSkipBudget && it.Skip.Budget != nil {
			b := it.Skip.Budget
			return fmt.Sprintf("额度用完了，没有自动做%s（%s的%s上限）", budgetWords[b.Role], budgetWords[b.Period], budgetWords[b.Limit])
		}
		if it.Skip != nil && it.Skip.Scope == aiops.InvestigationScopeSubject {
			return fmt.Sprintf("新开的这一起没有自动调查：同一对象、同一条检测 24 小时内已自动调查 %d 次（跨事件算）", it.Skip.Runs)
		}
		if it.Skip != nil && it.Skip.Reason == aiops.InvestigationSkipDailyCap {
			return fmt.Sprintf("复发了，没有重新自动调查：24 小时内已自动调查 %d 次", it.Skip.Runs)
		}
		return "复发了，没有重新自动调查：距上次自动调查还在间隔内"
	case aiops.TimelineItemSeverityCapped:
		if c := it.Cap; c != nil {
			return aiops.SeverityCapText(c)
		}
	case aiops.TimelineItemInvestigationFailed:
		if f := it.Failure; f != nil {
			return failedTimelineText(f, it.Actor, it.Note)
		}
	case aiops.TimelineItemConditionMatched:
		if d := it.Detector; d != nil {
			return fmt.Sprintf("自带检测「%s」（%s）命中，并进这起事件（严重度 %s）", model.DetectorLabel(d.Key), d.Target, aiops.SeverityLabel(it.Severity))
		}
		return fmt.Sprintf("告警条件「%s」命中，并进这起事件（严重度 %s）", it.Condition, aiops.SeverityLabel(it.Severity))
	}
	if it.Plan != nil {
		return planTimelineText(it)
	}
	return truncate.Runes(untrusted.Line(it.Detail), 200, "...")
}

// planTimelineText 方案那几条时间线（改什么写叫法，结果写说明代码的意思）
func planTimelineText(it aiops.IncidentTimelineItem) string {
	if it.Plan.Change == model.ChangeCaptureProfile {
		return captureTimelineText(it)
	}
	change := "（" + model.PlanChangeLabel(it.Plan.Change) + "）"
	switch it.Kind {
	case aiops.TimelinePlanApproved:
		if it.Actor == planActorSystem {
			return "AtlHyper 按白名单自己执行了方案" + change
		}
		text := who(it.Actor) + " 批准了方案，开始执行" + change
		if len(it.Plan.Gaps) > 0 {
			text += "；批准时缺：" + model.PlanNeedGapsText(it.Plan.Gaps)
		}
		return text
	case aiops.TimelinePlanAutoHeld:
		return "白名单里的方案没有自动执行" + change + "：" + model.PlanHeldText(it.Plan.Code, it.Plan.Gaps)
	case aiops.TimelinePlanExecuted:
		text := "方案开始观察" + change + executionNote("指令", it.Plan.Execution)
		if it.Plan.Code != "" {
			text += "：" + planCodeText(it.Plan.Code)
		}
		return text
	case aiops.TimelinePlanSucceeded:
		return "方案观察期满，指标达标，改动保留" + change + executionNote("指令", it.Plan.Execution)
	case aiops.TimelinePlanRolledBack:
		return "方案没达标，已改回原值" + change + executionNote("改回去的指令", it.Plan.Execution)
	case aiops.TimelinePlanRollbackFailed:
		return "方案没达标，改回原值也失败了" + change + executionNote("改回去的指令", it.Plan.Execution)
	case aiops.TimelinePlanRollbackRecovered, aiops.TimelinePlanRollbackNotRecovered, aiops.TimelinePlanRollbackUnjudged:
		return "方案" + model.PlanAfterRollbackText(it.Plan.Code) + change
	case aiops.TimelinePlanWithdrawn:
		return withdrawnTimelineText(it) + change
	case aiops.TimelinePlanRecoveredAfterTaken, aiops.TimelinePlanReceipt:
		return planCodeText(it.Plan.Code) + change
	case aiops.TimelinePlanVerified:
		return verifiedText(it.Actor, it.Plan.Code, it.Note) + change
	}
	text := "方案失败" + change
	if it.Plan.Code != "" {
		text += "：" + planCodeText(it.Plan.Code)
	}
	if by := it.Plan.TakenOver; by != nil {
		text += "（" + model.PlanTakenOverText(by, by.At) + "）"
	}
	return text
}

// executionNote 这一步说的那条指令执行没有；没记（改版前的）为空串
func executionNote(which, execution string) string {
	if text := model.PlanExecText(execution); text != "" {
		return "；" + which + "：" + text
	}
	return ""
}

// withdrawnTimelineText 批准之后、执行之前撤回的那一条：人撤的写谁，AtlHyper 自己撤的写为什么
func withdrawnTimelineText(it aiops.IncidentTimelineItem) string {
	if it.Plan.Auto {
		return "方案在执行之前撤回：" + planCodeText(it.Plan.Code)
	}
	return who(it.Actor) + " 撤回了方案，指令还没被 Station 取走，没有执行"
}

// captureTimelineText 抓剖析的方案（只读：没有观察、没有达标与改回）
func captureTimelineText(it aiops.IncidentTimelineItem) string {
	target := it.Plan.Namespace + "/" + it.Plan.Name
	switch it.Kind {
	case aiops.TimelinePlanApproved:
		if it.Actor == planActorSystem {
			return "AtlHyper 按白名单自己抓了一次协程剖析（" + target + "）"
		}
		return who(it.Actor) + " 批准抓一次协程剖析（" + target + "）"
	case aiops.TimelinePlanAutoHeld:
		return "没有自动抓协程剖析（" + target + "）：" + model.PlanHeldText(it.Plan.Code, it.Plan.Gaps)
	case aiops.TimelinePlanSucceeded:
		return "抓到了协程剖析（" + target + "）"
	case aiops.TimelinePlanWithdrawn:
		return withdrawnTimelineText(it) + "（抓协程剖析，" + target + "）"
	case aiops.TimelinePlanReceipt:
		return planCodeText(it.Plan.Code) + "（抓协程剖析，" + target + "）"
	}
	text := "没抓到协程剖析（" + target + "）"
	if it.Plan.Code != "" {
		text += "：" + planCodeText(it.Plan.Code)
	}
	return text
}

// failedTimelineText 调查没有完成：自动的写「自动调查」，人点的写谁点的与补充说明；原因写说法，不给错误码
func failedTimelineText(f *aiops.InvestigationFailure, actor, note string) string {
	reason := ai.ErrorSummary(f.ErrorCode)
	if f.Auto {
		return "自动调查没有完成：" + reason
	}
	text := who(actor) + " 发起的调查没有完成：" + reason
	if note != "" {
		text += "（补充说明：" + note + "）"
	}
	return text
}

// budgetWords 额度用完那一条给模型的叫法：用途、周期、哪一项（不给代码）
var budgetWords = map[string]string{
	ai.RoleBackground: "后台分析", ai.RoleAnalysis: "深度分析",
	budget.PeriodDaily: "每天", budget.PeriodMonthly: "每月",
	budget.LimitCalls: "调用次数", budget.LimitInputTokens: "输入 token", budget.LimitOutputTokens: "输出 token",
}

// triggerWords 自动调查的触发给模型的叫法（不给代码）
var triggerWords = map[string]string{TriggerIncidentCreated: "开立", TriggerStateEscalated: "升级", TriggerSeverityRaised: "严重度升档"}

// who 操作人；记录里没有名字时写「有人」
func who(name string) string {
	if name == "" {
		return "有人"
	}
	return name
}

// concurrentLine 同时段的一起事件：开始时刻、根因实体、峰值风险、状态（都写叫法）；计划内的中断标明
func concurrentLine(inc *database.AIOpsIncident) string {
	risk := "峰值风险 " + riskScore(inc.PeakRisk)
	if aiops.RiskBasisOf(inc.Source) == aiops.RiskBasisSeverity {
		risk = "严重度 " + aiops.SeverityLabel(inc.Severity) + "（条件定的）"
	}
	planned := ""
	if inc.IsExpected() {
		planned = " | 计划内的中断（" + aiops.ExpectedCauseText(inc.ExpectedKind, inc.ExpectedLabel) + "），不是故障"
	}
	return fmt.Sprintf("  - %s %s | %s | %s%s\n",
		stamp(inc.StartedAt), aiops.DescribeEntity(inc.RootCause), risk, aiops.IncidentStateLabel(inc.State), planned)
}

// queueSkipTexts 排队的自动深度分析轮到时没有开始的几种原因
var queueSkipTexts = map[string]string{
	aiops.InvestigationSkipQueueAutoOff: "没有自动做深度分析：排队轮到时，档位已不让自动调模型",
	aiops.InvestigationSkipQueueNotDue:  "没有自动做深度分析：排队轮到时，已不满足自动做的条件（触发方式、定时窗口或严重度门槛）",
	aiops.InvestigationSkipQueueClosed:  "没有自动做深度分析：排队轮到时，事件已关闭",
}
