package query

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

type incidentsEngine struct {
	aiops.Engine
	list []*aiops.Incident
	err  error
}

func (e incidentsEngine) GetIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return e.list, len(e.list), e.err
}

// --- aiops.Engine ---
type mockAIOpsEngine struct{}

func (m *mockAIOpsEngine) OnSnapshot(clusterID string) {}

func (m *mockAIOpsEngine) GetGraph(clusterID string) *aiops.DependencyGraph { return nil }

func (m *mockAIOpsEngine) GetBaseline(clusterID, entityKey string) *aiops.EntityBaseline {
	return nil
}

func (m *mockAIOpsEngine) GetClusterRisk(clusterID string) *aiops.ClusterRisk { return nil }

func (m *mockAIOpsEngine) GetEntityRisks(clusterID, sortBy string, limit int) []*aiops.EntityRisk {
	return nil
}

func (m *mockAIOpsEngine) GetEntityRisk(clusterID, entityKey string) *aiops.EntityRiskDetail {
	return nil
}

func (m *mockAIOpsEngine) GetIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return nil, 0, nil
}

func (m *mockAIOpsEngine) OpenIncidents(context.Context) ([]*aiops.Incident, error) { return nil, nil }

func (m *mockAIOpsEngine) ExpectInterruption(context.Context, aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error) {
	return nil, nil
}

func (m *mockAIOpsEngine) ReviewInterruption(context.Context, string, aiops.InterruptionQuery) aiops.InterruptionReview {
	return aiops.InterruptionReview{}
}

func (m *mockAIOpsEngine) NoteOtherSignal(string) {}

func (m *mockAIOpsEngine) ExpectedState(string) (bool, bool) { return false, false }

func (m *mockAIOpsEngine) CouldNotTell(string) bool { return false }

func (m *mockAIOpsEngine) GetIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error) {
	return nil, nil
}

func (m *mockAIOpsEngine) GetIncidentSignals(ctx context.Context, incidentID string) ([]aiops.MemberSignal, error) {
	return nil, nil
}

func (m *mockAIOpsEngine) IncidentSegments(context.Context, string) ([]aiops.IncidentSegment, error) {
	return nil, nil
}

func (m *mockAIOpsEngine) GetIncidentStats(ctx context.Context, clusterID string, since time.Time) *aiops.IncidentStats {
	return nil
}

func (m *mockAIOpsEngine) GetIncidentPatterns(ctx context.Context, clusterID, entityKey string, since time.Time) ([]*aiops.IncidentPattern, error) {
	return nil, nil
}

func (m *mockAIOpsEngine) SubscribeTransitions(func(aiops.IncidentTransition)) {}

func (m *mockAIOpsEngine) MemoryFillingNow(string, string) *aiops.MemoryFilling { return nil }

func (m *mockAIOpsEngine) MemoryNearLimit(string) []aiops.MemoryNearLimit { return nil }

func (m *mockAIOpsEngine) IncidentClearingSince(string, string, string) (time.Time, bool) {
	return time.Time{}, false
}

func (m *mockAIOpsEngine) IncidentRecoveryStartedAt(context.Context, string) (time.Time, bool) {
	return time.Time{}, false
}

func (m *mockAIOpsEngine) AcceptNewUsual(context.Context, string, string, []aiops.NewUsualKey) error {
	return nil
}

func (m *mockAIOpsEngine) UndoNewUsual(context.Context, string, string) error { return nil }

func (m *mockAIOpsEngine) RecordExternalTransition(context.Context, aiops.IncidentTransition, *aiops.SubjectRisk) {
}

func (m *mockAIOpsEngine) SubscribeLinks(func(aiops.IncidentLink)) {}

func (m *mockAIOpsEngine) SubscribeCoGroups(func(aiops.IncidentCoGroupMember)) {}

func (m *mockAIOpsEngine) CoGroupHold(string) aiops.CoGroupHold { return aiops.CoGroupHold{} }

func (m *mockAIOpsEngine) LinkedRoot(string) string { return "" }

func (m *mockAIOpsEngine) SetProbeFailures(aiops.ProbeFailureSource) {}

func (m *mockAIOpsEngine) SetServiceHours(aiops.ServiceHourReader) {}

func (m *mockAIOpsEngine) SetEntryComponents(aiops.EntryComponentSource) {}

func (m *mockAIOpsEngine) SetConditionClearing(aiops.ClearingSource) {}

func (m *mockAIOpsEngine) SubscribeImpacts(func(aiops.IncidentAffectedUpdate)) {}

func (m *mockAIOpsEngine) IncidentImpacts(context.Context, string) []aiops.IncidentAffected {
	return nil
}

func (m *mockAIOpsEngine) ActiveImpactOwners(context.Context, string) map[string]string { return nil }

func (m *mockAIOpsEngine) IncidentRecordedRecovery(context.Context, string) *aiops.RecordedRecovery {
	return nil
}

func (m *mockAIOpsEngine) IncidentsHavingTimeline(context.Context, []string, string) (map[string]bool, error) {
	return nil, nil
}

func (m *mockAIOpsEngine) IncidentK8sEvents(context.Context, string) []aiops.IncidentK8sEvent {
	return nil
}

func (m *mockAIOpsEngine) IncidentLinks(context.Context, string, string) (*aiops.IncidentLinkRef, []aiops.IncidentLinkRef) {
	return nil, nil
}

func (m *mockAIOpsEngine) Start(ctx context.Context) error { return nil }

func (m *mockAIOpsEngine) Stop() error { return nil }
