// atlhyper_master_v2/aiops/statemachine/trigger.go
// 状态评估 + 转换触发 + 事件变化的组装
package statemachine

import (
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// AbsenceCheck 主体这一轮不在评估里时，能不能据此认定它的对象已删除：能为 nil；
// 不能时给出判不了的那一路（判它在不在的那一类这一轮没采到）
type AbsenceCheck func(subjectKey string) *aiops.EvidenceGap

// Evaluate 评估一个集群里所有主体的状态转换（这一轮不在的主体都能按对象已删除判）
func (sm *StateMachine) Evaluate(
	ctx context.Context,
	clusterID string,
	subjectRisks map[string]*aiops.SubjectRisk,
) {
	sm.EvaluateWithAbsence(ctx, clusterID, subjectRisks, nil)
}

// EvaluateWithAbsence 同 Evaluate；absence 给出这一轮不在的主体能不能按对象已删除判（nil = 都能）。
//
// 分三段：先看哪几个主体这一轮要新开（或复发），到锁外问清它们是不是计划内的（要读库）；再拿这个集群的锁把这一轮评完，
// 期间只改内存；放开锁之后把变化按先后交给处理方（落库、归组、发给订阅者），交完才返回。
// 同一个集群的评估由调用方保证一轮一轮来
func (sm *StateMachine) EvaluateWithAbsence(
	ctx context.Context,
	clusterID string,
	subjectRisks map[string]*aiops.SubjectRisk,
	absence AbsenceCheck,
) {
	c, now := sm.clusterOf(clusterID), sm.clock()
	plans := sm.lookUpPlans(ctx, sm.openingsDue(clusterID, c, subjectRisks, now))
	sm.evaluateRound(ctx, clusterID, c, subjectRisks, absence, plans, now)
	sm.deliver(c)
}

// evaluateRound 拿着这个集群的锁评一轮，变化排进 outbox
func (sm *StateMachine) evaluateRound(ctx context.Context, clusterID string, c *clusterEntries, subjectRisks map[string]*aiops.SubjectRisk,
	absence AbsenceCheck, plans plannedOpenings, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for subjectKey, risk := range subjectRisks {
		if risk == nil {
			continue
		}
		entry := c.getOrCreate(clusterID, subjectKey)
		entry.LastRFinal = risk.RFinal
		entry.LastEvaluatedAt = now.Unix()
		entry.GoneSince = 0
		sm.refreshExpected(entry)

		sm.evaluateSubject(ctx, c, entry, risk, plans, now)
	}

	sm.handleGoneSubjects(ctx, clusterID, c, subjectRisks, absence, now)
}

// plannedOpenings 这一轮要新开的主体 → 是不是计划内的中断（不是为 nil）；nil = 没接上判断的来源，都不是
type plannedOpenings map[string]*aiops.ExpectedInterruption

// openingsDue 这一轮哪几个主体要新开一起（或复发）：在条目的副本上照评估的同一套判断走一遍，不改条目。没接上判断的来源时不用问，为 nil
func (sm *StateMachine) openingsDue(clusterID string, c *clusterEntries, subjectRisks map[string]*aiops.SubjectRisk, now time.Time) []Opening {
	if _, plan := sm.hooks(); plan == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	openings := []Opening{}
	for subjectKey, risk := range subjectRisks {
		entry := c.entries[subjectKey]
		if risk == nil || entry == nil { // 第一次见到的主体这一轮才开始计时，开不了
			continue
		}
		preview := *entry
		sm.refreshExpected(&preview)
		if to, due, _ := advance(&preview, risk, now); due && opensIncident(entry.CurrentState, to) {
			openings = append(openings, Opening{ClusterID: clusterID, SubjectKey: subjectKey, Onset: time.Unix(onsetOfTransition(&preview, now), 0).In(now.Location()), At: now, Risk: risk})
		}
	}
	return openings
}

// lookUpPlans 逐个问要新开的是不是计划内的（没拿着锁：要读库）
func (sm *StateMachine) lookUpPlans(ctx context.Context, openings []Opening) plannedOpenings {
	_, plan := sm.hooks()
	if plan == nil {
		return nil
	}
	plans := make(plannedOpenings, len(openings))
	for _, o := range openings {
		plans[o.SubjectKey] = plan(ctx, o)
	}
	return plans
}

// opensIncident 这次转换是不是新出的问题（建事件、恢复观察中又出问题）
func opensIncident(from, to aiops.EntityState) bool {
	return to == aiops.StateWarning && (from == aiops.StateHealthy || from == aiops.StateRecovery)
}

// handleGoneSubjects 本集群里这一轮评估没出现的主体：对象已被删除。
//
// 能跑到这里说明 Agent 还在上报，所以「不在」本身就是确定的信息：
//   - 刷新 LastEvaluatedAt，不让它被当成失联关闭（失联只留给 Agent 断连）
//   - 连续消失满 goneHold：警告 / 事件中的进入恢复观察（标明对象已删除）；没有事件的条目直接清掉；
//     已在恢复观察的照常等观察期满
//
// 这一轮一个主体都没有时（快照异常）不做判断。判它在不在的那一类这一轮没采到时（absence 给出缺口），
// 不计消失、保留现状；能判时离上一次能判超过容许的缺口，消失从这一轮重新计
func (sm *StateMachine) handleGoneSubjects(ctx context.Context, clusterID string, c *clusterEntries, subjectRisks map[string]*aiops.SubjectRisk, absence AbsenceCheck, now time.Time) {
	if len(subjectRisks) == 0 {
		return
	}
	for subjectKey, entry := range c.entries {
		if _, present := subjectRisks[subjectKey]; present {
			continue
		}
		entry.LastEvaluatedAt = now.Unix()
		if absence != nil {
			if gap := absence(subjectKey); gap != nil {
				entry.EvidenceGaps = []aiops.EvidenceGap{*gap}
				continue
			}
		}
		entry.EvidenceGaps = nil
		if entry.GoneSince == 0 || gapTooLong(entry, now) {
			entry.GoneSince = now.Unix()
		}
		entry.LastFreshAt = now.Unix()
		if now.Sub(time.Unix(entry.GoneSince, 0)) < goneHold {
			continue
		}
		switch {
		case entry.IncidentID == "":
			delete(c.entries, subjectKey)
		case entry.CurrentState == aiops.StateWarning || entry.CurrentState == aiops.StateIncident:
			from, goneSince := entry.CurrentState, time.Unix(entry.GoneSince, 0).In(now.Location())
			entry.CurrentState = aiops.StateRecovery
			entry.RecoveryStartedAt = now.Unix()
			entry.ConditionMetSince, entry.ConditionTarget = 0, ""
			sm.emit(ctx, c, aiops.TransitionRecoveryStarted, entry, from, nil, now, func(t *aiops.IncidentTransition) {
				t.SubjectGone, t.ClearedAt = true, goneSince
			})
			log.Info("主体的对象已删除，进入恢复观察", "cluster", clusterID, "subject", subjectKey, "incident", entry.IncidentID)
		}
	}
}

// exitCondition 当前状态下正在满足的出口条件
type exitCondition struct {
	to          aiops.EntityState
	minDuration time.Duration
}

// matchExitCondition 当前状态下第一个满足的出口条件；都不满足返回 nil（now 为这一轮评估的时刻）。
// 警告有两个出口，先看恢复再看升级。
func matchExitCondition(entry *aiops.StateMachineEntry, rFinal float64, now time.Time) *exitCondition {
	switch entry.CurrentState {
	case aiops.StateHealthy:
		if rFinal > riskRaised {
			return &exitCondition{aiops.StateWarning, raisedHold}
		}
	case aiops.StateWarning:
		if rFinal < riskCleared {
			return &exitCondition{aiops.StateRecovery, warningClearedHold}
		}
		if rFinal > riskEscalated {
			return &exitCondition{aiops.StateIncident, escalatedHold}
		}
	case aiops.StateIncident:
		if rFinal < riskCleared {
			return &exitCondition{aiops.StateRecovery, incidentClearedHold}
		}
	case aiops.StateRecovery:
		if rFinal > riskRaised {
			if entry.ReachedIncident && !reopensAfterRecovery(entry, recurOnset(entry, now)) {
				return &exitCondition{aiops.StateWarning, 0} // 升级过的事件：恢复后不久的复发立即生效
			}
			// 没升级过的复发，以及升级过的恢复后稳定够久、要另开一起的：与新事件一样持续 raisedHold
			return &exitCondition{aiops.StateWarning, raisedHold}
		}
	}
	return nil
}

// evaluateSubject 评估单个主体：先看状态转换，没有转换再看严重度是否升档。
// 这一轮的数据撑不起正在满足的出口时暂停：不推进、不清零、不升档（保留上一个已确认的状态）——
// 抬升类（开立、升级、复发）只有旧读数撑着，或回落时主体所依据的某一路采集断了。
// 依据断了超过容许的缺口，正在计的保持期从依据回来那一轮重新计
func (sm *StateMachine) evaluateSubject(
	ctx context.Context,
	c *clusterEntries,
	entry *aiops.StateMachineEntry,
	risk *aiops.SubjectRisk,
	plans plannedOpenings,
	now time.Time,
) {
	to, due, paused := advance(entry, risk, now)
	if paused {
		return
	}
	if due {
		plan, asked := plans[entry.SubjectKey]
		if plans != nil && !asked && opensIncident(entry.CurrentState, to) {
			// 看的时候还不到、现在到了：两次之间条目只会被关闭删掉（重新计时），走不到这里。真走到了就等下一轮问清再开，不在锁里读库
			log.Warn("要开的这一起还没问过是不是计划内的，下一轮再开", "cluster", entry.ClusterID, "subject", entry.SubjectKey)
			return
		}
		sm.transition(ctx, c, entry, risk, to, plan, now)
		entry.ConditionMetSince, entry.ConditionTarget = 0, ""
		return
	}

	// 严重度是峰值：警告 / 事件中时，本轮风险落入更高一档就升档
	if entry.CurrentState == aiops.StateWarning || entry.CurrentState == aiops.StateIncident {
		before := entry.Severity
		if raiseSeverity(entry, risk) {
			sm.emit(ctx, c, aiops.TransitionSeverityRaised, entry, entry.CurrentState, risk, now, func(t *aiops.IncidentTransition) { t.PreviousSeverity = before })
		}
		sm.noteSeverityCap(ctx, c, entry, risk, now)
	}
}

// advance 按这一轮的风险走条目上的计时、峰值与源头，返回保持期已满、该转到哪个状态（due = 该转了）；
// paused = 这一轮的数据撑不起，什么都不动。只改传进来的条目：评估前看「这一轮要不要新开」时拿副本走
func advance(entry *aiops.StateMachineEntry, risk *aiops.SubjectRisk, now time.Time) (to aiops.EntityState, due, paused bool) {
	gaps := risk.EvidenceGaps()
	entry.EvidenceGaps = gaps
	if lt := risk.LowTrafficBasis(); lt != nil && lt.NewFailure && isOpen(entry) {
		entry.NewEvidenceSinceOpen = true // 开立之后又有新的失败（开立那一轮之前的不算）
	}
	cond := matchExitCondition(entry, risk.RFinal, now)
	if cond != nil && !conditionSupported(entry, cond, risk, now) {
		if len(gaps) == 0 { // 只是没有新请求：采集照常，不算缺口
			entry.LastFreshAt = now.Unix()
		}
		return "", false, true
	}
	if cond != nil && entry.ConditionMetSince != 0 && entry.ConditionTarget == cond.to && gapTooLong(entry, now) {
		entry.ConditionMetSince = now.Unix()
	}
	entry.LastFreshAt = now.Unix()

	basis := risk.BasisRFinal()
	if entry.IncidentID != "" && basis > entry.PeakRisk {
		entry.PeakRisk = basis
	}
	if entry.IncidentID != "" && (entry.CurrentState == aiops.StateWarning || entry.CurrentState == aiops.StateIncident) {
		followRoot(entry, risk, now)
	}

	if cond == nil {
		entry.ConditionMetSince, entry.ConditionTarget = 0, ""
		return "", false, false
	}
	if entry.ConditionMetSince == 0 || entry.ConditionTarget != cond.to {
		entry.ConditionMetSince, entry.ConditionTarget = now.Unix(), cond.to
	}
	due = now.Sub(time.Unix(entry.ConditionMetSince, 0)) >= cond.minDuration && escalationBacked(entry, cond, risk)
	return cond.to, due, false
}

// onsetOfTransition 这次转换的异常起点：条件开始满足的时刻（建事件要持续 2 分钟，起点比开事件早 2 分钟），不是转换这一刻
func onsetOfTransition(entry *aiops.StateMachineEntry, now time.Time) int64 {
	if entry.ConditionMetSince != 0 && entry.ConditionMetSince < now.Unix() {
		return entry.ConditionMetSince
	}
	return now.Unix()
}

// conditionSupported 这一轮的数据撑不撑得起正在满足的出口：
//   - 抬升类（通往警告、事件中）：只按这一轮新证据算的风险也满足才算数
//   - 回落（通往恢复观察）：主体所依据的各路这一轮都采到了才算数（同一批请求再读到的服务统计带的是上一次的判定，不挡）
func conditionSupported(entry *aiops.StateMachineEntry, cond *exitCondition, risk *aiops.SubjectRisk, now time.Time) bool {
	if risk.Evidence == nil {
		return true
	}
	if cond.to == aiops.StateRecovery {
		return len(risk.Evidence.Gaps) == 0 && !risk.Evidence.Relearning
	}
	fresh := matchExitCondition(entry, risk.Evidence.FreshRFinal, now)
	return fresh != nil && fresh.to == cond.to
}

// isOpen 条目上有一起在进行（警告 / 事件中）的事件
func isOpen(entry *aiops.StateMachineEntry) bool {
	return entry.IncidentID != "" && (entry.CurrentState == aiops.StateWarning || entry.CurrentState == aiops.StateIncident)
}

// escalationBacked 升级（警告 → 事件中）有没有依据：低流量服务的失败信号撑着的主体，要开立之后见到过新的依据
// （NewEvidenceSinceOpen），或同时有别的信号（去掉这些失败信号、只按新证据算的风险自己就到了警告的程度，是独立的印证，
// 按合起来的风险照常升级，不压掉它）；都没有时保持期照常计着、不清零，等新的依据。别的转换不受影响
func escalationBacked(entry *aiops.StateMachineEntry, cond *exitCondition, risk *aiops.SubjectRisk) bool {
	lt := risk.LowTrafficBasis()
	if cond.to != aiops.StateIncident || lt == nil || entry.NewEvidenceSinceOpen {
		return true
	}
	return lt.OtherRFinal > riskRaised
}

// gapTooLong 离上一次依据都采到的评估超过了容许的缺口（重启后还没有记录时不算）
func gapTooLong(entry *aiops.StateMachineEntry, now time.Time) bool {
	return entry.LastFreshAt != 0 && now.Sub(time.Unix(entry.LastFreshAt, 0)) > evidenceGapTolerance
}

// transition 执行状态转换并发出对应的事件变化。plan 新出的问题是计划内的中断时是哪一次（评估前已问好），不是为 nil；
// 恢复观察中的正常故障遇上计划内的中断：一律另开一起，不算它的复发
func (sm *StateMachine) transition(
	ctx context.Context,
	c *clusterEntries,
	entry *aiops.StateMachineEntry,
	risk *aiops.SubjectRisk,
	to aiops.EntityState,
	plan *aiops.ExpectedInterruption,
	now time.Time,
) {
	from := entry.CurrentState
	entry.CurrentState = to

	// 通知、详情页与 AI 上下文的「开始时间 / 持续时间」都按它算
	onset := onsetOfTransition(entry, now)

	var kind aiops.TransitionKind
	var adjust []func(*aiops.IncidentTransition)
	reopen := from == aiops.StateRecovery && to == aiops.StateWarning && (plan != nil || reopensAfterRecovery(entry, onset))
	if reopen {
		// 升级过的事件恢复后稳定够久又出问题：旧的一起按已恢复收尾（指向后一起），下面按新事件另开一起（指向前一起）
		prev, next, stable := entry.IncidentID, sm.newIncidentID(now), int64(0)
		if entry.RecoveryStartedAt != 0 {
			stable = onset - entry.RecoveryStartedAt
		}
		entry.CurrentState = aiops.StateStable
		sm.emit(ctx, c, aiops.TransitionClosed, entry, aiops.StateRecovery, nil, now, func(t *aiops.IncidentTransition) {
			t.NextIncidentID, t.StableSeconds = next, stable
		})
		entry.CurrentState, entry.RecoveryStartedAt = to, 0
		from = aiops.StateHealthy
		adjust = append(adjust, func(t *aiops.IncidentTransition) { t.PreviousIncidentID = prev })
		entry.IncidentID = next
	}
	switch {
	case from == aiops.StateHealthy && to == aiops.StateWarning:
		kind = aiops.TransitionCreated
		if !reopen {
			entry.IncidentID = sm.newIncidentID(now)
		}
		entry.PeakRisk = risk.BasisRFinal()
		entry.Severity = ""
		entry.ReachedIncident = false
		entry.Recurrence = 0
		entry.OccurrenceTimes = []int64{now.Unix()}
		entry.EpisodeStartedAt = onset
		entry.RootCause, entry.RootOnset = "", 0 // 新的一起事件：源头重新取
		entry.NewEvidenceSinceOpen = false
		entry.SeverityCapNoted = false
		adjust = append(adjust, func(t *aiops.IncidentTransition) { t.Expected = plan })

	case to == aiops.StateIncident:
		kind = aiops.TransitionEscalated
		entry.ReachedIncident = true

	case to == aiops.StateRecovery:
		kind = aiops.TransitionRecoveryStarted
		entry.RecoveryStartedAt = now.Unix()
		// 异常的终点与起点对称：风险降到清除门槛以下、一直保持到现在的那一刻（保持期里回升过的，计时已清零，取最后一次）
		clearedAt := time.Unix(onset, 0).In(now.Location())
		adjust = append(adjust, func(t *aiops.IncidentTransition) { t.ClearedAt = clearedAt })

	case from == aiops.StateRecovery && to == aiops.StateWarning:
		kind = aiops.TransitionRecurred
		entry.RecoveryStartedAt = 0 // 复发：观察期作废，下次恢复重新计
		entry.Recurrence++
		entry.OccurrenceTimes = append(recentOccurrences(entry.OccurrenceTimes, now), now.Unix())
		entry.EpisodeStartedAt = onset
		entry.NewEvidenceSinceOpen = false // 复发：新依据从这一次复发起重新记
	}

	if kind != aiops.TransitionRecoveryStarted {
		// 风险抬升类的转换：严重度升档并在这条变化里带出，不另发 severity_raised（升高之前的那一档一起带出；新开的一起从空升起，不算升高）
		before := entry.Severity
		if raiseSeverity(entry, risk) && before != "" {
			adjust = append(adjust, func(t *aiops.IncidentTransition) { t.PreviousSeverity = before })
		}
		followRoot(entry, risk, now)
	}

	sm.emit(ctx, c, kind, entry, from, risk, now, adjust...)
	if kind != aiops.TransitionRecoveryStarted {
		sm.noteSeverityCap(ctx, c, entry, risk, now)
	}

	log.Info("状态转换",
		"cluster", entry.ClusterID,
		"subject", entry.SubjectKey,
		"incident", entry.IncidentID,
		"from", from,
		"to", to,
		"rFinal", risk.RFinal,
	)
}

// recurOnset 恢复观察中这一次超门槛从什么时候开始：已经在计「回到警告」时取开始计的时刻，否则就是这一轮。
// 另开一起还是并在同一起按它判（与 transition 里的 onset 同一个时刻）
func recurOnset(entry *aiops.StateMachineEntry, now time.Time) int64 {
	if entry.ConditionMetSince != 0 && entry.ConditionTarget == aiops.StateWarning {
		return entry.ConditionMetSince
	}
	return now.Unix()
}

// reopensAfterRecovery 恢复观察中再出问题时要不要另开一起：按 aiops.RecurRuleOf 只看升级到过「事件中」的事件，与告警条件开的事件同一条规则
// （model.SameIncidentAfterRecovery：恢复后稳定满 model.IncidentRecurWithinSeconds 才另开）；只到警告的照旧并在同一起，
// 「反复」按这一起的复发次数数。恢复时刻不知道时不另开
func reopensAfterRecovery(entry *aiops.StateMachineEntry, onset int64) bool {
	if entry.Expected {
		return entry.RecoveryStartedAt != 0 // 计划内的中断恢复后又出问题：一律另开一起，不算它的复发
	}
	if aiops.RecurRuleOf(database.IncidentSourceDetected, entry.ReachedIncident) != aiops.RecurRuleReopen || entry.RecoveryStartedAt == 0 {
		return false
	}
	return !model.SameIncidentAfterRecovery(time.Unix(entry.RecoveryStartedAt, 0), time.Unix(onset, 0))
}

// MarkOverdue 一起计划内的中断转成正常故障：状态不变，发一次 expected_overdue（带这一轮的风险）；条目已不是这一起时不做事
func (sm *StateMachine) MarkOverdue(ctx context.Context, clusterID, subjectKey, incidentID, reason string, risk *aiops.SubjectRisk) {
	c := sm.clusterOf(clusterID)
	if sm.markOverdueIn(ctx, c, subjectKey, incidentID, reason, risk) {
		sm.deliver(c)
	}
}

func (sm *StateMachine) markOverdueIn(ctx context.Context, c *clusterEntries, subjectKey, incidentID, reason string, risk *aiops.SubjectRisk) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := c.entries[subjectKey]
	if entry == nil || entry.IncidentID != incidentID {
		return false
	}
	sm.emit(ctx, c, aiops.TransitionExpectedOverdue, entry, entry.CurrentState, risk, sm.clock(), func(t *aiops.IncidentTransition) {
		t.Overdue = &aiops.ExpectedOverdueDetail{Reason: reason}
	})
	entry.Expected, entry.ExpectedClosable = false, false
	return true
}

// raiseSeverity 本轮风险（只按新证据算的那一份）对应的严重度高于已记录的峰值时升档，返回是否升了。
// 对应的严重度经 SubjectRisk.Severity 封顶（工作负载的可用副本够数时最高到「高」）；已记下的峰值不回头降
func raiseSeverity(entry *aiops.StateMachineEntry, risk *aiops.SubjectRisk) bool {
	current, _ := risk.Severity()
	if severity.Rank(current) <= severity.Rank(entry.Severity) {
		return false
	}
	entry.Severity = current
	return true
}

// noteSeverityCap 这一轮严重度被封住（风险本来该到的档高于事件现在的严重度）时记一条 severity_capped，每起事件只记第一次。
// 事件的严重度已经在封顶那一档之上的（封顶之前就升上去的）不记
func (sm *StateMachine) noteSeverityCap(ctx context.Context, c *clusterEntries, entry *aiops.StateMachineEntry, risk *aiops.SubjectRisk, now time.Time) {
	if entry.IncidentID == "" || entry.SeverityCapNoted || risk == nil {
		return
	}
	_, capped := risk.Severity()
	if capped == nil || severity.Rank(entry.Severity) >= severity.Rank(capped.RiskSeverity) {
		return
	}
	entry.SeverityCapNoted = true
	sm.emit(ctx, c, aiops.TransitionSeverityCapped, entry, entry.CurrentState, risk, now, func(t *aiops.IncidentTransition) { t.SeverityCap = capped })
}

// followRoot 事件的根因实体（故障链的源头）跟着本轮的领头走，但只在领头「开始出问题更早」时才换：
//   - 还没有源头：取本轮带风险的领头
//   - 领头就是源头：源头开始出问题的时刻取更早的那个
//   - 领头是别的成员：它开始出问题的时刻早于源头才换；源头的时刻不知道时不换
//
// 健康的成员（风险为 0）不当源头。滚动更新新起的 Pod 开始出问题一定晚于源头，所以取代不了它
func followRoot(entry *aiops.StateMachineEntry, risk *aiops.SubjectRisk, now time.Time) {
	lead := risk.Lead
	if lead == nil || lead.RFinal <= 0 {
		return
	}
	onset := onsetOf(lead, now)
	switch {
	case entry.RootCause == "":
		entry.RootCause, entry.RootOnset = lead.EntityKey, onset
	case lead.EntityKey == entry.RootCause:
		if entry.RootOnset == 0 || onset < entry.RootOnset {
			entry.RootOnset = onset
		}
	case entry.RootOnset != 0 && onset < entry.RootOnset:
		entry.RootCause, entry.RootOnset = lead.EntityKey, onset
	}
}

// onsetOf 成员开始出问题的时刻：风险评分器记下的首次异常；没有（风险只来自依赖传播）时算作现在
func onsetOf(member *aiops.EntityRisk, now time.Time) int64 {
	if member.FirstAnomaly > 0 {
		return member.FirstAnomaly
	}
	return now.Unix()
}

// recentOccurrences 去掉滑出 24 小时窗口的发生时刻
func recentOccurrences(times []int64, now time.Time) []int64 {
	cutoff := now.Add(-occurrenceWindow).Unix()
	recent := make([]int64, 0, len(times)+1)
	for _, at := range times {
		if at > cutoff {
			recent = append(recent, at)
		}
	}
	return recent
}

// emit 组装一条字段齐全的事件变化：当下让处理方记进内存，再排进 outbox，出锁之后交（deliver）。
// risk 为 nil 表示没有对应的评估（关闭类）
func (sm *StateMachine) emit(
	ctx context.Context,
	c *clusterEntries,
	kind aiops.TransitionKind,
	entry *aiops.StateMachineEntry,
	from aiops.EntityState,
	risk *aiops.SubjectRisk,
	now time.Time,
	adjust ...func(*aiops.IncidentTransition),
) {
	entry.OccurrenceTimes = recentOccurrences(entry.OccurrenceTimes, now)

	transition := aiops.IncidentTransition{
		Kind:            kind,
		IncidentID:      entry.IncidentID,
		ClusterID:       entry.ClusterID,
		SubjectKey:      entry.SubjectKey,
		RootCause:       entry.RootCause,
		FromState:       from,
		ToState:         entry.CurrentState,
		Severity:        entry.Severity,
		RFinal:          entry.LastRFinal,
		PeakRisk:        entry.PeakRisk,
		Recurrence:      entry.Recurrence,
		Occurrences24h:  len(entry.OccurrenceTimes),
		ReachedIncident: entry.ReachedIncident,
		At:              now,
	}
	if entry.EpisodeStartedAt != 0 {
		transition.EpisodeStartedAt = time.Unix(entry.EpisodeStartedAt, 0).In(now.Location())
	}
	if risk != nil {
		transition.RFinal = risk.RFinal
		for _, member := range risk.Members {
			transition.Members = append(transition.Members, member.EntityKey)
		}
	}

	for _, fn := range adjust {
		fn(&transition)
	}
	sm.handler.NoteTransition(&transition)
	c.outbox = append(c.outbox, emission{ctx, transition, risk})
}
