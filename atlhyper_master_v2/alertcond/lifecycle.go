package alertcond

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/aiops/statemachine"
	"AtlHyper/atlhyper_master_v2/model"
)

// 回到线内持续多久进入恢复观察；观察期与状态机里升级过的事件一致
const (
	clearHold   = 5 * time.Minute
	observation = statemachine.ObservationEscalated
)

type phase int

const (
	phaseIdle       phase = iota // 没有事件（可能正在累计过线时间）
	phaseFiring                  // 事件进行中
	phaseRecovering              // 恢复观察
	phaseAttached                // 并进了同一对象已有的事件（incidentID 是那起事件，不归这条条件管）
)

// hostLookup 同一对象正在进行的事件编号（不含这条条件自己的）；没有为空串
type hostLookup func(subject string) string

// condState 一条条件的判断进度（每轮整体存进库，重启后按存的进度接着判，并与没关闭的条件事件对账）
type condState struct {
	clusterID   string
	phase       phase
	breachSince time.Time // 连续过线的起点；没过线为零
	clearSince  time.Time // 连续在线内的起点；过线时为零
	recovering  time.Time // 进入恢复观察的时刻
	incidentID  string
	recurrence  int
	occurrences []time.Time // 建事件与每次复发的时刻（算近 24 小时次数）
	subject     string
	rootCause   string
	trigger     *aiops.ConditionTrigger // 最近一次的条件与值（通知、时间线用）
	severity    string                  // 最近一次的严重度（条件删掉后关闭时沿用）
}

// step 推进一步，返回要发出的事件变化（按顺序）；第二个返回值为真表示这条状态可以丢掉了。
// host 查同一对象有没有正在进行的事件：条件刚满足时有就并进去，不另开（同一对象只有一起事件）
func (st *condState) step(now time.Time, c *model.AlertCondition, v verdict, trigger *aiops.ConditionTrigger, host hostLookup) ([]emit, bool) {
	// 条件还在、但这一轮没有任何读数（如服务没有请求，错误率无从说起）：既不算过线也不算回到线内。
	// 连续过线与回到线内的计时都断开，等下一次有读数重新算；已在恢复观察的，观察期满照常关闭（进入恢复时已有读数为证，不会卡住）
	if c != nil && c.Enabled && !v.has {
		st.breachSince, st.clearSince = time.Time{}, time.Time{}
		if st.phase == phaseRecovering && now.Sub(st.recovering) >= observation {
			return []emit{st.emit(aiops.TransitionClosed, now, c, v, trigger)}, true
		}
		return nil, st.phase == phaseIdle
	}
	breached := c != nil && c.Enabled && len(v.breached) > 0
	if breached {
		if st.breachSince.IsZero() {
			st.breachSince = now
		}
		st.clearSince = time.Time{}
	} else {
		st.breachSince = time.Time{}
		if st.clearSince.IsZero() {
			st.clearSince = now
		}
	}
	held := breached && now.Sub(st.breachSince) >= time.Duration(c.ForSeconds)*time.Second

	switch st.phase {
	case phaseIdle:
		if !held {
			return nil, !breached
		}
		if id := host(v.subjectKey); id != "" {
			st.phase, st.incidentID, st.subject, st.rootCause = phaseAttached, id, v.subjectKey, v.worst.entityKey
			return []emit{st.emit(aiops.TransitionConditionMatched, now, c, v, trigger)}, false
		}
		st.phase, st.incidentID, st.occurrences = phaseFiring, incident.NewIncidentID(now), []time.Time{st.breachSince}
		st.subject, st.rootCause = v.subjectKey, v.worst.entityKey
		return []emit{st.emit(aiops.TransitionCreated, now, c, v, trigger), st.emit(aiops.TransitionEscalated, now, c, v, trigger)}, false
	case phaseFiring:
		if breached {
			st.rootCause = v.worst.entityKey
		}
		if !breached && now.Sub(st.clearSince) >= clearHold {
			st.phase, st.recovering = phaseRecovering, now
			return []emit{st.emit(aiops.TransitionRecoveryStarted, now, c, v, trigger)}, false
		}
	case phaseRecovering:
		if held {
			st.phase, st.recurrence = phaseFiring, st.recurrence+1
			st.occurrences = append(st.occurrences, st.breachSince)
			st.rootCause = v.worst.entityKey
			return []emit{st.emit(aiops.TransitionRecurred, now, c, v, trigger), st.emit(aiops.TransitionEscalated, now, c, v, trigger)}, false
		}
		if now.Sub(st.recovering) >= observation {
			return []emit{st.emit(aiops.TransitionClosed, now, c, v, trigger)}, true
		}
	case phaseAttached:
		if host(st.subject) != st.incidentID {
			// 那起事件已不在进行（恢复、关闭或换了一起）：不再挂着，按条件自己的进度接着判（仍满足就开自己的或并进新的）
			st.phase, st.incidentID = phaseIdle, ""
			return st.step(now, c, v, trigger, host)
		}
		if !breached && now.Sub(st.clearSince) >= clearHold {
			return nil, true // 回到线内：不再挂着
		}
	}
	return nil, false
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
	if n := len(st.occurrences); n > 0 {
		t.EpisodeStartedAt = st.occurrences[n-1]
	}
	out := emit{transition: t}
	switch kind {
	case aiops.TransitionCreated, aiops.TransitionEscalated, aiops.TransitionRecurred, aiops.TransitionConditionMatched:
		out.transition.Members, out.risk = membersOf(v, risk, c)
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
func membersOf(v verdict, risk float64, c *model.AlertCondition) ([]string, *aiops.SubjectRisk) {
	if c == nil || len(v.breached) == 0 {
		return nil, nil
	}
	sr := &aiops.SubjectRisk{RFinal: risk}
	keys := make([]string, 0, len(v.breached))
	for _, r := range v.breached {
		er := &aiops.EntityRisk{EntityKey: r.entityKey, EntityType: r.kind, Namespace: r.namespace, Name: r.name,
			RLocal: risk, RFinal: risk, RiskLevel: aiops.RiskLevel(risk), FirstAnomaly: 0,
			Signals: []aiops.RiskSignal{{Metric: c.Metric, Score: risk, Detail: signalDetail(c, r.value)}}}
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
