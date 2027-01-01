package actions

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/kube"
)

// fakeProfiles 剖析服务：能抓的 Pod、替方案抓（记下请求）、按要求者查
type fakeProfiles struct {
	mu       sync.Mutex
	pods     []model.ProfileTargetPod
	err      error // 抓的时候的错误
	captured []model.ProfileCaptureRequest
	by       []model.ProfileCaptureBy
	stored   map[string]*model.Profile // 要求者 → 剖析
}

func (f *fakeProfiles) Targets(context.Context, string, string, string, *string) (*model.ProfileTargets, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &model.ProfileTargets{Pods: append([]model.ProfileTargetPod(nil), f.pods...), Instrumented: len(f.pods) > 0}, nil
}

func (f *fakeProfiles) CaptureFor(_ context.Context, req model.ProfileCaptureRequest, by model.ProfileCaptureBy) (*model.Profile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.captured, f.by = append(f.captured, req), append(f.by, by)
	if f.err != nil {
		return nil, f.err
	}
	p := &model.Profile{ProfileSummary: model.ProfileSummary{ID: "prof-1", Kind: req.Kind, Pod: req.Pod, CapturedAt: "2026-12-01T05:00:05Z", Environment: req.Environment,
		Note: &model.ProfileNote{Code: model.ProfileNoteBlockedOnDB, Params: map[string]any{"count": 16}}}, Namespace: req.Namespace, Service: req.Service}
	if f.stored == nil {
		f.stored = map[string]*model.Profile{}
	}
	f.stored[by.Requester] = p
	return p, nil
}

func (f *fakeProfiles) ByRequester(_ context.Context, requestedBy string) (*model.Profile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stored[requestedBy], nil
}

func captureChange(pod string) model.PlanChange {
	return model.PlanChange{Kind: model.ChangeCaptureProfile, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"},
		Service: "db", Pod: pod, ProfileKind: command.ProfileGoroutine}
}

func slowReason() model.Phrase {
	return model.NewPhrase(phrases.CodePlanReasonSlowCPULow, map[string]any{"service": "db", "times": 3.2})
}

func captureHarness(t *testing.T) (*harness, *fakeProfiles) {
	h := newHarness(t)
	profiles := &fakeProfiles{pods: []model.ProfileTargetPod{{Name: "db-a", Ready: true}, {Name: "db-b", Ready: true}}}
	h.svc.SetProfiles(profiles)
	return h, profiles
}

// 规则建的抓剖析方案：只读（不观察、不改回、没有成功条件）、理由带上；同一起事件同一个服务只建一次（不论状态）；1 档不建
func TestCapture_ProposeOncePerIncidentService(t *testing.T) {
	h, _ := captureHarness(t)
	ctx := context.Background()
	p, err := h.svc.ProposeProfile(ctx, "c1", "inc-1", captureChange("db-a"), slowReason())
	if err != nil || p == nil {
		t.Fatalf("建：%v %v", p, err)
	}
	if p.Source != model.PlanSourceProfileSuggestion || p.Status != model.PlanProposed || p.Reversible || p.IrreversibleReason != model.PlanIrreversibleReadOnly ||
		len(p.Criteria) != 0 || p.WatchSeconds != 0 || p.Impact != nil || p.Argo != nil || p.Reason == nil || p.Reason.Code != phrases.CodePlanReasonSlowCPULow {
		t.Errorf("方案的形状：%+v", p)
	}
	if _, err := h.svc.Keep(ctx, p.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	again, err := h.svc.ProposeProfile(ctx, "c1", "inc-1", captureChange("db-b"), slowReason())
	if err != nil || again.ID != p.ID {
		t.Errorf("同一起事件同一个服务只建一次：%+v %v", again, err)
	}
	other, err := h.svc.ProposeProfile(ctx, "c1", "inc-2", captureChange("db-a"), slowReason())
	if err != nil || other == nil || other.ID == p.ID {
		t.Errorf("别的事件照建：%+v %v", other, err)
	}
	h.policy.p = PlanPolicy{Propose: false}
	if p, err := h.svc.ProposeProfile(ctx, "c1", "inc-3", captureChange("db-a"), slowReason()); err != nil || p != nil {
		t.Errorf("1 档不建：%+v %v", p, err)
	}
}

// 批准：迁到执行中后在后台抓，抓到了 → 已完成（profile_captured）；剖析记在 plan:<编号> 名下，指令编号与「执行中」那一步一致；
// 结果挂回方案；时间线记批准与完成；不下发改集群的指令
func TestCapture_ApproveCaptures(t *testing.T) {
	h, profiles := captureHarness(t)
	ctx := context.Background()
	timeline := &fakeTimeline{}
	h.svc.SetIncidentTimeline(timeline)
	p, _ := h.svc.ProposeProfile(ctx, "c1", "inc-1", captureChange("db-b"), slowReason())
	got := h.approveAndWait(t, p.ID)
	if got.Status != model.PlanSucceeded || got.Steps[len(got.Steps)-1].Code != model.PlanCodeProfileCaptured {
		t.Fatalf("抓到了：%+v", got.Steps)
	}
	if len(profiles.captured) != 1 || profiles.captured[0].Pod != "db-b" || profiles.captured[0].Kind != command.ProfileGoroutine || profiles.captured[0].Service != "db" {
		t.Fatalf("抓的请求：%+v", profiles.captured)
	}
	executing := executingCommand(got)
	if by := profiles.by[0]; by.Requester != "plan:"+p.ID || by.CommandID == "" || by.CommandID != executing || by.Issuer != "plan:"+p.ID || by.HistorySource != "" {
		t.Errorf("要求者与指令编号：%+v（执行中那一步 %s）", by, executing)
	}
	if got.Result == nil || got.Result.ProfileID != "prof-1" || got.Result.Pod != "db-b" || got.Result.Note == nil || got.Result.Expired {
		t.Errorf("结果挂回方案：%+v", got.Result)
	}
	if len(h.cmds.reqs) != 0 {
		t.Errorf("不下发改集群的指令：%+v", h.cmds.reqs)
	}
	if kinds := timelineTypes(timeline); len(kinds) != 2 || kinds[0] != aiops.TimelinePlanApproved || kinds[1] != aiops.TimelinePlanSucceeded {
		t.Errorf("时间线：%v", kinds)
	}
	if got := h.activity.kinds(); len(got) != 1 || got[0] != "plan_succeeded/profile_captured" || h.activity.list[0].Plan.Change != model.ChangeCaptureProfile || h.activity.list[0].Plan.Title != "" {
		t.Errorf("通知：%v %+v", got, h.activity.list)
	}
	// 过了保留期（剖析删了）：结果标过期
	profiles.mu.Lock()
	delete(profiles.stored, "plan:"+p.ID)
	profiles.mu.Unlock()
	if again, _ := h.svc.Get(ctx, p.ID); again.Result == nil || !again.Result.Expired {
		t.Errorf("剖析删了：%+v", again.Result)
	}
}

// 抓不到：连不上 → profile_unreached；选的 Pod 不在了换另一个；都没有 → no_profile_target
func TestCapture_Failures(t *testing.T) {
	ctx := context.Background()
	h, profiles := captureHarness(t)
	profiles.err = errors.New("agent down")
	p, _ := h.svc.ProposeProfile(ctx, "c1", "inc-1", captureChange("db-a"), slowReason())
	if got := h.approveAndWait(t, p.ID); got.Status != model.PlanFailed || got.Steps[len(got.Steps)-1].Code != model.PlanCodeProfileUnreached || got.Result != nil {
		t.Errorf("连不上：%+v", got.Steps)
	}

	h, profiles = captureHarness(t)
	profiles.pods = []model.ProfileTargetPod{{Name: "db-a", Ready: false}, {Name: "db-c", Ready: true}}
	p, _ = h.svc.ProposeProfile(ctx, "c1", "inc-1", captureChange("db-a"), slowReason())
	if got := h.approveAndWait(t, p.ID); got.Status != model.PlanSucceeded || profiles.captured[0].Pod != "db-c" {
		t.Errorf("选的 Pod 不在运行：换一个 %+v %+v", got.Steps, profiles.captured)
	}

	h, profiles = captureHarness(t)
	profiles.pods = nil
	p, _ = h.svc.ProposeProfile(ctx, "c1", "inc-1", captureChange("db-a"), slowReason())
	if got := h.approveAndWait(t, p.ID); got.Status != model.PlanFailed || got.Steps[len(got.Steps)-1].Code != model.PlanCodeNoProfileTarget {
		t.Errorf("没有能抓的 Pod：%+v", got.Steps)
	}
}

// 抓剖析不改对象：同一工作负载上改资源的方案在观察时照样能批准，也不挡改资源的方案
func TestCapture_NotBusyWithChangesOnWorkload(t *testing.T) {
	h, _ := captureHarness(t)
	ctx := context.Background()
	watching := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	if watching.Status != model.PlanWatching {
		t.Fatalf("改资源的方案在观察：%s", watching.Status)
	}
	p, _ := h.svc.ProposeProfile(ctx, "c1", "inc-1", captureChange("db-a"), slowReason())
	if _, err := h.svc.Approve(ctx, p.ID, model.PlanActor{Name: "alice"}); err != nil {
		t.Errorf("同一工作负载在观察时也能抓：%v", err)
	}
	h.svc.wg.Wait()
}

// 3 档且白名单里有它：不等批准直接抓，指令历史与审计的来源是 ai
func TestCapture_AutoWhenAllowlisted(t *testing.T) {
	h, profiles := captureHarness(t)
	h.policy.p = PlanPolicy{Propose: true, AutoExecute: true, Allowlist: []model.AutonomyRule{{Change: model.ChangeCaptureProfile, TargetKinds: []string{"Deployment"}}}}
	p, err := h.svc.ProposeProfile(context.Background(), "c1", "inc-1", captureChange("db-a"), slowReason())
	if err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	got, _ := h.svc.Get(context.Background(), p.ID)
	if got.Status != model.PlanSucceeded || got.ApprovedBy != actorSystem {
		t.Fatalf("自己抓：%+v", got)
	}
	if by := profiles.by[0]; by.HistorySource != command.SourceAI {
		t.Errorf("指令历史来源：%+v", by)
	}
	if len(h.audit.logs) != 1 || h.audit.logs[0].Source != command.SourceAI || h.audit.logs[0].CommandID != executingCommand(got) {
		t.Errorf("审计：%+v", h.audit.logs)
	}
}

// Master 重启时还在执行中的：重抓一次（记一步「接着做」，不另记批准）
func TestCapture_AdoptAfterRestart(t *testing.T) {
	h, profiles := captureHarness(t)
	ctx := context.Background()
	timeline := &fakeTimeline{}
	h.svc.SetIncidentTimeline(timeline)
	p, _ := h.svc.ProposeProfile(ctx, "c1", "inc-1", captureChange("db-a"), slowReason())
	row, _, err := h.svc.load(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	row.Status = model.PlanExecuting // 批准后、抓之前停了机
	if _, err := h.svc.repo.Transition(ctx, row, model.PlanProposed, database.ActionPlanStep{At: h.clock, Status: model.PlanExecuting, Actor: "alice", CommandID: "cmd-old"}); err != nil {
		t.Fatal(err)
	}
	tickAndSettle(h.svc)
	h.svc.wg.Wait()
	got, _ := h.svc.Get(ctx, p.ID)
	if got.Status != model.PlanSucceeded || len(profiles.captured) != 1 {
		t.Fatalf("重抓一次：%+v %+v", got.Steps, profiles.captured)
	}
	if st := got.Steps[2]; st.Status != model.PlanExecuting || st.Code != model.PlanCodeResumed || st.CommandID == "cmd-old" || profiles.by[0].CommandID != st.CommandID {
		t.Errorf("接着做那一步：%+v %+v", got.Steps, profiles.by)
	}
	for _, k := range timelineTypes(timeline) {
		if k == aiops.TimelinePlanApproved {
			t.Errorf("重抓不另记批准：%v", timelineTypes(timeline))
		}
	}
}

// 抓剖析的改动只由规则建：调查交上来的不建方案
func TestCapture_NotFromInvestigation(t *testing.T) {
	h, _ := captureHarness(t)
	c := captureChange("db-a")
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{{Title: "抓一下", Change: &c}}); err != nil {
		t.Fatal(err)
	}
	if list, _ := plansIn(h.svc, context.Background(), "c1", "inc-1"); len(list) != 0 {
		t.Errorf("调查提的抓剖析不建：%+v", list)
	}
}

// 改动的校验：抓剖析要服务、种类在名单里，不带改动类的字段；别的改动不带抓剖析的字段
func TestCapture_ChangeValidation(t *testing.T) {
	ok := captureChange("")
	if err := ok.Validate(); err != nil {
		t.Errorf("合格：%v", err)
	}
	for name, mut := range map[string]func(c *model.PlanChange){
		"缺服务":      func(c *model.PlanChange) { c.Service = "" },
		"种类不认得":    func(c *model.PlanChange) { c.ProfileKind = "block" },
		"协程带秒数":    func(c *model.PlanChange) { c.Seconds = 10 },
		"带了副本数":    func(c *model.PlanChange) { n := int32(2); c.Replicas = &n },
		"对象不是工作负载": func(c *model.PlanChange) { c.Target.Kind = "Pod" },
	} {
		c := captureChange("")
		mut(&c)
		if c.Validate() == nil {
			t.Errorf("%s：应不合格", name)
		}
	}
	scale := *scaleChange(2)
	scale.Service = "db"
	if scale.Validate() == nil {
		t.Error("调副本数带了 service：应不合格")
	}
	if got := model.ChangeTargetKinds(model.ChangeCaptureProfile); len(got) != 3 {
		t.Errorf("三种工作负载：%v", got)
	}
	if k := captureChange("").EntityKey(); k != "data/service/db" {
		t.Errorf("目标键是服务：%s", k)
	}
}

// timelineTypes 写进事件时间线的类型（按顺序）
func timelineTypes(f *fakeTimeline) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for _, e := range f.rows {
		out = append(out, e.EventType)
	}
	return out
}

// ==================== 「慢而 CPU 不高」的门槛 ====================

// slowSnap db 服务（Deployment db）两个 Pod：CPU 上限 1 核，用量各自给；带剖析端口
func slowSnap(cpuA, cpuB string) *cluster.ClusterSnapshot {
	pod := func(name, cpu string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: "data", OwnerKind: "ReplicaSet", OwnerName: "db-7f"},
			Status:     cluster.PodStatus{Phase: "Running", CPUUsage: cpu},
			Containers: []cluster.PodContainerDetail{{Name: "app", Limits: map[string]string{"cpu": "1"}, Requests: map[string]string{"cpu": "500m"}}}}
	}
	snap := &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Name: "db-7f", Namespace: "data", OwnerKind: "Deployment", OwnerName: "db"}}},
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "db", Namespace: "data"}}},
		Pods:        []cluster.Pod{pod("db-a", cpuA), pod("db-b", cpuB)},
		OTel:        &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "db", Namespace: "data", P99Ms: 320, SpanCount: 100}}},
	}
	return snap
}

func slowInput() suggestInput {
	return suggestInput{Namespace: "data", Service: "db", RootCause: "data/service/db", Members: []string{"data/pod/db-b"},
		Snap: slowSnap("120m", "90m"), P99Now: 320, P99Usual: 100,
		Targets: &model.ProfileTargets{Instrumented: true, Pods: []model.ProfileTargetPod{{Name: "db-a", Ready: true}, {Name: "db-b", Ready: true}}}}
}

func TestShouldSuggest(t *testing.T) {
	out, ok := shouldSuggest(slowInput())
	if !ok {
		t.Fatal("慢、CPU 低、源头是它、能抓：应建议")
	}
	if c := out.change; c.Kind != model.ChangeCaptureProfile || c.Target.Kind != "Deployment" || c.Target.Name != "db" || c.Service != "db" || c.Pod != "db-b" || c.ProfileKind != command.ProfileGoroutine || c.Validate() != nil {
		t.Errorf("改动（优先事件成员里的 Pod）：%+v", c)
	}
	if r := out.reason; r.Code != phrases.CodePlanReasonSlowCPULow || r.Params["times"] != 3.2 || r.Params["usualMs"] != 100.0 || r.Params["cpuPct"] != 12 ||
		r.Params["cpuOf"] != "limit" || r.Params["cpuMaxPct"] != profileCPUMaxPct {
		t.Errorf("理由：%+v", r)
	}
	for name, c := range map[string]struct {
		mut  func(in *suggestInput)
		want bool
		code string
	}{
		"有一个 Pod CPU 过门槛":         {func(in *suggestInput) { in.Snap = slowSnap("120m", "600m") }, false, ""},
		"没有剖析端口":                  {func(in *suggestInput) { in.Targets = &model.ProfileTargets{} }, false, ""},
		"能抓的 Pod 都不在运行":           {func(in *suggestInput) { in.Targets.Pods = []model.ProfileTargetPod{{Name: "db-a"}} }, false, ""},
		"源头是下游":                   {func(in *suggestInput) { in.RootCause = "data/service/cache" }, false, ""},
		"源头是它的工作负载":               {func(in *suggestInput) { in.RootCause = "data/deployment/db" }, true, phrases.CodePlanReasonSlowCPULow},
		"源头是它的 Pod":               {func(in *suggestInput) { in.RootCause = "data/pod/db-a" }, true, phrases.CodePlanReasonSlowCPULow},
		"不知道平时的 P99":              {func(in *suggestInput) { in.P99Usual = 0 }, true, phrases.CodePlanReasonSlowCPULowNoUsual},
		"没写上限按申请算（过门槛）":           {func(in *suggestInput) { dropLimits(in.Snap) }, false, ""}, // 120m / 500m = 24%… 见下一条
		"没有用量（metrics-server 没给）": {func(in *suggestInput) { in.Snap.Pods[0].Status.CPUUsage = "" }, false, ""},
		"上限申请都没写":                 {func(in *suggestInput) { dropLimits(in.Snap); dropRequests(in.Snap) }, false, ""},
	} {
		in := slowInput()
		c.mut(&in)
		out, ok := shouldSuggest(in)
		if name == "没写上限按申请算（过门槛）" {
			// 申请 500m：db-a 120m = 24%，db-b 90m = 18%，不到 50%：照样建议，按申请算
			if !ok || out.reason.Params["cpuOf"] != "request" || out.reason.Params["cpuPct"] != 24 {
				t.Errorf("%s：%v %+v", name, ok, out.reason)
			}
			continue
		}
		if ok != c.want || (ok && out.reason.Code != c.code) {
			t.Errorf("%s：期望 %v %s，实际 %v %+v", name, c.want, c.code, ok, out.reason)
		}
	}
}

func dropLimits(snap *cluster.ClusterSnapshot) {
	for i := range snap.Pods {
		for j := range snap.Pods[i].Containers {
			snap.Pods[i].Containers[j].Limits = nil
		}
	}
}

func dropRequests(snap *cluster.ClusterSnapshot) {
	for i := range snap.Pods {
		for j := range snap.Pods[i].Containers {
			snap.Pods[i].Containers[j].Requests = nil
		}
	}
}

// ==================== 建议规则的接线 ====================

type recordedProposer struct {
	mu    sync.Mutex
	calls []model.PlanChange
}

func (r *recordedProposer) ProposeProfile(_ context.Context, _, _ string, c model.PlanChange, _ model.Phrase) (*model.ActionPlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, c)
	return &model.ActionPlan{ID: "plan-x", Status: model.PlanProposed}, nil
}

func suggesterFor(t *testing.T, signals []*database.AIOpsIncidentSignal, level PlanPolicy) (*ProfileSuggester, *recordedProposer) {
	t.Helper()
	proposer := &recordedProposer{}
	s := NewProfileSuggester(proposer, ProfileSuggestDeps{Policy: &fakePolicy{p: level}, Signals: fakeSignals{"inc-1": signals},
		Snapshots: &fakeSnaps{snap: slowSnap("120m", "90m")},
		Targets:   &fakeProfiles{pods: []model.ProfileTargetPod{{Name: "db-a", Ready: true}}}})
	return s, proposer
}

// 有延迟类信号（含告警条件的 service.p95）的服务才判；只有错误率信号的不判；档位不够不判
func TestProfileSuggester_Handle(t *testing.T) {
	latency := []*database.AIOpsIncidentSignal{{EntityKey: "data/service/db", Metric: "service.p95"}}
	escalated := aiops.IncidentTransition{Kind: aiops.TransitionEscalated, IncidentID: "inc-1", ClusterID: "c1", RootCause: "data/service/db"}

	s, p := suggesterFor(t, latency, PlanPolicy{Propose: true})
	s.handle(escalated)
	if len(p.calls) != 1 || p.calls[0].Service != "db" {
		t.Errorf("告警条件的 P95 信号：%+v", p.calls)
	}
	s, p = suggesterFor(t, []*database.AIOpsIncidentSignal{{EntityKey: "data/service/db", Metric: "apm_error_rate"}}, PlanPolicy{Propose: true})
	s.handle(escalated)
	if len(p.calls) != 0 {
		t.Errorf("只有错误率信号：不建议 %+v", p.calls)
	}
	s, p = suggesterFor(t, latency, PlanPolicy{Propose: false})
	s.handle(escalated)
	if len(p.calls) != 0 {
		t.Errorf("1 档：不建议 %+v", p.calls)
	}
}

// 引擎持锁时调回调：只入队、不阻塞；只收升级与复发；队列满丢弃并计数
func TestProfileSuggester_OnTransitionNeverBlocks(t *testing.T) {
	s, _ := suggesterFor(t, nil, PlanPolicy{Propose: true}) // 没 Start：没人取
	s.OnTransition(aiops.IncidentTransition{Kind: aiops.TransitionCreated})
	if len(s.queue) != 0 {
		t.Error("建事件不入队")
	}
	done := make(chan struct{})
	go func() {
		for i := 0; i < suggestQueueSize+5; i++ {
			s.OnTransition(aiops.IncidentTransition{Kind: aiops.TransitionEscalated, IncidentID: "inc"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("回调阻塞了")
	}
	if s.Dropped() != 5 {
		t.Errorf("丢弃计数：%d", s.Dropped())
	}
}

// 计划内的中断不提方案；转成正常故障（已到事件中）那一刻补上，只到警告的不提
func TestProfileSuggester_Expected(t *testing.T) {
	s, _ := suggesterFor(t, nil, PlanPolicy{Propose: true})
	s.OnTransition(aiops.IncidentTransition{Kind: aiops.TransitionEscalated, IncidentID: "inc", Expected: &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindRollout}})
	s.OnTransition(aiops.IncidentTransition{Kind: aiops.TransitionExpectedOverdue, IncidentID: "inc", ToState: aiops.StateWarning})
	if len(s.queue) != 0 {
		t.Errorf("计划内的、只到警告的不提：%d", len(s.queue))
	}
	s.OnTransition(aiops.IncidentTransition{Kind: aiops.TransitionExpectedOverdue, IncidentID: "inc", ToState: aiops.StateIncident})
	if len(s.queue) != 1 {
		t.Errorf("转成正常故障补上那一次：%d", len(s.queue))
	}
}
