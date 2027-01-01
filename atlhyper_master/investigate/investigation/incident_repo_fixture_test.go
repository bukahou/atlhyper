// 库里的事件：测试用的仓库，给什么回什么
package investigation

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// mockIncidentRepo 模拟事件仓库
type mockIncidentRepo struct {
	incident *database.AIOpsIncident
	entities []*database.AIOpsIncidentEntity
	timeline []*database.AIOpsIncidentTimeline
	signals  []*database.AIOpsIncidentSignal
	byEntity []*database.AIOpsIncident
	listed   []*database.AIOpsIncident       // List 的返回
	listOpts database.AIOpsIncidentQueryOpts // List 第一次收到的条件（同时段那一次；之后认同类 Pod 有没有开事件的那次不覆盖）
	listN    int
	coGroup  []*database.AIOpsIncident // ListCoGroup 的返回
	// k8sEvents ListK8sEvents 的返回（事件进行期间记下的成员 K8s 事件）
	k8sEvents []*database.AIOpsIncidentK8sEvent
}

func (m *mockIncidentRepo) CreateIncident(ctx context.Context, inc *database.AIOpsIncident) error {
	return nil
}

func (m *mockIncidentRepo) GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error) {
	return m.incident, nil
}

func (m *mockIncidentRepo) GetFollowing(context.Context, string) (*database.AIOpsIncident, error) {
	return nil, nil
}

func (m *mockIncidentRepo) SetCoGroup(context.Context, string, []string) error { return nil }

func (m *mockIncidentRepo) SetHappened(context.Context, string, string) error { return nil }

func (m *mockIncidentRepo) SetBlamed(context.Context, string, string) error { return nil }

func (m *mockIncidentRepo) SignalsOf(context.Context, []string) (map[string][]*database.AIOpsIncidentSignal, error) {
	return nil, nil
}

func (m *mockIncidentRepo) HavingTimeline(context.Context, []string, string) (map[string]bool, error) {
	return nil, nil
}

func (m *mockIncidentRepo) SetCoGroupRule(context.Context, string, string) error { return nil }

func (m *mockIncidentRepo) SetExpected(context.Context, string, string, string, time.Time) error {
	return nil
}

func (m *mockIncidentRepo) MarkExpectedOverdue(context.Context, string, time.Time) error { return nil }

func (m *mockIncidentRepo) ListCoGroup(context.Context, string) ([]*database.AIOpsIncident, error) {
	return m.coGroup, nil
}

func (m *mockIncidentRepo) ListForCoGroups(context.Context, time.Time) ([]*database.AIOpsIncident, error) {
	return nil, nil
}

func (m *mockIncidentRepo) UpdateState(ctx context.Context, id, state string) error {
	return nil
}

func (m *mockIncidentRepo) RaiseSeverity(ctx context.Context, id, severity string, peakRisk float64) error {
	return nil
}

func (m *mockIncidentRepo) MarkEscalated(ctx context.Context, id string, escalatedAt time.Time) error {
	return nil
}

func (m *mockIncidentRepo) SetAnomalyDuration(ctx context.Context, id string, endedAt time.Time) error {
	return nil
}

func (m *mockIncidentRepo) Resolve(ctx context.Context, id string, resolvedAt time.Time, reason string) error {
	return nil
}

func (m *mockIncidentRepo) UpdateRootCause(ctx context.Context, id, rootCause string) error {
	return nil
}

func (m *mockIncidentRepo) UpdatePeakRisk(ctx context.Context, id string, peakRisk float64) error {
	return nil
}

func (m *mockIncidentRepo) RecordRecurrence(context.Context, string, string, *database.AIOpsIncidentTimeline) error {
	return nil
}

func (m *mockIncidentRepo) List(ctx context.Context, opts database.AIOpsIncidentQueryOpts) ([]*database.AIOpsIncident, error) {
	if m.listN == 0 {
		m.listOpts = opts
	}
	m.listN++
	return m.listed, nil
}

func (m *mockIncidentRepo) Count(ctx context.Context, opts database.AIOpsIncidentQueryOpts) (int, error) {
	return 0, nil
}

func (m *mockIncidentRepo) AddEntity(ctx context.Context, entity *database.AIOpsIncidentEntity) error {
	return nil
}

func (m *mockIncidentRepo) GetEntities(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentEntity, error) {
	return m.entities, nil
}

func (m *mockIncidentRepo) AddTimeline(ctx context.Context, entry *database.AIOpsIncidentTimeline) error {
	return nil
}

func (m *mockIncidentRepo) SaveLink(ctx context.Context, link *database.AIOpsIncidentLink) error {
	return nil
}

func (m *mockIncidentRepo) UnlinkIncident(ctx context.Context, incidentID string, at time.Time) error {
	return nil
}

func (m *mockIncidentRepo) UpsertImpact(context.Context, *database.AIOpsIncidentImpact, int) (bool, error) {
	return true, nil
}

func (m *mockIncidentRepo) UpsertK8sEvent(context.Context, *database.AIOpsIncidentK8sEvent, int) error {
	return nil
}

func (m *mockIncidentRepo) SetRecovery(context.Context, *database.AIOpsIncidentRecovery) error {
	return nil
}

func (m *mockIncidentRepo) DeleteRecovery(context.Context, string) error { return nil }

func (m *mockIncidentRepo) GetRecovery(context.Context, string) (*database.AIOpsIncidentRecovery, bool, error) {
	return nil, false, nil
}

func (m *mockIncidentRepo) ListK8sEvents(context.Context, string) ([]*database.AIOpsIncidentK8sEvent, error) {
	return m.k8sEvents, nil
}

func (m *mockIncidentRepo) MarkImpactChecked(context.Context, string, string, time.Time) error {
	return nil
}

func (m *mockIncidentRepo) ListImpacts(context.Context, string) ([]*database.AIOpsIncidentImpact, error) {
	return nil, nil
}

func (m *mockIncidentRepo) ListImpactChecks(context.Context, string) ([]string, error) {
	return nil, nil
}

func (m *mockIncidentRepo) ListActiveImpacts(context.Context, string) ([]*database.AIOpsIncidentImpact, error) {
	return nil, nil
}

func (m *mockIncidentRepo) ListEverLinks(context.Context, string) ([]*database.AIOpsIncidentLink, error) {
	return nil, nil
}

func (m *mockIncidentRepo) ListActiveLinks(ctx context.Context, clusterID string) ([]*database.AIOpsIncidentLink, error) {
	return nil, nil
}

func (m *mockIncidentRepo) UpsertSignal(ctx context.Context, signal *database.AIOpsIncidentSignal) error {
	return nil
}

func (m *mockIncidentRepo) GetSignals(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentSignal, error) {
	return m.signals, nil
}

func (m *mockIncidentRepo) GetTimeline(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentTimeline, error) {
	return m.timeline, nil
}

func (m *mockIncidentRepo) GetIncidentStats(ctx context.Context, clusterID string, since time.Time) (*database.AIOpsIncidentStatsRaw, error) {
	return nil, nil
}

func (m *mockIncidentRepo) TopRootCauses(ctx context.Context, clusterID string, since time.Time, limit int) ([]database.AIOpsRootCauseCount, error) {
	return nil, nil
}

func (m *mockIncidentRepo) ListByEntity(ctx context.Context, clusterID string, entityKeys []string, since time.Time) ([]*database.AIOpsIncident, error) {
	return m.byEntity, nil
}

func (m *mockIncidentRepo) DeleteResolvedBefore(context.Context, time.Time) (int64, error) {
	return 0, nil
}

// linksRepo 按事件号给记录与信号的仓库（其余同 mockIncidentRepo，「这一起」是 incident）
type linksRepo struct {
	*mockIncidentRepo
	byID      map[string]*database.AIOpsIncident
	signalsOf map[string][]*database.AIOpsIncidentSignal
}

func (r *linksRepo) GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error) {
	if inc, ok := r.byID[id]; ok {
		return inc, nil
	}
	return r.mockIncidentRepo.GetByID(ctx, id)
}

func (r *linksRepo) GetSignals(ctx context.Context, id string) ([]*database.AIOpsIncidentSignal, error) {
	if s, ok := r.signalsOf[id]; ok {
		return s, nil
	}
	return r.mockIncidentRepo.GetSignals(ctx, id)
}
