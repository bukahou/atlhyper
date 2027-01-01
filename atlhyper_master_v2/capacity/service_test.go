package capacity

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

type memRepo struct {
	rows map[string]*database.CapacityResult
}

func (m *memRepo) k(c, kind, key string) string { return c + "|" + kind + "|" + key }
func (m *memRepo) Upsert(_ context.Context, r *database.CapacityResult) error {
	cp := *r
	m.rows[m.k(r.ClusterID, r.Kind, r.Key)] = &cp
	return nil
}
func (m *memRepo) List(_ context.Context, c, kind string) ([]*database.CapacityResult, error) {
	out := []*database.CapacityResult{}
	for _, r := range m.rows {
		if r.ClusterID == c && r.Kind == kind {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}
func (m *memRepo) Get(_ context.Context, c, kind, key string) (*database.CapacityResult, error) {
	return m.rows[m.k(c, kind, key)], nil
}
func (m *memRepo) Delete(_ context.Context, c, kind, key string) error {
	delete(m.rows, m.k(c, kind, key))
	return nil
}

type fakeAgent struct {
	daily *metrics.CapacityDaily
	usage []metrics.ContainerUsage
	fail  bool
	subs  []string
}

func (f *fakeAgent) ExecuteCommandSync(_ context.Context, req *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	sub, _ := req.Params["sub_action"].(string)
	f.subs = append(f.subs, sub)
	if f.fail {
		return &command.Result{Success: false, Error: "no clickhouse"}, nil
	}
	var v any = f.daily
	if sub == command.MetricsCapacityUsage {
		v = f.usage
	}
	b, _ := json.Marshal(v)
	return &command.Result{Success: true, Output: string(b)}, nil
}

type fakeSnap struct{ snap *cluster.ClusterSnapshot }

func (f fakeSnap) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return f.snap, nil }

type fakeClusters struct{}

func (fakeClusters) ListAgents() ([]agentmodel.AgentInfo, error) {
	return []agentmodel.AgentInfo{{ClusterID: "c1"}, {ClusterID: "c1"}}, nil
}

type fakePlans struct {
	got   *model.PlanChange
	plans []*model.ActionPlan
}

func (f *fakePlans) ProposeChange(_ context.Context, clusterID, source string, c model.PlanChange, actor string) (*model.ActionPlan, error) {
	f.got = &c
	return &model.ActionPlan{ID: "plan-1", ClusterID: clusterID, Source: source, Change: c, Status: model.PlanProposed}, nil
}
func (f *fakePlans) ListSourcePlans(_ context.Context, _, source string, _ int) (*model.PlanListing, error) {
	out := &model.PlanListing{}
	for _, p := range f.plans {
		if p.Source == source {
			out.Plans = append(out.Plans, p)
		}
	}
	return out, nil
}
func (f *fakePlans) OpenByTarget(_ context.Context, _, source string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range f.plans {
		if p.Source == source && model.PlanIsOpen(p.Status) {
			out[p.Change.EntityKey()] = p.ID
		}
	}
	return out, nil
}

func capacitySnapshot() *cluster.ClusterSnapshot {
	snap := rightsizeSnapshot()
	n := cluster.Node{}
	n.Allocatable.Memory = "8Gi"
	snap.Nodes = []cluster.Node{n}
	for i := range snap.Pods {
		snap.Pods[i].Containers = []cluster.PodContainerDetail{{Requests: map[string]string{"memory": "512Mi"}}}
	}
	return snap
}

func newTestService(agent *fakeAgent, plans PlanProposer) (*Service, *memRepo) {
	repo := &memRepo{rows: map[string]*database.CapacityResult{}}
	s := NewCapacityService(repo, agent, fakeSnap{capacitySnapshot()}, fakeClusters{}, plans, nil, Config{Params: model.DefaultCapacityParams()})
	s.now = func() time.Time { return today.Add(10 * time.Hour) }
	return s, repo
}

func TestRefreshAndRead(t *testing.T) {
	daily := &metrics.CapacityDaily{Nodes: []metrics.NodeMemoryDay{}, Volumes: []metrics.VolumeDay{}}
	for i := 7; i >= 0; i-- {
		day := today.AddDate(0, 0, -i).Format(dayLayout)
		daily.Volumes = append(daily.Volumes, metrics.VolumeDay{Namespace: "data", PVC: "db-data", Day: day, MaxUsedBytes: int64((60 + 2*(7-i)) * (1 << 30) / 100), CapacityBytes: 1 << 30})
		daily.Nodes = append(daily.Nodes, metrics.NodeMemoryDay{Node: "worker-1", Day: day, MaxPct: 50, TotalBytes: 8 << 30})
	}
	agent := &fakeAgent{daily: daily, usage: []metrics.ContainerUsage{
		use("shop", "catalog-7d9f-aaaaa", "app", 0.15, 300, "2026-11-24T00:00:00Z"),
		use("shop", "catalog-7d9f-bbbbb", "app", 0.15, 300, "2026-11-24T00:00:00Z"), // 现在的两个 Pod 都要有持续的读数才给调低
	}}
	catalog := model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "shop", Name: "catalog"}}
	plans := &fakePlans{plans: []*model.ActionPlan{
		{ID: "p-cap", Source: model.PlanSourceCapacity, Status: model.PlanSucceeded, Change: catalog},
		{ID: "p-inc", Source: "investigation", Status: model.PlanProposed, Change: catalog},
	}}
	s, repo := newTestService(agent, plans)
	ctx := context.Background()

	// 以前算过一个 PVC，十多天没新数据了：删掉
	_ = s.save(ctx, "c1", kindForecast, "volume:old:gone", today, model.CapacityForecastDetail{
		Item:    model.CapacityForecast{Key: "volume:old:gone", Kind: model.CapacityKindVolume},
		History: []model.CapacityPoint{{Day: today.AddDate(0, 0, -12).Format(dayLayout), Value: 40}}})

	s.refreshAll()
	if _, ok := repo.rows["c1|forecast|volume:old:gone"]; ok {
		t.Error("没有新数据超过 7 天的要删掉")
	}

	list, err := s.Forecasts(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 3 || list.Items[0].Key != "volume:data:db-data" || list.Items[0].Eta.State != model.CapacityEtaDays {
		t.Fatalf("最先满的 PVC 排最前：%+v", list.Items)
	}
	if list.Summary.First == nil || list.Summary.First.Key != "volume:data:db-data" {
		t.Errorf("最先用完：%+v", list.Summary.First)
	}
	// 6 个没结束的 Pod 各申请 512Mi，可分配 8Gi
	if list.Summary.RequestedPct == nil || *list.Summary.RequestedPct != 37.5 || list.Summary.AllocatableBytes != 8<<30 {
		t.Errorf("内存已申请：%+v", list.Summary)
	}
	if list.Summary.OverRequested.Services != 1 || list.Summary.OverRequested.Bytes != (1024-448)*2*mi {
		t.Errorf("多申请的内存：%+v", list.Summary.OverRequested)
	}
	if list.ComputedAt == "" {
		t.Error("算过的时刻")
	}

	detail, err := s.ForecastDetail(ctx, "c1", "volume:data:db-data")
	if err != nil || len(detail.History) != 8 || len(detail.Projection) == 0 || detail.FullAt == "" {
		t.Fatalf("预测详情：%+v %v", detail, err)
	}
	if _, err := s.ForecastDetail(ctx, "c1", "volume:nope:x"); !errors.Is(err, model.ErrCapacityNotFound) {
		t.Errorf("没有这一项：%v", err)
	}

	rs, err := s.Rightsizing(ctx, "c1")
	if err != nil || len(rs.Items) != 1 || len(rs.Plans) != 1 || rs.Plans[0].ID != "p-cap" || rs.Params.OverRatio != 0.5 {
		t.Fatalf("申请的和实际用的、只列容量页生成的方案：%+v %v", rs, err)
	}
	if rs.Items[0].PlanOpen {
		t.Error("容量页的方案已结束、调查的方案不算：没有进行中的方案")
	}
	plans.plans = append(plans.plans, &model.ActionPlan{ID: "p-cap2", Source: model.PlanSourceCapacity, Status: model.PlanWatching, Change: catalog})
	if rs, _ = s.Rightsizing(ctx, "c1"); !rs.Items[0].PlanOpen || rs.Items[0].OpenPlanID != "p-cap2" {
		t.Error("容量页生成、还在观察的方案：planOpen")
	}
	plans.plans = plans.plans[:2]

	p, err := s.ProposePlan(ctx, "c1", model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: "catalog"}, "alice")
	if err != nil || p.ID != "plan-1" || plans.got.Requests["memory"] != "448Mi" || plans.got.Limits != nil || plans.got.Kind != model.ChangeSetResources {
		t.Fatalf("按建议建方案：只降申请 %+v %v", plans.got, err)
	}
	if _, err := s.ProposePlan(ctx, "c1", model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: "fine"}, "alice"); !errors.Is(err, model.ErrCapacityNotFound) {
		t.Errorf("合适的没有建议：%v", err)
	}
}

func TestRefresh_AgentDownKeepsHistory(t *testing.T) {
	agent := &fakeAgent{fail: true}
	s, repo := newTestService(agent, nil)
	ctx := context.Background()
	_ = s.save(ctx, "c1", kindForecast, "volume:old:keep", today, model.CapacityForecastDetail{
		Item:    model.CapacityForecast{Key: "volume:old:keep", Kind: model.CapacityKindVolume},
		History: []model.CapacityPoint{{Day: today.AddDate(0, 0, -12).Format(dayLayout), Value: 40}}})
	if err := s.Refresh(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := repo.rows["c1|forecast|volume:old:keep"]; !ok {
		t.Error("取不到 Agent 的数据时不删任何预测")
	}
	if _, ok := repo.rows["c1|forecast|pod_slots"]; !ok {
		t.Error("集群的申请量来自快照，照算")
	}
	if _, ok := repo.rows["c1|rightsizing|all"]; ok {
		t.Error("没有实际用量时不写「申请的和实际用的」")
	}
	rs, err := s.Rightsizing(ctx, "c1")
	if err != nil || len(rs.Items) != 0 || rs.Plans == nil || rs.ComputedAt != "" {
		t.Errorf("还没算过：空的结果、参数照给 %+v %v", rs, err)
	}
	if _, err := s.ProposePlan(ctx, "c1", model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: "catalog"}, "alice"); err == nil {
		t.Error("没有方案服务时不能生成方案")
	}
}

// 每天的最大用量到了行数上限（被截断）：没取到的对象不当成「没有新数据」，这一轮不删它们的预测
func TestRefresh_TruncatedKeepsUnseen(t *testing.T) {
	daily := &metrics.CapacityDaily{Truncated: true, Nodes: []metrics.NodeMemoryDay{}, Volumes: []metrics.VolumeDay{
		{Namespace: "data", PVC: "seen", Day: today.Format(dayLayout), MaxUsedBytes: 1 << 29, CapacityBytes: 1 << 30},
	}}
	s, repo := newTestService(&fakeAgent{daily: daily}, nil)
	ctx := context.Background()
	_ = s.save(ctx, "c1", kindForecast, "volume:data:cut-off", today, model.CapacityForecastDetail{
		Item:    model.CapacityForecast{Key: "volume:data:cut-off", Kind: model.CapacityKindVolume},
		History: []model.CapacityPoint{{Day: today.AddDate(0, 0, -12).Format(dayLayout), Value: 40}}})
	if err := s.Refresh(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := repo.rows["c1|forecast|volume:data:cut-off"]; !ok {
		t.Error("被截断的那一轮不删没取到的对象")
	}
	if _, ok := repo.rows["c1|forecast|volume:data:seen"]; !ok {
		t.Error("取到的照常算")
	}
}

func TestProposePlan_WorkloadKinds(t *testing.T) {
	s, _ := newTestService(&fakeAgent{daily: &metrics.CapacityDaily{}, usage: []metrics.ContainerUsage{use("data", "db-0", "db", 0.12, 498, "2026-11-24T00:00:00Z")}}, &fakePlans{})
	if err := s.Refresh(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	plans := s.plans.(*fakePlans)
	if _, err := s.ProposePlan(context.Background(), "c1", model.CapacityWorkload{Kind: "StatefulSet", Namespace: "data", Name: "db"}, "alice"); err != nil ||
		plans.got == nil || plans.got.Target.Kind != "StatefulSet" {
		t.Errorf("StatefulSet 也能生成方案：%v %+v", err, plans.got)
	}
	if !planable("Deployment") || !planable("DaemonSet") || planable("CronJob") {
		t.Error("能生成方案的与方案能改的对象同一份")
	}
}

// 「多申请的」「申请不够的」只在比得了的时候算数：还没有实际用量时 compared = 0（页面写「还比不了」，不写「没有」）
func TestForecasts_ComparedCount(t *testing.T) {
	s, _ := newTestService(&fakeAgent{}, nil)
	ctx := context.Background()
	list, err := s.Forecasts(ctx, "c1")
	if err != nil || list.Summary.Compared != 0 {
		t.Fatalf("还没算过：%v %+v", err, list.Summary)
	}
	rs := model.CapacityRightsizing{Items: []model.RightsizingItem{{Workload: model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: "catalog"}, Verdict: model.RightsizeOver}},
		Rest: model.RightsizingRest{Fine: 2, NoData: 5}}
	if err := s.save(ctx, "c1", kindRightsizing, rightsizingKey, today, rs); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Forecasts(ctx, "c1"); list.Summary.Compared != 3 {
		t.Errorf("合适的 2 个 + 列出的 1 个：%d", list.Summary.Compared)
	}
	if err := s.save(ctx, "c1", kindRightsizing, rightsizingKey, today, model.CapacityRightsizing{Items: []model.RightsizingItem{}, Rest: model.RightsizingRest{NoData: 7, TooShort: 5}}); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Forecasts(ctx, "c1"); list.Summary.Compared != 0 || list.Summary.TooShort != 5 {
		t.Errorf("都还比不了，其中 5 个在采了、还不够久：%+v", list.Summary)
	}
}

// 「申请不够的」写个数与最要紧的两个；名字由后端给成显示形式：命名空间/名字（两个命名空间里同名的分得开）；顺序同 rightsizing 表
func TestForecasts_UnderRequestedLabels(t *testing.T) {
	s, _ := newTestService(&fakeAgent{}, nil)
	ctx := context.Background()
	w := func(kind, ns, name string, v string) model.RightsizingItem {
		return model.RightsizingItem{Workload: model.CapacityWorkload{Kind: kind, Namespace: ns, Name: name}, Verdict: v}
	}
	rs := model.CapacityRightsizing{Items: []model.RightsizingItem{
		w("Deployment", "shop", "agent", model.RightsizeTight),
		w("Deployment", "shop-dev", "agent", model.RightsizeUnder),
		w("Deployment", "data", "cache", model.RightsizeUnder),
		w("StatefulSet", "data", "cache", model.RightsizeTight),
		w("Deployment", "shop", "catalog", model.RightsizeOver), // 多申请的不列
	}}
	if err := s.save(ctx, "c1", kindRightsizing, rightsizingKey, today, rs); err != nil {
		t.Fatal(err)
	}
	list, err := s.Forecasts(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range list.Summary.UnderRequested.Items {
		got = append(got, it.Label)
	}
	// 个数是全部的，名字只给最要紧的两个（名单在 rightsizing 表里）
	want := []string{"shop/agent", "shop-dev/agent"}
	if list.Summary.UnderRequested.Count != 4 || !slices.Equal(got, want) {
		t.Errorf("显示名 got %q want %q（count %d）", got, want, list.Summary.UnderRequested.Count)
	}
	if it := list.Summary.UnderRequested.Items[1]; it.Kind != "Deployment" || it.Namespace != "shop-dev" || it.Name != "agent" {
		t.Errorf("类型、命名空间、名字照旧给：%+v", it)
	}
}

type fakeNear []aiops.MemoryNearLimit

func (f fakeNear) MemoryNearLimit(string) []aiops.MemoryNearLimit { return f }

// 内存一直贴着上限的：还没算过预测也给，只列前十个、另给一共几个；没接上时是空的
func TestForecasts_NearLimit(t *testing.T) {
	s, _ := newTestService(&fakeAgent{}, nil)
	list, err := s.Forecasts(context.Background(), "c1")
	if err != nil || list.NearLimit.Items == nil || list.NearLimit.Total != 0 || list.NearLimit.Percent != 95 || list.NearLimit.Hours != 3 {
		t.Fatalf("%+v %v", list, err)
	}
	s.near = make(fakeNear, 12)
	if list, err = s.Forecasts(context.Background(), "c1"); err != nil || len(list.NearLimit.Items) != 10 || list.NearLimit.Total != 12 {
		t.Errorf("%+v %v", list, err)
	}
}
