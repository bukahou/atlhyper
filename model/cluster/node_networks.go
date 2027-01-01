package cluster

import "AtlHyper/model/metrics"

// NodeNetworks 这台节点的各块网卡；没有快照、没有监控数据、没有这台节点时为 nil（不知道，不是没有网卡）
func (s *ClusterSnapshot) NodeNetworks(node string) []metrics.NodeNetwork {
	if s == nil || s.OTel == nil {
		return nil
	}
	for i := range s.OTel.MetricsNodes {
		if s.OTel.MetricsNodes[i].NodeName == node {
			return s.OTel.MetricsNodes[i].Networks
		}
	}
	return nil
}
