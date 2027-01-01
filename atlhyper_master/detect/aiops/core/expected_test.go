package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// stubJudge 按测试给的结论答；asked 记下被问过的情况。给的是发布那一种时，认哪几类信号、又出了别的问题怎么办照
// expected.RolloutJudge 的口径（只认「不可用」的、马上转）；维护时段的都认、都不转
type stubJudge struct {
	plan   *aiops.ExpectedInterruption
	err    error
	review aiops.InterruptionReview
	asked  []aiops.InterruptionQuery
	seen   []aiops.InterruptionQuery // 复查时交代的情况
}

func (j *stubJudge) Expect(_ context.Context, q aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error) {
	j.asked = append(j.asked, q)
	if j.plan != nil && j.plan.Kind == aiops.ExpectedKindRollout && q.Signal == aiops.SignalAnyOther {
		return nil, j.err
	}
	return j.plan, j.err
}

func (j *stubJudge) Review(_ context.Context, e aiops.ExpectedInterruption, q aiops.InterruptionQuery) aiops.InterruptionReview {
	j.seen = append(j.seen, q)
	if e.Kind == aiops.ExpectedKindRollout && q.OtherSignal {
		return aiops.InterruptionReview{Verdict: aiops.InterruptionOverdue, Reason: aiops.OverdueOtherSignal}
	}
	return j.review
}

func inWindow(until time.Time) *aiops.ExpectedInterruption {
	return &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindWindow, Ref: "1", Label: "每周重启", Until: until}
}

func releasing(until time.Time) *aiops.ExpectedInterruption {
	return &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindRollout, Ref: "shop/deployment/gateway@5", Label: "gateway", Until: until}
}

// plannedEngine 引擎 + 状态机，来源是 judge；round 一次评估一轮、时钟走一分钟
type plannedEngine struct {
	*engine
	clock time.Time
	seen  []aiops.IncidentTransition
}

func newPlannedEngine(t *testing.T, repo database.AIOpsIncidentRepository, judge *stubJudge, clock time.Time) *plannedEngine {
	t.Helper()
	p := &plannedEngine{engine: linkEngine(t, repo), clock: clock}
	p.expected.judge = judge
	p.sm.SetExpected(p.ExpectedState, p.expectDetected)
	p.sm.SetClock(func() time.Time { return p.clock })
	p.SubscribeTransitions(func(tr aiops.IncidentTransition) { p.seen = append(p.seen, tr) })
	return p
}

func (p *plannedEngine) round(subject string, risk float64, signals ...aiops.RiskSignal) {
	member := podRisk(gwPod, risk)
	member.Signals = signals
	risks := map[string]*aiops.SubjectRisk{subject: {SubjectKey: subject, RFinal: risk, Lead: member, Members: []*aiops.EntityRisk{member}}}
	p.sm.Evaluate(p.bgCtx, linkCluster, risks)
	p.reviewExpectedDetected(linkCluster, risks)
	p.sm.CheckRecoveryToStable(p.bgCtx)
	p.clock = p.clock.Add(time.Minute)
}

func (p *plannedEngine) rounds(n int, subject string, risk float64, signals ...aiops.RiskSignal) {
	for range n {
		p.round(subject, risk, signals...)
	}
}

func (p *plannedEngine) count(kind aiops.TransitionKind) (n int) {
	for _, tr := range p.seen {
		if tr.Kind == kind {
			n++
		}
	}
	return n
}

func (p *plannedEngine) latest(t *testing.T) *aiops.Incident {
	t.Helper()
	list, _, err := p.GetIncidents(p.bgCtx, aiops.IncidentQueryOpts{Limit: 5})
	if err != nil || len(list) == 0 {
		t.Fatalf("要有事件：%v %v", len(list), err)
	}
	return list[0]
}

var (
	noReplicas = aiops.RiskSignal{Metric: "deployment_impact", Reason: "Unavailable", Score: 0.9}
	oomKilled  = aiops.RiskSignal{Metric: "container_anomaly", Reason: "OOMKilled", Score: 0.9}
	errorRate  = aiops.RiskSignal{Metric: "error_rate", Score: 0.9}
)

// 状态机开的不管哪个主体、哪类信号都问：只有「没有可用副本」一类信号的工作负载交代成不可用，其余交代成别的
// （发布那一种不认，维护时段认）；来源不认、判断出错、说不准，都按正常故障
func TestExpected_DetectedOpening(t *testing.T) {
	until := linkT0.Add(time.Hour)
	for _, c := range []struct {
		name            string
		subject         string
		signals         []aiops.RiskSignal
		err             error
		signal          aiops.InterruptionSignal
		rollout, window bool // 来源是哪一种时算计划内
	}{
		{name: "没有可用副本", subject: gwSubject, signals: []aiops.RiskSignal{noReplicas}, signal: aiops.SignalUnavailable, rollout: true, window: true},
		{name: "同时内存超限", subject: gwSubject, signals: []aiops.RiskSignal{noReplicas, oomKilled}, signal: aiops.SignalAnyOther, window: true},
		{name: "只有错误率", subject: gwSubject, signals: []aiops.RiskSignal{errorRate}, signal: aiops.SignalAnyOther, window: true},
		{name: "只有传播来的风险", subject: gwSubject, signal: aiops.SignalAnyOther, window: true},
		{name: "主体是服务，自己没有信号", subject: "shop/service/gateway", signal: aiops.SignalAnyOther, window: true},
		{name: "主体是服务", subject: "shop/service/gateway", signals: []aiops.RiskSignal{noReplicas}, signal: aiops.SignalAnyOther, window: true},
		{name: "主体是节点", subject: "_cluster/node/node-1", signal: aiops.SignalAnyOther, window: true},
		{name: "读不到数据", subject: gwSubject, signals: []aiops.RiskSignal{noReplicas}, err: errors.New("读快照失败"), signal: aiops.SignalUnavailable},
		{name: "现在说不准", subject: gwSubject, signals: []aiops.RiskSignal{noReplicas}, err: aiops.ErrInterruptionNotReady, signal: aiops.SignalUnavailable},
	} {
		for _, k := range []struct {
			plan *aiops.ExpectedInterruption
			want bool
		}{{releasing(until), c.rollout}, {inWindow(until), c.window}, {nil, false}} {
			name := c.name + "/来源不认"
			if k.plan != nil {
				name = c.name + "/" + k.plan.Kind
			}
			t.Run(name, func(t *testing.T) {
				j := &stubJudge{err: c.err, plan: k.plan}
				if c.err != nil {
					j.plan = nil
				}
				p := newPlannedEngine(t, openIncidentRepo(t), j, linkT0)
				p.rounds(10, c.subject, 0.9, c.signals...)
				if inc := p.latest(t); inc.IsExpected() != k.want {
					t.Errorf("计划内 = %v（要 %v）", inc.IsExpected(), k.want)
				}
				if len(j.asked) != 1 {
					t.Fatalf("开的时候问一次，问过 %d 次", len(j.asked))
				}
				if q := j.asked[0]; q.Signal != c.signal || q.Subject != c.subject || q.ClusterID != linkCluster || !q.BrokeAt.Equal(linkT0) || !q.Now.After(q.BrokeAt) {
					t.Errorf("问的时候交代信号、对象、开始与现在：%+v", q)
				}
			})
		}
	}
}

// 正常故障还在恢复观察里，同一个对象又出了问题、且这一次是计划内的：另开一起（不算复发，不重新打开旧的）；
// 不是计划内的照旧算复发。没升级过的、恢复不久的都一样
func TestExpected_DetectedAfterNormalIncident(t *testing.T) {
	for _, c := range []struct {
		name    string
		risk    float64 // 前一次的风险：0.4 只到警告，0.9 升级过
		planned bool
	}{{"升级过的，计划内", 0.9, true}, {"没升级过的，计划内", 0.4, true}, {"升级过的，不是计划内", 0.9, false}, {"没升级过的，不是计划内", 0.4, false}} {
		t.Run(c.name, func(t *testing.T) {
			j := &stubJudge{}
			p := newPlannedEngine(t, openIncidentRepo(t), j, linkT0)
			p.rounds(10, gwSubject, c.risk, noReplicas)
			p.rounds(15, gwSubject, 0)
			first := p.latest(t)
			if first.State != aiops.StateRecovery || first.IsExpected() {
				t.Fatalf("先有一起正常故障在恢复观察：%+v", first)
			}
			p.seen = nil
			if c.planned {
				j.plan = inWindow(p.clock.Add(time.Hour))
			}
			p.rounds(10, gwSubject, 0.9, noReplicas)
			got := p.latest(t)
			if !c.planned {
				if got.ID != first.ID || p.count(aiops.TransitionRecurred) != 1 || p.count(aiops.TransitionCreated) != 0 {
					t.Errorf("照旧算复发：%s %d 次复发", got.ID, p.count(aiops.TransitionRecurred))
				}
				return
			}
			if got.ID == first.ID || !got.IsExpected() || p.count(aiops.TransitionRecurred) != 0 || p.count(aiops.TransitionCreated) != 1 {
				t.Fatalf("另开一起计划内的：%+v，变化 %+v", got, p.seen)
			}
			for _, tr := range p.seen {
				if tr.IncidentID == first.ID && tr.Kind != aiops.TransitionClosed {
					t.Errorf("旧的一起只收尾：%s", tr.Kind)
				}
				if tr.IncidentID == got.ID && tr.Expected == nil {
					t.Errorf("新的一起每次变化都带标记：%s", tr.Kind)
				}
			}
			if old, _ := p.GetIncidentDetail(p.bgCtx, first.ID); old.State != aiops.StateStable || old.IsExpected() {
				t.Errorf("旧的一起按已恢复关闭、仍是正常故障：%s", old.State)
			}
		})
	}
}

// 状态机开的：来源说能关才关，恢复后不等观察期；没说能关时停在恢复观察
func TestExpected_WorkloadCloses(t *testing.T) {
	for _, c := range []struct {
		verdict aiops.InterruptionVerdict
		closed  bool
	}{{aiops.InterruptionClosable, true}, {aiops.InterruptionHold, false}} {
		j := &stubJudge{plan: releasing(linkT0.Add(time.Hour))}
		p := newPlannedEngine(t, openIncidentRepo(t), j, linkT0)
		p.rounds(10, gwSubject, 0.9, noReplicas)
		j.review.Verdict = c.verdict
		p.rounds(15, gwSubject, 0)
		if p.count(aiops.TransitionRecoveryStarted) != 1 || (p.count(aiops.TransitionClosed) == 1) != c.closed {
			t.Errorf("结论 %v：要关闭 = %v，变化 %d 次关闭", c.verdict, c.closed, p.count(aiops.TransitionClosed))
		}
		if last := j.seen[len(j.seen)-1]; last.State != aiops.InterruptionUp {
			t.Errorf("恢复后复查交代的是已恢复：%v", last.State)
		}
	}
}

// 维护时段里状态机开的，同一个对象又出了别的信号、另开了正常事件，都不转（时段盖住所有信号）；到点才转
func TestExpected_WindowKeepsOtherSignals(t *testing.T) {
	j := &stubJudge{plan: inWindow(linkT0.Add(time.Hour))}
	p := newPlannedEngine(t, openIncidentRepo(t), j, linkT0)
	p.rounds(10, gwSubject, 0.9, noReplicas)
	p.rounds(5, gwSubject, 0.9, noReplicas, oomKilled, errorRate)
	p.NoteOtherSignal(p.latest(t).ID)
	p.rounds(2, gwSubject, 0.9, noReplicas)
	if p.count(aiops.TransitionExpectedOverdue) != 0 || !p.latest(t).IsExpected() {
		t.Fatalf("又出了别的信号照旧算计划内：%+v", p.latest(t).Expected)
	}
	if last := j.seen[len(j.seen)-1]; !last.OtherSignal {
		t.Error("又出了别的问题要交代给来源")
	}
	j.review = aiops.InterruptionReview{Verdict: aiops.InterruptionOverdue, Reason: aiops.OverdueWindowEnded}
	p.rounds(3, gwSubject, 0.9, noReplicas)
	if p.count(aiops.TransitionExpectedOverdue) != 1 {
		t.Errorf("到点转一次，得到 %d 次", p.count(aiops.TransitionExpectedOverdue))
	}
}

// 状态机开的转成正常故障：来源说到点了、或同一个工作负载又出了别的信号；只转一次，编号、开始不变，之后按正常故障
func TestExpected_WorkloadOverdue(t *testing.T) {
	for _, c := range []struct {
		name, reason string
		signals      []aiops.RiskSignal
		review       aiops.InterruptionReview
	}{
		{"到点没恢复", aiops.OverdueStillDown, []aiops.RiskSignal{noReplicas}, aiops.InterruptionReview{Verdict: aiops.InterruptionOverdue, Reason: aiops.OverdueStillDown}},
		{"又出了内存超限", aiops.OverdueOtherSignal, []aiops.RiskSignal{noReplicas, oomKilled}, aiops.InterruptionReview{}},
		{"又出了错误率", aiops.OverdueOtherSignal, []aiops.RiskSignal{noReplicas, errorRate}, aiops.InterruptionReview{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			j := &stubJudge{plan: releasing(linkT0.Add(time.Hour))}
			p := newPlannedEngine(t, openIncidentRepo(t), j, linkT0)
			p.rounds(10, gwSubject, 0.9, noReplicas)
			opened := p.latest(t)
			if !opened.IsExpected() || p.count(aiops.TransitionExpectedOverdue) != 0 {
				t.Fatalf("先是计划内、没转：%+v", opened.Expected)
			}
			j.review = c.review
			p.rounds(5, gwSubject, 0.9, c.signals...)
			got := p.latest(t)
			if got.ID != opened.ID || !got.StartedAt.Equal(opened.StartedAt) || got.IsExpected() || got.State != opened.State {
				t.Errorf("同一起转成正常故障：%+v", got)
			}
			var overdue *aiops.IncidentTransition
			for i := range p.seen {
				if p.seen[i].Kind == aiops.TransitionExpectedOverdue {
					overdue = &p.seen[i]
				} else if overdue != nil && p.seen[i].Expected != nil {
					t.Errorf("转过之后不带标记：%s", p.seen[i].Kind)
				}
			}
			if p.count(aiops.TransitionExpectedOverdue) != 1 || overdue.Overdue == nil || overdue.Overdue.Reason != c.reason || overdue.Overdue.Label != "gateway" || overdue.Expected != nil {
				t.Errorf("只转一次、写着为什么：%d 次 %+v", p.count(aiops.TransitionExpectedOverdue), overdue)
			}
			p.rounds(15, gwSubject, 0)
			if p.count(aiops.TransitionClosed) != 0 {
				t.Error("转过的恢复后照常观察，不当场关")
			}
		})
	}
}

// 主控重启：状态机开的计划内事件仍按计划内、还在复查；转过的不再是
func TestExpected_WorkloadSurvivesRestart(t *testing.T) {
	repo := openIncidentRepo(t)
	now := time.Now().Truncate(time.Second)
	j := &stubJudge{plan: releasing(now.Add(time.Hour))}
	p := newPlannedEngine(t, repo, j, now)
	p.rounds(10, gwSubject, 0.9, noReplicas)

	again := newPlannedEngine(t, repo, j, p.clock)
	if err := again.reloadActiveIncidents(context.Background()); err != nil {
		t.Fatal(err)
	}
	j.review = aiops.InterruptionReview{Verdict: aiops.InterruptionOverdue, Reason: aiops.OverdueDeadline}
	again.rounds(3, gwSubject, 0.9, noReplicas)
	if again.count(aiops.TransitionExpectedOverdue) != 1 {
		t.Fatalf("重启后到点照样转，只转一次：%d", again.count(aiops.TransitionExpectedOverdue))
	}

	third := newPlannedEngine(t, repo, j, again.clock)
	if err := third.reloadActiveIncidents(context.Background()); err != nil {
		t.Fatal(err)
	}
	if on, _ := third.ExpectedState(again.latest(t).ID); on {
		t.Error("转过的重启后不变回去")
	}
}

// 同一个对象另开了一起正常故障：计划内的那一起也转；已进恢复观察的、别的对象的不受影响
func TestExpected_NormalIncidentOnSameSubject(t *testing.T) {
	open := func(e *engine, id, subject string, plan *aiops.ExpectedInterruption) {
		tr := detectorChange(aiops.TransitionCreated, id, subject, linkT0, linkT0)
		tr.Expected = plan
		e.OnTransition(e.bgCtx, tr, nil)
	}
	for _, c := range []struct {
		name, other string
		recovered   bool
		want        aiops.InterruptionVerdict
	}{
		{"同一个对象", entrySubject, false, aiops.InterruptionOverdue},
		{"别的对象", externalHost, false, aiops.InterruptionHold},
		{"计划内的已经恢复", entrySubject, true, aiops.InterruptionHold},
	} {
		e := linkEngine(t, openIncidentRepo(t))
		e.expected.judge = &stubJudge{review: aiops.InterruptionReview{Verdict: aiops.InterruptionHold}}
		open(e, entryIncident, entrySubject, releasing(linkT0.Add(time.Hour)))
		if c.recovered {
			e.OnTransition(e.bgCtx, detectorChange(aiops.TransitionRecoveryStarted, entryIncident, entrySubject, linkT0, linkT0.Add(time.Minute)), nil)
		}
		open(e, "inc-other", c.other, nil)
		if got := e.ReviewInterruption(e.bgCtx, entryIncident, aiops.InterruptionQuery{}); got.Verdict != c.want {
			t.Errorf("%s：%v %s，要 %v", c.name, got.Verdict, got.Reason, c.want)
		}
	}
}

// 归并源头：计划内的不当源头、也不挂到别人下面；转成正常故障之后照常归并
func TestExpected_NotLinked(t *testing.T) {
	for _, planned := range []string{gwIncidentID, entryIncident} {
		e := linkEngine(t, openIncidentRepo(t))
		openGateway(e, linkT0)
		openDetector(e, entryIncident, entrySubject, linkT0.Add(53*time.Second))
		e.expected.put(planned, &expectedIncident{clusterID: linkCluster, interruption: *releasing(linkT0.Add(time.Hour))})
		e.updateLinks(linkCluster, linkSubjects, linkT0.Add(time.Minute))
		if got := e.LinkedRoot(entryIncident); got != "" {
			t.Errorf("%s 是计划内的：入口那起不归到网关下，得到 %q", planned, got)
		}
		e.expected.remove(planned)
		e.updateLinks(linkCluster, linkSubjects, linkT0.Add(2*time.Minute))
		if got := e.LinkedRoot(entryIncident); got != gwIncidentID {
			t.Errorf("%s 转成正常故障后照常归并，得到 %q", planned, got)
		}
	}
}

// 归组：计划内的不进组，另外几起照样成组；重启后从库里放回时也不进
func TestExpected_NotCoGrouped(t *testing.T) {
	repo := openIncidentRepo(t)
	now := time.Now().UTC().Truncate(time.Second)
	e := newIncidentEngine(repo)
	e.coGroups = cogroup.NewTracker()
	planned := probeCreated("inc-a", "a.example.com", now)
	planned.Expected = releasing(now.Add(time.Hour))
	e.OnTransition(e.bgCtx, planned, nil)
	for _, x := range []string{"b", "c", "d"} {
		e.OnTransition(e.bgCtx, probeCreated("inc-"+x, x+".example.com", now), nil)
	}
	if h := e.CoGroupHold("inc-a"); h.GroupID != "" {
		t.Errorf("计划内的不进组：%+v", h)
	}
	if h := e.CoGroupHold("inc-c"); h.GroupID != "inc-b" {
		t.Errorf("另外三起照样成组：%+v", h)
	}

	// 重启：库里一起计划内、一起正常，再来一起正常的不够三起；放回时把计划内的也算上就会成组
	repo = openIncidentRepo(t)
	before := newIncidentEngine(repo)
	before.coGroups = cogroup.NewTracker()
	before.OnTransition(before.bgCtx, planned, nil)
	before.OnTransition(before.bgCtx, probeCreated("inc-b", "b.example.com", now), nil)
	restarted := newIncidentEngine(repo)
	restarted.coGroups = cogroup.NewTracker()
	restarted.reloadCoGroups()
	restarted.OnTransition(restarted.bgCtx, probeCreated("inc-c", "c.example.com", now.Add(20*time.Second)), nil)
	for _, id := range []string{"inc-a", "inc-c"} {
		if h := restarted.CoGroupHold(id); h.GroupID != "" {
			t.Errorf("重启后计划内的也不算进组：%s %+v", id, h)
		}
	}
}
