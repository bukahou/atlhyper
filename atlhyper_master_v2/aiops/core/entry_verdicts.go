package core

// entry_verdicts.go 对外入口后面的服务怎么样：从外面打不开时，告警条件先问这里（alertcond.EntryVerdicts）

// servicesBehind 这个对外入口转发到的服务
func (e *engine) servicesBehind(clusterID, ingressKey string) (services []string) {
	graph := e.corr.GetGraph(clusterID)
	if graph == nil { // 一份快照都还没收到
		return nil
	}
	for _, edge := range graph.Edges {
		if edge.Type == "routes_to" && edge.From == ingressKey {
			services = append(services, edge.To)
		}
	}
	return services
}

// EntryEmptied 这个对外入口后面的服务全被人缩到了 0（或刚开回来）：从外面打不开是应该的
func (e *engine) EntryEmptied(clusterID, ingressKey string) bool {
	services := e.servicesBehind(clusterID, ingressKey)
	for _, service := range services {
		if !e.behind.emptied(clusterID, service, e.clockNow()) {
			return false
		}
	}
	return len(services) > 0
}

// EntryFailuresByChance 后面的服务有人认下过错误率的，从外面打它碰巧连着失败几次还不算稀奇；没认过为 0
func (e *engine) EntryFailuresByChance(clusterID, ingressKey string) (most int) {
	for _, service := range e.servicesBehind(clusterID, ingressKey) {
		most = max(most, e.sustained.ProbeFailuresByChance(clusterID, service))
	}
	return most
}
