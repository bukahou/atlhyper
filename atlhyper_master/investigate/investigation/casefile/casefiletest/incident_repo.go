// 库里的事件：测试用的仓库，给什么回什么
package casefiletest

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// MockIncidentRepo 模拟事件仓库
type MockIncidentRepo struct {
	Incident *database.AIOpsIncident
	Entities []*database.AIOpsIncidentEntity
	Timeline []*database.AIOpsIncidentTimeline
	Signals  []*database.AIOpsIncidentSignal
	ByEntity []*database.AIOpsIncident
	Listed   []*database.AIOpsIncident       // List 的返回
	ListOpts database.AIOpsIncidentQueryOpts // List 第一次收到的条件（同时段那一次；之后认同类 Pod 有没有开事件的那次不覆盖）
	listN    int
	CoGroup  []*database.AIOpsIncident // ListCoGroup 的返回
	// K8sEvents ListK8sEvents 的返回（事件进行期间记下的成员 K8s 事件）
	K8sEvents []*database.AIOpsIncidentK8sEvent
}

func (m *MockIncidentRepo) CreateIncident(ctx context.Context, inc *database.AIOpsIncident) error {
	return nil
}

func (m *MockIncidentRepo) GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error) {
	return m.Incident, nil
}

func (m *MockIncidentRepo) GetFollowing(context.Context, string) (*database.AIOpsIncident, error) {
	return nil, nil
}

func (m *MockIncidentRepo) SetCoGroup(context.Context, string, []string) error { return nil }

func (m *MockIncidentRepo) SetHappened(context.Context, string, string) error { return nil }

func (m *MockIncidentRepo) SetBlamed(context.Context, string, string) error { return nil }

func (m *MockIncidentRepo) SignalsOf(context.Context, []string) (map[string][]*database.AIOpsIncidentSignal, error) {
	return nil, nil
}

func (m *MockIncidentRepo) HavingTimeline(context.Context, []string, string) (map[string]bool, error) {
	return nil, nil
}

func (m *MockIncidentRepo) SetCoGroupRule(context.Context, string, string) error { return nil }

func (m *MockIncidentRepo) SetExpected(context.Context, string, string, string, time.Time) error {
	return nil
}

func (m *MockIncidentRepo) MarkExpectedOverdue(context.Context, string, time.Time) error { return nil }

func (m *MockIncidentRepo) ListCoGroup(context.Context, string) ([]*database.AIOpsIncident, error) {
	return m.CoGroup, nil
}

func (m *MockIncidentRepo) ListForCoGroups(context.Context, time.Time) ([]*database.AIOpsIncident, error) {
	return nil, nil
}

func (m *MockIncidentRepo) UpdateState(ctx context.Context, id, state string) error {
	return nil
}

func (m *MockIncidentRepo) RaiseSeverity(ctx context.Context, id, severity string, peakRisk float64) error {
	return nil
}

func (m *MockIncidentRepo) MarkEscalated(ctx context.Context, id string, escalatedAt time.Time) error {
	return nil
}

func (m *MockIncidentRepo) SetAnomalyDuration(ctx context.Context, id string, endedAt time.Time) error {
	return nil
}

func (m *MockIncidentRepo) Resolve(ctx context.Context, id string, resolvedAt time.Time, reason string) error {
	return nil
}

func (m *MockIncidentRepo) UpdateRootCause(ctx context.Context, id, rootCause string) error {
	return nil
}

func (m *MockIncidentRepo) UpdatePeakRisk(ctx context.Context, id string, peakRisk float64) error {
	return nil
}

func (m *MockIncidentRepo) RecordRecurrence(context.Context, string, string, *database.AIOpsIncidentTimeline) error {
	return nil
}

func (m *MockIncidentRepo) List(ctx context.Context, opts database.AIOpsIncidentQueryOpts) ([]*database.AIOpsIncident, error) {
	if m.listN == 0 {
		m.ListOpts = opts
	}
	m.listN++
	return m.Listed, nil
}

func (m *MockIncidentRepo) Count(ctx context.Context, opts database.AIOpsIncidentQueryOpts) (int, error) {
	return 0, nil
}

func (m *MockIncidentRepo) AddEntity(ctx context.Context, entity *database.AIOpsIncidentEntity) error {
	return nil
}

func (m *MockIncidentRepo) GetEntities(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentEntity, error) {
	return m.Entities, nil
}

func (m *MockIncidentRepo) AddTimeline(ctx context.Context, entry *database.AIOpsIncidentTimeline) error {
	return nil
}

func (m *MockIncidentRepo) SaveLink(ctx context.Context, link *database.AIOpsIncidentLink) error {
	return nil
}

func (m *MockIncidentRepo) UnlinkIncident(ctx context.Context, incidentID string, at time.Time) error {
	return nil
}

func (m *MockIncidentRepo) UpsertImpact(context.Context, *database.AIOpsIncidentImpact, int) (bool, error) {
	return true, nil
}

func (m *MockIncidentRepo) UpsertK8sEvent(context.Context, *database.AIOpsIncidentK8sEvent, int) error {
	return nil
}

func (m *MockIncidentRepo) SetRecovery(context.Context, *database.AIOpsIncidentRecovery) error {
	return nil
}

func (m *MockIncidentRepo) DeleteRecovery(context.Context, string) error { return nil }

func (m *MockIncidentRepo) GetRecovery(context.Context, string) (*database.AIOpsIncidentRecovery, bool, error) {
	return nil, false, nil
}

func (m *MockIncidentRepo) ListK8sEvents(context.Context, string) ([]*database.AIOpsIncidentK8sEvent, error) {
	return m.K8sEvents, nil
}

func (m *MockIncidentRepo) MarkImpactChecked(context.Context, string, string, time.Time) error {
	return nil
}

func (m *MockIncidentRepo) ListImpacts(context.Context, string) ([]*database.AIOpsIncidentImpact, error) {
	return nil, nil
}

func (m *MockIncidentRepo) ListImpactChecks(context.Context, string) ([]string, error) {
	return nil, nil
}

func (m *MockIncidentRepo) ListActiveImpacts(context.Context, string) ([]*database.AIOpsIncidentImpact, error) {
	return nil, nil
}

func (m *MockIncidentRepo) ListEverLinks(context.Context, string) ([]*database.AIOpsIncidentLink, error) {
	return nil, nil
}

func (m *MockIncidentRepo) ListActiveLinks(ctx context.Context, clusterID string) ([]*database.AIOpsIncidentLink, error) {
	return nil, nil
}

func (m *MockIncidentRepo) UpsertSignal(ctx context.Context, signal *database.AIOpsIncidentSignal) error {
	return nil
}

func (m *MockIncidentRepo) GetSignals(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentSignal, error) {
	return m.Signals, nil
}

func (m *MockIncidentRepo) GetTimeline(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentTimeline, error) {
	return m.Timeline, nil
}

func (m *MockIncidentRepo) GetIncidentStats(ctx context.Context, clusterID string, since time.Time) (*database.AIOpsIncidentStatsRaw, error) {
	return nil, nil
}

func (m *MockIncidentRepo) TopRootCauses(ctx context.Context, clusterID string, since time.Time, limit int) ([]database.AIOpsRootCauseCount, error) {
	return nil, nil
}

func (m *MockIncidentRepo) ListByEntity(ctx context.Context, clusterID string, entityKeys []string, since time.Time) ([]*database.AIOpsIncident, error) {
	return m.ByEntity, nil
}

func (m *MockIncidentRepo) DeleteResolvedBefore(context.Context, time.Time) (int64, error) {
	return 0, nil
}

// linksRepo 按事件号给记录与信号的仓库（其余同 MockIncidentRepo，「这一起」是 incident）
type linksRepo struct {
	*MockIncidentRepo
	byID      map[string]*database.AIOpsIncident
	signalsOf map[string][]*database.AIOpsIncidentSignal
}

func (r *linksRepo) GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error) {
	if inc, ok := r.byID[id]; ok {
		return inc, nil
	}
	return r.MockIncidentRepo.GetByID(ctx, id)
}

func (r *linksRepo) GetSignals(ctx context.Context, id string) ([]*database.AIOpsIncidentSignal, error) {
	if s, ok := r.signalsOf[id]; ok {
		return s, nil
	}
	return r.MockIncidentRepo.GetSignals(ctx, id)
}
