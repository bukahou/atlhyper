package platformhealth

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/subject"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// judgeDNS 集群 DNS：全不答是严重，有的 Pod 不答是中；不答的那个在出事的节点上时只作那台节点的证据。
// network 是节点之间这一轮判出来的
func judgeDNS(r round, network []aiops.PlatformFault) verdict {
	key := model.PlatformRowDNS
	all := r.checks.DNS
	if len(all) == 0 {
		code := model.PlatformDNSNoEndpoints
		if r.checks.DNSSkip == cluster.PlatformSkipNoClusterDomain {
			code = model.PlatformDNSNoDomain
		}
		return verdict{row: unknownRow(key, model.NewPhrase(code, nil)), unknown: true}
	}
	d := splitDNS(r, all, network)
	v := verdict{}
	for _, c := range d.explained {
		v.faults = append(v.faults, aiops.PlatformFault{SubjectKey: nodeSubject(d.nodeOf(c)), Node: d.nodeOf(c), Metric: aiops.MetricClusterDNS, Reason: aiops.PlatformDNSOnBadNode,
			Since: sinceOr(c.BadSince, r.now), Risk: model.PlatformRiskEvidence, Detail: fmt.Sprintf("DNS 的 Pod %s 不答（连着 %d 轮）", c.Target, c.BadStreak)})
	}
	params := map[string]any{}
	fault := aiops.PlatformFault{Metric: aiops.MetricClusterDNS, SubjectKey: dnsSubject(r, all)}
	var code string
	switch {
	case d.allDown() && len(d.unexplained) > 0:
		code, fault.Reason, fault.Risk = model.PlatformDNSAll, aiops.PlatformDNSAll, model.PlatformRiskCritical
		fault.Since, fault.Detail = earliest(d.unexplained, r.now), "集群 DNS 全都不答：按名字找不到集群里的服务"
	case d.pods == 0 && d.service != nil:
		code, fault.Reason, fault.Risk = model.PlatformDNSAll, aiops.PlatformDNSAll, model.PlatformRiskCritical
		fault.Since, fault.Detail = sinceOr(d.service.BadSince, r.now), "集群 DNS 不答：没有就绪的 DNS Pod"
	case len(d.unexplained) > 0:
		first := d.unexplained[0]
		code, fault.Reason, fault.Risk = model.PlatformDNSOnePod, aiops.PlatformDNSOnePod, model.PlatformRiskMedium
		fault.Since = earliest(d.unexplained, r.now)
		fault.Detail = fmt.Sprintf("DNS 的 Pod %s 不答（%d 个里有 %d 个不答），别的正常：一部分查询可能会慢", first.Target, d.pods, len(d.unexplained))
		params = map[string]any{"target": first.Target, "bad": len(d.unexplained), "total": d.pods}
	case d.service != nil && len(d.explained) == 0:
		code, fault.Reason, fault.Risk = model.PlatformDNSService, aiops.PlatformDNSService, model.PlatformRiskHigh
		fault.Since, fault.Detail = sinceOr(d.service.BadSince, r.now), "每个 DNS 的 Pod 都答，走它的 Service 地址不答"
	}
	switch {
	case code != "":
		v.faults = append([]aiops.PlatformFault{fault}, v.faults...)
		v.row = rowOf(key, toneOfRisk(fault.Risk), code, params)
		v.row.Subject = fault.SubjectKey
	case len(d.explained) > 0:
		first := d.explained[0]
		v.row = rowOf(key, model.ToneWarn, model.PlatformDNSOnBadNode, map[string]any{"target": first.Target, "node": d.nodeOf(first)})
		v.row.Subject = nodeSubject(d.nodeOf(first))
	case d.waiting != nil:
		v.row = rowOf(key, model.ToneWarn, model.PlatformDNSPending, map[string]any{"target": d.waiting.Target, "rounds": d.waiting.BadStreak, "need": cluster.PlatformBadRounds})
	case !anyOK(all):
		v.unknown = true
		v.row = rowOf(key, model.ToneUnknown, model.PlatformDNSNeverAnswered, map[string]any{"since": r.checks.StartedAt.UTC().Format(time.RFC3339)})
	default:
		v.row = rowOf(key, model.ToneOK, model.PlatformDNSOK, map[string]any{"ms": slowest(all), "count": d.pods})
	}
	return v
}

// dnsSplit 这一轮 DNS 各条分成几类
type dnsSplit struct {
	pods int
	// explained 不答、而它那台节点出了事；unexplained 不答、那台节点没事
	explained, unexplained []cluster.EndpointCheck
	// service 走 Service 地址不答；没有为 nil
	service, waiting *cluster.EndpointCheck
	isolated         string // Agent 那台和别人之间不通时是它：别的节点上的 DNS 不答都是它的事
}

func splitDNS(r round, all []cluster.EndpointCheck, network []aiops.PlatformFault) dnsSplit {
	d := dnsSplit{}
	broken := map[string]bool{}
	for _, f := range network {
		broken[f.Node] = true
		if f.Reason == aiops.PlatformNodeIsolated {
			d.isolated = f.Node
		}
	}
	for i := range all {
		c := &all[i]
		pod := c.Kind == cluster.EndpointDNSPod
		if pod {
			d.pods++
		}
		switch {
		case !confirmed(*c, all):
			if c.BadStreak > 0 && c.BadStreak < cluster.PlatformBadRounds && d.waiting == nil {
				d.waiting = c
			}
		case !pod:
			d.service = c
		case broken[c.Node] || r.nodeAway(c.Node) || (d.isolated != "" && c.Node != d.isolated):
			d.explained = append(d.explained, *c)
		default:
			d.unexplained = append(d.unexplained, *c)
		}
	}
	return d
}

func (d dnsSplit) allDown() bool { return d.pods > 0 && len(d.explained)+len(d.unexplained) == d.pods }

// nodeOf 不答的这个 DNS Pod 算到哪台节点头上
func (d dnsSplit) nodeOf(c cluster.EndpointCheck) string {
	if d.isolated != "" {
		return d.isolated
	}
	return c.Node
}

func earliest(checks []cluster.EndpointCheck, now time.Time) time.Time {
	first := now
	for _, c := range checks {
		if at := sinceOr(c.BadSince, now); at.Before(first) {
			first = at
		}
	}
	return first
}

func toneOfRisk(risk float64) model.Tone {
	if risk >= model.PlatformRiskHigh {
		return model.ToneCrit
	}
	return model.ToneWarn
}

// dnsSubject DNS 的事挂在它的工作负载上（与容器出问题的事件同一个对象）；认不出工作负载时挂在它的 Service 上
func dnsSubject(r round, all []cluster.EndpointCheck) string {
	if known := dnsWorkload(r.snap, all); known != "" {
		return known
	}
	if r.dnsSubject != "" {
		return r.dnsSubject
	}
	for _, c := range all {
		if c.Kind == cluster.EndpointDNSService {
			return aiops.EntityKey(c.Namespace, "service", c.Target)
		}
	}
	return aiops.EntityKey("kube-system", "service", "kube-dns")
}

// dnsWorkload DNS 的 Pod 属于哪个工作负载；认不出为空
func dnsWorkload(snap *cluster.ClusterSnapshot, all []cluster.EndpointCheck) string {
	subjects := subject.ResolveSubjects(snap)
	for _, c := range all {
		if s, ok := subjects[aiops.EntityKey(c.Namespace, "pod", c.Target)]; ok && c.Kind == cluster.EndpointDNSPod {
			return s
		}
	}
	return ""
}
