package cluster

// ClusterSummary 集群摘要统计：主控判整个集群的节点就绪不就绪用
type ClusterSummary struct {
	TotalNodes int `json:"totalNodes"`
	ReadyNodes int `json:"readyNodes"`
}

func (s *ClusterSnapshot) GenerateSummary() ClusterSummary {
	sum := ClusterSummary{TotalNodes: len(s.Nodes)}
	for _, n := range s.Nodes {
		if n.IsReady() {
			sum.ReadyNodes++
		}
	}
	return sum
}
