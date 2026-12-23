// atlhyper_master_v2/aiops/core/platform_faults.go
// 集群底层的不正常（platformhealth）在引擎里的一环：每份快照判一遍，把对象（多数是节点）的风险直接交给状态机。
// 与节点不就绪（node_down.go）同一个主体：一台节点同一时刻只有一起事件，磁盘慢、etcd 慢、Pod 网络断都是它的证据；
// 同样不经风险评分，免得顺着依赖图传给节点上所有的 Pod。
// 归组时，对象在出事节点上的、与同时「从外面打不开」的几起归到节点那一起下面
package core

import (
	"context"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/aiops/nodedown"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// platformGroupWindow 几台节点的事、节点与「从外面打不开」相隔多久之内算同一时刻（与节点组的窗口相同）
const platformGroupWindow = time.Duration(model.NodeGroupWindowSeconds) * time.Second

// watchesPlatform 这份快照要不要看集群底层
func (e *engine) watchesPlatform(snap *cluster.ClusterSnapshot) bool {
	return e.platform != nil && snap.Platform != nil
}

// observePlatform 这一份快照里集群底层的不正常；开关关着时只留已有进行中事件的对象（那一起照常走完）
func (e *engine) observePlatform(clusterID string, snap *cluster.ClusterSnapshot, downs []nodedown.Episode, now time.Time) []aiops.PlatformFault {
	if e.platform == nil {
		return nil
	}
	recovering := make(map[string]bool, len(downs))
	for _, ep := range downs {
		recovering[ep.Node] = true
	}
	faults := e.platform.Observe(clusterID, snap, recovering, now)
	if e.detectorOn(model.DetectorPlatformHealth) {
		return faults
	}
	open := map[string]bool{}
	for _, en := range e.sm.ActiveIncidents(clusterID) {
		open[en.SubjectKey] = true
	}
	kept := faults[:0:0]
	for _, f := range faults {
		if open[f.SubjectKey] {
			kept = append(kept, f)
		}
	}
	return kept
}

// overlayPlatformFaults 把每一处接到它对象的主体风险上：领头是对象自己，各处是它的信号（对象原有的信号接在后面）。
// 检查在送来之前已经连着确认过几轮：没有标成接着用上一次的（Held）才算这一轮的新证据、才不用再等保持期
func overlayPlatformFaults(subjectRisks map[string]*aiops.SubjectRisk, faults []aiops.PlatformFault) {
	for _, f := range faults {
		key := f.SubjectKey
		sr := subjectRisks[key]
		if sr == nil {
			sr = &aiops.SubjectRisk{SubjectKey: key}
			subjectRisks[key] = sr
		}
		before := sr.RFinal
		_, kind, name := aiops.SplitEntityKey(key)
		own := &aiops.EntityRisk{EntityKey: key, EntityType: kind, Name: name, WTime: 1, FirstAnomaly: f.Since.Unix()}
		others := make([]*aiops.EntityRisk, 0, len(sr.Members))
		for _, m := range sr.Members {
			if m.EntityKey == key {
				merged := *m
				own = &merged
				continue
			}
			others = append(others, m)
		}
		if own.FirstAnomaly == 0 || f.Since.Unix() < own.FirstAnomaly {
			own.FirstAnomaly = f.Since.Unix()
		}
		own.RLocal, own.RWeighted, own.RFinal = max(own.RLocal, f.Risk), max(own.RWeighted, f.Risk), max(own.RFinal, f.Risk)
		own.RiskLevel = aiops.RiskLevel(own.RFinal)
		own.Signals = append(append([]aiops.RiskSignal(nil), own.Signals...), aiops.RiskSignal{Metric: f.Metric, Score: f.Risk, Detail: f.Detail, Reason: f.Reason})
		sr.Members = append([]*aiops.EntityRisk{own}, others...)
		if sr.Lead == nil || sr.Lead.EntityKey == key || own.RFinal >= sr.Lead.RFinal {
			sr.Lead = own
		}
		sr.RFinal = max(sr.RFinal, own.RFinal)
		if f.Metric == aiops.MetricClusterDNS {
			sr.Serving = nil // K8s 说副本够数，可它不答：不能据此把严重度封住
		}
		if f.Held {
			if sr.Evidence == nil {
				sr.Evidence = &aiops.SubjectEvidence{FreshRFinal: before}
			}
			continue
		}
		if sr.Evidence != nil {
			sr.Evidence.FreshRFinal = max(sr.Evidence.FreshRFinal, f.Risk)
		}
		if c := sr.Confirmed; c == nil {
			sr.Confirmed = &aiops.ConfirmedRisk{RFinal: f.Risk, Since: f.Since}
		} else {
			c.RFinal = max(c.RFinal, f.Risk)
			if f.Since.Before(c.Since) {
				c.Since = f.Since
			}
		}
	}
}

// platformTroubles 归组认的出事节点；开关关着时只认已经开了事件的那几台
func (e *engine) platformTroubles(clusterID string, now time.Time) []aiops.PlatformFault {
	if e.platform == nil {
		return nil
	}
	troubles := e.platform.NodeTroubles(clusterID, platformGroupWindow, now)
	if e.detectorOn(model.DetectorPlatformHealth) {
		return troubles
	}
	kept := troubles[:0:0]
	for _, f := range troubles {
		if e.sm.OpenIncidentOf(clusterID, f.SubjectKey) != "" {
			kept = append(kept, f)
		}
	}
	return kept
}

// anchorRule 与 f 同一时刻出事的几台节点归成一组，代表是最先该看的那台（troubles 已按它排好）
func anchorRule(f aiops.PlatformFault, troubles []aiops.PlatformFault) string {
	for _, other := range troubles {
		if gap := other.Since.Sub(f.Since); gap <= platformGroupWindow && gap >= -platformGroupWindow {
			return cogroup.NodeRule(other.Node)
		}
	}
	return cogroup.NodeRule(f.Node)
}

// recentTroubles 代表还收得进组员的那几处（开始到现在不超过节点组的窗口）。更早就在出事的节点，它那一起早已开立，
// 换成按它归就哪一组都不进了：照平时的规则归
func recentTroubles(troubles []aiops.PlatformFault, at time.Time) []aiops.PlatformFault {
	return slices.DeleteFunc(slices.Clone(troubles), func(f aiops.PlatformFault) bool { return at.Sub(f.Since) > platformGroupWindow })
}

// platformRuleOf 状态机开的这起事件的对象是底层出事的节点、或在它上面时，按节点归组的规则；都不是为空串
func (e *engine) platformRuleOf(t aiops.IncidentTransition) string {
	troubles := e.platformTroubles(t.ClusterID, t.At)
	if len(troubles) == 0 {
		return ""
	}
	var nodes map[string]bool
	if ns, typ, name := aiops.SplitEntityKey(t.SubjectKey); ns == "" && typ == "node" {
		return ruleOnNodes(map[string]bool{name: true}, troubles)
	}
	troubles = recentTroubles(troubles, t.At)
	if snap := e.snapshotOf(t.ClusterID); snap != nil && len(troubles) > 0 {
		nodes = objectNodes(snap, append([]string{t.RootCause, t.SubjectKey}, t.Members...))
	}
	return ruleOnNodes(nodes, troubles)
}

func ruleOnNodes(nodes map[string]bool, troubles []aiops.PlatformFault) string {
	for _, f := range troubles {
		if nodes[f.Node] {
			return anchorRule(f, troubles)
		}
	}
	return ""
}

// unreachableRuleOf 「从外面打不开」的这一起要不要归到节点那一组：有节点的 Pod 网络断着 → 归
// （从外面进来要经过入口、隧道等好几个 Pod，不必都在那台上）；否则它背后的 Pod 在出事的节点上才归。不归为空串
func (e *engine) unreachableRuleOf(t aiops.IncidentTransition) string {
	if t.Detector == nil || model.DetectorKey(t.Detector.Key) != model.DetectorProbeUnreachable {
		return ""
	}
	troubles := recentTroubles(e.platformTroubles(t.ClusterID, t.At), t.At)
	for _, f := range troubles {
		if f.Metric == aiops.MetricPodNetwork {
			return anchorRule(f, troubles)
		}
	}
	snap := e.snapshotOf(t.ClusterID)
	if len(troubles) == 0 || snap == nil {
		return ""
	}
	return ruleOnNodes(objectNodes(snap, append(hostServices(snap, t.Detector.Target), t.SubjectKey)), troubles)
}

// hostServices 一个对外域名背后的 Service（实体键）
func hostServices(snap *cluster.ClusterSnapshot, host string) []string {
	var out []string
	for _, r := range snap.EntryRoutes() {
		if !strings.EqualFold(r.Host, host) {
			continue
		}
		for _, backend := range r.Backends {
			if ns, name, ok := strings.Cut(backend, "/"); ok {
				out = append(out, aiops.EntityKey(ns, "service", name))
			}
		}
	}
	return out
}

// adoptUnreachable 节点那一起刚开立（代表）时，把稍早已经开立、还没恢复的「从外面打不开」也归过来
func (e *engine) adoptUnreachable(ctx context.Context, t aiops.IncidentTransition, rule string) {
	if t.Kind != aiops.TransitionCreated || !cogroup.AnchorOf(rule, t.SubjectKey) || len(e.platformTroubles(t.ClusterID, t.At)) == 0 {
		return
	}
	for _, inc := range e.external.list(t.ClusterID) {
		if t.At.Sub(inc.openedAt) > platformGroupWindow {
			continue
		}
		earlier := aiops.IncidentTransition{Kind: aiops.TransitionCreated, ClusterID: t.ClusterID, IncidentID: inc.incidentID, SubjectKey: inc.subjectKey, At: inc.openedAt, Detector: inc.detector}
		if e.unreachableRuleOf(earlier) == rule {
			e.incidentStore.ApplyCoGroupRule(ctx, inc.incidentID, rule)
			e.observeCoGroup(ctx, earlier, rule)
		}
	}
}

func (e *engine) snapshotOf(clusterID string) *cluster.ClusterSnapshot {
	if e.store == nil {
		return nil
	}
	snap, err := e.store.GetSnapshot(clusterID)
	if err != nil {
		return nil
	}
	return snap
}
