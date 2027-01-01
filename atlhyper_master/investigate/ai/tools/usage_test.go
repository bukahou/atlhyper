package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/kube"
	"AtlHyper/model_v3/metrics"
	"AtlHyper/model_v3/testtools"
)

// kubeletStats podmetrics 经 Agent 取到的原始曲线：每分钟一点，CPU 在 40–50 分之间贴着上限
type kubeletStats struct {
	params []command.QueryMetricsParams
	empty  bool
	// throttling CPU 曲线带来的；nil = 旧版 Station 不带
	throttling       []metrics.ContainerThrottling
	throttlingFailed bool
	fail             map[string]error // 按 metric
}

func (k *kubeletStats) RunInto(_ context.Context, _, _ string, q command.QueryParams, _ time.Duration, out any) error {
	p := q.(command.QueryMetricsParams)
	k.params = append(k.params, p)
	if err := k.fail[p.Metric]; err != nil {
		return err
	}
	s := out.(*metrics.PodSeries)
	if p.Metric == metrics.PodMetricCPU {
		s.Throttling, s.ThrottlingFailed = k.throttling, k.throttlingFailed
	}
	if k.empty {
		return nil
	}
	from, _ := time.Parse(time.RFC3339, p.StartTime)
	to, _ := time.Parse(time.RFC3339, p.EndTime)
	step := time.Duration(p.StepSeconds) * time.Second
	for at := from; at.Before(to); at = at.Add(step) {
		v := 0.05
		if m := at.Sub(from); m >= 40*time.Minute && m < 50*time.Minute {
			v = 0.294
		}
		if p.Metric == metrics.PodMetricMemory {
			v = 100 * 1024 * 1024
		}
		s.Points = append(s.Points, metrics.PodSeriesPoint{At: at.Format(time.RFC3339), Avg: v, Max: v, Pods: 1})
	}
	s.LastAt = to.Format(time.RFC3339)
	return nil
}

func authSnapshot() *cluster.ClusterSnapshot {
	res := cluster.PodContainerDetail{Name: "auth", Requests: map[string]string{"cpu": "50m"}, Limits: map[string]string{"cpu": "300m", "memory": "256Mi"}}
	return &cluster.ClusterSnapshot{
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Name: "auth-7c9f-abcde", Namespace: "shop"}, Containers: []cluster.PodContainerDetail{res}}},
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "auth", Namespace: "shop"}, Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "auth", Limits: res.Limits}}}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Name: "auth-7c9f", Namespace: "shop", OwnerKind: "Deployment", OwnerName: "auth"}}},
	}
}

func usageDeps(k *kubeletStats) Deps {
	return Deps{Pods: podmetrics.NewPodMetricsService(k, fakeSnaps{authSnapshot()}), Snapshots: fakeSnaps{authSnapshot()}}
}

// 登录变慢：看得到这个 Pod 的 CPU 有一阵用到上限 300m 的 98%，曲线压成十几个点、最高的那一点不丢；旧版 Station 不带限流，要写明
func TestUsage_PodCPUNearLimit(t *testing.T) {
	d := usageDeps(&kubeletStats{})
	const params = `{"action":"usage","kind":"Pod","namespace":"shop","name":"auth-7c9f-abcde","start":"%s","end":"%s"}`
	end := time.Now().UTC().Truncate(time.Hour)
	got := callDig(t, d, "query_cluster", strings.NewReplacer("%s\",\"end\":\"%s", end.Add(-time.Hour).Format(time.RFC3339)+`","end":"`+end.Format(time.RFC3339)).Replace(params))
	cpu := got["cpu"].(map[string]any)
	if cpu["unit"] != "millicores" || cpu["limit"] != 300.0 || cpu["request"] != 50.0 {
		t.Errorf("单位与上限：%v", cpu)
	}
	peak := cpu["peak"].(map[string]any)
	if peak["value"] != 294.0 || peak["limitPct"] != 98.0 || peak["at"] != end.Add(-20*time.Minute).Format(time.RFC3339) {
		t.Errorf("最高的一点：%v", peak)
	}
	points := cpu["points"].([]any)
	top := 0.0
	for _, p := range points {
		top = max(top, p.(map[string]any)["max"].(float64))
	}
	if len(points) < 10 || len(points) > maxUsagePoints || top != 294 {
		t.Errorf("%d 个点，最高 %v", len(points), top)
	}
	mem := got["memory"].(map[string]any)
	if mem["unit"] != "MiB" || mem["limit"] != 256.0 || mem["request"] != nil || mem["peak"].(map[string]any)["value"] != 100.0 {
		t.Errorf("内存：%v", mem)
	}
	if th, _ := got["throttling"].(map[string]any); th["collected"] != false || th["note"] == "" {
		t.Errorf("限流没采集要写明：%v", got["throttling"])
	}
}

// 限流：说得出是哪个容器、占百分之几、哪个 Pod 最厉害；没有采到、没查到、没有上限分开说，没有数时 ⛔ 都不说成没有被限
func TestUsage_Throttling(t *testing.T) {
	const params = `{"action":"usage","kind":"Deployment","namespace":"shop","name":"auth"}`
	k := &kubeletStats{throttling: []metrics.ContainerThrottling{
		{Pod: "auth-7c9f-abcde", Container: "auth", Periods: 1000, ThrottledPeriods: 400, ThrottledSeconds: 20},
		{Pod: "auth-7c9f-fghij", Container: "auth", Periods: 1000, ThrottledPeriods: 100, ThrottledSeconds: 3},
	}}
	th := callDig(t, usageDeps(k), "query_cluster", params)["throttling"].(map[string]any)
	got, _ := json.Marshal(th["containers"])
	const want = `[{"container":"auth","stoppedSeconds":23,"throttledPct":25,"worstPct":40,"worstPod":"auth-7c9f-abcde"}]`
	if th["collected"] != true || string(got) != want {
		t.Errorf("得到 %v %s", th["collected"], got)
	}

	k = &kubeletStats{throttling: []metrics.ContainerThrottling{{Pod: "auth-7c9f-abcde", Container: "auth", Periods: 1000}}}
	th = callDig(t, usageDeps(k), "query_cluster", params)["throttling"].(map[string]any)
	if th["collected"] != true || th["containers"].([]any)[0].(map[string]any)["throttledPct"] != 0.0 {
		t.Errorf("真的没有被限，要说得出是 0：%v", th)
	}

	for name, tc := range map[string]struct {
		k    *kubeletStats
		want string
	}{
		"旧版 Station": {&kubeletStats{}, "没有采集"},
		"没有采到":       {&kubeletStats{throttling: []metrics.ContainerThrottling{}}, "没有采到"},
		"查询失败":       {&kubeletStats{throttlingFailed: true}, "没查到"},
		"CPU 整项失败":   {&kubeletStats{fail: map[string]error{metrics.PodMetricCPU: errors.New("timeout")}}, "没查到"},
	} {
		th := callDig(t, usageDeps(tc.k), "query_cluster", params)["throttling"].(map[string]any)
		note, _ := th["note"].(string)
		if th["collected"] != false || !strings.Contains(note, tc.want) || !strings.Contains(note, "不能说没有被限") {
			t.Errorf("%s：%v", name, th)
		}
	}

	unlimited := authSnapshot()
	delete(unlimited.Deployments[0].Template.Containers[0].Limits, "cpu")
	d := Deps{Pods: podmetrics.NewPodMetricsService(&kubeletStats{throttling: []metrics.ContainerThrottling{}}, fakeSnaps{unlimited}), Snapshots: fakeSnaps{unlimited}}
	th = callDig(t, d, "query_cluster", params)["throttling"].(map[string]any)
	if note := th["containers"].([]any)[0].(map[string]any)["note"].(string); th["collected"] != true || !strings.Contains(note, "没有设 CPU 上限") {
		t.Errorf("没有上限的不会被限：%v", th)
	}
}

// 与页面同一刻取的同一份：最高的一点占上限多少、上限都来自 podmetrics 的那一份
func TestUsage_SameNumbersAsPage(t *testing.T) {
	k := &kubeletStats{}
	d := usageDeps(k)
	got := callDig(t, d, "query_cluster", `{"action":"usage","kind":"Deployment","namespace":"shop","name":"auth","since":"6h"}`)
	if len(k.params) != 2 || k.params[0].SubAction != command.MetricsGetWorkloadSeries || k.params[0].Owners[0].Name != "auth-7c9f" {
		t.Fatalf("工作负载要按它名下的 Pod 查：%+v", k.params)
	}
	from, _ := time.Parse(time.RFC3339, k.params[0].StartTime)
	to, _ := time.Parse(time.RFC3339, k.params[0].EndTime)
	page, err := d.Pods.WorkloadSeries(context.Background(), "c1", "shop", "deployment", "auth", metrics.PodMetricCPU, podmetrics.Window{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	top := 0.0
	for _, p := range page.Points {
		top = max(top, *p.MaxLimitRatio)
	}
	cpu := got["cpu"].(map[string]any)
	if cpu["peak"].(map[string]any)["limitPct"] != top || cpu["limit"].(float64) != *page.Limit*1000 {
		t.Errorf("工具 %v，页面最高 %v、上限 %v", cpu["peak"], top, *page.Limit)
	}
}

// 没有数、查失败、没有这个对象分开说；一项查失败另一项照给
func TestUsage_NoDataFailedMissing(t *testing.T) {
	got := callDig(t, usageDeps(&kubeletStats{empty: true}), "query_cluster", `{"action":"usage","kind":"Pod","namespace":"shop","name":"auth-7c9f-abcde"}`)
	if cpu := got["cpu"].(map[string]any); cpu["points"] != nil || !strings.Contains(cpu["note"].(string), "没有采到") {
		t.Errorf("没有数：%v", cpu)
	}
	half := &kubeletStats{fail: map[string]error{metrics.PodMetricCPU: errors.New("agent timeout")}}
	got = callDig(t, usageDeps(half), "query_cluster", `{"action":"usage","kind":"Pod","namespace":"shop","name":"auth-7c9f-abcde"}`)
	if cpu := got["cpu"].(map[string]any); !strings.Contains(cpu["note"].(string), "没查到") || got["memory"].(map[string]any)["peak"] == nil {
		t.Errorf("一项失败：%v", got)
	}
	both := &kubeletStats{fail: map[string]error{metrics.PodMetricCPU: errors.New("x"), metrics.PodMetricMemory: errors.New("x")}}
	if out, err := digRaw(usageDeps(both), "query_cluster", `{"action":"usage","kind":"Pod","namespace":"shop","name":"auth-7c9f-abcde"}`); err == nil {
		t.Errorf("两项都失败要报错：%s", out)
	}
	for params, want := range map[string]error{
		`{"action":"usage","kind":"Deployment","namespace":"shop","name":"nope"}`:           toolkit.ErrNotFound,
		`{"action":"usage","kind":"Service","namespace":"shop","name":"auth"}`:              toolkit.ErrInvalidParams,
		`{"action":"usage","kind":"Pod","namespace":"shop"}`:                                toolkit.ErrInvalidParams,
		`{"action":"usage","kind":"Pod","namespace":"kube-system","name":"x"}`:              toolkit.ErrInvalidParams,
		`{"action":"usage","kind":"Pod","namespace":"shop","name":"auth-x","since":"800h"}`: toolkit.ErrInvalidParams,
	} {
		if _, err := digRaw(usageDeps(&kubeletStats{}), "query_cluster", params); !errors.Is(err, want) {
			t.Errorf("%s：%v", params, err)
		}
	}
}

// 权限与页面那条曲线相同（metrics.read），没有它的人用不了；名单命名空间里的按不存在回答
func TestUsage_PermissionAndHidden(t *testing.T) {
	reg := toolkit.NewRegistry()
	Register(reg, usageDeps(&kubeletStats{}))
	params := `{"action":"usage","kind":"Pod","namespace":"shop","name":"auth-7c9f-abcde"}`
	tool, _ := reg.Lookup("query_cluster")
	call := func(allow toolkit.PermissionCheck, hidden ...string) (string, error) {
		inv := testInvocation()
		inv.Hidden = testtools.List{Namespaces: hidden}
		return tool.Call(toolkit.WithInvocation(context.Background(), inv), "c1", allow, json.RawMessage(params))
	}
	if _, err := call(func(p string) bool { return p != toolkit.PermMetricsRead }); !errors.Is(err, toolkit.ErrPermissionDenied) {
		t.Errorf("要 metrics.read：%v", err)
	}
	if _, err := call(func(p string) bool { return p == toolkit.PermMetricsRead }); err != nil {
		t.Errorf("有 metrics.read 就能看：%v", err)
	}
	if _, err := call(allowEverything, "shop"); !errors.Is(err, toolkit.ErrNotFound) {
		t.Errorf("名单里的按不存在回答：%v", err)
	}
}
