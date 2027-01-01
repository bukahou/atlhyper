package alertcond

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
	"AtlHyper/model_v3/metrics"
)

type fakeSink struct {
	mu          sync.Mutex
	transitions []aiops.IncidentTransition
	risks       []*aiops.SubjectRisk
	open        []*aiops.Incident
	// recoveryStarted 事件进入恢复观察的时刻（库里时间线记的）；没有的按不知道
	recoveryStarted map[string]time.Time
	// openFails 启动恢复读没关闭的事件时先失败几次；-1 = 一直失败
	openFails int
}

var errOpenReadFailed = errors.New("读没关闭的事件失败")

// failOpenRead 这一次读没关闭的事件要不要失败（按 openFails 计）
func (f *fakeSink) failOpenRead() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.openFails < 0:
		return true
	case f.openFails > 0:
		f.openFails--
		return true
	}
	return false
}

func (f *fakeSink) IncidentRecoveryStartedAt(_ context.Context, incidentID string) (time.Time, bool) {
	at, ok := f.recoveryStarted[incidentID]
	return at, ok
}

func (f *fakeSink) RecordExternalTransition(_ context.Context, t aiops.IncidentTransition, r *aiops.SubjectRisk) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transitions = append(f.transitions, t)
	f.risks = append(f.risks, r)
}

func (f *fakeSink) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return f.open, len(f.open), nil
}

func (f *fakeSink) OpenIncidents(context.Context) ([]*aiops.Incident, error) {
	if f.failOpenRead() {
		return nil, errOpenReadFailed
	}
	return f.open, nil
}

func (f *fakeSink) kinds() []aiops.TransitionKind {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]aiops.TransitionKind, len(f.transitions))
	for i, t := range f.transitions {
		out[i] = t.Kind
	}
	return out
}

type fakeSnaps struct{ snap *cluster.ClusterSnapshot }

func (f *fakeSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return f.snap, nil }

func snapWith(errorRate float64) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Name: "db-7f", Namespace: "data", OwnerKind: "Deployment", OwnerName: "db"}}},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Name: "db-7f-a", Namespace: "data", OwnerKind: "ReplicaSet", OwnerName: "db-7f"},
				Status:     cluster.PodStatus{MemoryUsage: "900Mi", CPUUsage: "100m"},
				Containers: []cluster.PodContainerDetail{{Name: "pg", Limits: map[string]string{"memory": "1Gi", "cpu": "1"}}}},
			{Summary: cluster.PodSummary{Name: "cache-0", Namespace: "data", OwnerKind: "StatefulSet", OwnerName: "cache"},
				Status:     cluster.PodStatus{MemoryUsage: "100Mi"},
				Containers: []cluster.PodContainerDetail{{Name: "redis"}}}, // 没设上限：不算
		},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", SpanCount: 100, SuccessRate: 1 - errorRate/100, P95Ms: 120, RPS: 3}},
			MetricsNodes: []metrics.NodeMetrics{
				{NodeName: "n1", CPU: metrics.NodeCPU{UsagePct: 40}, Temperature: metrics.NodeTemperature{CPUTempC: 61}},
				{NodeName: "n2", CPU: metrics.NodeCPU{UsagePct: 90}, Unavailable: []string{metrics.SectionTemperature}},
			},
		},
	}
}

// 告警条件按用户设的线判，读快照里的服务列表，不经基线：请求不到 aiops.MinServiceRequests 个的窗口照样有错误率读数
func TestReadings_ServiceErrorRateWithFewRequests(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
		{Name: "checkout", Namespace: "shop", SpanCount: 2, SuccessRate: 0.5, P95Ms: 0.3, RPS: 2.0 / 900},
	}}}
	target := model.ConditionTarget{Kind: "service", Namespace: "shop", Name: "checkout"}
	if rs := readings(snap, target, "service.error_rate"); len(rs) != 1 || rs[0].value != 50 {
		t.Errorf("2 个请求坏 1 个：错误率读数 %+v，期望 50", rs)
	}
	if rs := readings(snap, target, "service.p95"); len(rs) != 1 {
		t.Errorf("P95 读数 %+v", rs)
	}
}

// 头一分钟 CPU 还算不出来：没有读数，不按 0% 判（「低于 N%」的条件会误报，「高于」的会当成好了）
func TestReadings_NodeCPUPending(t *testing.T) {
	snap := snapWith(0)
	snap.OTel.MetricsNodes[0].Pending = []string{metrics.SectionCPU}
	if rs := readings(snap, model.ConditionTarget{Kind: "node"}, "node.cpu"); len(rs) != 1 || rs[0].name != "n2" {
		t.Errorf("只有 n2 有 CPU 读数：%+v", rs)
	}
}

func TestReadings(t *testing.T) {
	snap := snapWith(6)
	if rs := readings(snap, model.ConditionTarget{Kind: "service", Namespace: "shop", Name: "checkout"}, "service.error_rate"); len(rs) != 1 || rs[0].value < 5.99 || rs[0].value > 6.01 || rs[0].entityKey != "shop/service/checkout" {
		t.Errorf("服务错误率：%+v", rs)
	}
	rs := readings(snap, model.ConditionTarget{Kind: "pod", Namespace: "data"}, "pod.memory_limit_pct")
	if len(rs) != 1 || rs[0].name != "db-7f-a" || rs[0].value < 87 || rs[0].value > 88 {
		t.Errorf("Pod 内存占上限：只算设了上限的 %+v", rs)
	}
	if rs := readings(snap, model.ConditionTarget{Kind: "pod", Namespace: "data", Name: "cache"}, "pod.memory_limit_pct"); len(rs) != 0 {
		t.Errorf("按工作负载筛：cache 没设上限 %+v", rs)
	}
	if rs := readings(snap, model.ConditionTarget{Kind: "pod", Namespace: "data", Name: "db"}, "pod.cpu_limit_pct"); len(rs) != 1 || rs[0].value != 10 {
		t.Errorf("按工作负载筛 CPU：%+v", rs)
	}
	if rs := readings(snap, model.ConditionTarget{Kind: "node"}, "node.temperature"); len(rs) != 1 || rs[0].name != "n1" {
		t.Errorf("温度没采到的节点不出现：%+v", rs)
	}
	v := judge("gt", 80, readings(snap, model.ConditionTarget{Kind: "node"}, "node.cpu"))
	if !v.has || v.worst.name != "n2" || len(v.breached) != 1 {
		t.Errorf("判断：%+v", v)
	}
	if v := judge("lt", 50, readings(snap, model.ConditionTarget{Kind: "node"}, "node.cpu")); v.worst.name != "n1" || len(v.breached) != 1 {
		t.Errorf("低于线：%+v", v)
	}
}

func TestRiskForSeverityMatchesBands(t *testing.T) {
	for _, s := range model.ConditionSeverities {
		if got := aiops.SeverityFromRisk(riskForSeverity(s)); got != s {
			t.Errorf("%s → 风险 %v → %s", s, riskForSeverity(s), got)
		}
	}
}

type harness struct {
	svc   *Service
	sink  *fakeSink
	snaps *fakeSnaps
	clock time.Time
	db    *database.DB
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	h := &harness{sink: &fakeSink{}, snaps: &fakeSnaps{snap: snapWith(1)}, clock: time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC), db: db}
	h.svc = NewConditionService(db.AlertConditions, h.sink, h.snaps)
	h.svc.now = func() time.Time { return h.clock }
	return h
}

func ptr[T any](v T) *T { return &v }

func errorRateInput(forSeconds int) model.ConditionInput {
	return model.ConditionInput{ClusterID: "c1", Name: "下单错误率", Source: "metric", Target: model.ConditionTarget{Kind: "service", Namespace: "shop", Name: "checkout"},
		Metric: "service.error_rate", Op: "gt", Threshold: ptr(5.0), ForSeconds: ptr(forSeconds), Severity: severity.Critical, Enabled: ptr(true)}
}

func (h *harness) advance(d time.Duration) {
	h.clock = h.clock.Add(d)
	h.svc.tick()
}

func TestService_CRUDAndCurrent(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	c, err := h.svc.Create(ctx, errorRateInput(300), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if c.Threshold.Unit != model.UnitPercent || c.Current == nil || c.Current.Breached || c.Current.Ratio != 0.2 || c.CreatedBy != "alice" {
		t.Errorf("新建：%+v %+v", c, c.Current)
	}
	in := errorRateInput(600)
	in.Enabled = ptr(false)
	if c, err = h.svc.Update(ctx, c.ID, in); err != nil || c.ForSeconds != 600 || c.Enabled || c.Current != nil {
		t.Errorf("修改（停用后没有现在值）：%+v %v", c, err)
	}
	in.ClusterID = "c2"
	if _, err := h.svc.Update(ctx, c.ID, in); !errors.Is(err, model.ErrConditionInvalid) {
		t.Errorf("集群不能改：%v", err)
	}
	if _, err := h.svc.Update(ctx, "cond-x", errorRateInput(0)); !errors.Is(err, model.ErrConditionNotFound) {
		t.Errorf("没有这条：%v", err)
	}
	list, err := h.svc.List(ctx, "c1")
	if err != nil || len(list.Conditions) != 1 || len(list.Options.Metrics) != len(model.ConditionMetrics) {
		t.Errorf("列表：%+v %v", list, err)
	}
	if name, ok := h.svc.Name(ctx, c.ID); !ok || name != "下单错误率" {
		t.Errorf("名字：%q %v", name, ok)
	}
	if err := h.svc.Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Delete(ctx, c.ID); !errors.Is(err, model.ErrConditionNotFound) {
		t.Errorf("删两次：%v", err)
	}
}

func TestService_Lifecycle(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	c, err := h.svc.Create(ctx, errorRateInput(300), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = snapWith(8) // 过线
	h.advance(0)
	h.advance(4 * time.Minute)
	if n := len(h.sink.kinds()); n != 0 {
		t.Fatalf("没持续够 5 分钟不开事件：%v", h.sink.kinds())
	}
	h.advance(time.Minute)
	k := h.sink.kinds()
	if len(k) != 2 || k[0] != aiops.TransitionCreated || k[1] != aiops.TransitionEscalated {
		t.Fatalf("过线 5 分钟：开立并升级 %v", k)
	}
	first := h.sink.transitions[0]
	if first.Condition == nil || first.Condition.ID != c.ID || first.Severity != severity.Critical || first.SubjectKey != "shop/service/checkout" ||
		!first.EpisodeStartedAt.Equal(h.clock.Add(-5*time.Minute)) || h.sink.risks[0] == nil || h.sink.risks[0].Lead.EntityKey != "shop/service/checkout" {
		t.Errorf("开立：%+v", first)
	}
	if list, _ := h.svc.List(ctx, "c1"); list.Conditions[0].IncidentID != first.IncidentID || !list.Conditions[0].Current.Breached {
		t.Errorf("列表带上进行中的事件：%+v", list.Conditions[0])
	}

	h.snaps.snap = snapWith(1) // 回到线内
	h.advance(30 * time.Second)
	h.advance(5 * time.Minute)
	if k := h.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
		t.Fatalf("回到线内 5 分钟进入恢复观察：%v", k)
	}
	h.snaps.snap = snapWith(9)
	h.advance(30 * time.Second)
	h.advance(5 * time.Minute)
	if k := h.sink.kinds(); len(k) != 5 || k[3] != aiops.TransitionRecurred || k[4] != aiops.TransitionEscalated || h.sink.transitions[3].Recurrence != 1 {
		t.Fatalf("观察期内再过线：复发并升级 %v", k)
	}

	if err := h.svc.Delete(ctx, c.ID); err != nil { // 删掉：按回到线内处理
		t.Fatal(err)
	}
	h.advance(30 * time.Second)
	h.advance(5 * time.Minute)
	h.advance(observation)
	k = h.sink.kinds()
	if len(k) != 7 || k[5] != aiops.TransitionRecoveryStarted || k[6] != aiops.TransitionClosed || h.sink.transitions[6].Condition.Name != "下单错误率" {
		t.Fatalf("删掉后恢复、观察期满关闭（通知仍写得出是哪条）：%v", k)
	}
	if len(h.svc.states) != 0 {
		t.Errorf("关闭后丢掉进度：%d", len(h.svc.states))
	}
}

func TestService_RestoreFromOpenIncidents(t *testing.T) {
	h := newHarness(t)
	c, err := h.svc.Create(context.Background(), errorRateInput(0), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.sink.open = []*aiops.Incident{
		{ID: "inc-1", ClusterID: "c1", State: aiops.StateIncident, Severity: severity.Critical, Source: database.IncidentSourceCondition, ConditionID: c.ID, StartedAt: h.clock},
		{ID: "inc-2", ClusterID: "c1", State: aiops.StateIncident, Source: database.IncidentSourceDetected},
	}
	h.svc.restore()
	if st := h.svc.states[c.ID]; st == nil || st.phase != phaseFiring || st.incidentID != "inc-1" || len(h.svc.states) != 1 {
		t.Fatalf("接着管条件开的那起：%+v", h.svc.states)
	}
	h.snaps.snap = snapWith(9)
	h.advance(time.Minute)
	if n := len(h.sink.kinds()); n != 0 {
		t.Errorf("还在过线：不重复开立 %v", h.sink.kinds())
	}
}

func TestService_Validation(t *testing.T) {
	h := newHarness(t)
	for name, mut := range map[string]func(*model.ConditionInput){
		"指标不认识":     func(in *model.ConditionInput) { in.Metric = "service.cpu" },
		"指标和对象不配":   func(in *model.ConditionInput) { in.Target.Kind = "node" },
		"百分比超过 100": func(in *model.ConditionInput) { in.Threshold = ptr(120.0) },
		"持续时间不在选项里": func(in *model.ConditionInput) { in.ForSeconds = ptr(42) },
		"严重度不对":     func(in *model.ConditionInput) { in.Severity = "low" },
		"缺 enabled": func(in *model.ConditionInput) { in.Enabled = nil },
		"命名空间不合法":   func(in *model.ConditionInput) { in.Target.Namespace = "Bad_NS" },
		"服务缺名字":     func(in *model.ConditionInput) { in.Target.Name = "" },
	} {
		in := errorRateInput(0)
		mut(&in)
		if _, err := h.svc.Create(context.Background(), in, "alice"); !errors.Is(err, model.ErrConditionInvalid) {
			t.Errorf("%s：期望不合格，实际 %v", name, err)
		}
	}
}

// 服务彻底没有请求时没有读数：既不算过线也不算回到线内，事件保持进行中，等有读数再判
func TestService_NoReadingHoldsState(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(60), "alice"); err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	h.advance(time.Minute)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Fatalf("先开立：%v", k)
	}

	down := snapWith(0)
	down.OTel.APMServices[0].SpanCount, down.OTel.APMServices[0].RPS = 0, 0 // 挂了：这段时间一个请求都没有
	h.snaps.snap = down
	h.advance(30 * time.Second)
	h.advance(10 * time.Minute)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Fatalf("没有读数不应进入恢复：%v", k)
	}

	h.snaps.snap = snapWith(1) // 有请求了，且在线内
	h.advance(30 * time.Second)
	h.advance(5 * time.Minute)
	if k := h.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
		t.Fatalf("有读数且回到线内 5 分钟才进入恢复：%v", k)
	}
}

// 同一对象已有进行中的事件：条件并进去（不另开、记一条并入）；别的集群的同名对象不算；那起事件不在了、条件仍满足：开自己的
func TestService_MergesIntoOpenIncidentOfSameSubject(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if _, err := h.svc.Create(ctx, errorRateInput(300), "alice"); err != nil {
		t.Fatal(err)
	}
	h.sink.open = []*aiops.Incident{
		{ID: "inc-other-cluster", ClusterID: "c2", State: aiops.StateIncident, Subject: "shop/service/checkout", StartedAt: h.clock},
		{ID: "inc-host", ClusterID: "c1", State: aiops.StateIncident, Subject: "shop/service/checkout", Severity: severity.Critical, Source: database.IncidentSourceDetected, StartedAt: h.clock},
	}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	h.advance(5 * time.Minute)
	k := h.sink.kinds()
	if len(k) != 1 || k[0] != aiops.TransitionConditionMatched || h.sink.transitions[0].IncidentID != "inc-host" || h.sink.risks[0] == nil {
		t.Fatalf("并进同一集群同一对象的事件：%v %+v", k, h.sink.transitions)
	}
	if tr := h.sink.transitions[0]; tr.Condition == nil || tr.Severity != severity.Critical {
		t.Errorf("并入带上条件与严重度：%+v", tr)
	}
	h.advance(time.Minute)
	if len(h.sink.kinds()) != 1 {
		t.Errorf("挂着时不重复记：%v", h.sink.kinds())
	}

	h.sink.open = nil // 那起事件恢复了，条件还满足
	h.advance(30 * time.Second)
	h.advance(14 * time.Minute)
	if len(h.sink.kinds()) != 1 {
		t.Errorf("错误率是十五分钟的合计，里面还有刚才坏的：先不开 %v", h.sink.kinds())
	}
	h.advance(time.Minute)
	k = h.sink.kinds()
	if len(k) != 3 || k[1] != aiops.TransitionCreated || k[2] != aiops.TransitionEscalated || h.sink.transitions[1].IncidentID == "inc-host" {
		t.Fatalf("那起事件不在了：开自己的 %v", k)
	}
}

// 恢复观察中的事件不算进行中：条件满足时照常开自己的
func TestService_DoesNotMergeIntoRecoveringIncident(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(0), "alice"); err != nil {
		t.Fatal(err)
	}
	h.sink.open = []*aiops.Incident{{ID: "inc-rec", ClusterID: "c1", State: aiops.StateRecovery, Subject: "shop/service/checkout", StartedAt: h.clock}}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 2 || k[0] != aiops.TransitionCreated {
		t.Fatalf("恢复观察中的不并：%v", k)
	}
}

// 「请求量低于 N」在流量全停时：服务 15 分钟没请求就从服务列表消失，但最近一小时的服务曲线里还有它——读数按 0 算，
// 计时不断开，持续时间到了就开事件；曲线里也没有（一小时以上没请求、或从没出现过）的仍然没有读数
func TestService_RPSBelowFiresWhenTrafficStops(t *testing.T) {
	h := newHarness(t)
	in := errorRateInput(300)
	in.Name, in.Metric, in.Op, in.Threshold = "下单请求量", "service.rps", "lt", ptr(1.0)
	c, err := h.svc.Create(context.Background(), in, "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.advance(0) // 平时 3 次/秒
	stopped := snapWith(1)
	stopped.OTel.APMServices = []apm.APMService{{Name: "other", Namespace: "shop", SpanCount: 10, RPS: 1}}
	stopped.OTel.APMTimeSeries = []cluster.APMServiceTimeSeries{{ServiceName: "checkout", Namespace: "shop", Points: []cluster.APMTimePoint{{Timestamp: h.clock, RPS: 0.2}}}}
	h.snaps.snap = stopped
	if rs := readings(stopped, c.Target, c.Metric); len(rs) != 1 || rs[0].value != 0 || rs[0].entityKey != "shop/service/checkout" {
		t.Errorf("从服务列表消失、最近一小时还有曲线：读数 0 %+v", rs)
	}
	h.advance(30 * time.Second)
	h.advance(4 * time.Minute)
	if n := len(h.sink.kinds()); n != 0 {
		t.Fatalf("还没满 5 分钟：%v", h.sink.kinds())
	}
	h.advance(time.Minute)
	if k := h.sink.kinds(); len(k) != 2 || k[0] != aiops.TransitionCreated {
		t.Errorf("流量归零持续 5 分钟：开事件 %v", k)
	}
	// 一小时以上没请求（曲线里也没有了）：没有读数，不当成 0
	stopped.OTel.APMTimeSeries = nil
	if rs := readings(stopped, c.Target, c.Metric); len(rs) != 0 {
		t.Errorf("曲线里也没有：没有读数 %+v", rs)
	}
	// 错误率、P95 没有请求时仍然无从说起
	stopped.OTel.APMTimeSeries = []cluster.APMServiceTimeSeries{{ServiceName: "checkout", Namespace: "shop", Points: []cluster.APMTimePoint{{Timestamp: h.clock}}}}
	if rs := readings(stopped, c.Target, "service.error_rate"); len(rs) != 0 {
		t.Errorf("错误率没有请求时没有读数 %+v", rs)
	}
}

// observation 告警条件与自带检测开的事件的恢复观察期
const observation = aiops.ObservationEscalated
