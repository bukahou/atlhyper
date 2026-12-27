package capacity

import (
	"fmt"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// 全集群的排名：按占比从高到低，几个 Pod 合成一条写最厉害的那个；没被限过的、认不出是哪个工作负载的不算；太多时只留前面的、照写一共几个
func TestThrottledNow_RanksWholeCluster(t *testing.T) {
	snap := &cluster.ClusterSnapshot{}
	var usage []metrics.ContainerUsage
	add := func(name, pod, container string, minutes, pct float64) {
		u := use("shop", pod, container, 0.1, 100, "2026-11-24T00:00:00Z")
		if minutes > 0 {
			u.Throttling = throttledFor(minutes, pct)
		} else {
			u.Throttling = &metrics.ContainerThrottling{Periods: 1000}
		}
		usage = append(usage, u)
		for _, w := range snap.Deployments {
			if w.Summary.Name == name {
				return
			}
		}
		snap.Deployments = append(snap.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: name},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Limits: map[string]string{"cpu": "200m"}}}, Sidecars: []cluster.ContainerDetail{{Name: "proxy", Limits: map[string]string{"cpu": "50m"}}}}})
		snap.ReplicaSets = append(snap.ReplicaSets, cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: name + "-7d9f", OwnerKind: "Deployment", OwnerName: name}})
	}
	add("checkout", "checkout-7d9f-aaaaa", "app", 30, 20)
	add("checkout", "checkout-7d9f-bbbbb", "app", 200, 55.04)
	add("checkout", "checkout-7d9f-bbbbb", "proxy", 5, 70)
	add("catalog", "catalog-7d9f-aaaaa", "app", 0, 0)
	usage = append(usage, use("shop", "gone-1234-xxxxx", "app", 0.1, 100, "2026-11-24T00:00:00Z"))
	usage[len(usage)-1].Throttling = throttledFor(500, 99)

	got := throttledNow(indexWorkloads(snap), usage)
	want := []model.ThrottledContainer{
		{Workload: model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: "checkout"}, Container: "proxy", Limit: "50m", Pct: 70, Minutes: 5, Pod: "checkout-7d9f-bbbbb"},
		{Workload: model.CapacityWorkload{Kind: "Deployment", Namespace: "shop", Name: "checkout"}, Container: "app", Limit: "200m", Pct: 55, Minutes: 200, Pod: "checkout-7d9f-bbbbb"},
	}
	if got.Total != 2 || fmt.Sprint(got.Items) != fmt.Sprint(want) {
		t.Errorf("排名：%+v\n要 %+v", got, want)
	}
	for i := range model.ThrottledRankingKept + 5 {
		name := fmt.Sprintf("app%02d", i)
		add(name, name+"-7d9f-aaaaa", "app", 10, 10)
	}
	if got := throttledNow(indexWorkloads(snap), usage); len(got.Items) != model.ThrottledRankingKept || got.Total != model.ThrottledRankingKept+7 {
		t.Errorf("留 %d 个、一共 %d 个", len(got.Items), got.Total)
	}
}
