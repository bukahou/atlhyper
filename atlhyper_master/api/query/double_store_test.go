package query

import (
	"time"

	agentmodel "AtlHyper/model/agent"
	"AtlHyper/model/cluster"
)

type mockStoreForK8s struct {
	snapshots map[string]*cluster.ClusterSnapshot
}

func (m *mockStoreForK8s) SetSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) error {
	return nil
}

func (m *mockStoreForK8s) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	if m.snapshots != nil {
		return m.snapshots[clusterID], nil
	}
	return nil, nil
}

func (m *mockStoreForK8s) UpdateHeartbeat(clusterID, version string) error { return nil }

func (m *mockStoreForK8s) GetAgentStatus(clusterID string) (*agentmodel.AgentStatus, error) {
	return nil, nil
}

func (m *mockStoreForK8s) ListAgents() ([]agentmodel.AgentInfo, error) { return nil, nil }

func (m *mockStoreForK8s) GetEvents(clusterID string) ([]cluster.Event, error) {
	return nil, nil
}

func (m *mockStoreForK8s) GetOTelTimeline(clusterID string, since time.Time) ([]cluster.OTelEntry, error) {
	return nil, nil
}

func (m *mockStoreForK8s) Start() error { return nil }

func (m *mockStoreForK8s) Stop() error { return nil }

// --- datahub.Store ---
type mockStore struct{}

func (m *mockStore) SetSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) error {
	return nil
}

func (m *mockStore) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) { return nil, nil }

func (m *mockStore) UpdateHeartbeat(clusterID, version string) error { return nil }

func (m *mockStore) GetAgentStatus(clusterID string) (*agentmodel.AgentStatus, error) {
	return nil, nil
}

func (m *mockStore) ListAgents() ([]agentmodel.AgentInfo, error) { return nil, nil }

func (m *mockStore) GetEvents(clusterID string) ([]cluster.Event, error) { return nil, nil }

func (m *mockStore) GetOTelTimeline(clusterID string, since time.Time) ([]cluster.OTelEntry, error) {
	return nil, nil
}

func (m *mockStore) Start() error { return nil }

func (m *mockStore) Stop() error { return nil }

type mockStoreForOverview struct {
	snapshots     map[string]*cluster.ClusterSnapshot
	agents        []agentmodel.AgentInfo
	events        map[string][]cluster.Event
	agentStatuses map[string]*agentmodel.AgentStatus
	otelTimeline  []cluster.OTelEntry
}

func (m *mockStoreForOverview) SetSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) error {
	return nil
}

func (m *mockStoreForOverview) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	if m.snapshots != nil {
		return m.snapshots[clusterID], nil
	}
	return nil, nil
}

func (m *mockStoreForOverview) UpdateHeartbeat(clusterID, version string) error { return nil }

func (m *mockStoreForOverview) GetAgentStatus(clusterID string) (*agentmodel.AgentStatus, error) {
	if m.agentStatuses != nil {
		return m.agentStatuses[clusterID], nil
	}
	return nil, nil
}

func (m *mockStoreForOverview) ListAgents() ([]agentmodel.AgentInfo, error) {
	return m.agents, nil
}

func (m *mockStoreForOverview) GetEvents(clusterID string) ([]cluster.Event, error) {
	if m.events != nil {
		return m.events[clusterID], nil
	}
	return nil, nil
}

func (m *mockStoreForOverview) GetOTelTimeline(clusterID string, since time.Time) ([]cluster.OTelEntry, error) {
	return m.otelTimeline, nil
}

func (m *mockStoreForOverview) Start() error { return nil }

func (m *mockStoreForOverview) Stop() error { return nil }

// snapStore 只给一份快照（其余方法沿用 mockStore 的空实现）
type snapStore struct {
	mockStore
	snap *cluster.ClusterSnapshot
}

func (s *snapStore) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.snap, nil }
