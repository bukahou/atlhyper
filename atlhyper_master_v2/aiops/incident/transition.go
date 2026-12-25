// atlhyper_master_v2/aiops/incident/transition.go
// 事件变化的落库：状态机每发出一条 IncidentTransition，在这里换成对事件表、实体表、时间线的写入
package incident

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// 事件实体的角色
const (
	roleRootCause = "root_cause" // 领头实体
	roleAffected  = "affected"   // 其余成员
)

// incidentSeq 自增序列号，避免同一毫秒内多个事件号冲突
var incidentSeq atomic.Int64

// NewIncidentID 分配事件号。
// 事件号在建事件的那一刻就定下、不等写库：写库走重试队列，状态机要靠事件号关联这条事件之后的变化。
func NewIncidentID(now time.Time) string {
	seq := incidentSeq.Add(1)
	return fmt.Sprintf("inc-%d%04d", now.UnixMilli(), seq%10000)
}

// ApplyTransition 把一次事件变化落库。
//
// risk 是触发这次变化的那一轮主体风险；关闭类变化没有对应的评估，为 nil。
// 写入一律走重试队列（见 write_queue.go）：平时入队后当场执行完才返回；写锁被占住时留在队里稍后重试，不丢。
func (s *Store) ApplyTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	if transition.IncidentID == "" {
		return
	}

	var writes []pendingWrite
	switch transition.Kind {
	case aiops.TransitionCreated:
		writes = s.createdWrites(transition, risk)
	case aiops.TransitionEscalated:
		writes = s.escalatedWrites(transition, risk)
	case aiops.TransitionSeverityRaised:
		writes = s.severityRaisedWrites(transition, risk)
	case aiops.TransitionRecoveryStarted:
		writes = s.recoveryStartedWrites(transition)
	case aiops.TransitionRecurred:
		writes = s.recurredWrites(ctx, transition, risk)
	case aiops.TransitionClosed:
		if transition.NextIncidentID != "" {
			writes = s.followedByWrites(transition)
			break
		}
		writes = s.closedWrites(transition, aiops.CloseReasonRecovered, "事件已关闭: 恢复观察期满")
	case aiops.TransitionClosedStale:
		writes = s.closedWrites(transition, aiops.CloseReasonStale, "事件已关闭: 主体长时间没有数据（对象已删除或 Agent 断连）")
	case aiops.TransitionNewUsual:
		writes = s.newUsualWrites(transition)
	case aiops.TransitionConditionMatched:
		writes = s.conditionMatchedWrites(transition, risk)
	case aiops.TransitionExpectedOverdue:
		writes = s.expectedOverdueWrites(transition)
	case aiops.TransitionSeverityCapped:
		writes = s.severityCappedWrites(transition)
	default:
		log.Warn("未知的事件变化，未落库", "kind", transition.Kind, "incident", transition.IncidentID)
		return
	}
	s.submit(ctx, writes...)
}

// createdWrites 健康 → 警告：建事件行、写成员、时间线
func (s *Store) createdWrites(t aiops.IncidentTransition, risk *aiops.SubjectRisk) []pendingWrite {
	id := t.IncidentID
	inc := &database.AIOpsIncident{
		ID:        id,
		ClusterID: t.ClusterID,
		State:     string(t.ToState),
		Severity:  t.Severity,
		Subject:   t.SubjectKey,
		RootCause: t.RootCause,
		PeakRisk:  t.PeakRisk,
		StartedAt: t.At,
		CreatedAt: t.At,
		Source:    database.IncidentSourceDetected,

		PreviousIncidentID: t.PreviousIncidentID,
	}
	switch {
	case t.Condition != nil:
		inc.Source, inc.ConditionID = database.IncidentSourceCondition, t.Condition.ID
	case t.Detector != nil:
		inc.Source, inc.DetectorKey, inc.DetectorTarget = database.IncidentSourceDetector, t.Detector.Key, t.Detector.Target
	}
	if e := t.Expected; e != nil {
		until := e.Until
		inc.ExpectedKind, inc.ExpectedRef, inc.ExpectedLabel, inc.ExpectedUntil = e.Kind, e.Ref, e.Label, &until
	}
	// 事件的开始时间 = 异常的起点（条件开始满足的时刻），开事件的时刻记在 CreatedAt
	if !t.EpisodeStartedAt.IsZero() {
		inc.StartedAt = t.EpisodeStartedAt
	}
	if inc.State == "" {
		inc.State = string(aiops.StateWarning)
	}

	writes := []pendingWrite{
		{"创建事件 " + id, func(ctx context.Context) error { return s.repo.CreateIncident(ctx, inc) }},
	}
	writes = append(writes, s.memberWrites(id, t.RootCause, risk)...)
	writes = append(writes, s.timelineWrite(id, t.At, aiops.TimelineStateChange, t.RootCause, "状态变更: healthy → warning"))
	writes = append(writes, s.leadSignalWrites(id, t.At, risk)...)

	log.Info("事件已创建", "id", id, "subject", t.SubjectKey, "rootCause", t.RootCause, "severity", t.Severity)
	return writes
}

// escalatedWrites 警告 → 事件中：状态、峰值严重度、首次升级时间、根因与成员、时间线
func (s *Store) escalatedWrites(t aiops.IncidentTransition, risk *aiops.SubjectRisk) []pendingWrite {
	id := t.IncidentID
	writes := []pendingWrite{
		s.stateWrite(id, aiops.StateIncident),
		s.severityWrite(t),
		{"记录升级时间 " + id, func(ctx context.Context) error { return s.repo.MarkEscalated(ctx, id, t.At) }},
	}
	writes = append(writes, s.leadWrites(t, risk)...)
	writes = append(writes, s.timelineWrite(id, t.At, aiops.TimelineStateChange, t.RootCause,
		fmt.Sprintf("状态变更 → %s (风险 %s)", aiops.StateIncident, displayRisk(t.RFinal))))
	return append(writes, s.leadSignalWrites(id, t.At, risk)...)
}

// severityRaisedWrites 严重度升高一档以上：峰值严重度、根因与成员、时间线；状态不变
func (s *Store) severityRaisedWrites(t aiops.IncidentTransition, risk *aiops.SubjectRisk) []pendingWrite {
	id := t.IncidentID
	writes := []pendingWrite{s.severityWrite(t)}
	writes = append(writes, s.leadWrites(t, risk)...)
	writes = append(writes, s.timelineWrite(id, t.At, aiops.TimelineSeverityRaised, t.RootCause,
		fmt.Sprintf("严重度升高 → %s (风险 %s)", t.Severity, displayRisk(t.RFinal))))
	return append(writes, s.leadSignalWrites(id, t.At, risk)...)
}

// conditionMatchedWrites 告警条件并进已有事件：严重度只升不降、条件的信号记进证据、一条时间线；状态、根因与成员都不动
func (s *Store) conditionMatchedWrites(t aiops.IncidentTransition, risk *aiops.SubjectRisk) []pendingWrite {
	detail := aiops.ConditionMatchDetail{Severity: t.Severity}
	if t.Condition != nil {
		detail.ConditionID, detail.Condition = t.Condition.ID, t.Condition.Name
	}
	if t.Detector != nil {
		detail.DetectorKey, detail.Target = t.Detector.Key, t.Detector.Target
	}
	raw, _ := json.Marshal(detail) // 都是字符串字段，编码不会失败
	entry := &database.AIOpsIncidentTimeline{IncidentID: t.IncidentID, Timestamp: t.At, EventType: aiops.TimelineConditionMatched, EntityKey: t.RootCause, Detail: string(raw)}
	timeline := pendingWrite{"添加时间线 " + t.IncidentID + " " + aiops.TimelineConditionMatched, func(ctx context.Context) error {
		existing, err := s.repo.GetTimeline(ctx, t.IncidentID)
		if err != nil {
			return err
		}
		if conditionAlreadyMatched(existing, detail) {
			return nil // 条件这边的挂靠只在内存里，重启后会再报一次；同一段里已经记过就不重复
		}
		return s.repo.AddTimeline(ctx, entry)
	}}
	writes := []pendingWrite{s.severityWrite(t), timeline}
	if risk != nil {
		writes = append(writes, s.memberSignalWrites(t.IncidentID, risk.Members, t.At)...)
	}
	log.Info("告警条件并入已有事件", "id", t.IncidentID, "condition", detail.Condition, "detector", detail.DetectorKey, "subject", t.SubjectKey)
	return writes
}

// conditionAlreadyMatched 这条条件（或这项自带检测对这个域名）在事件的当前一段里（最近一次恢复观察或复发之后）已经记过并入
func conditionAlreadyMatched(timeline []*database.AIOpsIncidentTimeline, want aiops.ConditionMatchDetail) bool {
	if want.ConditionID == "" && want.DetectorKey == "" {
		return false
	}
	var last, boundary time.Time
	for _, e := range timeline {
		switch e.EventType {
		case aiops.TimelineRecoveryStarted, aiops.TimelineRecurrence:
			if e.Timestamp.After(boundary) {
				boundary = e.Timestamp
			}
		case aiops.TimelineConditionMatched:
			var d aiops.ConditionMatchDetail
			if json.Unmarshal([]byte(e.Detail), &d) == nil && sameMatcher(d, want) && e.Timestamp.After(last) {
				last = e.Timestamp
			}
		}
	}
	return !last.IsZero() && !last.Before(boundary)
}

// sameMatcher 两条并入记录是不是同一个来源：同一条条件，或同一项自带检测对同一个域名
func sameMatcher(a, b aiops.ConditionMatchDetail) bool {
	if b.ConditionID != "" {
		return a.ConditionID == b.ConditionID
	}
	return a.ConditionID == "" && a.DetectorKey == b.DetectorKey && a.Target == b.Target
}

// recoveryStartedWrites → 恢复观察：状态、至今的峰值风险、时间线。成员不动（这一轮的风险已经回落）
func (s *Store) recoveryStartedWrites(t aiops.IncidentTransition) []pendingWrite {
	id := t.IncidentID
	detail := fmt.Sprintf("状态变更 → %s (风险 %s)", aiops.StateRecovery, displayRisk(t.RFinal))
	if t.SubjectGone {
		detail = fmt.Sprintf("状态变更 → %s (%s)", aiops.StateRecovery, subjectGoneNote)
	}
	ended := t.AnomalyEndedAt()
	writes := []pendingWrite{
		// 时长先于状态写：读的一方把「恢复观察中且时长已记」当成时长已定。时长到异常结束为止（与开始对称，不含清除保持期）
		{"记录异常时长 " + id, func(ctx context.Context) error { return s.repo.SetAnomalyDuration(ctx, id, ended) }},
		s.stateWrite(id, aiops.StateRecovery),
		s.peakRiskWrite(t),
	}
	if ended.Before(t.At) {
		// 复发过的事件按时间线分段，每一段的结束取这一条
		writes = append(writes, s.timelineWrite(id, ended, aiops.TimelineRiskCleared, t.RootCause, ""))
	}
	// 独立类型：进入恢复观察的时刻据此结构化识别（文案前缀不变，旧数据仍靠它兼容）
	return append(writes, s.timelineWrite(id, t.At, aiops.TimelineRecoveryStarted, t.RootCause, detail))
}

// followedByWrites 恢复后稳定够久又出问题、另开了一起：这一起按已恢复关闭（异常时长沿用进入恢复观察时记下的），
// 时间线记一条为什么结束、后一起是谁
func (s *Store) followedByWrites(t aiops.IncidentTransition) []pendingWrite {
	id := t.IncidentID
	raw, _ := json.Marshal(aiops.FollowedByDetail{NextIncidentID: t.NextIncidentID, StableSeconds: t.StableSeconds,
		RecurWithinSeconds: model.IncidentRecurWithinSeconds}) // 字段都是字符串与整数，编码不会失败
	log.Info("恢复后稳定够久又出问题，另开一起，旧的一起到此结束", "id", id, "next", t.NextIncidentID, "stableSeconds", t.StableSeconds)
	return []pendingWrite{
		s.peakRiskWrite(t),
		{"关闭事件 " + id, func(ctx context.Context) error { return s.repo.Resolve(ctx, id, t.At, aiops.CloseReasonRecovered) }},
		s.timelineWrite(id, t.At, aiops.TimelineFollowedBy, t.RootCause, string(raw)),
	}
}

// closedWrites 关闭：至今的峰值风险、结束时间与关闭原因、时间线。严重度是峰值，关闭时保留
func (s *Store) closedWrites(t aiops.IncidentTransition, reason, detail string) []pendingWrite {
	id := t.IncidentID
	return []pendingWrite{
		s.peakRiskWrite(t),
		{"关闭事件 " + id, func(ctx context.Context) error { return s.repo.Resolve(ctx, id, t.At, reason) }},
		s.timelineWrite(id, t.At, aiops.TimelineStateChange, t.RootCause, detail),
	}
}

// expectedOverdueWrites 计划内的中断转成正常故障：转的时刻与一条时间线；编号、开始时刻、状态都不动
func (s *Store) expectedOverdueWrites(t aiops.IncidentTransition) []pendingWrite {
	id := t.IncidentID
	detail := aiops.ExpectedOverdueDetail{}
	if t.Overdue != nil {
		detail = *t.Overdue
	}
	raw, _ := json.Marshal(detail) // 都是字符串字段，编码不会失败
	log.Info("计划内的中断转成正常故障", "id", id, "subject", t.SubjectKey, "kind", detail.Kind, "reason", detail.Reason)
	return []pendingWrite{
		{"计划内的中断转成正常故障 " + id, func(ctx context.Context) error { return s.repo.MarkExpectedOverdue(ctx, id, t.At) }},
		s.timelineWrite(id, t.At, aiops.TimelineExpectedOverdue, t.RootCause, string(raw)),
	}
}

// SetExpected 计划内的中断的起止有变（发布完成后截止时刻提前、期间又发布了一次）
func (s *Store) SetExpected(ctx context.Context, incidentID string, e aiops.ExpectedInterruption) {
	s.submit(ctx, pendingWrite{"更新计划内的中断 " + incidentID, func(ctx context.Context) error {
		return s.repo.SetExpected(ctx, incidentID, e.Ref, e.Label, e.Until)
	}})
}

// ==================== 单步写入 ====================

func (s *Store) stateWrite(incidentID string, state aiops.EntityState) pendingWrite {
	return pendingWrite{"更新事件状态 " + incidentID, func(ctx context.Context) error {
		return s.repo.UpdateState(ctx, incidentID, string(state))
	}}
}

// severityWrite 抬高峰值严重度与峰值风险（库里只升不降）
func (s *Store) severityWrite(t aiops.IncidentTransition) pendingWrite {
	return pendingWrite{"更新峰值严重度 " + t.IncidentID, func(ctx context.Context) error {
		return s.repo.RaiseSeverity(ctx, t.IncidentID, t.Severity, t.PeakRisk)
	}}
}

func (s *Store) peakRiskWrite(t aiops.IncidentTransition) pendingWrite {
	return pendingWrite{"更新峰值风险 " + t.IncidentID, func(ctx context.Context) error {
		return s.repo.UpdatePeakRisk(ctx, t.IncidentID, t.PeakRisk)
	}}
}

// leadWrites 风险抬升类变化共有的两步：事件的根因写成变化里的源头（由状态机定）、成员写入实体表
func (s *Store) leadWrites(t aiops.IncidentTransition, risk *aiops.SubjectRisk) []pendingWrite {
	var writes []pendingWrite
	if t.RootCause != "" {
		writes = append(writes, pendingWrite{"更新根因 " + t.IncidentID, func(ctx context.Context) error {
			return s.repo.UpdateRootCause(ctx, t.IncidentID, t.RootCause)
		}})
	}
	return append(writes, s.memberWrites(t.IncidentID, t.RootCause, risk)...)
}

// leadSignalWrites 一条「异常检测」时间线：写明领头实体由哪些信号推动
func (s *Store) leadSignalWrites(incidentID string, at time.Time, risk *aiops.SubjectRisk) []pendingWrite {
	if risk == nil || risk.Lead == nil {
		return nil
	}
	// 时间线只写领头；证据记下全部成员的信号（成员各自中了什么、几个中招）
	return append([]pendingWrite{s.signalTimelineWrite(incidentID, at, risk.Lead)}, s.memberSignalWrites(incidentID, risk.Members, at)...)
}

// memberWrites 把本轮有风险的成员写进事件实体表：源头（rootCause，由状态机定）为 root_cause，其余为 affected。
//
// 已在表里的成员更新为本轮的风险值，新出现的成员补进去，不在本轮的成员保留原样；
// 原来的 root_cause 若已不是源头，降为 affected，表里始终只有一个 root_cause。
//
// 成员的值在这里就拷贝下来：写入可能被推迟重试，届时评分器里的对象已是下一轮的了。
func (s *Store) memberWrites(incidentID, rootCause string, risk *aiops.SubjectRisk) []pendingWrite {
	if risk == nil || len(risk.Members) == 0 {
		return nil
	}

	leadEntity := rootCause
	members := make([]*database.AIOpsIncidentEntity, len(risk.Members))
	for i, member := range risk.Members {
		role := roleAffected
		if member.EntityKey == leadEntity {
			role = roleRootCause
		}
		entityType := member.EntityType
		if entityType == "" {
			entityType = aiops.ExtractEntityType(member.EntityKey)
		}
		members[i] = &database.AIOpsIncidentEntity{
			IncidentID: incidentID,
			EntityKey:  member.EntityKey,
			EntityType: entityType,
			RLocal:     member.RLocal,
			RFinal:     member.RFinal,
			Role:       role,
		}
	}

	return []pendingWrite{{"写入事件成员 " + incidentID, func(ctx context.Context) error {
		if leadEntity != "" {
			existing, err := s.repo.GetEntities(ctx, incidentID)
			if err != nil {
				return err
			}
			for _, entity := range existing {
				if entity.Role != roleRootCause || entity.EntityKey == leadEntity {
					continue
				}
				entity.Role = roleAffected
				if err := s.repo.AddEntity(ctx, entity); err != nil { // (incident_id, entity_key) 主键覆盖写
					return err
				}
			}
		}
		for _, member := range members {
			if err := s.repo.AddEntity(ctx, member); err != nil {
				return err
			}
		}
		return nil
	}}}
}
