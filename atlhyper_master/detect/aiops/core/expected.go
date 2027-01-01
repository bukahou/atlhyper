package core

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/expected"
	"AtlHyper/atlhyper_master/detect/aiops/statemachine"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 计划内的中断：引擎记着哪几起是计划内的（没转成正常故障、没关闭），事件的每次变化据此带上标记再交给订阅者。
// 告警条件与自带检测开的由它们问、它们复查；风险状态机开的在这里问（expectDetected）、每轮评估后在这里复查

// expectedIncident 一起计划内的事件
type expectedIncident struct {
	clusterID, subject string
	interruption       aiops.ExpectedInterruption
	// detected 风险状态机开的：由引擎每轮复查
	detected bool
	// closable 确认恢复后能不能关；otherSignal 同一对象又出了别的问题，复查时交给来源定
	closable, otherSignal bool
	// recovered 已进入恢复观察：同一对象之后另开的正常故障与它无关
	recovered bool
	seenAt    time.Time // 最后一次复查时还看得到它断没断；没有为零
}

// expectedIncidents 事件号 → 计划内的事件；自带锁，拿着它的锁时不调别的模块
type expectedIncidents struct {
	judge expected.Judge // nil = 没有来源，一律不是计划内的

	mu     sync.Mutex
	active map[string]*expectedIncident
	// blind 转成正常故障时读不到数据、之后还没确认好没好的几起（见 still_down.go）
	blind map[string]blindIncident
}

func (x *expectedIncidents) put(incidentID string, inc *expectedIncident) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.active == nil {
		x.active = map[string]*expectedIncident{}
	}
	x.active[incidentID] = inc
}

func (x *expectedIncidents) remove(incidentID string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.active, incidentID)
}

// of 这一起的副本；不是计划内的 ok = false
func (x *expectedIncidents) of(incidentID string) (expectedIncident, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if inc := x.active[incidentID]; inc != nil {
		return *inc, true
	}
	return expectedIncident{}, false
}

func (x *expectedIncidents) has(incidentID string) bool {
	_, ok := x.of(incidentID)
	return ok
}

// noteOther 又出了别的问题：按事件号，或（incidentID 为空时）同一集群同一对象的都记
func (x *expectedIncidents) noteOther(incidentID, clusterID, subject string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for id, inc := range x.active {
		if id == incidentID || (incidentID == "" && !inc.recovered && inc.clusterID == clusterID && inc.subject == subject) {
			inc.otherSignal = true
		}
	}
}

// reviewed 记下复查的结论：确认恢复后能不能关、起止的新值
func (x *expectedIncidents) reviewed(incidentID string, r aiops.InterruptionReview) {
	x.mu.Lock()
	defer x.mu.Unlock()
	inc := x.active[incidentID]
	if inc == nil {
		return
	}
	inc.closable = r.Verdict == aiops.InterruptionClosable
	if r.Updated != nil {
		inc.interruption = *r.Updated
	}
}

func (x *expectedIncidents) markRecovered(incidentID string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if inc := x.active[incidentID]; inc != nil {
		inc.recovered = true
	}
}

// detectedIn 一个集群里风险状态机开的几起：事件号 → 主体键
func (x *expectedIncidents) detectedIn(clusterID string) map[string]string {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := map[string]string{}
	for id, inc := range x.active {
		if inc.detected && inc.clusterID == clusterID {
			out[id] = inc.subject
		}
	}
	return out
}

// ExpectInterruption 见 aiops.ExpectedInterruptions
func (e *engine) ExpectInterruption(ctx context.Context, q aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error) {
	if e.expected.judge == nil {
		return nil, nil
	}
	return e.expected.judge.Expect(ctx, q)
}

// ReviewInterruption 见 aiops.ExpectedInterruptions
func (e *engine) ReviewInterruption(ctx context.Context, incidentID string, q aiops.InterruptionQuery) aiops.InterruptionReview {
	inc, ok := e.expected.of(incidentID)
	if !ok {
		return aiops.InterruptionReview{Verdict: aiops.InterruptionHold}
	}
	if e.expected.judge == nil {
		return aiops.InterruptionReview{Verdict: aiops.InterruptionOverdue, Reason: aiops.OverdueCannotTell}
	}
	q.OtherSignal = inc.otherSignal
	e.expected.saw(incidentID, q)
	r := e.expected.judge.Review(ctx, inc.interruption, q)
	e.expected.reviewed(incidentID, r)
	if r.Updated != nil && r.Verdict != aiops.InterruptionOverdue {
		e.incidentStore.SetExpected(ctx, incidentID, *r.Updated)
	}
	return r
}

// NoteOtherSignal 见 aiops.ExpectedInterruptions
func (e *engine) NoteOtherSignal(incidentID string) {
	if incidentID != "" {
		e.expected.noteOther(incidentID, "", "")
	}
}

// ExpectedState 见 aiops.ExpectedInterruptions
func (e *engine) ExpectedState(incidentID string) (isExpected, closable bool) {
	inc, ok := e.expected.of(incidentID)
	return ok, inc.closable
}

// trackExpected 按一次变化更新登记，并给计划内事件的变化带上标记。落库与发给订阅者之前调用；
// 状态机的变化在它还拿着这个集群的锁时调（登记与条目同时变，之后的检查关闭读到的是新的）：只改内存
func (e *engine) trackExpected(t *aiops.IncidentTransition) {
	switch t.Kind {
	case aiops.TransitionCreated:
		detected := t.Condition == nil && t.Detector == nil
		if t.Expected == nil {
			// 同一个对象另开了一起正常故障：计划内的那一起也算又出了别的问题
			e.expected.noteOther("", t.ClusterID, t.SubjectKey)
			return
		}
		log.Info("事件按计划内的中断记", "id", t.IncidentID, "subject", t.SubjectKey, "kind", t.Expected.Kind, "until", t.Expected.Until)
		e.expected.put(t.IncidentID, &expectedIncident{clusterID: t.ClusterID, subject: t.SubjectKey, interruption: *t.Expected, detected: detected})
	case aiops.TransitionExpectedOverdue:
		if inc, ok := e.expected.of(t.IncidentID); ok && t.Overdue != nil {
			t.Overdue.Kind, t.Overdue.Label = inc.interruption.Kind, inc.interruption.Label
			e.expected.noteBlind(t, inc)
		}
		t.Expected = nil
		e.expected.remove(t.IncidentID)
	default:
		t.Expected = nil
		e.expected.settleBlind(t)
		if inc, ok := e.expected.of(t.IncidentID); ok {
			t.Expected = &inc.interruption
		}
		if t.Kind == aiops.TransitionRecoveryStarted {
			e.expected.markRecovered(t.IncidentID)
		}
		if t.Kind == aiops.TransitionClosed || t.Kind == aiops.TransitionClosedStale || t.Kind == aiops.TransitionNewUsual {
			e.expected.remove(t.IncidentID)
		}
	}
}

// restoreExpected 启动时把没关闭、没转过的计划内事件放回登记
func (e *engine) restoreExpected(inc *aiops.Incident) {
	if !inc.IsExpected() {
		e.expected.restoreBlind(inc)
		return
	}
	x := inc.Expected
	e.expected.put(inc.ID, &expectedIncident{clusterID: inc.ClusterID, subject: inc.Subject, detected: inc.Source == database.IncidentSourceDetected,
		recovered:    inc.State == aiops.StateRecovery,
		interruption: aiops.ExpectedInterruption{Kind: x.Kind, Ref: x.Ref, Label: x.Label, Until: x.Until}})
}

// expectDetected 风险状态机要开的这一起是不是计划内的（statemachine.PlanLookup）：说不准、出错都按正常故障
func (e *engine) expectDetected(ctx context.Context, o statemachine.Opening) *aiops.ExpectedInterruption {
	if e.expected.judge == nil {
		return nil
	}
	got, err := e.expected.judge.Expect(ctx, aiops.InterruptionQuery{ClusterID: o.ClusterID, Subject: o.SubjectKey, Signal: detectedSignal(o.SubjectKey, o.Risk),
		BrokeAt: o.Onset, State: aiops.InterruptionDown, Now: o.At})
	if err != nil {
		log.Warn("判断不了是不是计划内的中断，按正常故障开", "cluster", o.ClusterID, "subject", o.SubjectKey, "err", err)
		return nil
	}
	return got
}

// detectedSignal 风险状态机的主体出的是哪一类问题：工作负载、且这一轮只有「没有可用副本」一类信号的是不可用，其余都是别的
func detectedSignal(subjectKey string, risk *aiops.SubjectRisk) aiops.InterruptionSignal {
	if unavailable, other := availabilitySignals(risk); unavailable && !other && isWorkloadSubject(subjectKey) {
		return aiops.SignalUnavailable
	}
	return aiops.SignalAnyOther
}

// reviewExpectedDetected 每轮评估之后复查风险状态机开的计划内事件：来源说该转的（到点没恢复……）转成正常故障
func (e *engine) reviewExpectedDetected(clusterID string, risks map[string]*aiops.SubjectRisk) {
	e.confirmStillDown(clusterID, risks)
	open := e.expected.detectedIn(clusterID)
	closable := false
	for _, id := range sortedIDs(open) {
		subject := open[id]
		entry := e.sm.GetEntry(clusterID, subject)
		if entry == nil || entry.IncidentID != id {
			continue
		}
		risk := risks[subject]
		// 工作负载一律按「不可用」交代（已经回落的这一轮没有信号可看）；又出了别的信号另外记（NoteOtherSignal）
		q := aiops.InterruptionQuery{ClusterID: clusterID, Subject: subject, Signal: aiops.SignalAnyOther, State: e.detectedState(entry, risk), Now: e.sm.Now()}
		if isWorkloadSubject(subject) {
			q.Signal = aiops.SignalUnavailable
		}
		if entry.EpisodeStartedAt != 0 {
			q.BrokeAt = time.Unix(entry.EpisodeStartedAt, 0)
		}
		if _, other := availabilitySignals(risk); other && q.State == aiops.InterruptionDown {
			e.NoteOtherSignal(id)
		}
		r := e.ReviewInterruption(e.bgCtx, id, q)
		if r.Verdict == aiops.InterruptionOverdue {
			e.sm.MarkOverdue(e.bgCtx, clusterID, subject, id, r.Reason, risk)
		}
		closable = closable || (r.Verdict == aiops.InterruptionClosable && entry.CurrentState == aiops.StateRecovery)
	}
	if closable {
		e.sm.CloseRecovered(e.bgCtx, clusterID) // 确认恢复、来源说能关的当场关，不等下一次定期检查
	}
}

// isWorkloadSubject 主体是 Deployment / StatefulSet / DaemonSet
func isWorkloadSubject(subjectKey string) bool {
	switch _, kind, _ := aiops.SplitEntityKey(subjectKey); kind {
	case "deployment", "statefulset", "daemonset":
		return true
	}
	return false
}

// availabilitySignals 主体这一轮的信号里有没有「没有可用副本」一类的、有没有别的（崩溃、内存超限、镜像拉不下来、错误率、延迟……）。
// 只由依赖传播来的风险没有信号，两个都为假
func availabilitySignals(risk *aiops.SubjectRisk) (unavailable, other bool) {
	if risk == nil {
		return false, false
	}
	for _, m := range risk.Members {
		if m == nil {
			continue
		}
		for _, s := range m.Signals {
			if s.Score <= 0 {
				continue
			}
			if baseline.OnlyUnavailable(s.Metric, s.Reason) {
				unavailable = true
			} else {
				other = true
			}
		}
	}
	return unavailable, other
}
