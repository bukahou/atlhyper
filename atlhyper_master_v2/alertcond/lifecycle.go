package alertcond

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// clearHold 回到线内持续多久进入恢复观察
const clearHold = 5 * time.Minute

type phase int

const (
	phaseIdle       phase = iota // 没有事件（可能正在累计过线时间）
	phaseFiring                  // 事件进行中
	phaseRecovering              // 恢复观察
	phaseAttached                // 并进了同一对象已有的事件（incidentID 是那起事件，不归这条条件管）
)

// hostLookup 同一对象正在进行、替得了这条条件说的事件编号（不含这条条件自己的，见 hosts.go）；没有为空串
type hostLookup func(subject string) string

// condState 一条条件的判断进度（每轮整体存进库，重启后按存的进度接着判，并与没关闭的条件事件对账）
type condState struct {
	clusterID   string
	phase       phase
	breachSince time.Time // 连续过线的起点；没过线为零
	clearSince  time.Time // 连续在线内的起点；过线时为零
	recovering  time.Time // 进入恢复观察的时刻（观察期从它算；停机太久时从重启后重新算）
	// recoveredAt 真正进入恢复观察的时刻（停机不改它）：再出问题时据此判同一起还是另开一起；零 = 不知道
	recoveredAt time.Time
	incidentID  string
	recurrence  int
	occurrences []time.Time // 建事件与每次复发的时刻（算近 24 小时次数）
	subject     string
	rootCause   string
	trigger     *aiops.ConditionTrigger // 最近一次的条件与值（通知、时间线用）
	lately      lineRange               // 最近一阵子的数在什么范围里
	severity    string                  // 最近一次的严重度（条件删掉后关闭时沿用）
	// detector 自带检测的进度：哪一项、哪个域名、最近一次的值（用户条件为 nil）
	detector *aiops.DetectorTrigger
	// probeOKAt 这一段回到线内（clearSince 起）失败之后第一次打得开的那次探测；只在内存里，重启后按下一轮的读数补
	probeOKAt time.Time
	// failingFrom 现在这一段连续失败从哪一次探测开始（只有看探测连续失败的有）；每轮按读数取
	failingFrom time.Time
	// exitHold 最近一轮判断时，事件进行中回到线内要保持多久才进入恢复观察（exitRule.hold）；只在内存里，重启后第一轮判断前为 0
	exitHold time.Duration
	// expected 自己开的这起现在是计划内的中断，closable 确认恢复后能不能关：每轮推进前按引擎的登记取（refreshExpected），只在内存里
	expected, closable bool
	// waitingSince 说不准是不是计划内的、从哪一轮开始等的；没在等为零。只在内存里
	waitingSince time.Time
	// apart 恢复观察中再出问题一律另开一起（原来那起或新的这一次是计划内的）：每轮推进时定
	apart    bool
	fromHost // 从并进的那一起上下来的（lately.go）
}

// observed 恢复观察期满了没有；计划内的中断还要来源说能关
func (st *condState) observed(now time.Time) bool {
	if st.expected && !st.closable {
		return false
	}
	return now.Sub(st.recovering) >= aiops.ObservationPeriodOf(st.source(), true, st.expected)
}

// advance 一次推进的结果
type advance int

const (
	advNone    advance = iota
	advHeld            // 没有事件时连续过线够了「持续多久」：该开事件（或并进同一对象已有的），阶段由调用方定
	advRecover         // 事件进行中回到线内满 exitRule.hold：进入恢复观察
	advRecur           // 恢复观察中又连续过线够了：复发
	advReopen          // 恢复观察中又连续过线够了，但恢复后已稳定够久：旧的一起到此结束，另开一起
	advClose           // 观察期满：关闭
)

// exitRule 事件进行中怎样算回到线内
type exitRule struct {
	hold time.Duration // 回到线内持续多久进入恢复观察
	// dirty 没过线、但这一刻（或两轮之间）有过一次不正常：严格恢复的指标不算回到线内，重新计时
	dirty bool
}

// recoveryOf 事件进行中回到线内多久进入恢复观察；strict = 这段时间里每一次都要正常，不只是没过线。
// 看探测连续失败（高于线）的：每一次都打得开满 ProbeRecoverSeconds（成功一次连续失败就清零，只看过没过线时
// 时好时坏会被当成反复恢复）；机器没有声音了的满 machineBackHold；其余回到线内满 clearHold
func recoveryOf(metric, op string) (time.Duration, bool) {
	if metric == MetricProbeFailures && op != model.ConditionOpBelow {
		return time.Duration(model.ProbeRecoverSeconds) * time.Second, true
	}
	if metric == metricMachineSilent {
		return machineBackHold, false
	}
	return clearHold, false
}

// tick 持续与复发的判断（实时与回放共用这一个函数）：按这一刻有没有读数、过没过线推进计时与阶段。
// since 是这次读数代表的那段时间的起点：实时 = now（一刻的读数）；回放 = 这一格的开头（一格的平均过线，算整格都过线）。
// exit 是事件进行中怎样算回到线内。第二个返回值为真表示这条状态可以丢掉了
func (st *condState) tick(now, since time.Time, has, breached bool, hold time.Duration, exit exitRule) (advance, bool) {
	// 没有任何读数（如服务没有请求，错误率无从说起）：既不算过线也不算回到线内。
	// 连续过线与回到线内的计时都断开，等下一次有读数重新算；已在恢复观察的，观察期满照常关闭（进入恢复时已有读数为证，不会卡住）
	if !has {
		st.breachSince, st.clearSince = time.Time{}, time.Time{}
		if st.phase == phaseRecovering && st.observed(now) {
			return advClose, true
		}
		return advNone, st.phase == phaseIdle
	}
	if breached {
		if st.breachSince.IsZero() {
			st.breachSince = since
		}
	} else {
		st.breachSince = time.Time{}
	}
	unsettled := breached || exit.dirty
	if unsettled {
		st.clearSince = time.Time{}
	} else if st.clearSince.IsZero() {
		st.clearSince = since
	}
	held := breached && now.Sub(st.breachSince) >= hold
	cleared := !unsettled && now.Sub(st.clearSince) >= exit.hold

	switch st.phase {
	case phaseIdle:
		if held {
			return advHeld, false
		}
		return advNone, !breached
	case phaseFiring:
		if cleared {
			st.phase, st.recovering, st.recoveredAt = phaseRecovering, now, now
			return advRecover, false
		}
	case phaseRecovering:
		// 条件与自带检测的事件开立即升级：按 aiops.RecurRuleOf 一律是「稳定够久另开」
		if held && (st.apart || aiops.RecurRuleOf(st.source(), true) == aiops.RecurRuleReopen && !model.SameIncidentAfterRecovery(st.recoveredSince(), st.breachSince)) {
			return advReopen, false
		}
		if held {
			st.phase, st.recurrence = phaseFiring, st.recurrence+1
			st.occurrences = append(st.occurrences, st.began())
			return advRecur, false
		}
		if st.observed(now) {
			return advClose, true
		}
	case phaseAttached:
		if cleared {
			return advNone, true // 回到线内：不再挂着
		}
	}
	return advNone, false
}

// exitRule 这一轮事件进行中怎样算回到线内：条件删了或停用按一般的回到线内；严格恢复的指标里，最近一次没打开、
// 或上次起算之后又失败过（两轮之间失败、这一轮又打得开），都重新计时
func (st *condState) exitRule(c *model.AlertCondition, v verdict) exitRule {
	if c == nil || !c.Enabled {
		return exitRule{hold: clearHold}
	}
	hold, strict := recoveryOf(c.Metric, c.Op)
	out := exitRule{hold: hold}
	if strict && v.has {
		last := v.worst.lastFailureAt
		out.dirty = v.worst.failing || (!last.IsZero() && !st.clearSince.IsZero() && last.After(st.clearSince))
	}
	return out
}

// fire 没有事件时过线够久、自己开一起：进入事件进行中，从坏起的时刻算第一次
func (st *condState) fire() {
	st.phase, st.occurrences = phaseFiring, []time.Time{st.began()}
	st.recurrence, st.recovering, st.recoveredAt = 0, time.Time{}, time.Time{}
}

// source 这条进度开的事件的来源：自带检测，或用户定的告警条件
func (st *condState) source() string {
	if st.detector != nil {
		return database.IncidentSourceDetector
	}
	return database.IncidentSourceCondition
}

// recoveredSince 判同一起还是另开一起用的恢复时刻：真正的恢复时刻，不知道时用观察期的起点
func (st *condState) recoveredSince() time.Time {
	if !st.recoveredAt.IsZero() {
		return st.recoveredAt
	}
	return st.recovering
}

// reopen 恢复后稳定够久又出问题：旧的一起到此结束（关闭，指向后一起），另开一起（指向前一起），复发次数从 0 算
func (st *condState) reopen(now time.Time, c *model.AlertCondition, v verdict, trigger *aiops.ConditionTrigger, plan *aiops.ExpectedInterruption) []emit {
	prev, stable := st.incidentID, st.breachSince.Sub(st.recoveredSince())
	closing := st.emit(aiops.TransitionClosed, now, c, v, trigger)
	st.rootCause = v.worst.entityKey
	st.fire()
	st.incidentID = incident.NewIncidentID(now)
	closing.transition.NextIncidentID, closing.transition.StableSeconds = st.incidentID, int64(stable/time.Second)
	created, escalated := st.emit(aiops.TransitionCreated, now, c, v, trigger), st.emit(aiops.TransitionEscalated, now, c, v, trigger)
	created.transition.PreviousIncidentID, escalated.transition.PreviousIncidentID = prev, prev
	created.transition.Expected = plan
	return []emit{closing, created, escalated}
}

// step 实时推进一步，返回要发出的事件变化（按顺序）；第二个返回值为真表示这条状态可以丢掉了。
// host 查同一对象有没有正在进行的事件：条件刚满足时有就并进去，不另开（同一对象只有一起事件）；
// plans 要开的这一次是不是计划内的中断（nil = 一律不是）
func (st *condState) step(now time.Time, c *model.AlertCondition, v verdict, trigger *aiops.ConditionTrigger, host hostLookup, plans planLookup) ([]emit, bool) {
	// 条件删了或停用：当作回到线内（照常走恢复观察与关闭）；条件还在时以这一轮有没有读数为准
	enabled := c != nil && c.Enabled
	has, breached := !enabled || v.has, enabled && len(v.breached) > 0
	var hold time.Duration
	if c != nil {
		hold = time.Duration(c.ForSeconds) * time.Second
	}
	if enabled && v.noNewEvidence {
		// 这一轮没有新证据（服务统计是同一批请求或沿用的）：不推进、不当回到线内，计时原样保留；
		// 已在恢复观察的，观察期满照常关闭（与没有读数时相同）
		if st.phase == phaseRecovering && st.observed(now) {
			return []emit{st.emit(aiops.TransitionClosed, now, c, v, trigger)}, true
		}
		return nil, false
	}
	if st.phase == phaseAttached && has && host(st.subject) != st.incidentID {
		// 那起事件已不在进行（恢复、关闭或换了一起），或替不了它说：不再挂着，按条件自己的进度接着判（仍满足就开自己的或并进新的）
		st.leave(now)
	}
	hold = st.holdNow(hold, v, now)
	exit := st.exitRule(c, v)
	st.exitHold = exit.hold
	plan, wait := st.plan(now, has && breached, hold, v, host, plans)
	if wait {
		return nil, false // 还说不准是不是计划内的：这一轮不开，连续过线的起点照记
	}
	st.failingFrom = v.worst.failingSince
	adv, drop := st.tick(now, now, has, breached, hold, exit)
	st.noteProbeOK(v)
	switch adv {
	case advHeld:
		st.subject, st.rootCause = v.subjectKey, v.worst.entityKey
		if id := host(v.subjectKey); id != "" {
			st.phase, st.incidentID = phaseAttached, id
			return []emit{st.emit(aiops.TransitionConditionMatched, now, c, v, trigger)}, false
		}
		st.fire()
		st.incidentID = incident.NewIncidentID(now)
		created := st.emit(aiops.TransitionCreated, now, c, v, trigger)
		created.transition.Expected = plan
		return []emit{created, st.emit(aiops.TransitionEscalated, now, c, v, trigger)}, false
	case advRecover:
		return []emit{st.emit(aiops.TransitionRecoveryStarted, now, c, v, trigger)}, false
	case advRecur:
		st.rootCause = v.worst.entityKey
		return []emit{st.emit(aiops.TransitionRecurred, now, c, v, trigger), st.emit(aiops.TransitionEscalated, now, c, v, trigger)}, false
	case advReopen:
		return st.reopen(now, c, v, trigger, plan), false
	case advClose:
		return []emit{st.emit(aiops.TransitionClosed, now, c, v, trigger)}, true
	}
	if st.phase == phaseFiring && breached {
		st.rootCause = v.worst.entityKey
	}
	return nil, drop
}

// plan 这一轮要另开一起（或并进同一起算复发）之前，先看这一次中断是不是计划内的；不会开、会并进别的事件的不问。
// 恢复观察中原来那起或这一次是计划内的，一律另开
func (st *condState) plan(now time.Time, breached bool, hold time.Duration, v verdict, host hostLookup, plans planLookup) (*aiops.ExpectedInterruption, bool) {
	st.apart = st.expected
	if !breached || plans == nil || (st.phase != phaseIdle && st.phase != phaseRecovering) {
		st.waitingSince = time.Time{}
		return nil, false
	}
	if st.breachSince.IsZero() {
		st.breachSince = now
	}
	if now.Sub(st.breachSince) < hold || (st.phase == phaseIdle && host(v.subjectKey) != "") {
		return nil, false
	}
	plan, wait := plans(v)
	st.apart = st.apart || plan != nil
	return plan, wait
}

// emit 一次要发出的变化与对应的主体风险（关闭类没有风险）
type emit struct {
	transition aiops.IncidentTransition
	risk       *aiops.SubjectRisk
}

var fromTo = map[aiops.TransitionKind][2]aiops.EntityState{
	aiops.TransitionCreated:         {aiops.StateHealthy, aiops.StateWarning},
	aiops.TransitionEscalated:       {aiops.StateWarning, aiops.StateIncident},
	aiops.TransitionRecoveryStarted: {aiops.StateIncident, aiops.StateRecovery},
	aiops.TransitionRecurred:        {aiops.StateRecovery, aiops.StateWarning},
	aiops.TransitionClosed:          {aiops.StateRecovery, aiops.StateStable},
}

func (st *condState) emit(kind aiops.TransitionKind, now time.Time, c *model.AlertCondition, v verdict, trigger *aiops.ConditionTrigger) emit {
	sev := st.severity
	if c != nil {
		sev = c.Severity
	}
	if sev == "" {
		sev = severity.Medium
	}
	risk := riskForSeverity(sev)
	ft := fromTo[kind]
	t := aiops.IncidentTransition{
		Kind: kind, IncidentID: st.incidentID, ClusterID: st.clusterID, SubjectKey: st.subject, RootCause: st.rootCause,
		FromState: ft[0], ToState: ft[1], Severity: sev, RFinal: risk, PeakRisk: risk, Recurrence: st.recurrence,
		Occurrences24h: st.recent(now), ReachedIncident: kind != aiops.TransitionCreated, Condition: trigger, At: now,
	}
	detail := func(value float64) string { return signalDetail(c, value) }
	if st.detector != nil {
		d := *st.detector
		t.Condition, t.Detector = nil, &d
		detail = func(value float64) string { return detectorSignalDetail(d.Key, int(value)) }
	}
	if n := len(st.occurrences); n > 0 {
		t.EpisodeStartedAt = st.occurrences[n-1]
		if st.breachSince.After(t.EpisodeStartedAt) {
			t.NoticedAt = st.breachSince // 归组照旧按过线的时刻比先后
		}
	}
	if kind == aiops.TransitionRecoveryStarted {
		t.ClearedAt = st.clearSince // 异常的终点：回到线内、一直保持到现在的那一刻
		t.ProbeOKAt = st.probeOKAt  // 服务恢复：失败之后第一次打得开的那次探测（只有看探测连续失败的有）
		if !t.ProbeOKAt.IsZero() && t.ProbeOKAt.Before(t.ClearedAt) && t.ProbeOKAt.After(t.EpisodeStartedAt) {
			t.ClearedAt = t.ProbeOKAt
		}
	}
	out := emit{transition: t}
	switch kind {
	case aiops.TransitionCreated, aiops.TransitionEscalated, aiops.TransitionRecurred, aiops.TransitionConditionMatched, aiops.TransitionExpectedOverdue, aiops.TransitionStillDown:
		out.transition.Members, out.risk = membersOf(v, risk, c, detail)
	}
	return out
}

func (st *condState) recent(now time.Time) int {
	n := 0
	for _, at := range st.occurrences {
		if now.Sub(at) <= 24*time.Hour {
			n++
		}
	}
	return n
}

// riskForSeverity 条件事件的风险取严重度那一档的下沿（风险的分档只在 aiops.SeverityFromRisk 一处，测试核对两边一致）
func riskForSeverity(sev string) float64 {
	switch sev {
	case severity.Critical:
		return 0.9
	case severity.High:
		return 0.7
	default:
		return 0.5
	}
}

// membersOf 过线的对象作为事件成员，最过线的领头；每个成员带一条信号说清过了哪条线
func membersOf(v verdict, risk float64, c *model.AlertCondition, detail func(value float64) string) ([]string, *aiops.SubjectRisk) {
	if c == nil || len(v.breached) == 0 {
		return nil, nil
	}
	sr := &aiops.SubjectRisk{RFinal: risk}
	keys := make([]string, 0, len(v.breached))
	for _, r := range v.breached {
		er := &aiops.EntityRisk{EntityKey: r.entityKey, EntityType: r.kind, Namespace: r.namespace, Name: r.name,
			RLocal: risk, RFinal: risk, RiskLevel: aiops.RiskLevel(risk), FirstAnomaly: 0,
			Signals: []aiops.RiskSignal{{Metric: c.Metric, Score: risk, Detail: detail(r.value)}}}
		sr.Members = append(sr.Members, er)
		keys = append(keys, r.entityKey)
	}
	sr.Lead = sr.Members[0]
	sr.SubjectKey = v.subjectKey
	return keys, sr
}

// signalDetail 时间线与证据里的一句（给人看；程序不读它）
func signalDetail(c *model.AlertCondition, value float64) string {
	op := ">"
	if c.Op == model.ConditionOpBelow {
		op = "<"
	}
	return fmt.Sprintf("告警条件「%s」：%s %s %s", c.Name, model.ConditionValueText(value, c.Threshold.Unit), op, model.ConditionValueText(c.Threshold.Value, c.Threshold.Unit))
}
