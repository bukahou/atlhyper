package correlator

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

func logsGraph(withLogs bool) *aiops.DependencyGraph {
	g := aiops.NewDependencyGraph("c1")
	g.AddNode("shop/service/checkout", "service", "shop", "checkout", nil)
	g.AddNode("shop/pod/checkout-1", "pod", "shop", "checkout-1", nil)
	g.AddEdge("shop/service/checkout", "shop/pod/checkout-1", "selects", 1)
	if withLogs {
		g.AddNode(LogsGlobalKey, "logs", aiops.ClusterScope, "Log Summary", nil)
	}
	g.RebuildIndex()
	return g
}

// 错误日志变多的服务：logs/global → 服务 各一条 logs_from；不在图上的服务不连；原图不改
func TestWithLogSources_AddsLogsFromEdges(t *testing.T) {
	g := logsGraph(true)
	out := WithLogSources(g, []string{"shop/service/checkout", "shop/service/ghost"})
	if got := out.Adjacency()[LogsGlobalKey]; len(got) != 1 || got[0] != "shop/service/checkout" {
		t.Fatalf("logs/global 的出边 = %v", got)
	}
	last := out.Edges[len(out.Edges)-1]
	if last.Type != EdgeLogsFrom || last.From != LogsGlobalKey {
		t.Errorf("边 = %+v", last)
	}
	if len(g.Edges) != 1 || len(g.Adjacency()[LogsGlobalKey]) != 0 {
		t.Errorf("原图不应被改: %+v", g.Edges)
	}
}

// 对照：没有日志汇总节点（快照没带日志概要）、一个服务都没有时原样返回，不复制
func TestWithLogSources_NothingToAdd(t *testing.T) {
	noLogs := logsGraph(false)
	if out := WithLogSources(noLogs, []string{"shop/service/checkout"}); out != noLogs {
		t.Error("图里没有 logs/global 时应原样返回")
	}
	g := logsGraph(true)
	if out := WithLogSources(g, nil); out != g {
		t.Error("没有服务时应原样返回")
	}
	if out := WithLogSources(g, []string{"shop/service/ghost", LogsGlobalKey}); out != g {
		t.Error("服务都不在图上（或是它自己）时应原样返回")
	}
}
