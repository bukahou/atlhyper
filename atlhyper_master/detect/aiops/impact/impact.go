// Package impact 被一起事件连带、自己没开事件的对象（调用它失败的服务、5xx 的入口、探测失败的域名）。
//
// 引擎每一轮在拓扑归并之后算一次：从每个源头（或没有归到别人下面的那一起）连同归到它下面的事件的成员出发，
// 沿依赖图反向走（谁调它、哪个入口转给它、哪个域名经过那个入口），每个上游看它这一轮的证据过没过门槛
// （调用与入口：model.CallFailing；域名：model.ProbeImpactMinFailures），过了就记一行。
// 只用快照里已有的数与已经读到的探测状态，不另查；这一轮没取到的那一类证据不下结论。
// 本身是某起进行中事件成员的对象不记（那一起走归并）
package impact

import (
	"math"
	"sort"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// MaxSteps 从成员往上游最多走几层（调用、入口各算一层；成员背后的 Service、节点上的 Pod 不算层；域名跟着入口，不另算）
const MaxSteps = 4

// 依赖图的边（与 correlator 建图时的叫法一致）；EdgeServes 是「域名 → 入口」，依赖图里没有这种边，只在被连带对象里出现
const (
	edgeCalls    = "calls"
	edgeRoutesTo = "routes_to"
	edgeSelects  = "selects"
	edgeRunsOn   = "runs_on"
	EdgeServes   = "serves"
)

// 被连带对象的类别
const (
	KindService  = "service"
	KindIngress  = "ingress"
	KindExternal = "external"
)

// CallStat 一条调用这一轮的失败（调用一侧的记录）：失败次数与错误率（0–1）
type CallStat struct {
	Failures  int64
	ErrorRate float64
}

// Evidence 一轮里各类证据；某一类为 nil = 这一轮没取到（不下结论）
type Evidence struct {
	// Calls（调用方实体键, 被调方实体键）→ 调用一侧的失败
	Calls map[[2]string]CallStat
	// Ingress 入口实体键 → 5xx 次数与错误率
	Ingress map[string]CallStat
	// Probes 域名 → 连续失败次数
	Probes map[string]int
	// HostsOf 入口实体键 → 经过它的域名（排序）
	HostsOf map[string][]string
}

// Checked 这一轮取到了的证据类别（aiops.ImpactSource*，排序）
func (ev Evidence) Checked() []string {
	var out []string
	if ev.Calls != nil {
		out = append(out, aiops.ImpactSourceCallerEdge)
	}
	if ev.Ingress != nil {
		out = append(out, aiops.ImpactSourceIngressSLO)
	}
	if ev.Probes != nil {
		out = append(out, aiops.ImpactSourceProbe)
	}
	return out
}

// Group 记被连带对象的那一起（源头，或没有归到别人下面的）与出发的成员（它的成员 + 归到它下面的事件的成员）
type Group struct {
	IncidentID string
	Members    []string
}

// Finding 这一轮一个被连带的对象
type Finding struct {
	IncidentID string
	EntityKey  string
	Kind       string
	Via        string
	Edge       string
	Source     string
	Failed     int64
	ErrorPct   *float64 // 百分数，一位小数；域名为 nil
}

type revEdge struct{ from, typ string }

// Find 各组这一轮被连带的对象（按组、层、实体键排）。owned 是所有进行中事件的成员（它们不记）
func Find(graph *aiops.DependencyGraph, groups []Group, owned []string, ev Evidence) []Finding {
	if graph == nil {
		return nil
	}
	rev := map[string][]revEdge{}
	for _, e := range graph.Edges {
		if !e.InUse() {
			continue // 最近没调用的边不把调用方算成被连带
		}
		rev[e.To] = append(rev[e.To], revEdge{from: e.From, typ: e.Type})
	}
	for k := range rev {
		sort.Slice(rev[k], func(i, j int) bool { return rev[k][i].from < rev[k][j].from })
	}
	// 进行中事件的成员，连同选中成员 Pod 的 Service（同一个服务，不当它的上游记）
	ownedSet := passThrough(rev, owned, edgeSelects)

	var out []Finding
	for _, g := range groups {
		start := passThrough(rev, g.Members, edgeSelects, edgeRunsOn)
		seen := make(map[string]bool, len(start))
		frontier := make([]string, 0, len(start))
		for k := range start {
			seen[k] = true
			frontier = append(frontier, k)
		}
		sort.Strings(frontier)
		hostSeen := map[string]bool{}
		for step := 0; step < MaxSteps && len(frontier) > 0; step++ {
			var next []string
			for _, y := range frontier {
				for _, e := range rev[y] {
					x := e.from
					if seen[x] || ownedSet[x] {
						continue
					}
					if e.typ == edgeRoutesTo {
						out = append(out, hostFindings(g.IncidentID, x, ev, hostSeen)...)
					}
					f, ok := judge(graph, x, y, e.typ, ev)
					if !ok {
						continue
					}
					seen[x] = true
					f.IncidentID = g.IncidentID
					out = append(out, f)
					next = append(next, x)
				}
			}
			sort.Strings(next)
			frontier = next
		}
	}
	return out
}

// passThrough keys 连同沿这几种边反向能到的（成员 Pod 背后的 Service、成员节点上的 Pod 及其 Service）
func passThrough(rev map[string][]revEdge, keys []string, types ...string) map[string]bool {
	set := make(map[string]bool, len(keys))
	queue := append([]string(nil), keys...)
	for _, k := range keys {
		set[k] = true
	}
	for len(queue) > 0 {
		k := queue[0]
		queue = queue[1:]
		for _, e := range rev[k] {
			if set[e.from] {
				continue
			}
			for _, t := range types {
				if e.typ == t {
					set[e.from] = true
					queue = append(queue, e.from)
					break
				}
			}
		}
	}
	return set
}

// judge 上游 x 经边 typ 到 y：这一轮的证据过没过门槛
func judge(graph *aiops.DependencyGraph, x, y, typ string, ev Evidence) (Finding, bool) {
	node := graph.Nodes[x]
	switch {
	case typ == edgeCalls && ev.Calls != nil && node != nil && node.Type == KindService:
		st, ok := ev.Calls[[2]string{x, y}]
		if !ok || !model.CallFailing(st.Failures, st.ErrorRate) {
			return Finding{}, false
		}
		return Finding{EntityKey: x, Kind: KindService, Via: y, Edge: edgeCalls, Source: aiops.ImpactSourceCallerEdge,
			Failed: st.Failures, ErrorPct: pct(st.ErrorRate)}, true
	case typ == edgeRoutesTo && ev.Ingress != nil && node != nil && node.Type == KindIngress:
		st, ok := ev.Ingress[x]
		if !ok || !model.CallFailing(st.Failures, st.ErrorRate) {
			return Finding{}, false
		}
		return Finding{EntityKey: x, Kind: KindIngress, Via: y, Edge: edgeRoutesTo, Source: aiops.ImpactSourceIngressSLO,
			Failed: st.Failures, ErrorPct: pct(st.ErrorRate)}, true
	}
	return Finding{}, false
}

// hostFindings 经过入口 ingressKey 的域名里探测连续失败够门槛的（每组每个域名只记一次）
func hostFindings(incidentID, ingressKey string, ev Evidence, seen map[string]bool) []Finding {
	if ev.Probes == nil {
		return nil
	}
	var out []Finding
	for _, host := range ev.HostsOf[ingressKey] {
		failures, ok := ev.Probes[host]
		if !ok || seen[host] || failures < model.ProbeImpactMinFailures {
			continue
		}
		seen[host] = true
		out = append(out, Finding{IncidentID: incidentID, EntityKey: HostEntityKey(host), Kind: KindExternal,
			Via: ingressKey, Edge: EdgeServes, Source: aiops.ImpactSourceProbe, Failed: int64(failures)})
	}
	return out
}

// HostEntityKey 域名的实体键（与故障链「有关的变更」里域名的键同一种拼法）
func HostEntityKey(host string) string { return aiops.EntityKey("", "host", host) }

// pct 0–1 → 百分数，一位小数
func pct(rate float64) *float64 {
	v := math.Round(rate*1000) / 10
	return &v
}
