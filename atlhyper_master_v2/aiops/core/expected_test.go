package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/database"
)

// stubJudge 按测试给的结论答；asked 记下被问过的情况
type stubJudge struct {
	plan   *aiops.ExpectedInterruption
	err    error
	review aiops.InterruptionReview
	asked  []aiops.InterruptionQuery
	seen   []aiops.InterruptionQuery // 复查时交代的情况
}

func (j *stubJudge) Expect(_ context.Context, q aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error) {
	j.asked = append(j.asked, q)
	return j.plan, j.err
}

func (j *stubJudge) Review(_ context.Context, _ aiops.ExpectedInterruption, q aiops.InterruptionQuery) aiops.InterruptionReview {
	j.seen = append(j.seen, q)
	return j.review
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
	p.sm.SetExpected(p.ExpectedState)
	p.sm.SetClock(func() time.Time { return p.clock })
	p.SubscribeTransitions(func(tr aiops.IncidentTransition) { p.seen = append(p.seen, tr) })
	return p
}

func (p *plannedEngine) round(subject string, risk float64, signals ...aiops.RiskSignal) {
	member := podRisk(gwPod, risk)
	member.Signals = signals
	risks := map[string]*aiops.SubjectRisk{subject: {SubjectKey: subject, RFinal: risk, Lead: member, Members: []*aiops.EntityRisk{member}}}
	p.sm.Evaluate(p.bgCtx, linkCluster, risks)
	p.reviewExpectedWorkloads(linkCluster, risks)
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

// 状态机开的：只有「没有可用副本」一类信号的工作负载才问；有别的信号、不是工作负载、判断出错或说不准，都按正常故障
func TestExpected_WorkloadOpening(t *testing.T) {
	for _, c := range []struct {
		name    string
		subject string
		signals []aiops.RiskSignal
		plan    bool
		err     error
		asked   bool
		want    bool
	}{
		{name: "没有可用副本、来源认", subject: gwSubject, signals: []aiops.RiskSignal{noReplicas}, plan: true, asked: true, want: true},
		{name: "来源不认", subject: gwSubject, signals: []aiops.RiskSignal{noReplicas}, asked: true},
		{name: "同时内存超限", subject: gwSubject, signals: []aiops.RiskSignal{noReplicas, oomKilled}, plan: true},
		{name: "只有错误率", subject: gwSubject, signals: []aiops.RiskSignal{errorRate}, plan: true},
		{name: "只有传播来的风险", subject: gwSubject, plan: true},
		{name: "主体是服务", subject: "shop/service/gateway", signals: []aiops.RiskSignal{noReplicas}, plan: true},
		{name: "读不到数据", subject: gwSubject, signals: []aiops.RiskSignal{noReplicas}, err: errors.New("读快照失败"), asked: true},
		{name: "现在说不准", subject: gwSubject, signals: []aiops.RiskSignal{noReplicas}, err: aiops.ErrInterruptionNotReady, asked: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			j := &stubJudge{err: c.err}
			if c.plan {
				j.plan = releasing(linkT0.Add(time.Hour))
			}
			p := newPlannedEngine(t, openIncidentRepo(t), j, linkT0)
			p.rounds(10, c.subject, 0.9, c.signals...)
			inc := p.latest(t)
			if inc.IsExpected() != c.want || (len(j.asked) > 0) != c.asked {
				t.Errorf("计划内 = %v（要 %v），问过 %d 次", inc.IsExpected(), c.want, len(j.asked))
			}
			if c.asked && (j.asked[0].Signal != aiops.SignalUnavailable || j.asked[0].BrokeAt.IsZero()) {
				t.Errorf("问的时候交代信号与开始：%+v", j.asked[0])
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
