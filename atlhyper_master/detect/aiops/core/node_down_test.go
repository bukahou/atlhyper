package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/aiops/nodedown"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 出事的节点：主体风险定为「高」那一档、领头是节点自己并带一条「节点不就绪 / 重启」（原因码在信号上，不从文字里取）；
// 节点原有的信号接在后面；Pod 的主体不动（不经评分传播）；快照里没风险的节点也留在主体里（状态机不当它删了）
func TestOverlayNodeDowns(t *testing.T) {
	since := time.Date(2026, 12, 9, 9, 1, 30, 0, time.UTC)
	pod := &aiops.EntityRisk{EntityKey: "shop/pod/a-0", RFinal: 0.1}
	pressure := &aiops.EntityRisk{EntityKey: "_cluster/node/n1", EntityType: "node", RLocal: 0.3, RFinal: 0.3,
		Signals: []aiops.RiskSignal{{Metric: "memory_pressure", Score: 0.3}}}
	risks := map[string]*aiops.SubjectRisk{
		"shop/deployment/a": {SubjectKey: "shop/deployment/a", RFinal: 0.1, Lead: pod, Members: []*aiops.EntityRisk{pod}},
		"_cluster/node/n1":  {SubjectKey: "_cluster/node/n1", RFinal: 0.3, Lead: pressure, Members: []*aiops.EntityRisk{pressure}},
	}
	snap := &cluster.ClusterSnapshot{Nodes: []cluster.Node{{Summary: cluster.NodeSummary{Name: "n1"}}, {Summary: cluster.NodeSummary{Name: "n2"}}}}
	ep := nodedown.Episode{Node: "n1", Since: since, BackAt: since.Add(time.Minute), Reboot: &aiops.NodeReboot{KernelFrom: "k1", KernelTo: "k2"}}
	overlayNodeDowns(risks, snap, []nodedown.Episode{ep})

	n1 := risks["_cluster/node/n1"]
	if n1.RFinal != model.NodeDownRisk || n1.Lead.EntityKey != "_cluster/node/n1" || n1.Lead.FirstAnomaly != since.Unix() || len(n1.Members) != 1 {
		t.Fatalf("节点主体：%+v lead=%+v", n1, n1.Lead)
	}
	if s := n1.Lead.Signals; len(s) != 2 || s[0].Metric != aiops.MetricNodeDown || s[0].Reason != nodedown.ReasonRebooted || s[0].Detail != "节点重启过（内核 k1 → k2）" || s[1].Metric != "memory_pressure" {
		t.Errorf("信号：%+v", s)
	}
	if p := incident.ProblemOf(n1); p == nil || p.Signal != aiops.SignalNodeDown || p.Reason != nodedown.ReasonRebooted {
		t.Errorf("通知与主证据的问题：%+v", p)
	}
	if risks["shop/deployment/a"].RFinal != 0.1 {
		t.Errorf("Pod 的主体不动：%+v", risks["shop/deployment/a"])
	}
	if n2 := risks["_cluster/node/n2"]; n2 == nil || n2.RFinal != 0 {
		t.Errorf("没风险的节点也在：%+v", n2)
	}
}
