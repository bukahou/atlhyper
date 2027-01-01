package platformhealth

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/model_v3/cluster"
)

// judgeDNS 集群 DNS：全不答是严重，有的 Pod 不答是中；不答的那个在出事的节点上时只作那台节点的证据。
// 没答的要先看 Agent 到那台的路通不通：不通、或那台还没数到轮数时，不下结论
func judgeDNS(r round, o outlook) verdict {
	key := model.PlatformRowDNS
	all := r.checks.DNS
	if len(all) == 0 {
		code := model.PlatformDNSNoEndpoints
		if r.checks.DNSSkip == cluster.PlatformSkipNoClusterDomain {
			code = model.PlatformDNSNoDomain
		}
		return verdict{row: unknownRow(key, model.NewPhrase(code, nil)), unknown: true}
	}
	d := splitDNS(r, all, o)
	v := verdict{unknown: d.unreached > 0 || d.waiting != nil}
	for _, c := range d.explained {
		if !o.isolated && !o.broken[c.Node] {
			continue // 那台不就绪、刚回来或整台连不上：没有它的事件可以挂，只写在页面上
		}
		v.faults = append(v.faults, aiops.PlatformFault{SubjectKey: nodeSubject(o.blame(c.Node)), Node: o.blame(c.Node), Metric: aiops.MetricClusterDNS, Reason: aiops.PlatformDNSOnBadNode,
			Since: sinceOr(c.BadSince, r.now), Risk: model.PlatformRiskEvidence, Detail: fmt.Sprintf("DNS 的 Pod %s 不答（连着 %d 轮）", c.Target, c.BadStreak)})
	}
	fault, code, params := d.judge(r, o)
	fault.Metric, fault.SubjectKey = aiops.MetricClusterDNS, dnsSubject(r, all)
	switch {
	case code != "":
		v.faults = append([]aiops.PlatformFault{fault}, v.faults...)
		v.row = rowOf(key, toneOfRisk(fault.Risk), code, params)
		v.row.Subject = fault.SubjectKey
	case o.isolated && len(d.explained) > 0, d.unreached > 0, d.service != nil && d.pods == 0:
		v.unknown = true // 之前判过的先留着：现在看不到，不等于好了
		v.row = o.pathRow(key)
	case len(d.explained) > 0:
		first := d.explained[0]
		v.row = rowOf(key, model.ToneWarn, model.PlatformDNSOnBadNode, map[string]any{"target": first.Target, "node": first.Node})
		v.row.Subject = nodeSubject(first.Node)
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

// judge 去掉归到节点头上的与说不清的，剩下的真不正常是什么样；没有为 code 空串
func (d dnsSplit) judge(r round, o outlook) (fault aiops.PlatformFault, code string, params map[string]any) {
	// gone 所在的节点不就绪、或上面的 Pod 谁也连不上：别处也用不上它。只是 Agent 这边看不到的（断口另一边、整台连不上）不算
	gone := 0
	for _, c := range d.explained {
		if !o.isolated && o.states[c.Node] != reachCut {
			gone++
		}
	}
	say := func(why, text string, risk float64, since time.Time, detail string, p map[string]any) (aiops.PlatformFault, string, map[string]any) {
		return aiops.PlatformFault{Reason: why, Risk: risk, Since: since, Detail: detail}, text, p
	}
	risk := model.PlatformRiskMedium
	if gone+len(d.failing)+len(d.slow) == d.pods { // 没有一个是好的
		risk = model.PlatformRiskHigh
	}
	switch {
	case len(d.failing) > 0 && gone+len(d.failing) == d.pods:
		return say(aiops.PlatformDNSAll, model.PlatformDNSAll, model.PlatformRiskCritical, earliest(d.failing, r.now), "集群 DNS 全都答不上来：按名字找不到集群里的服务", nil)
	case len(d.failing) > 0:
		first := d.failing[0]
		return say(aiops.PlatformDNSOnePod, model.PlatformDNSOnePod, risk, earliest(d.failing, r.now),
			fmt.Sprintf("DNS 的 Pod %s 答不上来（%d 个里有 %d 个）：一部分查询可能会慢", first.Target, d.pods, len(d.failing)),
			map[string]any{"target": first.Target, "bad": len(d.failing), "total": d.pods})
	case len(d.slow) > 0:
		first := d.slow[0]
		detail := fmt.Sprintf("DNS 的 Pod %s 答得很慢（%d 个里有 %d 个），最近一次 %s", first.Target, d.pods, len(d.slow), msText(first.LatencyMs))
		if len(d.slow) == d.pods {
			detail = fmt.Sprintf("集群 DNS 的 %d 个 Pod 都答得很慢，最近一次 %s", d.pods, msText(first.LatencyMs))
		}
		return say(aiops.PlatformDNSSlow, model.PlatformDNSSlow, risk, earliest(d.slow, r.now), detail, map[string]any{"target": first.Target, "ms": first.LatencyMs})
	case d.service == nil || len(d.explained)+d.unreached > 0:
		return fault, "", nil
	case d.service.OK: // Pod 都好好的，走 Service 地址慢
		return say(aiops.PlatformDNSSlow, model.PlatformDNSSlow, model.PlatformRiskMedium, sinceOr(d.service.BadSince, r.now),
			"走集群 DNS 的 Service 地址答得很慢，最近一次 "+msText(d.service.LatencyMs), map[string]any{"target": d.service.Target, "ms": d.service.LatencyMs})
	case d.pods > 0:
		return say(aiops.PlatformDNSService, model.PlatformDNSService, model.PlatformRiskHigh, sinceOr(d.service.BadSince, r.now), "每个 DNS 的 Pod 都答，走它的 Service 地址不答", nil)
	case answered(*d.service) || (!o.unsure && len(o.podsOn) > 0):
		return say(aiops.PlatformDNSAll, model.PlatformDNSAll, model.PlatformRiskCritical, sinceOr(d.service.BadSince, r.now), "集群 DNS 的 Service 地址答不上来：按名字找不到集群里的服务", nil)
	}
	return fault, "", nil
}

// dnsSplit 这一轮 DNS 各条分成几类
type dnsSplit struct {
	pods int
	// explained 没答、而它那台节点出了事；failing 不答或答得不对、那台节点没事；slow 答得出、但很慢
	explained, failing, slow []cluster.EndpointCheck
	// service 走 Service 地址不答、答得不对或很慢；没有为 nil
	service, waiting *cluster.EndpointCheck
	// unreached 不答、而 Agent 到它那台的路说不准的有几个
	unreached int
}

func splitDNS(r round, all []cluster.EndpointCheck, o outlook) dnsSplit {
	d := dnsSplit{}
	for i := range all {
		c := &all[i]
		pod := c.Kind == cluster.EndpointDNSPod
		if pod {
			d.pods++
		}
		switch {
		case !r.confirmed(*c, all):
			if counting(*c) && d.waiting == nil {
				d.waiting = c
			}
		case !pod:
			d.service = c
		case c.OK:
			d.slow = append(d.slow, *c)
		case answered(*c):
			d.failing = append(d.failing, *c)
		case o.beyondBreak(c.Node) || o.broken[c.Node] || o.states[c.Node] == reachAway || o.states[c.Node] == reachCut && o.reaches(c.Node, o.podsOn):
			d.explained = append(d.explained, *c)
		case o.states[c.Node] == reachFailing || !o.reaches(c.Node, o.podsOn):
			d.unreached++
		default:
			d.failing = append(d.failing, *c)
		}
	}
	return d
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
