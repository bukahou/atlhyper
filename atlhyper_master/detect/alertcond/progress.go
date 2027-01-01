package alertcond

import (
	"context"
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// outageTolerance 停机（两轮判断之间）超过这么久，重启后过线 / 回到线内的计时与恢复观察从现在起重新算：
// 停机期间的读数不知道，不当作一直过线或一直在线内。短于它（如发版换 Pod）则接着算
const outageTolerance = 10 * time.Minute

// 进度表里的阶段名
var phaseNames = map[phase]string{
	phaseIdle:       "idle",
	phaseFiring:     "firing",
	phaseRecovering: "recovering",
	phaseAttached:   "attached",
}

func phaseByName(name string) (phase, bool) {
	for p, n := range phaseNames {
		if n == name {
			return p, true
		}
	}
	return phaseIdle, false
}

func optionalTime(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

func timeOrZero(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return *at
}

// toProgress 一条条件的进度 → 进度表的一行
func (st *condState) toProgress(conditionID string, evaluatedAt time.Time) *database.AlertConditionProgress {
	p := &database.AlertConditionProgress{
		ConditionID: conditionID, ClusterID: st.clusterID, Phase: phaseNames[st.phase],
		BreachSince: optionalTime(st.breachSince), ClearSince: optionalTime(st.clearSince), RecoveringAt: optionalTime(st.recovering),
		IncidentID: st.incidentID, Recurrence: st.recurrence, Occurrences: append([]time.Time(nil), st.occurrences...),
		Subject: st.subject, RootCause: st.rootCause, Severity: st.severity, EvaluatedAt: evaluatedAt,
	}
	if st.detector != nil {
		p.DetectorKey, p.DetectorTarget = st.detector.Key, st.detector.Target
	}
	return p
}

// stateFromProgress 进度表的一行 → 进度；ok = false 表示不再接着管（阶段认不出，或自己开的事件已经不在进行）。
// 停机超过 outageTolerance 时计时与恢复观察从 now 起重新算
func stateFromProgress(p *database.AlertConditionProgress, now time.Time, open map[string]*aiops.Incident, recovered recoveryStarts) (*condState, bool) {
	ph, ok := phaseByName(p.Phase)
	if !ok {
		return nil, false
	}
	if ph == phaseFiring || ph == phaseRecovering {
		if inc := open[p.IncidentID]; inc == nil {
			return nil, false
		}
	}
	st := &condState{clusterID: p.ClusterID, phase: ph, breachSince: timeOrZero(p.BreachSince), clearSince: timeOrZero(p.ClearSince),
		recovering: timeOrZero(p.RecoveringAt), incidentID: p.IncidentID, recurrence: p.Recurrence, occurrences: p.Occurrences,
		subject: p.Subject, rootCause: p.RootCause, severity: p.Severity}
	if p.DetectorKey != "" {
		st.detector = &aiops.DetectorTrigger{Key: p.DetectorKey, Target: p.DetectorTarget}
	}
	if ph == phaseRecovering {
		// 判同一起还是另开一起按真正的恢复时刻：库里事件记下的为准（停机重算观察期时进度里的会被改成重启时刻）
		st.recoveredAt = st.recovering
		if at := recovered.of(open[p.IncidentID]); !at.IsZero() {
			st.recoveredAt = at
		}
	}
	if now.Sub(p.EvaluatedAt) > outageTolerance {
		st.breachSince, st.clearSince = time.Time{}, time.Time{}
		if ph == phaseRecovering {
			st.recovering = now
		}
	}
	return st, true
}

// recoveryStarts 恢复观察中的事件真正进入恢复观察的时刻（库里时间线记的；事件时长只到异常结束，比它早一个保持期）
type recoveryStarts map[string]time.Time

// loadRecoveryStarts 读出这些事件里恢复观察中的那几起进入观察的时刻；读不到的不放（按不知道）
func loadRecoveryStarts(ctx context.Context, sink IncidentSink, open map[string]*aiops.Incident) recoveryStarts {
	out := recoveryStarts{}
	for id, inc := range open {
		if inc.State != aiops.StateRecovery {
			continue
		}
		if at, ok := sink.IncidentRecoveryStartedAt(ctx, id); ok {
			out[id] = at
		}
	}
	return out
}

// of 事件进入恢复观察的时刻；不在恢复观察或不知道为零
func (r recoveryStarts) of(inc *aiops.Incident) time.Time {
	if inc == nil || inc.State != aiops.StateRecovery {
		return time.Time{}
	}
	return r[inc.ID]
}

// saveProgress 这一轮之后还有进度的条件整体存进库；上一轮和这一轮都没有时不写
func (s *Service) saveProgress(ctx context.Context, list []*database.AlertConditionProgress) {
	if len(list) == 0 && s.savedNone {
		return
	}
	if err := s.repo.ReplaceProgress(ctx, list); err != nil {
		log.Warn("存告警条件的判断进度失败，重启后这一轮的进度接不上", "err", err)
		return
	}
	s.savedNone = len(list) == 0
}

// inOrder 这一轮要看的条件：开着的，与还有进度的。按编号的先后，同一轮开的几起每次按同样的先后编号、发出
func (s *Service) inOrder(conds map[string]*model.AlertCondition) []string {
	ids := make(map[string]bool, len(conds)+len(s.states))
	for id, c := range conds {
		if c.Enabled {
			ids[id] = true
		}
	}
	for id, st := range s.states {
		if st.detector == nil {
			ids[id] = true
		}
	}
	return slices.Sorted(maps.Keys(ids))
}
