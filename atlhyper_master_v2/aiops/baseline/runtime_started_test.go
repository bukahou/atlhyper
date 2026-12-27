package baseline

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// runtimeSnapshot shop/auth 一个 Pod，建出来 age 这么久、上一次在 crashed 之前结束过（0 = 没有）
func runtimeSnapshot(at time.Time, age, crashed time.Duration) *cluster.ClusterSnapshot {
	n := func(v float64) *float64 { return &v }
	c := cluster.PodContainerDetail{Name: "main", State: "running", Ready: true}
	if crashed > 0 {
		c.LastTerminationTime = at.Add(-crashed).Format(time.RFC3339)
	}
	return &cluster.ClusterSnapshot{FetchedAt: at,
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "auth", Replicas: 1, Available: 1}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "auth-1", OwnerKind: "Deployment", OwnerName: "auth"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "auth-1-x", OwnerKind: "ReplicaSet", OwnerName: "auth-1", CreatedAt: at.Add(-age)}, Containers: []cluster.PodContainerDetail{c}}},
		OTel: &cluster.OTelSnapshot{
			APMServices:      []apm.APMService{{Namespace: "shop", Name: "auth", SpanCount: 100, SuccessRate: 1}},
			ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "auth", Workload: "auth", LastSeen: at}},
			RuntimeNow:       []apm.ServiceRuntimeNow{{Service: "auth", Namespace: "shop", Goroutines: n(30), HeapBytes: n(4e7), Pools: []apm.RuntimePoolNow{{Name: "db", Used: n(5), Max: n(5), Pending: n(2)}}}},
		}}
}

// 刚起来的服务，协程数、堆和平时不一样是常事：这一阵不出这两项（不判、也不学进平时）；连接池占满照出
func TestExtractMetrics_RuntimeOfJustStarted(t *testing.T) {
	at := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name         string
		age, crashed time.Duration
		want         bool
	}{
		{"起来一分钟", time.Minute, 0, false},
		{"起来九分钟", 9 * time.Minute, 0, false},
		{"起来半小时", 30 * time.Minute, 0, true},
		{"Pod 是老的，容器两分钟前退出过又起来", 48 * time.Hour, 2 * time.Minute, false},
		{"容器昨天退出过", 48 * time.Hour, 24 * time.Hour, true},
	} {
		snap := runtimeSnapshot(at, c.age, c.crashed)
		seen := map[string]bool{}
		for _, p := range ExtractMetrics("c1", snap, snap.OTel) {
			seen[p.MetricName] = true
		}
		if seen[aiops.MetricRuntimeGoroutines] != c.want || seen[aiops.MetricRuntimeHeapBytes] != c.want || !seen["db_pool_saturated"] {
			t.Errorf("%s：出了 %v", c.name, seen)
		}
	}
}

// 协程数、堆比平时少不是坏事（副本少了、刚重启过）；比平时多照算
func TestDetect_RuntimeOnlyHigherIsWorse(t *testing.T) {
	for _, metric := range []string{aiops.MetricRuntimeGoroutines, aiops.MetricRuntimeHeapBytes} {
		learned := func() *aiops.BaselineState {
			st := &aiops.BaselineState{EntityKey: "shop/service/auth", MetricName: metric}
			for i := range int64(aiops.ColdStartMinCount) + 20 {
				st, _ = Detect(st, 300+float64(i%5), i)
			}
			return st
		}
		if _, r := Detect(learned(), 40, 10000); r.IsAnomaly {
			t.Errorf("%s 变少：不该算异常 %+v", metric, r)
		}
		if _, r := Detect(learned(), 1200, 10000); !r.IsAnomaly {
			t.Errorf("%s 变多：该算异常 %+v", metric, r)
		}
	}
}
