package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/shared/aiops"
)

const logsIncident = "inc-logs"

// logsLinkEngine linkEngine 的图再加日志汇总节点与一个无关的服务 shop/service/other（有自己的 Pod）；
// 网关那起（状态机，只到警告）与「错误日志激增」那起（状态机，主体 logs/global，晚 1 分钟）都在进行
func logsLinkEngine(t *testing.T, withLogsNode bool, elevated ...string) *engine {
	t.Helper()
	e := linkEngine(t, openIncidentRepo(t))
	g := e.corr.GetGraph(linkCluster)
	if withLogsNode {
		g.AddNode(correlator.LogsGlobalKey, "logs", aiops.ClusterScope, "Log Summary", nil)
	}
	g.AddNode("shop/service/other", "service", "shop", "other", nil)
	g.AddNode("shop/pod/other-1", "pod", "shop", "other-1", nil)
	g.AddEdge("shop/service/other", "shop/pod/other-1", "selects", 1)
	g.RebuildIndex()
	e.anomalyCache = map[string][]*aiops.AnomalyResult{linkCluster: {}}
	for _, key := range elevated {
		e.anomalyCache[linkCluster] = append(e.anomalyCache[linkCluster],
			&aiops.AnomalyResult{EntityKey: key, MetricName: baseline.LogErrorMetric, IsAnomaly: true, Score: 0.9})
	}
	openGateway(e, linkT0)
	logsRisk := &aiops.SubjectRisk{SubjectKey: correlator.LogsGlobalKey, RFinal: 0.6,
		Lead: &aiops.EntityRisk{EntityKey: correlator.LogsGlobalKey, EntityType: "logs", RFinal: 0.6}}
	logsRisk.Members = []*aiops.EntityRisk{logsRisk.Lead}
	e.OnTransition(e.bgCtx, aiops.IncidentTransition{
		Kind: aiops.TransitionCreated, IncidentID: logsIncident, ClusterID: linkCluster, SubjectKey: correlator.LogsGlobalKey,
		RootCause: correlator.LogsGlobalKey, FromState: aiops.StateHealthy, ToState: aiops.StateWarning, Severity: "medium",
		RFinal: 0.6, PeakRisk: 0.6, EpisodeStartedAt: linkT0.Add(time.Minute), At: linkT0.Add(time.Minute),
	}, logsRisk)
	e.sm.RestoreEntry(&aiops.StateMachineEntry{
		ClusterID: linkCluster, SubjectKey: correlator.LogsGlobalKey, CurrentState: aiops.StateIncident, IncidentID: logsIncident,
		EpisodeStartedAt: linkT0.Add(time.Minute).Unix(), LastRFinal: 0.6, RootCause: correlator.LogsGlobalKey,
	})
	return e
}

// 网关的错误日志明显变多：logs/global → 日志来自 → 网关服务 → 选中 → Pod，「错误日志激增」那起挂到网关那起下面
func TestLogsEdge_LinkedViaServiceErrors(t *testing.T) {
	e := logsLinkEngine(t, true, "shop/service/gateway")
	e.updateLinks(linkCluster, linkSubjects, linkT0.Add(2*time.Minute))
	if got := e.LinkedRoot(logsIncident); got != gwIncidentID {
		t.Fatalf("错误日志激增那起应挂到网关下: %q", got)
	}
	links := e.incidentStore.ActiveLinksWithSubjects(e.bgCtx)
	if len(links) != 1 || len(links[0].Path) != 3 || links[0].Path[1].Edge != correlator.EdgeLogsFrom ||
		links[0].Path[1].EntityKey != "shop/service/gateway" {
		t.Errorf("路径应经 logs_from 边: %+v", links)
	}
	if len(e.corr.GetGraph(linkCluster).Adjacency()[correlator.LogsGlobalKey]) != 0 {
		t.Error("存着的依赖图不加这种边")
	}
}

// 对照：只有无关服务的错误日志变多不挂；没有按服务的计数（旧版 Agent：没有按服务的异常）不挂；快照没带日志概要（图里没有 logs/global）不挂
func TestLogsEdge_Controls(t *testing.T) {
	for name, e := range map[string]*engine{
		"无关服务":     logsLinkEngine(t, true, "shop/service/other"),
		"没有按服务的计数": logsLinkEngine(t, true),
		"图里没有日志汇总": logsLinkEngine(t, false, "shop/service/gateway"),
	} {
		e.updateLinks(linkCluster, linkSubjects, linkT0.Add(2*time.Minute))
		if got := e.LinkedRoot(logsIncident); got != "" {
			t.Errorf("%s：不应挂，实际挂到 %q", name, got)
		}
	}
}
