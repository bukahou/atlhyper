package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// 哪种读数撑着事件就看哪种：磁盘的看这台的 Agent，CPU 的看 metrics-server；不是靠读数的（没就绪）、断之前好着的不拦恢复；
// 别的节点断了、节点删掉了不相干
func TestNodeReadings_Hold(t *testing.T) {
	const subject = "_cluster/node/node-1"
	at := time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)
	shot := func(agent, usage bool) *cluster.ClusterSnapshot {
		snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{{NodeName: "node-2"}}}}
		one, two := cluster.Node{Summary: cluster.NodeSummary{Name: "node-1"}, Metrics: &cluster.NodeResourceUsage{}}, cluster.Node{Summary: cluster.NodeSummary{Name: "node-2"}}
		if agent {
			snap.OTel.MetricsNodes = append(snap.OTel.MetricsNodes, metrics.NodeMetrics{NodeName: "node-1"})
		}
		if usage {
			one.Metrics.CPU.UtilPct = 50
		}
		snap.Nodes = []cluster.Node{one, two}
		return snap
	}
	risk := func(metric string) map[string]*aiops.SubjectRisk {
		sr := &aiops.SubjectRisk{SubjectKey: subject}
		if metric != "" {
			sr.Members = []*aiops.EntityRisk{{EntityKey: subject, Signals: []aiops.RiskSignal{{Metric: metric}}}}
		}
		return map[string]*aiops.SubjectRisk{subject: sr, "_cluster/node/node-2": {SubjectKey: "_cluster/node/node-2"}}
	}
	for _, c := range []struct {
		name, metric string
		agent, usage bool // 之后还有没有
		held         bool
	}{
		{"磁盘快满，Agent 没了", "disk_usage", false, true, true},
		{"磁盘写入慢，Agent 没了", aiops.MetricDiskWrite, false, true, true},
		{"磁盘快满，只是 metrics-server 没数了", "disk_usage", true, false, false},
		{"CPU 高，metrics-server 没数了", "cpu_usage", true, false, true},
		{"节点没就绪，Agent 也没了", aiops.MetricNodeDown, false, true, false},
		{"断之前好着", "", false, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := &nodeReadings{}
			r.hold("c1", shot(true, true), risk(c.metric), at)
			after := risk("")
			r.hold("c1", shot(c.agent, c.usage), after, at.Add(time.Hour))
			gaps := after[subject].EvidenceGaps()
			if (len(gaps) == 1) != c.held || c.held && (gaps[0].Source != aiops.SourceNodeReadings || !gaps[0].LastSuccessAt.Equal(at)) {
				t.Errorf("得 %+v", gaps)
			}
			if other := after["_cluster/node/node-2"].EvidenceGaps(); len(other) != 0 {
				t.Errorf("别的节点不相干：%+v", other)
			}
			back := risk("")
			if r.hold("c1", shot(true, true), back, at.Add(2*time.Hour)); len(back[subject].EvidenceGaps()) != 0 {
				t.Errorf("读数回来了：%+v", back[subject].EvidenceGaps())
			}
			gone := shot(true, true)
			gone.Nodes = gone.Nodes[1:]
			if r.hold("c1", gone, risk(""), at.Add(3*time.Hour)); len(r.seen["c1"]) != 2 {
				t.Errorf("节点删掉了还记着：%+v", r.seen["c1"])
			}
		})
	}
}
