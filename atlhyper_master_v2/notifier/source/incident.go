// atlhyper_master_v2/notifier/source/incident.go
// 事件 → 告警：把 AIOps 引擎发布的事件变化变成告警
package source

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

// maxListedMembers 告警详情里最多列出多少个成员实体，其余只计数
const maxListedMembers = 10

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
	if transition.Kind == aiops.TransitionCreated && !memoryKilledFirst(transition) && !tellsAtOnce(transition) {
		return // 「高」以下的建事件不产生告警（内存撑满被终止的第一次除外），不必占队列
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
//	容器内存撑满被终止、24 小时里的第一次           → 没升级也触发，见 memoryKillAlert
//	created，严重度「高」以上                       → 触发，不等升级（tellsAtOnce）
//	escalated（进入事件中）                         → 触发；开立时已经说过的只更新内容
//	expected_overdue，且处于事件中或「高」以上      → 触发（计划内的中断转成正常故障；其余与平时一样，升级时才通知）
//	still_down                                      → 现在说的是「不知道好没好」的，补一条还没好（管道按存着的那一条认）
//	severity_raised，且事件处于事件中               → 升级
//	severity_raised，没升级、这一次升到「高」以上   → 触发；早就说过的（高 → 严重）是升级
//	recovery_started，事件升级过                    → 结束，发恢复通知
//	recovery_started，没升级过                      → 开立时说过的发恢复通知；说的是「内存撑满被终止」的安静结束，反复类不动（管道按存着的那一条认）
//	recurred，事件升级过                            → 复发
//	recurred，没升级过，近 24 小时发生次数 ≥ 阈值   → 反复
//	closed                                          → 结束（告警若仍在持续），发恢复通知；另开了一起时写明
//	                                                  （另开的那一起是新的事件号、新的告警，发正常的「触发」）
//	closed_stale                                    → 结束，不发恢复通知
//	new_usual                                       → 结束，说明是谁把什么水平认作了新的平时（不说恢复）
//	其余（created、不到阈值的 recurred 等）         → 不产生告警
//
// 「结束」对没有在持续的告警不起作用（管道会忽略），所以这里不必知道告警当前的状态。
// 没升级过的事件进入恢复观察时，反复类告警不结束、要等事件关闭：否则每抖一次都是「恢复 + 反复」两条。
// 事件告警被策略关掉时不再产生新的告警，但「结束」照常放行 —— 否则已有的告警会永远停在持续中
func IncidentAlert(transition aiops.IncidentTransition, policy *database.NotifyPolicy) (alert.Alert, bool) {
	if transition.Expected != nil {
		return alert.Alert{}, false
	}
	if a, produced, decided := memoryKillAlert(transition, policy); decided {
		return a, produced
	}
	switch transition.Kind {
	case aiops.TransitionCreated:
		if !tellsAtOnce(transition) {
			return alert.Alert{}, false
		}
		return openingAlert(transition, policy, alert.KindFiring, happened(alert.SummaryEscalated, transition))

	case aiops.TransitionExpectedOverdue:
		if transition.Overdue == nil || transition.ToState != aiops.StateIncident && (!tellsAtOnce(transition) || transition.Overdue.Reason == aiops.OverdueCannotTell) {
			return alert.Alert{}, false
		}
		summary := happened(alert.SummaryOverdue, transition)
		summary.Overdue = transition.Overdue
		if transition.Overdue.Reason == aiops.OverdueCannotTell && incidentSeverity(transition.Severity).Rank() > alert.SeverityMedium.Rank() {
			transition.Severity = string(alert.SeverityMedium) // 读不到数据、不知道好没好的，不写成严重
		}
		summary.BlindFrom = transition.BlindFrom
		return openingAlert(transition, policy, alert.KindFiring, summary)

	case aiops.TransitionStillDown:
		a, produced := openingAlert(transition, policy, alert.KindFiring, happened(alert.SummaryStillDown, transition))
		a.AfterCannotTell = true
		return a, produced

	case aiops.TransitionEscalated:
		code := alert.SummaryEscalated
		if transition.Condition != nil {
			code = alert.SummaryCondition
		} else if transition.Detector != nil {
			code = alert.SummaryDetector
		}
		return openingAlert(transition, policy, alert.KindFiring, happened(code, transition))

	case aiops.TransitionSeverityRaised:
		return raisedAlert(transition, policy)

	case aiops.TransitionRecurred:
		if transition.Condition != nil || transition.Detector != nil {
			return alert.Alert{}, false // 条件（含自带条件）事件复发后紧接着升级，由升级那条通知（不重复发两条）
		}
		if transition.ReachedIncident {
			again := happened(alert.SummaryRecurred, transition)
			again.Count = transition.Recurrence
			return openingAlert(transition, policy, alert.KindRecurred, again)
		}
		threshold := policy.WarningFlapThreshold
		if threshold <= 0 || transition.Occurrences24h < threshold {
			return alert.Alert{}, false
		}
		often := happened(alert.SummaryFlapping, transition)
		often.Count = transition.Occurrences24h
		return openingAlert(transition, policy, alert.KindFlapping, often)

	case aiops.TransitionRecoveryStarted:
		if transition.SubjectGone {
			return closingAlert(transition, alert.SummaryFacts{Code: alert.SummarySubjectGone}, false), true
		}
		if c := transition.Condition; c != nil {
			return closingAlert(transition, alert.SummaryFacts{Code: alert.SummaryConditionCleared, Condition: c}, false), true
		}
		if d := transition.Detector; d != nil {
			return closingAlert(transition, alert.SummaryFacts{Code: alert.SummaryDetectorCleared, Detector: d}, false), true
		}
		if end := transition.MemoryEnd; end != nil {
			return closingAlert(transition, alert.SummaryFacts{Code: alert.SummaryMemoryEnd, MemoryEnd: end}, false), true
		}
		return closingAlert(transition, alert.SummaryFacts{Code: alert.SummaryRiskCleared}, false), true

	case aiops.TransitionClosed:
		if transition.NextIncidentID != "" {
			// 这一起的告警在进入恢复观察时已经结束；这里只在它还在持续时收尾，另开的那一起发自己的「触发」
			return closingAlert(transition, alert.SummaryFacts{Code: alert.SummaryNextOpened}, false), true
		}
		return closingAlert(transition, alert.SummaryFacts{Code: alert.SummaryClosed}, false), true

	case aiops.TransitionClosedStale:
		// 主体失联（对象已删除或 Agent 断连）并不是真的恢复：结束告警，但不发恢复通知
		return closingAlert(transition, alert.SummaryFacts{Code: alert.SummaryClosedLost}, true), true

	case aiops.TransitionNewUsual:
		if transition.NewUsual == nil {
			return alert.Alert{}, false
		}
		return closingAlert(transition, alert.SummaryFacts{Code: alert.SummaryNewUsual, NewUsual: transition.NewUsual, At: transition.At}, false), true

	default:
		return alert.Alert{}, false
	}
}

// happened 出了什么事、现在怎样：各种「坏了」的变化共用
func happened(code alert.SummaryCode, t aiops.IncidentTransition) alert.SummaryFacts {
	return alert.SummaryFacts{Code: code, At: t.At, Problem: t.Problem, MemoryKill: t.MemoryKill, Condition: t.Condition, Detector: t.Detector,
		Serving: t.Serving, Behind: t.Behind}
}

// openingAlert 一条「在持续」的告警；事件告警被策略关掉时不产生
func openingAlert(transition aiops.IncidentTransition, policy *database.NotifyPolicy, kind alert.Kind, summary alert.SummaryFacts) (alert.Alert, bool) {
	if !policy.IncidentAlertsEnabled {
		return alert.Alert{}, false
	}
	base := incidentAlertBase(transition)
	// 开始时间是这一轮异常开始的时刻，不是这条变化（如升级）发生的时刻：通知里的持续时间按它算
	startsAt := transition.EpisodeStartedAt
	if startsAt.IsZero() {
		startsAt = transition.At
	}
	base.Status, base.Kind, base.StartsAt, base.WorsenedAt = alert.StatusFiring, kind, startsAt, transition.WorsenedAt
	base.Early = transition.ToState != aiops.StateIncident && !transition.ReachedIncident && kind != alert.KindFlapping
	base.Say(summary)
	return base, true
}

// closingAlert 一条「结束」的告警
func closingAlert(transition aiops.IncidentTransition, summary alert.SummaryFacts, quiet bool) alert.Alert {
	base := incidentAlertBase(transition)
	endsAt := transition.AnomalyEndedAt() // 与事件时长同一个结束时刻：通知里的持续时间与事件页一致
	base.Status, base.Kind, base.EndsAt, base.Quiet = alert.StatusResolved, alert.KindResolved, &endsAt, quiet
	base.NeverEscalated = transition.Kind == aiops.TransitionRecoveryStarted && !transition.ReachedIncident
	base.Say(summary)
	return base
}

// severityBased 条件（含自带检测）开的事件：峰值风险是按严重度换算的常数（aiops.RiskBasisOf），通知里不当风险写
func severityBased(t aiops.IncidentTransition) bool {
	return t.Condition != nil || t.Detector != nil
}

// incidentAlertBase 各种变化共用的部分。
// 指纹用事件号（一个事件一条告警）；标题与标签用主体 —— 领头实体会随 Pod 重建变化，主体不会。
// 标题写成「类型 命名空间/名字 + 什么问题」（alert.TitleText，与页面上的送达记录同一种说法）：
// 告警条件写条件名，系统发现的写主证据，都没有时写「风险异常」；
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
	switch {
	case transition.Detector != nil:
		withDetector(details, transition, transition.Detector)
	case transition.Condition != nil:
		details[alert.DetailConditionName] = transition.Condition.Name
	case transition.Problem != nil:
		details[alert.DetailProblemSignal], details[alert.DetailProblemReason] = transition.Problem.Signal, transition.Problem.Reason
		noteToldOnce(details, transition.Problem)
		if u := transition.Problem.Usual; u != nil {
			details[alert.DetailWorseSince] = u.Since.UTC().Format(time.RFC3339)
		}
	}
	return alert.Alert{
		Fingerprint: alert.IncidentFingerprint(transition.IncidentID),
		Source:      alert.SourceIncident,
		ClusterID:   transition.ClusterID,
		Severity:    incidentSeverity(transition.Severity),
		Labels: map[string]string{
			alert.LabelNamespace:   namespace,
			alert.LabelSubject:     transition.SubjectKey,
			alert.LabelSubjectType: subjectType,
		},
		Details: details,
	}.Named()
}

// withDetector 自带检测开立的事件：记下哪一项、哪个域名（标题按它写）与这一次的值（关闭类不写，保留上一次的）
func withDetector(details map[string]string, transition aiops.IncidentTransition, d *aiops.DetectorTrigger) {
	if d.Key == aiops.DetectorMachineSilent {
		details[alert.DetailMachine] = d.Target
		if d.Silent != nil && d.Silent.Count > 1 {
			details[alert.DetailMachineCount] = strconv.Itoa(d.Silent.Count)
			if d.Silent.All {
				details[alert.DetailMachineAll] = "1"
			}
		}
		return
	}
	details[alert.DetailProbeHost] = d.Target
	closing := transition.Kind == aiops.TransitionRecoveryStarted || transition.Kind == aiops.TransitionClosed || transition.Kind == aiops.TransitionClosedStale
	if model.DetectorKey(d.Key) == model.DetectorCertExpiring {
		details[alert.DetailProbeCheck] = alert.ProbeCheckCertExpiring
		if !closing {
			details[alert.DetailCertDaysLeft] = strconv.Itoa(d.Value)
		}
		return
	}
	details[alert.DetailProbeCheck] = alert.ProbeCheckUnreachable
	if !closing {
		details[alert.DetailProbeFailures] = strconv.Itoa(d.Value)
	}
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
