package querytest

import (
	"time"

	agentmodel "AtlHyper/model/agent"
	"AtlHyper/model/cluster"
)

// MockStore 实时数据（datahub.Store）的替身：填了什么就读到什么，没填的读到「没有」；写进来的不存
type MockStore struct {
	Snap          *cluster.ClusterSnapshot            // 填了就不看 Snapshots：问哪个集群都是它
	Snapshots     map[string]*cluster.ClusterSnapshot // 按集群
	Agents        []agentmodel.AgentInfo
	Events        map[string][]cluster.Event
	AgentStatuses map[string]*agentmodel.AgentStatus
	OtelTimeline  []cluster.OTelEntry
}

func (m *MockStore) SetSnapshot(string, *cluster.ClusterSnapshot) error { return nil }

func (m *MockStore) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	if m.Snap != nil {
		return m.Snap, nil
	}
	return m.Snapshots[clusterID], nil
}

func (m *MockStore) UpdateHeartbeat(string, string) error { return nil }

func (m *MockStore) GetAgentStatus(clusterID string) (*agentmodel.AgentStatus, error) {
	return m.AgentStatuses[clusterID], nil
}

func (m *MockStore) ListAgents() ([]agentmodel.AgentInfo, error) { return m.Agents, nil }

func (m *MockStore) GetEvents(clusterID string) ([]cluster.Event, error) {
	return m.Events[clusterID], nil
}

func (m *MockStore) GetOTelTimeline(string, time.Time) ([]cluster.OTelEntry, error) {
	return m.OtelTimeline, nil
}

func (m *MockStore) Start() error { return nil }

func (m *MockStore) Stop() error { return nil }
