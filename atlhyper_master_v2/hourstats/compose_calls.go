// compose_calls.go 由各小时合出拓扑：节点取服务那一份（与服务列表、详情同一份数），边取调用那一份。

package hourstats

import (
	"cmp"
	"slices"
	"strings"

	"AtlHyper/model_v3/apm"
)

// topologyOf 服务拓扑
func topologyOf(g *gathered, w span) (*apm.Topology, error) {
	services := grouped[apm.ServiceRef]{}
	if err := g.eachService(func(s *apm.HourService) error { return services.add(refOf(s), s.RequestStats) }); err != nil {
		return nil, err
	}
	sec := w.seconds()
	topo := &apm.Topology{Nodes: []apm.TopologyNode{}, Edges: []apm.TopologyEdge{}, CallerEdges: []apm.CallerEdge{}, CallerSide: true, CallerK8s: true}
	known, ownNs := map[string]bool{}, map[string]float64{}
	for ref, t := range services {
		node := apm.ServiceTopologyNode(ref, t.estimated/float64(sec), t.successRate(), t.latency.QuantileMs(0.95), t.latency.QuantileMs(0.99))
		topo.Nodes = append(topo.Nodes, node)
		known[node.Id], ownNs[node.Id] = true, float64(t.sumNs)
	}
	edges, clients, err := g.calls()
	if err != nil {
		return nil, err
	}
	for k, t := range edges {
		source, target := apm.ServiceNodeID(k[0].Namespace, k[0].Name, k[0].Environment), apm.ServiceNodeID(k[1].Namespace, k[1].Name, k[1].Environment)
		if !known[source] || !known[target] {
			continue
		}
		topo.Edges = append(topo.Edges, apm.TopologyEdge{
			Source: source, Target: target, CallCount: t.count, RPS: apm.RoundRPS(t.estimated / float64(sec)),
			AvgMs: apm.RoundTo(t.avgMs(), 2), P95Ms: t.pctMs(0.95), ErrorRate: apm.RoundTo(float64(t.errors)/float64(t.count), 4),
			TimeSharePct: apm.TimeSharePct(float64(t.sumNs), ownNs[source]),
		})
	}
	slices.SortFunc(topo.Edges, func(a, b apm.TopologyEdge) int {
		return cmp.Or(strings.Compare(a.Source, b.Source), strings.Compare(a.Target, b.Target))
	})
	if len(clients) > apm.MaxCallerEdges {
		clients, topo.CallerEdgesTruncated = clients[:apm.MaxCallerEdges], true
	}
	dbNodes, dbEdges, callerEdges := apm.FoldClientCalls(clients, known, ownNs, sec)
	topo.Nodes, topo.Edges, topo.CallerEdges = append(topo.Nodes, dbNodes...), append(topo.Edges, dbEdges...), callerEdges
	slices.SortFunc(topo.Nodes, func(a, b apm.TopologyNode) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Id, b.Id))
	})
	return topo, nil
}

// calls 各小时的调用加起来：服务之间的（被调方记的，[调用方, 被调方]），与调用一侧记的各组（按次数从多到少）
func (g *gathered) calls() (map[[2]apm.ServiceRef]*totals, []apm.ClientCallGroup, error) {
	edges := grouped[[2]apm.ServiceRef]{}
	clients, errorSpans := grouped[apm.ClientCallKey]{}, map[apm.ClientCallKey]int64{}
	for _, h := range g.traces {
		for i := range h.Edges {
			e := &h.Edges[i]
			key := [2]apm.ServiceRef{{Namespace: e.SourceNamespace, Name: e.Source, Environment: e.SourceEnvironment}, {Namespace: e.TargetNamespace, Name: e.Target, Environment: e.TargetEnvironment}}
			if err := edges.add(key, e.RequestStats); err != nil {
				return nil, nil, err
			}
		}
		for i := range h.Clients {
			c := &h.Clients[i]
			errorSpans[c.ClientCallKey] += c.ErrorSpans
			if err := clients.add(c.ClientCallKey, c.RequestStats); err != nil {
				return nil, nil, err
			}
		}
	}
	groups := make([]apm.ClientCallGroup, 0, len(clients))
	for k, t := range clients {
		groups = append(groups, apm.ClientCallGroup{ClientCallKey: k, Calls: t.count, ErrorSpans: errorSpans[k], Failures: t.errors,
			P95Ms: t.latency.QuantileMs(0.95), P99Ms: t.latency.QuantileMs(0.99), DurationNs: float64(t.sumNs), Estimated: t.estimated})
	}
	slices.SortFunc(groups, func(a, b apm.ClientCallGroup) int {
		return cmp.Or(cmp.Compare(b.Calls, a.Calls), compareClientKeys(a.ClientCallKey, b.ClientCallKey))
	})
	return edges, groups, nil
}

func compareClientKeys(a, b apm.ClientCallKey) int {
	return cmp.Or(strings.Compare(a.Service, b.Service), strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Environment, b.Environment),
		strings.Compare(a.K8sNamespace, b.K8sNamespace), strings.Compare(a.DBSystem, b.DBSystem), strings.Compare(a.DBName, b.DBName),
		strings.Compare(a.PeerService, b.PeerService), strings.Compare(a.PeerHost, b.PeerHost), strings.Compare(a.PeerPort, b.PeerPort))
}
