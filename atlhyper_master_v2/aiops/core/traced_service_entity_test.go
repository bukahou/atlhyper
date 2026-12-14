package core

import (
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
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

// loggedOnlySnap 同名快照再加日志概要：只在日志里出现的服务 worker（没有链路数据，集群里也没有对应的 K8s Service）有错误日志
func loggedOnlySnap(workerErrors int64) *cluster.ClusterSnapshot {
	return withLogs(mergeSnap(""), workerErrors+2,
		logmodel.ServiceErrorCount{Namespace: "shop", Service: "worker", Count: workerErrors},
		logmodel.ServiceErrorCount{Namespace: "shop", Service: "gateway", Count: 2})
}

// 只靠错误日志露面的服务：错误日志条数学够基线后激增，它在风险表里、评得到分（以前不在依赖图上，评分遍历不到它）
func TestLoggedOnlyService_Scored(t *testing.T) {
	m := newMergeEngine(t)
	for range 105 {
		m.round(t, loggedOnlySnap(3))
	}
	for range 3 {
		m.round(t, loggedOnlySnap(900))
	}
	risk := m.scorer.GetEntityRiskMap(mergeCluster)["shop/service/worker"]
	if risk == nil || risk.RFinal <= 0 {
		t.Fatalf("worker 的风险 = %+v, 全部实体 %v", risk, m.riskKeys())
	}
	t.Logf("worker 风险 %.3f，开出的主体 %v", risk.RFinal, m.createdSubjects())
}

// 对照：有链路数据的服务（gateway）在日志里也有错误时，实体与开出的事件和只有链路时一样
func TestLoggedOnlyService_TracedServiceUnchanged(t *testing.T) {
	plain, logged := newMergeEngine(t), newMergeEngine(t)
	for range 4 {
		plain.round(t, mergeSnap(""))
		logged.round(t, withLogs(mergeSnap(""), 2, logmodel.ServiceErrorCount{Namespace: "shop", Service: "gateway", Count: 2}))
	}
	keys := func(m *mergeEngine) []string {
		var out []string
		for _, k := range m.riskKeys() {
			if k != "_cluster/logs/global" {
				out = append(out, k)
			}
		}
		return out
	}
	if a, b := keys(plain), keys(logged); !equalStrings(a, b) {
		t.Errorf("风险表实体 = %v, 只有链路时 %v", b, a)
	}
	if a, b := plain.createdSubjects(), logged.createdSubjects(); !equalStrings(a, b) {
		t.Errorf("开出的事件主体 = %v, 只有链路时 %v", b, a)
	}
}
