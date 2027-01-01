package querytest

import (
	"time"

	agentmodel "AtlHyper/model/agent"
	"AtlHyper/model/cluster"
)

type MockStoreForK8s struct {
	Snapshots map[string]*cluster.ClusterSnapshot
}

func (m *MockStoreForK8s) SetSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) error {
	return nil
}

func (m *MockStoreForK8s) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	if m.Snapshots != nil {
		return m.Snapshots[clusterID], nil
	}
	return nil, nil
}

func (m *MockStoreForK8s) UpdateHeartbeat(clusterID, version string) error { return nil }

func (m *MockStoreForK8s) GetAgentStatus(clusterID string) (*agentmodel.AgentStatus, error) {
	return nil, nil
}

func (m *MockStoreForK8s) ListAgents() ([]agentmodel.AgentInfo, error) { return nil, nil }

func (m *MockStoreForK8s) GetEvents(clusterID string) ([]cluster.Event, error) {
	return nil, nil
}

func (m *MockStoreForK8s) GetOTelTimeline(clusterID string, since time.Time) ([]cluster.OTelEntry, error) {
	return nil, nil
}

func (m *MockStoreForK8s) Start() error { return nil }

func (m *MockStoreForK8s) Stop() error { return nil }

// --- datahub.Store ---
type MockStore struct{}

func (m *MockStore) SetSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) error {
	return nil
}

func (m *MockStore) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) { return nil, nil }

func (m *MockStore) UpdateHeartbeat(clusterID, version string) error { return nil }

func (m *MockStore) GetAgentStatus(clusterID string) (*agentmodel.AgentStatus, error) {
	return nil, nil
}

func (m *MockStore) ListAgents() ([]agentmodel.AgentInfo, error) { return nil, nil }

func (m *MockStore) GetEvents(clusterID string) ([]cluster.Event, error) { return nil, nil }

func (m *MockStore) GetOTelTimeline(clusterID string, since time.Time) ([]cluster.OTelEntry, error) {
	return nil, nil
}

func (m *MockStore) Start() error { return nil }

func (m *MockStore) Stop() error { return nil }

type MockStoreForOverview struct {
	Snapshots     map[string]*cluster.ClusterSnapshot
	Agents        []agentmodel.AgentInfo
	Events        map[string][]cluster.Event
	AgentStatuses map[string]*agentmodel.AgentStatus
	OtelTimeline  []cluster.OTelEntry
}

func (m *MockStoreForOverview) SetSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) error {
	return nil
}

func (m *MockStoreForOverview) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	if m.Snapshots != nil {
		return m.Snapshots[clusterID], nil
	}
	return nil, nil
}

func (m *MockStoreForOverview) UpdateHeartbeat(clusterID, version string) error { return nil }

func (m *MockStoreForOverview) GetAgentStatus(clusterID string) (*agentmodel.AgentStatus, error) {
	if m.AgentStatuses != nil {
		return m.AgentStatuses[clusterID], nil
	}
	return nil, nil
}

func (m *MockStoreForOverview) ListAgents() ([]agentmodel.AgentInfo, error) {
	return m.Agents, nil
}

func (m *MockStoreForOverview) GetEvents(clusterID string) ([]cluster.Event, error) {
	if m.Events != nil {
		return m.Events[clusterID], nil
	}
	return nil, nil
}

func (m *MockStoreForOverview) GetOTelTimeline(clusterID string, since time.Time) ([]cluster.OTelEntry, error) {
	return m.OtelTimeline, nil
}

func (m *MockStoreForOverview) Start() error { return nil }

func (m *MockStoreForOverview) Stop() error { return nil }

// SnapStore 只给一份快照（其余方法沿用 MockStore 的空实现）
type SnapStore struct {
	MockStore
	Snap *cluster.ClusterSnapshot
}

func (s *SnapStore) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.Snap, nil }
