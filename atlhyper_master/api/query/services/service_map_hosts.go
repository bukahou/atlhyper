package services

// service_map_hosts.go 依赖图旁边列的主机

import (
	"sort"

	"AtlHyper/atlhyper_master/shared/model"
)

// mapHosts 按节点归组：每个节点上的服务方块（按名字），有异常（warn / crit）的服务多的节点在前，再按节点名
func mapHosts(nodes []model.ServiceMapNode) []model.ServiceMapHost {
	byNode := map[string]*model.ServiceMapHost{}
	for _, n := range nodes {
		troubled := n.Status.Tone == model.ToneWarn || n.Status.Tone == model.ToneCrit
		for _, host := range n.NodeNames {
			h := byNode[host]
			if h == nil {
				h = &model.ServiceMapHost{Node: host, ServiceIDs: []string{}}
				byNode[host] = h
			}
			h.ServiceIDs = append(h.ServiceIDs, n.ID)
			if troubled {
				h.Troubled++
			}
		}
	}
	out := make([]model.ServiceMapHost, 0, len(byNode))
	for _, h := range byNode {
		sort.Strings(h.ServiceIDs)
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Troubled != out[j].Troubled {
			return out[i].Troubled > out[j].Troubled
		}
		return out[i].Node < out[j].Node
	})
	return out
}
