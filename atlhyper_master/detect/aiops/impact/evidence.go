package impact

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/grouping"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// ProbeMaxAge 探测状态读到多久以内算这一轮的（自带检测每 30 秒读一次；更旧的不用，域名那一类记成没取到）
const ProbeMaxAge = time.Minute

// EvidenceFrom 这一轮的证据，只用快照里已有的数与已经读到的探测状态：
//   - 调用：拓扑带了调用一侧的聚合（CallerSide）时，取与依赖图 calls 边同一份的调用边（correlator.ServiceCalls）里按调用方记的；
//     旧版 Agent、那条查询失败、没有拓扑时为 nil（被调方自己记的漏算连不上的失败，不拿来判）
//   - 入口：快照带了入口的请求统计时（SLOIngress 不为 nil）按入口实体取 5xx 次数与错误率
//   - 域名：probesOK 时取各域名的连续失败次数（probes 只含这段时间有探测结果的域名）；经过入口的域名按对外路由
func EvidenceFrom(snap *cluster.ClusterSnapshot, probes map[string]int, probesOK bool) Evidence {
	ev := Evidence{HostsOf: map[string][]string{}}
	if snap == nil {
		return ev
	}
	if otel := snap.OTel; otel != nil {
		if topo := otel.APMTopology; topo != nil && topo.CallerSide {
			ev.Calls = map[[2]string]CallStat{}
			for _, c := range correlator.ServiceCalls(snap, topo, aiops.ServiceKeyIndexOf(otel)) {
				if c.Edge.Basis == model.CallBasisCaller {
					ev.Calls[[2]string{c.From, c.To}] = CallStat{Failures: c.Edge.Failures(), ErrorRate: c.Edge.ErrorRate}
				}
			}
		}
		if otel.SLOIngress != nil {
			ev.Ingress = map[string]CallStat{}
			for _, in := range otel.SLOIngress {
				if in.ServiceKey != "" {
					ev.Ingress[aiops.IngressEntityKey(in.ServiceKey)] = CallStat{Failures: in.TotalErrors, ErrorRate: in.ErrorRate / 100}
				}
			}
		}
	}
	if probesOK {
		ev.Probes = map[string]int{}
		for host, failures := range probes {
			ev.Probes[host] = failures
		}
	}
	for _, r := range snap.EntryRoutes() {
		for _, backend := range r.Backends {
			key := aiops.IngressEntityKey(backend)
			if !slices.Contains(ev.HostsOf[key], r.Host) {
				ev.HostsOf[key] = append(ev.HostsOf[key], r.Host)
			}
		}
	}
	for key := range ev.HostsOf {
		slices.Sort(ev.HostsOf[key])
	}
	return ev
}

// GroupsOf 这一轮记被连带对象的各组：没有归到别人下面的每一起（含只能挂到别人下面、这一轮没挂上的），出发的成员是它自己的
// 加上归到它下面的事件的；owned 是所有进行中事件的成员
func GroupsOf(candidates []grouping.Candidate, links map[string]grouping.Link) (groups []Group, owned []string) {
	below := map[string][]string{}
	for _, c := range candidates {
		owned = append(owned, c.Members...)
		if link, ok := links[c.IncidentID]; ok {
			below[link.RootIncidentID] = append(below[link.RootIncidentID], c.Members...)
		}
	}
	for _, c := range candidates {
		if _, linked := links[c.IncidentID]; linked {
			continue
		}
		members := append(append([]string(nil), c.Members...), below[c.IncidentID]...)
		groups = append(groups, Group{IncidentID: c.IncidentID, Members: members})
	}
	return groups, owned
}
