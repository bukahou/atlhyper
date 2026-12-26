package podmetrics

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

type fakeSource struct {
	got   []command.QueryMetricsParams
	reply metrics.PodSeries
	err   error
}

func (f *fakeSource) RunInto(_ context.Context, _ string, action string, q command.QueryParams, _ time.Duration, out any) error {
	if action != command.ActionQueryMetrics {
		return errors.New("wrong action")
	}
	if err := q.Validate(); err != nil {
		return err
	}
	f.got = append(f.got, q.(command.QueryMetricsParams))
	if f.err != nil {
		return f.err
	}
	b, _ := json.Marshal(f.reply)
	return json.Unmarshal(b, out)
}

type fakeSnaps struct{ snap *cluster.ClusterSnapshot }

func (f fakeSnaps) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return f.snap, nil }

var t0 = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

func ctr(reqMem, limMem string) cluster.ContainerDetail {
	c := cluster.ContainerDetail{Requests: map[string]string{}, Limits: map[string]string{}}
	if reqMem != "" {
		c.Requests["memory"] = reqMem
	}
	if limMem != "" {
		c.Limits["memory"] = limMem
	}
	return c
}

func snapshot() *cluster.ClusterSnapshot {
	rs := func(name, owner string, at time.Time) cluster.ReplicaSet {
		return cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Name: name, Namespace: "shop", OwnerKind: "Deployment", OwnerName: owner, CreatedAt: at}}
	}
	s := &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{rs("checkout-old", "checkout", t0.Add(-48*time.Hour)), rs("checkout-new", "checkout", t0), rs("other-1", "other", t0)},
		Pods: []cluster.Pod{{
			Summary:    cluster.PodSummary{Name: "checkout-new-abcde", Namespace: "shop"},
			Containers: []cluster.PodContainerDetail{{Requests: map[string]string{"memory": "256Mi"}, Limits: map[string]string{"memory": "512Mi"}}},
		}},
	}
	s.Deployments = []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "checkout", Namespace: "shop"},
		Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{ctr("256Mi", "512Mi"), ctr("64Mi", "128Mi")}}}}
	s.StatefulSets = []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Name: "db", Namespace: "shop"},
		Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{ctr("1Gi", "")}}}}
	s.DaemonSets = []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Name: "agent", Namespace: "ops"}}}
	return s
}

func newTestService(src *fakeSource) *Service {
	s := NewPodMetricsService(src, fakeSnaps{snapshot()})
	s.now = func() time.Time { return t0.Add(time.Hour) }
	return s
}

func hour() Window { return Window{From: t0, To: t0.Add(time.Hour)} }

func TestWorkloadSeries_Deployment(t *testing.T) {
	src := &fakeSource{reply: metrics.PodSeries{Metric: "memory", StepSeconds: 30, LastAt: t0.Add(59*time.Minute + 40*time.Second).Format(time.RFC3339),
		Points: []metrics.PodSeriesPoint{{At: t0.Format(time.RFC3339), Avg: 300 << 20, Max: 320 << 20, Pods: 2}}}}
	out, err := newTestService(src).WorkloadSeries(context.Background(), "c1", "shop", "deployment", "checkout", metrics.PodMetricMemory, hour())
	if err != nil {
		t.Fatal(err)
	}
	q := src.got[0]
	if q.SubAction != command.MetricsGetWorkloadSeries || len(q.Owners) != 2 || q.Owners[0].Name != "checkout-new" || q.Owners[1].Name != "checkout-old" || q.Owners[0].Ordinal {
		t.Errorf("Deployment 名下的 ReplicaSet（新的在前）：%+v", q.Owners)
	}
	if q.StepSeconds != 30 || q.StartTime != "2026-12-01T03:00:00Z" || q.EndTime != "2026-12-01T04:00:00Z" {
		t.Errorf("1 小时 30 秒一格、起止对齐：%+v", q)
	}
	if out.Unit != model.PodUnitBytes || out.Limit == nil || *out.Limit != 640<<20 || out.Request == nil || *out.Request != 320<<20 {
		t.Errorf("上限与申请量 = 模板里各容器之和：%+v", out)
	}
	p := out.Points[0]
	if p.Value != 300<<20 || p.Max != 320<<20 || p.Pods != 2 || p.LimitRatio == nil || *p.LimitRatio != 46.9 || p.MaxLimitRatio == nil || *p.MaxLimitRatio != 50 {
		t.Errorf("点：%+v", p)
	}
	if out.Freshness.Stale || out.Freshness.LastAt == nil {
		t.Errorf("20 秒前还有点，不算断：%+v", out.Freshness)
	}
}

func TestWorkloadSeries_OtherKinds(t *testing.T) {
	src := &fakeSource{reply: metrics.PodSeries{Points: []metrics.PodSeriesPoint{}}}
	svc := newTestService(src)
	out, err := svc.WorkloadSeries(context.Background(), "c1", "shop", "statefulset", "db", metrics.PodMetricMemory, hour())
	if err != nil || len(src.got[0].Owners) != 1 || !src.got[0].Owners[0].Ordinal || src.got[0].Owners[0].Name != "db" {
		t.Fatalf("StatefulSet 按序号：%+v %v", src.got, err)
	}
	if out.Limit != nil || out.Request == nil {
		t.Errorf("有容器没设上限时没有上限；申请量都设了就有：%+v", out)
	}
	if out.Points == nil || len(out.Points) != 0 || !out.Freshness.Stale || out.Freshness.LastAt != nil {
		t.Errorf("没有数据：空数组、算断：%+v", out)
	}
	if _, err := svc.WorkloadSeries(context.Background(), "c1", "ops", "daemonset", "agent", metrics.PodMetricCPU, hour()); err != nil || src.got[1].Owners[0].Ordinal {
		t.Errorf("DaemonSet 按随机串：%+v %v", src.got, err)
	}
	if _, err := svc.WorkloadSeries(context.Background(), "c1", "shop", "deployment", "gone", metrics.PodMetricCPU, hour()); !errors.Is(err, ErrWorkloadNotFound) {
		t.Errorf("快照里没有：%v", err)
	}
	if _, err := svc.WorkloadSeries(context.Background(), "c1", "shop", "cronjob", "x", metrics.PodMetricCPU, hour()); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("不支持的类型：%v", err)
	}
	if _, err := svc.WorkloadSeries(context.Background(), "c1", "shop", "deployment", "checkout", "disk", hour()); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("不认识的指标：%v", err)
	}
}

func TestWorkloadSeries_DeploymentWithoutReplicaSets(t *testing.T) {
	src := &fakeSource{}
	svc := newTestService(src)
	svc.snaps.(fakeSnaps).snap.ReplicaSets = nil
	out, err := svc.WorkloadSeries(context.Background(), "c1", "shop", "deployment", "checkout", metrics.PodMetricCPU, hour())
	if err != nil || len(src.got) != 0 || len(out.Points) != 0 || !out.Freshness.Stale {
		t.Errorf("没有 ReplicaSet：不查、没有数据：%+v %v %v", out, src.got, err)
	}
}

func TestPodSeries(t *testing.T) {
	src := &fakeSource{reply: metrics.PodSeries{Points: []metrics.PodSeriesPoint{{At: t0.Format(time.RFC3339), Avg: 0.25, Max: 0.25, Pods: 1}}, LastAt: t0.Format(time.RFC3339)}}
	svc := newTestService(src)
	out, err := svc.PodSeries(context.Background(), "c1", "shop", "checkout-new-abcde", metrics.PodMetricMemory, hour())
	if err != nil || src.got[0].Pod != "checkout-new-abcde" || src.got[0].SubAction != command.MetricsGetPodSeries {
		t.Fatalf("%+v %v", src.got, err)
	}
	if out.Limit == nil || *out.Limit != 512<<20 {
		t.Errorf("上限取快照里这个 Pod 的：%+v", out)
	}
	if !out.Freshness.Stale {
		t.Error("最后一个点在 1 小时前：算断")
	}
	// 已经不在快照里的 Pod（事件里的旧 Pod）照样查，只是没有上限
	out, err = svc.PodSeries(context.Background(), "c1", "shop", "checkout-old-zzzzz", metrics.PodMetricCPU, hour())
	if err != nil || out.Limit != nil || out.Unit != model.PodUnitCores || out.Points[0].LimitRatio != nil {
		t.Errorf("不在快照里：%+v %v", out, err)
	}
}

func TestWindowStep(t *testing.T) {
	cases := []struct {
		window time.Duration
		step   time.Duration
	}{
		{time.Hour, 30 * time.Second},
		{6 * time.Hour, 3 * time.Minute},
		{24 * time.Hour, 15 * time.Minute},
		{7 * 24 * time.Hour, time.Hour}, // 格宽最多 1 小时
	}
	for _, c := range cases {
		if got := autoStep(c.window); got != c.step {
			t.Errorf("%s → %s，期望 %s", c.window, got, c.step)
		}
	}
	w, err := Window{From: t0.Add(10 * time.Second), To: t0.Add(time.Hour + 10*time.Second), Step: time.Minute}.aligned()
	if err != nil || !w.From.Equal(t0) || !w.To.Equal(t0.Add(time.Hour+time.Minute)) {
		t.Errorf("起止按格对齐（终点往后取整，不丢最后一格）：%+v %v", w, err)
	}
	if _, err := (Window{From: t0, To: t0}).aligned(); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("空的时间范围：%v", err)
	}
}

func TestAgentErrorsPassThrough(t *testing.T) {
	src := &fakeSource{err: model.ErrClusterOffline}
	if _, err := newTestService(src).PodSeries(context.Background(), "c1", "shop", "p", metrics.PodMetricCPU, hour()); !errors.Is(err, model.ErrClusterOffline) {
		t.Errorf("取数失败原样往上（不装成没有数据）：%v", err)
	}
}

// 工作负载的申请与上限按整个 Pod 算：用量那条曲线是 Pod 的合计，漏了 sidecar 会画成远超上限
func TestTemplateTotals_CountSidecars(t *testing.T) {
	tpl := &cluster.PodTemplate{Containers: []cluster.ContainerDetail{ctr("128Mi", "256Mi")}, Sidecars: []cluster.ContainerDetail{ctr("1Gi", "4Gi")}}
	req, lim := totals(templateContainers(tpl), metrics.PodMetricMemory)
	if req == nil || *req != (1024+128)*(1<<20) || lim == nil || *lim != (4096+256)*(1<<20) {
		t.Errorf("要把 sidecar 加进去：%v %v", req, lim)
	}
}
