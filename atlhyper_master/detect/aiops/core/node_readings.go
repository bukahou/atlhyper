// node_readings.go 一台节点自己的读数断了（那台的 Agent 没了、指标取不到了）不等于好了：
// 事件靠这些读数撑着的，读数回来之前停在原来的样子，写「读数断了，好没好不知道」
package core

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/common/timeptr"
	"AtlHyper/model/cluster"
)

// readingOfNode 节点上的一项指标出自哪一种读数；不是靠读数的（就绪没有、压力标记、集群底层的检查）为空
func readingOfNode(metric string) string {
	switch metric {
	case "cpu_usage", "memory_usage":
		return "usage" // metrics-server 的用量
	case aiops.MetricDiskWrite:
		return "agent"
	}
	if aiops.SourceOfMetric(metric) == aiops.SourceNodeMetrics {
		return "agent" // 这台的 Agent 采的
	}
	return ""
}

// nodeReading 一台节点的一种读数：最近一次什么时候有，那时撑不撑着事件
type nodeReading struct {
	lastAt time.Time
	odd    bool
}

type nodeReadings struct {
	mu   sync.Mutex
	seen map[string]map[string]*nodeReading // 集群 → 「节点主体|哪一种」
}

func (r *nodeReadings) of(clusterID, subject, kind string) *nodeReading {
	if r.seen == nil {
		r.seen = map[string]map[string]*nodeReading{}
	}
	if r.seen[clusterID] == nil {
		r.seen[clusterID] = map[string]*nodeReading{}
	}
	key := subject + "|" + kind
	if r.seen[clusterID][key] == nil {
		r.seen[clusterID][key] = &nodeReading{}
	}
	return r.seen[clusterID][key]
}

// hold 有读数的记下；断了、断之前正撑着事件的，给那台的主体标上这一路没采到，状态机就停在原处
func (r *nodeReadings) hold(clusterID string, snap *cluster.ClusterSnapshot, subjectRisks map[string]*aiops.SubjectRisk, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	present := map[string]bool{}
	if snap.OTel != nil {
		for i := range snap.OTel.MetricsNodes {
			present[aiops.EntityKey(aiops.ClusterScope, "node", snap.OTel.MetricsNodes[i].NodeName)+"|agent"] = true
		}
	}
	for i := range snap.Nodes {
		n := &snap.Nodes[i]
		if m := n.Metrics; m != nil && (m.CPU.UtilPct > 0 || m.Memory.UtilPct > 0) {
			present[aiops.EntityKey(aiops.ClusterScope, "node", n.GetName())+"|usage"] = true
		}
	}
	here := map[string]bool{}
	for i := range snap.Nodes {
		subject := aiops.EntityKey(aiops.ClusterScope, "node", snap.Nodes[i].GetName())
		here[subject+"|agent"], here[subject+"|usage"] = true, true
		sr := subjectRisks[subject]
		for _, kind := range []string{"agent", "usage"} {
			one := r.of(clusterID, subject, kind)
			if present[subject+"|"+kind] {
				one.lastAt, one.odd = now, heldUpBy(sr, kind)
				continue
			}
			if !one.odd || sr == nil {
				continue
			}
			gap := aiops.EvidenceGap{Source: aiops.SourceNodeReadings, State: aiops.EvidenceNotCollected, LastSuccessAt: timeptr.OrNil(one.lastAt)}
			if sr.Evidence == nil {
				sr.Evidence = &aiops.SubjectEvidence{FreshRFinal: sr.RFinal}
			} else {
				evidence := *sr.Evidence
				sr.Evidence = &evidence
			}
			sr.Evidence.Gaps = append(sr.Evidence.Gaps[:len(sr.Evidence.Gaps):len(sr.Evidence.Gaps)], gap)
			break
		}
	}
	for key := range r.seen[clusterID] {
		if !here[key] {
			delete(r.seen[clusterID], key)
		}
	}
}

// heldUpBy 这个主体这一轮有没有出自这种读数的信号
func heldUpBy(sr *aiops.SubjectRisk, kind string) bool {
	if sr == nil {
		return false
	}
	for _, m := range sr.Members {
		for _, s := range m.Signals {
			if readingOfNode(s.Metric) == kind {
				return true
			}
		}
	}
	return false
}

// resumeNodeReadings 主控启动：还在进行的节点事件，最近还靠哪一种读数撑着
func (e *engine) resumeNodeReadings(ctx context.Context, inc *aiops.Incident) {
	if inc.State == aiops.StateRecovery || aiops.ExtractEntityType(inc.Subject) != "node" {
		return
	}
	signals, err := e.incidentStore.MemberSignals(ctx, inc.ID)
	if err != nil {
		log.Warn("读事件的信号失败，读数断没断从头看起", "incident", inc.ID, "err", err)
		return
	}
	var newest time.Time
	for _, s := range signals {
		if s.LastSeen.After(newest) {
			newest = s.LastSeen
		}
	}
	e.nodeReadings.mu.Lock()
	defer e.nodeReadings.mu.Unlock()
	for _, s := range signals {
		if kind := readingOfNode(s.Metric); kind != "" && newest.Sub(s.LastSeen) <= 2*signalRecordInterval {
			one := e.nodeReadings.of(inc.ClusterID, inc.Subject, kind)
			one.lastAt, one.odd = s.LastSeen, true
		}
	}
}
