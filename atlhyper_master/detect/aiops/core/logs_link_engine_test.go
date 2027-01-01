package core

import (
	"testing"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
)

// withLogs 同名快照加上日志概要（与 Agent 报上来的同形：集群级的各级别计数 + 按服务的 ERROR 条数，命名空间与 APM 服务同一取法）
func withLogs(snap *cluster.ClusterSnapshot, globalErrors int64, serviceErrors ...logmodel.ServiceErrorCount) *cluster.ClusterSnapshot {
	snap.OTel.LogsSummary = &logmodel.Summary{
		TotalEntries:   globalErrors + 1000,
		SeverityCounts: map[string]int64{"ERROR": globalErrors, "INFO": 1000},
		ServiceErrors:  serviceErrors,
	}
	return snap
}

// runLogSpike 先让各服务的错误日志条数学够基线（冷启动只学不判），再让 spiking 那个服务与集群的错误日志一起激增几轮
func runLogSpike(t *testing.T, spiking string) *mergeEngine {
	t.Helper()
	m := newMergeEngine(t)
	steady := func() []logmodel.ServiceErrorCount {
		return []logmodel.ServiceErrorCount{{Namespace: "shop", Service: "gateway", Count: 3}, {Namespace: "shop", Service: "checkout", Count: 3}}
	}
	for range 105 {
		m.round(t, withLogs(mergeSnap(""), 6, steady()...))
	}
	for range 4 {
		errs := steady()
		for i := range errs {
			if errs[i].Service == spiking {
				errs[i].Count = 900
			}
		}
		m.round(t, withLogs(mergeSnap(""), 903, errs...))
	}
	return m
}

// incidentOf 主体此刻在进行的那一起
func (m *mergeEngine) incidentOf(subject string) string {
	for _, entry := range m.sm.ActiveIncidents(mergeCluster) {
		if entry.SubjectKey == subject {
			return entry.IncidentID
		}
	}
	return ""
}

// 端到端：网关（Pod 在 CrashLoopBackOff，已有事件）的错误日志与集群的错误日志一起激增：
// 「错误日志激增」那起开出来，并沿 logs/global → 日志来自 → 网关服务 → 选中 → Pod 挂到网关那起下面
func TestLogsEdge_EndToEndUnderGateway(t *testing.T) {
	m := runLogSpike(t, "gateway")
	logsID, gwID := m.incidentOf(correlator.LogsGlobalKey), m.incidentOf("shop/deployment/gateway")
	if logsID == "" || gwID == "" {
		t.Fatalf("两起都应在进行: logs=%q gateway=%q, 开出的主体 %v", logsID, gwID, m.createdSubjects())
	}
	if got := m.LinkedRoot(logsID); got != gwID {
		t.Errorf("错误日志激增那起应挂到网关下，实际 %q", got)
	}
}

// 对照：激增的是没有事件的 checkout：「错误日志激增」那起照旧单独一起
func TestLogsEdge_EndToEndUnrelatedService(t *testing.T) {
	m := runLogSpike(t, "checkout")
	logsID := m.incidentOf(correlator.LogsGlobalKey)
	if logsID == "" {
		t.Fatalf("错误日志激增那起应开出来, 开出的主体 %v", m.createdSubjects())
	}
	if got := m.LinkedRoot(logsID); got != "" {
		t.Errorf("不应挂到 %q 下", got)
	}
}
