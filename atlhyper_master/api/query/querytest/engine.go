package querytest

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

type IncidentsEngine struct {
	aiops.Engine
	List []*aiops.Incident
	Err  error
}

func (e IncidentsEngine) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return e.List, len(e.List), e.Err
}

// --- aiops.Engine ---
type MockAIOpsEngine struct{}

func (m *MockAIOpsEngine) OnSnapshot(clusterID string) {}

func (m *MockAIOpsEngine) GetGraph(clusterID string) *aiops.DependencyGraph { return nil }

func (m *MockAIOpsEngine) GetBaseline(clusterID, entityKey string) *aiops.EntityBaseline {
	return nil
}

func (m *MockAIOpsEngine) GetClusterRisk(clusterID string) *aiops.ClusterRisk { return nil }

func (m *MockAIOpsEngine) GetEntityRisks(clusterID, sortBy string, limit int) []*aiops.EntityRisk {
	return nil
}

func (m *MockAIOpsEngine) GetEntityRisk(clusterID, entityKey string) *aiops.EntityRiskDetail {
	return nil
}

func (m *MockAIOpsEngine) GetIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return nil, 0, nil
}

func (m *MockAIOpsEngine) OpenIncidents(context.Context) ([]*aiops.Incident, error) { return nil, nil }

func (m *MockAIOpsEngine) ExpectInterruption(context.Context, aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error) {
	return nil, nil
}

func (m *MockAIOpsEngine) ReviewInterruption(context.Context, string, aiops.InterruptionQuery) aiops.InterruptionReview {
	return aiops.InterruptionReview{}
}

func (m *MockAIOpsEngine) NoteOtherSignal(string) {}

func (m *MockAIOpsEngine) ExpectedState(string) (bool, bool) { return false, false }

func (m *MockAIOpsEngine) CouldNotTell(string) bool { return false }

func (m *MockAIOpsEngine) GetIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error) {
	return nil, nil
}

func (m *MockAIOpsEngine) GetIncidentSignals(ctx context.Context, incidentID string) ([]aiops.MemberSignal, error) {
	return nil, nil
}

func (m *MockAIOpsEngine) IncidentSegments(context.Context, string) ([]aiops.IncidentSegment, error) {
	return nil, nil
}

func (m *MockAIOpsEngine) GetIncidentStats(ctx context.Context, clusterID string, since time.Time) *aiops.IncidentStats {
	return nil
}

func (m *MockAIOpsEngine) GetIncidentPatterns(ctx context.Context, clusterID, entityKey string, since time.Time) ([]*aiops.IncidentPattern, error) {
	return nil, nil
}

func (m *MockAIOpsEngine) SubscribeTransitions(func(aiops.IncidentTransition)) {}

func (m *MockAIOpsEngine) MemoryFillingNow(string, string) *aiops.MemoryFilling { return nil }

func (m *MockAIOpsEngine) MemoryNearLimit(string) []aiops.MemoryNearLimit { return nil }

func (m *MockAIOpsEngine) IncidentClearingSince(string, string, string) (time.Time, bool) {
	return time.Time{}, false
}

func (m *MockAIOpsEngine) IncidentRecoveryStartedAt(context.Context, string) (time.Time, bool) {
	return time.Time{}, false
}

func (m *MockAIOpsEngine) AcceptNewUsual(context.Context, string, string, []aiops.NewUsualKey) error {
	return nil
}

func (m *MockAIOpsEngine) UndoNewUsual(context.Context, string, string) error { return nil }

func (m *MockAIOpsEngine) RecordExternalTransition(context.Context, aiops.IncidentTransition, *aiops.SubjectRisk) {
}

func (m *MockAIOpsEngine) SubscribeLinks(func(aiops.IncidentLink)) {}

func (m *MockAIOpsEngine) SubscribeCoGroups(func(aiops.IncidentCoGroupMember)) {}

func (m *MockAIOpsEngine) CoGroupHold(string) aiops.CoGroupHold { return aiops.CoGroupHold{} }

func (m *MockAIOpsEngine) LinkedRoot(string) string { return "" }

func (m *MockAIOpsEngine) SetProbeFailures(aiops.ProbeFailureSource) {}

func (m *MockAIOpsEngine) SetServiceHours(aiops.ServiceHourReader) {}

func (m *MockAIOpsEngine) SetEntryComponents(aiops.EntryComponentSource) {}

func (m *MockAIOpsEngine) SetConditionClearing(aiops.ClearingSource) {}

func (m *MockAIOpsEngine) SubscribeImpacts(func(aiops.IncidentAffectedUpdate)) {}

func (m *MockAIOpsEngine) IncidentImpacts(context.Context, string) []aiops.IncidentAffected {
	return nil
}

func (m *MockAIOpsEngine) ActiveImpactOwners(context.Context, string) map[string]string { return nil }

func (m *MockAIOpsEngine) IncidentRecordedRecovery(context.Context, string) *aiops.RecordedRecovery {
	return nil
}

func (m *MockAIOpsEngine) IncidentsHavingTimeline(context.Context, []string, string) (map[string]bool, error) {
	return nil, nil
}

func (m *MockAIOpsEngine) IncidentK8sEvents(context.Context, string) []aiops.IncidentK8sEvent {
	return nil
}

func (m *MockAIOpsEngine) IncidentLinks(context.Context, string, string) (*aiops.IncidentLinkRef, []aiops.IncidentLinkRef) {
	return nil, nil
}

func (m *MockAIOpsEngine) Start(ctx context.Context) error { return nil }

func (m *MockAIOpsEngine) Stop() error { return nil }
