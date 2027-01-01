// atlhyper_master_v2/aiops/core/node_down.go
// 节点不就绪或重启当根因（detect/aiops/nodedown）在引擎里的一环：每份快照按节点的 Ready 条件与变更记录器比出来的重启，
// 判哪些节点「出事」，把节点那一个主体的风险直接交给状态机（开一起以节点为主体的事件）；
// 不经风险评分，否则会顺着依赖图传给这台节点上所有的 Pod，健康的 Pod 也开事件。
// 归组时（trackCoGroup）对象在出事节点上的事件按节点归，代表是节点那一起
package core

import (
	"sort"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/detect/aiops/nodedown"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// NodeReboots 变更记录器比出来的最近的节点重启（changes.ChangeRecorder 满足）
type NodeReboots interface {
	RecentNodeReboots(clusterID string, since time.Time) []aiops.NodeReboot
}

// rebootLookback 每份快照向变更记录器要多久之内的重启（nodedown 只接回来 15 分钟之内才比出来的）
const rebootLookback = time.Duration(model.NodeGroupWindowSeconds) * time.Second

// observeNodeDowns 这一份快照里哪些节点出事
func (e *engine) observeNodeDowns(clusterID string, snap *cluster.ClusterSnapshot, now time.Time) []nodedown.Episode {
	if e.nodeDowns == nil {
		return nil
	}
	var reboots []aiops.NodeReboot
	if e.reboots != nil {
		reboots = e.reboots.RecentNodeReboots(clusterID, now.Add(-rebootLookback))
	}
	return e.nodeDowns.Observe(clusterID, snap, reboots, now)
}

// overlayNodeDowns 出事节点的主体风险定为 model.NodeDownRisk（原来更高的照旧），领头是节点自己、带一条「节点不就绪 / 重启」的信号。
// 快照里的节点都留在主体里（没风险的为 0）：依赖图里只有跑着 Pod 的节点，Pod 都被赶走的节点不能被状态机当成已删除
func overlayNodeDowns(subjectRisks map[string]*aiops.SubjectRisk, snap *cluster.ClusterSnapshot, downs []nodedown.Episode) {
	if snap != nil {
		for i := range snap.Nodes {
			key := aiops.EntityKey("", "node", snap.Nodes[i].Summary.Name)
			if subjectRisks[key] == nil {
				subjectRisks[key] = &aiops.SubjectRisk{SubjectKey: key}
			}
		}
	}
	for _, ep := range downs {
		key := aiops.EntityKey("", "node", ep.Node)
		risk := model.NodeDownRisk
		signal := aiops.RiskSignal{Metric: aiops.MetricNodeDown, Score: risk, Detail: ep.Detail(), Reason: ep.Reason()}
		sr := subjectRisks[key]
		if sr == nil {
			sr = &aiops.SubjectRisk{SubjectKey: key}
			subjectRisks[key] = sr
		}
		lead := &aiops.EntityRisk{EntityKey: key, EntityType: "node", Name: ep.Node, RLocal: risk, WTime: 1, RWeighted: risk, RFinal: risk,
			RiskLevel: aiops.RiskLevel(risk), FirstAnomaly: ep.Since.Unix(), Signals: []aiops.RiskSignal{signal}}
		members := []*aiops.EntityRisk{lead}
		for _, m := range sr.Members {
			if m.EntityKey == key { // 节点自己原有的信号（压力等）接在后面
				lead.Signals = append(lead.Signals, m.Signals...)
				lead.RLocal, lead.RFinal = max(lead.RLocal, m.RLocal), max(lead.RFinal, m.RFinal)
				continue
			}
			members = append(members, m)
		}
		sr.Lead, sr.Members, sr.RFinal = lead, members, max(sr.RFinal, lead.RFinal)
		if sr.Evidence != nil { // 节点失联是这一轮新判出的
			sr.Evidence.FreshRFinal = max(sr.Evidence.FreshRFinal, lead.RFinal)
		}
	}
}

// nodeRuleOf 状态机开的这起事件按节点归组的规则：节点不就绪或重启的先看，其次看集群底层出事的节点（platform_faults.go）
func (e *engine) nodeRuleOf(t aiops.IncidentTransition) string {
	if rule := e.nodeDownRuleOf(t); rule != "" {
		return rule
	}
	return e.platformRuleOf(t)
}

// nodeDownRuleOf 主体就是不就绪或重启的节点（代表）；否则它的对象（Pod、Service 背后的 Pod）
// 在这样的节点上时按那台节点（有几台时取名字最小的）。都不是为空串
func (e *engine) nodeDownRuleOf(t aiops.IncidentTransition) string {
	if e.nodeDowns == nil {
		return ""
	}
	active := e.nodeDowns.ForGrouping(t.ClusterID, t.At)
	if len(active) == 0 {
		return ""
	}
	if ns, typ, name := aiops.SplitEntityKey(t.SubjectKey); ns == "" && typ == "node" {
		if _, ok := active[name]; ok {
			return cogroup.NodeRule(name)
		}
		return ""
	}
	if e.store == nil {
		return ""
	}
	snap, err := e.store.GetSnapshot(t.ClusterID)
	if err != nil || snap == nil {
		return ""
	}
	var hit []string
	for node := range objectNodes(snap, append([]string{t.RootCause, t.SubjectKey}, t.Members...)) {
		if _, ok := active[node]; ok {
			hit = append(hit, node)
		}
	}
	if len(hit) == 0 {
		return ""
	}
	sort.Strings(hit)
	return cogroup.NodeRule(hit[0])
}

// objectNodes 这些对象在哪些节点上：Pod 看它所在的节点；Service 看端点里各 Pod 所在的节点（Agent 带了 EndpointSlice 就照用，
// 没带时按选择器认，与 serviceresolve.Resolver.SelectedBackends 一致）。Service 实体按链路名并过来的也认（TracedServiceNames）
func objectNodes(snap *cluster.ClusterSnapshot, keys []string) map[string]bool {
	out := map[string]bool{}
	traced := aiops.ServiceEntityNames(serviceresolve.Of(snap).TracedServiceNames())
	for _, key := range keys {
		ns, typ, name := aiops.SplitEntityKey(key)
		switch typ {
		case "pod":
			for i := range snap.Pods {
				if p := &snap.Pods[i].Summary; p.Namespace == ns && p.Name == name && p.NodeName != "" {
					out[p.NodeName] = true
				}
			}
		case "service":
			for i := range snap.Services {
				svc := &snap.Services[i]
				if id := traced.IdentityOf(svc.Summary.Namespace, svc.Summary.Name); (svc.Summary.Namespace != ns || svc.Summary.Name != name) && (id.Namespace != ns || id.Name != name) {
					continue
				}
				if b := serviceresolve.Of(snap).SelectedBackends(svc); b != nil {
					for _, ep := range b.Endpoints {
						if ep.NodeName != "" {
							out[ep.NodeName] = true
						}
					}
				}
			}
		}
	}
	return out
}
