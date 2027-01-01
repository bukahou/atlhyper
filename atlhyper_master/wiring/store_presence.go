package wiring

import (
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/model/cluster"
)

// StorePresence 指令服务要知道的集群现状，取自 DataHub：在不在线（不在线的不发指令）、最近的快照（判断要读的是不是自己的凭据）
type StorePresence struct {
	Store datahub.Store
}

func (p StorePresence) IsClusterOnline(clusterID string) bool {
	status, err := p.Store.GetAgentStatus(clusterID)
	return err == nil && status != nil && status.IsOnline()
}

func (p StorePresence) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	return p.Store.GetSnapshot(clusterID)
}
