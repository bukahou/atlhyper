package core

import (
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// tracedOnlySnap 同名快照再加一个只在链路里出现的服务 worker：有链路数据、是拓扑里的节点，
// 没有调用边，集群里也没有对应的 K8s Service；它的请求全部失败
func tracedOnlySnap() *cluster.ClusterSnapshot {
	snap := mergeSnap("")
	snap.OTel.APMServices = append(snap.OTel.APMServices, apm.APMService{Namespace: "shop", Name: "worker", SpanCount: 200, SuccessRate: 0, RPS: 2, P99Ms: 30})
	snap.OTel.APMTopology.Nodes = append(snap.OTel.APMTopology.Nodes, apm.TopologyNode{Id: "shop/worker", Name: "worker", Namespace: "shop", Type: "service"})
	return snap
}

// 只在链路里出现、没有调用关系的服务出问题：有风险分、开事件（以前不在依赖图上，评分遍历不到它）
func TestTracedOnlyService_ScoredAndOpensIncident(t *testing.T) {
	m := newMergeEngine(t)
	for range 4 {
		m.round(t, tracedOnlySnap())
	}
	risk := m.scorer.GetEntityRiskMap(mergeCluster)["shop/service/worker"]
	if risk == nil || risk.RFinal <= 0 {
		t.Fatalf("worker 的风险 = %+v, 全部实体 %v", risk, m.riskKeys())
	}
	if got := m.createdSubjects(); !containsString(got, "shop/service/worker") {
		t.Errorf("开出的事件主体 = %v, 应含 shop/service/worker", got)
	}
}

// 对照：能对应到 K8s Service 的服务（链路名与 K8s 名不同）仍只有一个服务实体、服务一级只开一起
func TestTracedOnlyService_MappedServiceStillOneEntity(t *testing.T) {
	m := newMergeEngine(t)
	for range 4 {
		m.round(t, mergeSnap("-dev"))
	}
	keys := m.riskKeys()
	if containsString(keys, "shop/service/gateway") || containsString(keys, "shop/service/checkout") {
		t.Errorf("不应多出 K8s 名的服务实体：%v", keys)
	}
	if got, want := m.createdSubjects(), []string{"shop/deployment/gateway", "shop/service/gateway-dev"}; !equalStrings(got, want) {
		t.Errorf("开出的事件主体 = %v, want %v", got, want)
	}
}
