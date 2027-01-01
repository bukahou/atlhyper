package capacity

import (
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
	"AtlHyper/model_v3/metrics"
)

const mi = 1 << 20

func container(name, cpuReq, cpuLim, memReq, memLim string) cluster.ContainerDetail {
	c := cluster.ContainerDetail{Name: name, Requests: map[string]string{}, Limits: map[string]string{}}
	for k, v := range map[string]string{"cpu": cpuReq, "memory": memReq} {
		if v != "" {
			c.Requests[k] = v
		}
	}
	for k, v := range map[string]string{"cpu": cpuLim, "memory": memLim} {
		if v != "" {
			c.Limits[k] = v
		}
	}
	return c
}

func rightsizeSnapshot() *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{}
	dep := func(ns, name string, c cluster.ContainerDetail) cluster.Deployment {
		d := cluster.Deployment{}
		d.Summary.Namespace, d.Summary.Name = ns, name
		d.Template.Containers = []cluster.ContainerDetail{c}
		return d
	}
	snap.Deployments = []cluster.Deployment{
		dep("shop", "catalog", container("app", "200m", "1", "1Gi", "1Gi")),      // 内存申请多了
		dep("shop", "checkout", container("app", "200m", "1", "256Mi", "512Mi")), // CPU 比申请多
		dep("shop", "fine", container("app", "100m", "", "128Mi", "")),           // 合适
		dep("shop", "fresh", container("app", "100m", "", "128Mi", "")),          // 刚起来，数据不够
	}
	sts := cluster.StatefulSet{}
	sts.Summary.Namespace, sts.Summary.Name = "data", "db"
	sts.Template.Containers = []cluster.ContainerDetail{container("db", "500m", "", "512Mi", "512Mi")} // 内存顶着上限
	snap.StatefulSets = []cluster.StatefulSet{sts}
	rs := func(ns, name, owner string) cluster.ReplicaSet {
		return cluster.ReplicaSet{CommonMeta: kube.CommonMeta{Namespace: ns, Name: name, OwnerKind: "Deployment", OwnerName: owner}}
	}
	snap.ReplicaSets = []cluster.ReplicaSet{rs("shop", "catalog-7d9f", "catalog"), rs("shop", "catalog-5c4b", "catalog"), rs("shop", "checkout-6a1b", "checkout"),
		rs("shop", "fine-1111", "fine"), rs("shop", "fresh-2222", "fresh")}
	pod := func(ns, name, ownerKind, owner string) cluster.Pod {
		p := cluster.Pod{}
		p.Summary.Namespace, p.Summary.Name, p.Summary.OwnerKind, p.Summary.OwnerName = ns, name, ownerKind, owner
		return p
	}
	snap.Pods = []cluster.Pod{
		pod("shop", "catalog-7d9f-aaaaa", "ReplicaSet", "catalog-7d9f"), pod("shop", "catalog-7d9f-bbbbb", "ReplicaSet", "catalog-7d9f"),
		pod("shop", "checkout-6a1b-ccccc", "ReplicaSet", "checkout-6a1b"), pod("shop", "fine-1111-ddddd", "ReplicaSet", "fine-1111"),
		pod("shop", "fresh-2222-eeeee", "ReplicaSet", "fresh-2222"), pod("data", "db-0", "StatefulSet", "db"),
	}
	return snap
}

// use 新版 Agent 的一行：从 first 到 2026-12-01 00:00 每个整点小时 CPU、内存都有读数
func use(ns, pod, ctr string, cpuP95, memP95MiB float64, first string) metrics.ContainerUsage {
	return withSampled(metrics.ContainerUsage{Namespace: ns, Pod: pod, Container: ctr, CPUP95: cpuP95, CPUMax: cpuP95 * 1.2,
		MemP95: int64(memP95MiB * mi), MemMax: int64(memP95MiB * mi * 1.05), FirstAt: first, LastAt: "2026-12-01T00:00:00Z"})
}

// withSampled 按 FirstAt 到 LastAt 每个整点小时都有读数（CPU、内存都是）记上样本情况
func withSampled(u metrics.ContainerUsage) metrics.ContainerUsage {
	h := hourSpan(u.FirstAt, u.LastAt)
	u.Sampled = &metrics.UsageSampled{CPU: []metrics.HourSpan{h}, Memory: []metrics.HourSpan{h}}
	return u
}

// hourSpan from 所在的整点小时到 last 所在的整点小时（含）
func hourSpan(from, last string) metrics.HourSpan {
	f, _ := time.Parse(time.RFC3339, from)
	l, _ := time.Parse(time.RFC3339, last)
	return metrics.HourSpan{From: f.Truncate(time.Hour).Format(time.RFC3339), To: l.Truncate(time.Hour).Add(time.Hour).Format(time.RFC3339)}
}

func TestRightsize(t *testing.T) {
	p := model.DefaultCapacityParams()
	week := "2026-11-24T00:00:00Z"
	usage := []metrics.ContainerUsage{
		use("shop", "catalog-7d9f-aaaaa", "app", 0.15, 300, week),
		use("shop", "catalog-7d9f-bbbbb", "app", 0.15, 290, week),
		use("shop", "catalog-5c4b-zzzzz", "app", 0.1, 310, week), // 旧 ReplicaSet 的 Pod，已经不在快照里
		use("shop", "checkout-6a1b-ccccc", "app", 0.34, 200, week),
		use("shop", "fine-1111-ddddd", "app", 0.08, 100, week),
		use("shop", "fresh-2222-eeeee", "app", 0.01, 10, "2026-11-30T20:00:00Z"),
		use("data", "db-0", "db", 0.12, 498, week),
		use("gone", "orphan-1", "x", 1, 1, week), // 认不出工作负载：不算
	}
	got := rightsize(indexWorkloads(rightsizeSnapshot()), usage, p, func(kind string) bool { return kind == "Deployment" })

	if got.Rest != (model.RightsizingRest{Fine: 1, NoData: 1, TooShort: 1}) || len(got.Items) != 3 {
		t.Fatalf("列表只放要处理的，合适 1 个、采了四小时还不够久的 1 个：%+v", got.Rest)
	}
	db := got.Items[0]
	if db.Workload.Name != "db" || db.Verdict != model.RightsizeTight || db.Suggestion.Code != model.SuggestRaiseLimit || db.Planable {
		t.Errorf("顶着上限的排最前；StatefulSet 现在不能生成方案：%+v", db)
	}
	// 上限 = 最大值 498×1.05×1.2 ≈ 627 MiB，按 64 MiB 取整 = 640 MiB
	if db.Suggestion.To != 640*mi {
		t.Errorf("建议的上限：%v MiB", db.Suggestion.To/mi)
	}
	checkout := got.Items[1]
	if checkout.Verdict != model.RightsizeUnder || checkout.Suggestion.Code != model.SuggestRaiseRequest || checkout.Suggestion.Resource != "cpu" || checkout.Suggestion.To != 0.45 || !checkout.Planable {
		t.Errorf("CPU 比申请多：申请调到 0.34×1.3 取整 0.45 核：%+v %+v", checkout, checkout.Suggestion)
	}
	catalog := got.Items[2]
	if catalog.Verdict != model.RightsizeOver || catalog.Pods != 2 || catalog.Suggestion.Code != model.SuggestLowerRequest {
		t.Fatalf("内存申请多了：%+v %+v", catalog, catalog.Suggestion)
	}
	// P95 取各 Pod 里最大的 310 MiB，×1.3 = 403 → 448 MiB；两个 Pod 共省 (1024-448)×2
	if catalog.Suggestion.To != 448*mi || catalog.Suggestion.Savings != (1024-448)*2*mi || *catalog.Suggestion.From != 1024*mi {
		t.Errorf("建议与省下的：%+v", catalog.Suggestion)
	}
	if catalog.DataHours != 168 {
		t.Errorf("覆盖的小时数：%v", catalog.DataHours)
	}
}

func TestJudgeAndSuggest(t *testing.T) {
	p := model.DefaultCapacityParams()
	if u := judge(nil, nil, 1, 1, p); u.Verdict != model.RightsizeNoRequest {
		t.Errorf("没写申请：%+v", u)
	}
	// 申请调高时不超过上限
	u := judge(ptr(0.2), ptr(0.4), 0.38, 0.39, p)
	if u.Verdict != model.RightsizeTight {
		t.Errorf("0.38 ≥ 0.4×0.95：顶着上限 %+v", u)
	}
	u = judge(ptr(0.2), ptr(0.35), 0.3, 0.31, p)
	if s := suggest("app", "cpu", u, p.CPUStepCores, 1, p); s == nil || s.To != 0.35 {
		t.Errorf("申请最多调到上限：%+v", s)
	}
	if kubeQuantity("cpu", 0.45) != "450m" || kubeQuantity("memory", 448*mi) != "448Mi" {
		t.Error("写回 K8s 的数量")
	}
	if roundUp(1, 64*mi) != 64*mi || roundUp(0.001, 0.05) != 0.05 {
		t.Error("至少一个 step")
	}
}

// sidecar：列出申请与实际用量、标明是 sidecar，⛔ 不影响判断与建议 —— 装上带 sidecar 的 Station 那一刻，
// 建议与不带时逐条相同（用量早就有了，参与判断的话会一下子多出一批建议，而它还不能在这里改）
func TestRightsize_SidecarsListedNotJudged(t *testing.T) {
	const week = "2026-11-24T00:00:00Z"
	usage := []metrics.ContainerUsage{
		use("shop", "catalog-7d9f-aaaaa", "app", 0.2, 300, week), use("shop", "catalog-7d9f-bbbbb", "app", 0.2, 300, week),
		use("shop", "fine-1111-ddddd", "app", 0.09, 120, week), use("shop", "fine-1111-ddddd", "store", 3, 4000, week),
		use("shop", "catalog-7d9f-aaaaa", "store", 0.01, 10, week), use("shop", "catalog-7d9f-bbbbb", "store", 0.01, 10, week),
	}
	planable := func(string) bool { return true }
	before := rightsize(indexWorkloads(rightsizeSnapshot()), usage, model.DefaultCapacityParams(), planable)
	snap := rightsizeSnapshot()
	for i := range snap.Deployments {
		snap.Deployments[i].Template.Sidecars = []cluster.ContainerDetail{container("store", "1", "1", "1Gi", "4Gi")}
	}
	after := rightsize(indexWorkloads(snap), usage, model.DefaultCapacityParams(), planable)
	if len(before.Items) == 0 || len(after.Items) != len(before.Items) || after.Rest != before.Rest {
		t.Fatalf("多了或少了几行：%+v\n%+v", before, after)
	}
	for i := range after.Items {
		a, b := after.Items[i], before.Items[i]
		if a.Workload != b.Workload || a.Verdict != b.Verdict || a.Planable != b.Planable || !reflect.DeepEqual(a.Suggestion, b.Suggestion) || !reflect.DeepEqual(a.LowerHeld, b.LowerHeld) || a.DataHours != b.DataHours {
			t.Errorf("判断与建议要相同：%+v\n%+v", a, b)
		}
		if a.Workload.Kind != "Deployment" {
			continue
		}
		if len(a.Containers) != 2 || a.Containers[0].Sidecar || !a.Containers[1].Sidecar || a.Containers[1].Name != "store" || a.Containers[1].Memory.Request == nil {
			t.Fatalf("sidecar 列在后面：%+v", a.Containers)
		}
		if u := a.Containers[1].Memory; a.Workload.Name == "catalog" && (u.P95 == nil || *u.P95 != 10*mi) {
			t.Errorf("sidecar 的实际用量：%+v", u)
		}
	}
}
