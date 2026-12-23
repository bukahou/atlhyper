// atlhyper_master_v2/notifier/source/incident.go
// 事件 → 告警：把 AIOps 引擎发布的事件变化变成告警
package source

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/notifier/template"
)

const (
	// maxListedMembers 告警详情里最多列出多少个成员实体，其余只计数
	maxListedMembers = 10
)

// IncidentSource 订阅事件变化，交给通知管道
type IncidentSource struct {
	submitter AlertSubmitter
}

// NewIncidentSource 创建 IncidentSource
func NewIncidentSource(submitter AlertSubmitter) *IncidentSource {
	return &IncidentSource{submitter: submitter}
}

// OnTransition 引擎的订阅回调。
//
// 调用方拿着事件写入队列的锁，且多在处理快照的协程里：这里只把变化放进管道的有界队列就返回。
// 「要不要产生告警」取决于通知策略（开关、反复阈值），读库与判断都推迟到管道的协程里做。
// 队列满时这次变化被丢弃、不会补发：管道计数并限频记日志，这里另记一条写明哪种变化、哪一起事件
func (s *IncidentSource) OnTransition(transition aiops.IncidentTransition) {
	if transition.Kind == aiops.TransitionCreated && !memoryKilledFirst(transition) {
		return // 建事件不产生告警（内存撑满被终止的第一次除外），不必占队列
	}
	if transition.Expected != nil {
		return // 计划内的中断不通知（升级、恢复、关闭都不发）；转成正常故障的那次变化不带这个标记
	}
	// 成员切片可能被引擎复用：留一份自己的
	transition.Members = append([]string(nil), transition.Members...)
	queued := s.submitter.SubmitDeferred(func(policy *database.NotifyPolicy) (alert.Alert, bool) {
		return IncidentAlert(transition, policy)
	})
	if !queued {
		log.Warn("通知队列已满或管道已停止，这次事件变化没有入队，不会补发",
			"kind", string(transition.Kind), "incident", transition.IncidentID, "cluster", transition.ClusterID, "subject", transition.SubjectKey)
	}
}

// IncidentAlert 按当前策略把一次事件变化变成告警；第二个返回值为假表示这次变化不产生告警。
//
//	没升级，容器内存撑满被终止、24 小时里的第一次   → 触发（多半马上又起来了，等不到升级）；进入恢复观察时结束，不发恢复通知：那一条里已经写了起来没有
//	escalated（进入事件中）                         → 触发
//	expected_overdue，且事件处于事件中              → 触发（计划内的中断转成正常故障；只到警告的与平时一样，升级时才通知）
//	severity_raised，且事件处于事件中               → 升级
//	recovery_started，事件升级过                    → 结束，发恢复通知
//	recurred，事件升级过                            → 复发
//	recurred，没升级过，近 24 小时发生次数 ≥ 阈值   → 反复
//	closed                                          → 结束（告警若仍在持续），发恢复通知；另开了一起时写明
//	                                                  （另开的那一起是新的事件号、新的告警，发正常的「触发」）
//	closed_stale                                    → 结束，不发恢复通知
//	其余（created、不到阈值的 recurred 等）         → 不产生告警
//
// 「结束」对没有在持续的告警不起作用（管道会忽略），所以这里不必知道告警当前的状态。
// 没升级过的事件进入恢复观察时不结束告警：反复类告警要等事件关闭才结束，
// 否则每抖一次都是「恢复 + 反复」两条。
// 事件告警被策略关掉时不再产生新的告警，但「结束」照常放行 —— 否则已有的告警会永远停在持续中
func IncidentAlert(transition aiops.IncidentTransition, policy *database.NotifyPolicy) (alert.Alert, bool) {
	if transition.Expected != nil {
		return alert.Alert{}, false
	}
	peakRisk := riskPercent(transition.PeakRisk)
	if memoryKilledFirst(transition) {
		return openingAlert(transition, policy, alert.KindFiring, transition.MemoryKill.Words())
	}
	if k := transition.MemoryKill; k != nil && k.Told && transition.Kind != aiops.TransitionRecoveryStarted {
		return alert.Alert{}, false // 这一起已经告诉过，之后只是别的副本也被终止了一次、都起来了
	}
	switch transition.Kind {
	case aiops.TransitionExpectedOverdue:
		if transition.ToState != aiops.StateIncident || transition.Overdue == nil {
			return alert.Alert{}, false
		}
		summary := aiops.ExpectedOverdueText(*transition.Overdue)
		switch {
		case transition.Condition != nil:
			summary += "：" + conditionCrossed(transition.Condition)
		case transition.Detector != nil:
			summary += "：" + detectorCrossed(transition.Detector)
		case transition.Problem != nil:
			summary += "：" + aiops.ProblemLabel(transition.Problem.Signal, transition.Problem.Reason)
		}
		return openingAlert(transition, policy, alert.KindFiring, summary)

	case aiops.TransitionEscalated:
		if c := transition.Condition; c != nil {
			return openingAlert(transition, policy, alert.KindFiring, conditionCrossed(c))
		}
		if d := transition.Detector; d != nil {
			return openingAlert(transition, policy, alert.KindFiring, detectorCrossed(d))
		}
		return openingAlert(transition, policy, alert.KindFiring, escalatedSummary(transition, peakRisk))

	case aiops.TransitionSeverityRaised:
		if transition.ToState != aiops.StateIncident {
			return alert.Alert{}, false
		}
		severity := template.SeverityText(incidentSeverity(transition.Severity))
		if severityBased(transition) {
			return openingAlert(transition, policy, alert.KindEscalated, fmt.Sprintf("严重度升高为%s", severity))
		}
		return openingAlert(transition, policy, alert.KindEscalated,
			fmt.Sprintf("严重度升高为%s（峰值风险 %d）", severity, peakRisk))

	case aiops.TransitionRecurred:
		if transition.Condition != nil || transition.Detector != nil {
			return alert.Alert{}, false // 条件（含自带条件）事件复发后紧接着升级，由升级那条通知（不重复发两条）
		}
		if transition.ReachedIncident {
			return openingAlert(transition, policy, alert.KindRecurred,
				fmt.Sprintf("恢复后再次出现，第 %d 次复发", transition.Recurrence))
		}
		threshold := policy.WarningFlapThreshold
		if threshold <= 0 || transition.Occurrences24h < threshold {
			return alert.Alert{}, false
		}
		return openingAlert(transition, policy, alert.KindFlapping,
			fmt.Sprintf("近 24 小时内反复 %d 次，未达事件级别", transition.Occurrences24h))

	case aiops.TransitionRecoveryStarted:
		if k := transition.MemoryKill; k != nil && k.Told {
			return closingAlert(transition, "没有再出现，进入恢复观察", true), true
		}
		if !transition.ReachedIncident {
			return alert.Alert{}, false
		}
		if transition.SubjectGone {
			return closingAlert(transition, "对象已删除，进入恢复观察（同名对象再出问题会按复发通知）", false), true
		}
		if c := transition.Condition; c != nil {
			return closingAlert(transition, fmt.Sprintf("告警条件「%s」回到线内，进入恢复观察", c.Name), false), true
		}
		if d := transition.Detector; d != nil {
			return closingAlert(transition, detectorCleared(d), false), true
		}
		return closingAlert(transition, "风险已回落，进入恢复观察", false), true

	case aiops.TransitionClosed:
		if transition.NextIncidentID != "" {
			// 这一起的告警在进入恢复观察时已经结束；这里只在它还在持续时收尾，另开的那一起发自己的「触发」
			return closingAlert(transition, "恢复后稳定够久又出问题，另开了一起事件，这一起已结束", false), true
		}
		return closingAlert(transition, "观察期内未再出现，事件已关闭", false), true

	case aiops.TransitionClosedStale:
		// 主体失联（对象已删除或 Agent 断连）并不是真的恢复：结束告警，但不发恢复通知
		return closingAlert(transition, "主体长时间没有数据，事件已关闭", true), true

	default:
		return alert.Alert{}, false
	}
}

// memoryKilledFirst 容器内存撑满被终止、还没升级、24 小时里的第一次
func memoryKilledFirst(t aiops.IncidentTransition) bool {
	return t.MemoryKill != nil && t.MemoryKill.First && t.Expected == nil
}

// openingAlert 一条「在持续」的告警；事件告警被策略关掉时不产生
func openingAlert(transition aiops.IncidentTransition, policy *database.NotifyPolicy, kind alert.Kind, summary string) (alert.Alert, bool) {
	if !policy.IncidentAlertsEnabled {
		return alert.Alert{}, false
	}
	base := incidentAlertBase(transition)
	// 开始时间是这一轮异常开始的时刻，不是这条变化（如升级）发生的时刻：通知里的持续时间按它算
	startsAt := transition.EpisodeStartedAt
	if startsAt.IsZero() {
		startsAt = transition.At
	}
	base.Status, base.Kind, base.Summary, base.StartsAt = alert.StatusFiring, kind, summary, startsAt
	return base, true
}

// closingAlert 一条「结束」的告警
func closingAlert(transition aiops.IncidentTransition, summary string, quiet bool) alert.Alert {
	base := incidentAlertBase(transition)
	endsAt := transition.AnomalyEndedAt() // 与事件时长同一个结束时刻：通知里的持续时间与事件页一致
	base.Status, base.Kind, base.Summary, base.EndsAt, base.Quiet = alert.StatusResolved, alert.KindResolved, summary, &endsAt, quiet
	return base
}

// severityBased 条件（含自带检测）开的事件：峰值风险是按严重度换算的常数（aiops.RiskBasisOf），通知里不当风险写
func severityBased(t aiops.IncidentTransition) bool {
	return t.Condition != nil || t.Detector != nil
}

// incidentAlertBase 各种变化共用的部分。
// 指纹用事件号（一个事件一条告警）；标题与标签用主体 —— 领头实体会随 Pod 重建变化，主体不会。
// 标题写成「类型 命名空间/名字 + 什么问题」（aiops.DescribeEntity，与页面上的送达记录同一种说法）：
// 告警条件写条件名，系统发现的写主证据（aiops.ProblemLabel），都没有时写「风险异常」；
// 关闭类的变化没有这一轮的风险，不带问题（告警里已有的详情与标题由管道保留）
func incidentAlertBase(transition aiops.IncidentTransition) alert.Alert {
	namespace, subjectType, _ := aiops.SplitEntityKey(transition.SubjectKey)
	details := map[string]string{
		alert.DetailIncidentID:     transition.IncidentID,
		alert.DetailRecurrence:     strconv.Itoa(transition.Recurrence),
		alert.DetailOccurrences24h: strconv.Itoa(transition.Occurrences24h),
	}
	if !severityBased(transition) {
		details[alert.DetailPeakRisk] = strconv.Itoa(riskPercent(transition.PeakRisk))
	}
	// 关闭类的变化不带成员与根因：没有值就不写，免得结束时把告警里已有的值冲成空
	if transition.RootCause != "" {
		details[alert.DetailRootCause] = transition.RootCause
	}
	if len(transition.Members) > 0 {
		details[alert.DetailMemberCount] = strconv.Itoa(len(transition.Members))
		details[alert.DetailMembers] = listMembers(transition.Members)
	}
	title := aiops.DescribeEntity(transition.SubjectKey) + " 风险异常"
	switch {
	case transition.Detector != nil:
		title = withDetector(details, transition, transition.Detector)
	case transition.Condition != nil:
		details[alert.DetailConditionName] = transition.Condition.Name
		title = aiops.DescribeEntity(transition.SubjectKey) + " 告警条件「" + transition.Condition.Name + "」过线"
	case transition.Problem != nil:
		details[alert.DetailProblemSignal], details[alert.DetailProblemReason] = transition.Problem.Signal, transition.Problem.Reason
		if r := transition.Problem.Rollout; r != nil {
			details[alert.DetailOnce] = ""
			if r.OldServing {
				details[alert.DetailOnce] = transition.Problem.Signal // 发布卡住、旧版本还在接请求：等发布的人处理，不用隔几个小时催一次
			}
		}
		title = aiops.DescribeEntity(transition.SubjectKey) + " " + aiops.ProblemLabel(transition.Problem.Signal, transition.Problem.Reason)
	}
	return alert.Alert{
		Fingerprint: alert.IncidentFingerprint(transition.IncidentID),
		Source:      alert.SourceIncident,
		ClusterID:   transition.ClusterID,
		Severity:    incidentSeverity(transition.Severity),
		Title:       title,
		Labels: map[string]string{
			alert.LabelNamespace:   namespace,
			alert.LabelSubject:     transition.SubjectKey,
			alert.LabelSubjectType: subjectType,
		},
		Details: details,
	}
}

// withDetector 自带检测开立的事件：记下哪一项、哪个域名（送达记录的标题按它取）与这一次的值（关闭类不写，保留上一次的），
// 返回标题（与页面送达记录同一种说法）
func withDetector(details map[string]string, transition aiops.IncidentTransition, d *aiops.DetectorTrigger) string {
	details[alert.DetailProbeHost] = d.Target
	closing := transition.Kind == aiops.TransitionRecoveryStarted || transition.Kind == aiops.TransitionClosed || transition.Kind == aiops.TransitionClosedStale
	if model.DetectorKey(d.Key) == model.DetectorCertExpiring {
		details[alert.DetailProbeCheck] = alert.ProbeCheckCertExpiring
		if !closing {
			details[alert.DetailCertDaysLeft] = strconv.Itoa(d.Value)
		}
		return d.Target + " 的证书快到期"
	}
	details[alert.DetailProbeCheck] = alert.ProbeCheckUnreachable
	if !closing {
		details[alert.DetailProbeFailures] = strconv.Itoa(d.Value)
	}
	return d.Target + " 从外面打不开"
}

// detectorCrossed 自带检测过线的一句
func detectorCrossed(d *aiops.DetectorTrigger) string {
	if model.DetectorKey(d.Key) == model.DetectorCertExpiring {
		return fmt.Sprintf("%s 的证书还剩 %d 天，没有续期的迹象", d.Target, d.Value)
	}
	return fmt.Sprintf("%s 从外面连续 %d 次探测失败", d.Target, d.Value)
}

// detectorCleared 自带检测回到线内的一句
func detectorCleared(d *aiops.DetectorTrigger) string {
	if model.DetectorKey(d.Key) == model.DetectorCertExpiring {
		return d.Target + " 的证书已续期，进入恢复观察"
	}
	return d.Target + " 从外面打得开了，进入恢复观察"
}

// incidentSeverity 事件的峰值严重度；认不出的取值按 low —— 宁可当成最低档发出，也不让它因为不满足任何门槛而无声消失
func incidentSeverity(text string) alert.Severity {
	if severity, known := alert.ParseSeverity(text); known {
		return severity
	}
	return alert.SeverityLow
}

// listMembers 成员实体键，逗号分隔；过多时只列前几个
func listMembers(members []string) string {
	if len(members) <= maxListedMembers {
		return strings.Join(members, ", ")
	}
	return strings.Join(members[:maxListedMembers], ", ") + fmt.Sprintf(" 等 %d 个", len(members))
}

// riskPercent 风险值（0–1）→ 百分数（0–100，四舍五入）
func riskPercent(risk float64) int {
	return int(math.Round(risk * 100))
}

// conditionCrossed 告警条件过线的一句（从条件的结构化字段写，⛔ 不从别的文字里取）
func conditionCrossed(c *aiops.ConditionTrigger) string {
	op := "高于"
	if c.Op == model.ConditionOpBelow {
		op = "低于"
	}
	text := fmt.Sprintf("告警条件「%s」过线：现在 %s，%s %s", c.Name, model.ConditionValueText(c.Value, c.Unit), op, model.ConditionValueText(c.Threshold, c.Unit))
	if c.ForSeconds > 0 {
		text += fmt.Sprintf("，已持续 %d 分钟", c.ForSeconds/60)
	}
	return text
}
