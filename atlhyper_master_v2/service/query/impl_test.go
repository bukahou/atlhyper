package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/mq"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// ==================== Minimal Mocks ====================

// --- datahub.Store ---
type mockStore struct{}

func (m *mockStore) SetSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) error {
	return nil
}
func (m *mockStore) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) { return nil, nil }
func (m *mockStore) UpdateHeartbeat(clusterID, version string) error                { return nil }
func (m *mockStore) GetAgentStatus(clusterID string) (*agentmodel.AgentStatus, error) {
	return nil, nil
}
func (m *mockStore) ListAgents() ([]agentmodel.AgentInfo, error)         { return nil, nil }
func (m *mockStore) GetEvents(clusterID string) ([]cluster.Event, error) { return nil, nil }
func (m *mockStore) GetOTelTimeline(clusterID string, since time.Time) ([]cluster.OTelEntry, error) {
	return nil, nil
}
func (m *mockStore) Start() error { return nil }
func (m *mockStore) Stop() error  { return nil }

var _ datahub.Store = (*mockStore)(nil)

// --- mq.Producer ---
type mockBus struct{}

func (m *mockBus) EnqueueCommand(clusterID, topic string, cmd *command.Command) error { return nil }
func (m *mockBus) GetCommandStatus(cmdID string) (*command.Status, error)             { return nil, nil }
func (m *mockBus) WithdrawCommand(string)                                             {}

func (m *mockBus) WaitCommandResult(ctx context.Context, cmdID string, timeout time.Duration) (*command.Result, error) {
	return nil, nil
}

var _ mq.Producer = (*mockBus)(nil)

// --- database.ClusterEventRepository ---
type mockEventRepo struct{}

func (m *mockEventRepo) Upsert(ctx context.Context, event *database.ClusterEvent) error { return nil }
func (m *mockEventRepo) UpsertBatch(ctx context.Context, events []*database.ClusterEvent) error {
	return nil
}
func (m *mockEventRepo) ListByCluster(ctx context.Context, clusterID string, opts database.EventQueryOpts) ([]*database.ClusterEvent, error) {
	return nil, nil
}
func (m *mockEventRepo) ListByInvolvedResource(ctx context.Context, clusterID, kind, namespace, name string) ([]*database.ClusterEvent, error) {
	return nil, nil
}
func (m *mockEventRepo) ListByType(ctx context.Context, clusterID, eventType string, since time.Time) ([]*database.ClusterEvent, error) {
	return nil, nil
}
func (m *mockEventRepo) GetLatestEventID(ctx context.Context) (int64, error) { return 0, nil }
func (m *mockEventRepo) GetEventsSince(ctx context.Context, sinceID int64) ([]*database.ClusterEvent, error) {
	return nil, nil
}
func (m *mockEventRepo) DeleteBefore(ctx context.Context, clusterID string, before time.Time) (int64, error) {
	return 0, nil
}
func (m *mockEventRepo) DeleteOldest(ctx context.Context, clusterID string, keepCount int) (int64, error) {
	return 0, nil
}
func (m *mockEventRepo) CountByCluster(ctx context.Context, clusterID string) (int64, error) {
	return 0, nil
}
func (m *mockEventRepo) CountByHour(ctx context.Context, clusterID string, hours int) ([]database.HourlyEventCount, error) {
	return nil, nil
}
func (m *mockEventRepo) CountByHourAndKind(ctx context.Context, clusterID string, hours int) ([]database.HourlyKindCount, error) {
	return nil, nil
}

var _ database.ClusterEventRepository = (*mockEventRepo)(nil)

// --- aiops.Engine ---
type mockAIOpsEngine struct{}

func (m *mockAIOpsEngine) OnSnapshot(clusterID string)                      {}
func (m *mockAIOpsEngine) GetGraph(clusterID string) *aiops.DependencyGraph { return nil }
func (m *mockAIOpsEngine) GetGraphTrace(clusterID, fromKey, direction string, maxDepth int) *aiops.TraceResult {
	return nil
}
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
func (m *mockAIOpsEngine) NoteOtherSignal(string)            {}
func (m *mockAIOpsEngine) ExpectedState(string) (bool, bool) { return false, false }
func (m *mockAIOpsEngine) CouldNotTell(string) bool          { return false }
func (m *mockAIOpsEngine) GetIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error) {
	return nil, nil
}
func (m *mockAIOpsEngine) GetClusterRiskSeries(ctx context.Context, clusterID string, since time.Time) ([]aiops.RiskPoint, error) {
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
func (m *mockAIOpsEngine) SubscribeTransitions(func(aiops.IncidentTransition))  {}
func (m *mockAIOpsEngine) MemoryFillingNow(string, string) *aiops.MemoryFilling { return nil }
func (m *mockAIOpsEngine) MemoryNearLimit(string) []aiops.MemoryNearLimit        { return nil }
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
func (m *mockAIOpsEngine) SubscribeLinks(func(aiops.IncidentLink))             {}
func (m *mockAIOpsEngine) SubscribeCoGroups(func(aiops.IncidentCoGroupMember)) {}
func (m *mockAIOpsEngine) CoGroupHold(string) aiops.CoGroupHold                { return aiops.CoGroupHold{} }
func (m *mockAIOpsEngine) LinkedRoot(string) string                            { return "" }
func (m *mockAIOpsEngine) SetProbeFailures(aiops.ProbeFailureSource)           {}
func (m *mockAIOpsEngine) SetServiceHours(aiops.ServiceHourReader)             {}
func (m *mockAIOpsEngine) SetEntryComponents(aiops.EntryComponentSource)       {}
func (m *mockAIOpsEngine) SetConditionClearing(aiops.ClearingSource)           {}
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
func (m *mockAIOpsEngine) Stop() error                     { return nil }

var _ aiops.Engine = (*mockAIOpsEngine)(nil)

// --- Admin repo mocks ---
type mockAuditRepo struct{}

func (m *mockAuditRepo) Create(ctx context.Context, log *database.AuditLog) error { return nil }
func (m *mockAuditRepo) List(ctx context.Context, opts database.AuditQueryOpts) ([]*database.AuditLog, error) {
	return nil, nil
}
func (m *mockAuditRepo) Count(ctx context.Context, opts database.AuditQueryOpts) (int64, error) {
	return 0, nil
}

type mockCommandRepo struct{}

func (m *mockCommandRepo) Create(ctx context.Context, cmd *database.CommandHistory) error { return nil }
func (m *mockCommandRepo) UpdateFrom(context.Context, *database.CommandHistory, ...string) (bool, error) {
	return true, nil
}
func (m *mockCommandRepo) RecordResult(context.Context, database.ResultRecord) (database.ResultOutcome, error) {
	return database.ResultStored, nil
}

func (m *mockCommandRepo) Claim(context.Context, string, time.Time) (database.CommandClaim, error) {
	return database.CommandClaimed, nil
}
func (m *mockCommandRepo) Revoke(context.Context, string, string, time.Time) (bool, error) {
	return true, nil
}
func (m *mockCommandRepo) GetByCommandID(ctx context.Context, cmdID string) (*database.CommandHistory, error) {
	return nil, nil
}
func (m *mockCommandRepo) ListByCluster(ctx context.Context, clusterID string, limit, offset int) ([]*database.CommandHistory, error) {
	return nil, nil
}
func (m *mockCommandRepo) List(ctx context.Context, opts database.CommandQueryOpts) ([]*database.CommandHistory, error) {
	return nil, nil
}
func (m *mockCommandRepo) Count(ctx context.Context, opts database.CommandQueryOpts) (int64, error) {
	return 0, nil
}

func (m *mockCommandRepo) DeleteBefore(ctx context.Context, before time.Time, _ []string) (int64, error) {
	return 0, nil
}

type mockAIProviderRepo struct{}

func (m *mockAIProviderRepo) Create(ctx context.Context, p *database.AIProvider) error { return nil }
func (m *mockAIProviderRepo) Update(ctx context.Context, p *database.AIProvider) error { return nil }
func (m *mockAIProviderRepo) Delete(ctx context.Context, id int64) error               { return nil }
func (m *mockAIProviderRepo) GetByID(ctx context.Context, id int64) (*database.AIProvider, error) {
	return nil, nil
}
func (m *mockAIProviderRepo) List(ctx context.Context) ([]*database.AIProvider, error) {
	return nil, nil
}
func (m *mockAIProviderRepo) UpdateRoles(ctx context.Context, id int64, roles []string) error {
	return nil
}
func (m *mockAIProviderRepo) FindByRole(ctx context.Context, role string) (*database.AIProvider, error) {
	return nil, nil
}
func (m *mockAIProviderRepo) IncrementUsage(ctx context.Context, id int64, requests, tokens int64, cost float64) error {
	return nil
}
func (m *mockAIProviderRepo) UpdateStatus(ctx context.Context, id int64, status, errorMsg string) error {
	return nil
}

type mockAIModelRepo struct{}

func (m *mockAIModelRepo) Create(ctx context.Context, mod *database.AIProviderModel) error {
	return nil
}
func (m *mockAIModelRepo) Delete(ctx context.Context, id int64) error { return nil }
func (m *mockAIModelRepo) GetByID(ctx context.Context, id int64) (*database.AIProviderModel, error) {
	return nil, nil
}
func (m *mockAIModelRepo) ListByProvider(ctx context.Context, provider string) ([]*database.AIProviderModel, error) {
	return nil, nil
}
func (m *mockAIModelRepo) ListAll(ctx context.Context) ([]*database.AIProviderModel, error) {
	return nil, nil
}
func (m *mockAIModelRepo) GetDefaultModel(ctx context.Context, provider string) (*database.AIProviderModel, error) {
	return nil, nil
}

type mockAIBudgetRepo struct{}

func (m *mockAIBudgetRepo) Get(ctx context.Context, role string) (*database.AIRoleBudget, error) {
	return nil, nil
}
func (m *mockAIBudgetRepo) ListAll(ctx context.Context) ([]*database.AIRoleBudget, error) {
	return nil, nil
}
func (m *mockAIBudgetRepo) Upsert(ctx context.Context, budget *database.AIRoleBudget) error {
	return nil
}
func (m *mockAIBudgetRepo) Delete(ctx context.Context, role string) error { return nil }
func (m *mockAIBudgetRepo) IncrementUsage(ctx context.Context, role string, usage database.AIBudgetUsage) error {
	return nil
}
func (m *mockAIBudgetRepo) ResetDailyUsage(context.Context, string, time.Time, time.Time) (bool, error) {
	return true, nil
}
func (m *mockAIBudgetRepo) ResetMonthlyUsage(context.Context, string, time.Time, time.Time) (bool, error) {
	return true, nil
}

type mockAIReportRepo struct{}

func (m *mockAIReportRepo) Create(ctx context.Context, report *database.AIReport) error { return nil }
func (m *mockAIReportRepo) CreateIfIncident(context.Context, *database.AIReport, database.IncidentMark) (bool, error) {
	return true, nil
}
func (m *mockAIReportRepo) GetByID(ctx context.Context, id int64) (*database.AIReport, error) {
	return nil, nil
}
func (m *mockAIReportRepo) LatestFindings(context.Context, string) (map[string]*database.AIReport, error) {
	return nil, nil
}
func (m *mockAIReportRepo) LatestQuickLooks(context.Context, string) (map[string]*database.AIReport, error) {
	return nil, nil
}
func (m *mockAIReportRepo) ListByIncident(ctx context.Context, incidentID string) ([]*database.AIReport, error) {
	return nil, nil
}
func (m *mockAIReportRepo) ListByCluster(ctx context.Context, clusterID, role string, limit int) ([]*database.AIReport, error) {
	return nil, nil
}
func (m *mockAIReportRepo) ListRecent(ctx context.Context, role string, limit, offset int) ([]*database.AIReport, int, error) {
	return nil, 0, nil
}
func (m *mockAIReportRepo) CountByClusterAndRole(ctx context.Context, clusterID, role string, since time.Time) (int, error) {
	return 0, nil
}
func (m *mockAIReportRepo) ClearStepContentBefore(context.Context, time.Time) (int64, error) {
	return 0, nil
}
func (m *mockAIReportRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	return 0, nil
}
func (m *mockAIReportRepo) UpdateInvestigationSteps(ctx context.Context, id int64, steps string) error {
	return nil
}
func (m *mockAIReportRepo) UpdateResult(ctx context.Context, id int64, report *database.AIReport) error {
	return nil
}
func (m *mockAIReportRepo) ClearOutdated(context.Context, int64, string) (bool, error) {
	return false, nil
}
func (m *mockAIReportRepo) ReplaceTrigger(context.Context, int64, string, string) (int64, error) {
	return 0, nil
}

// ==================== 测试用例 ====================

func TestNewQueryService_AllDeps(t *testing.T) {
	store := &mockStore{}
	bus := &mockBus{}
	eventRepo := &mockEventRepo{}
	sloRepo := &mockSLORepo{} // from slo_test.go (same package)
	engine := &mockAIOpsEngine{}

	auditRepo := &mockAuditRepo{}
	commandRepo := &mockCommandRepo{}
	aiProviderRepo := &mockAIProviderRepo{}
	aiModelRepo := &mockAIModelRepo{}
	aiBudgetRepo := &mockAIBudgetRepo{}
	aiReportRepo := &mockAIReportRepo{}

	svc := NewQueryService(QueryServiceDeps{
		Store:       store,
		Bus:         bus,
		EventRepo:   eventRepo,
		SLORepo:     sloRepo,
		AIOpsEngine: engine,
		AdminRepos: AdminRepos{
			Audit:      auditRepo,
			Command:    commandRepo,
			AIProvider: aiProviderRepo,
			AIModel:    aiModelRepo,
			AIBudget:   aiBudgetRepo,
			AIReport:   aiReportRepo,
		},
	})

	// 每个功能域小服务都拿到了自己的依赖（在 package query 内部可访问未导出字段）
	checks := map[string]bool{
		"K8sQuery.store":            svc.K8sQuery.store == store,
		"OTelQuery.store":           svc.OTelQuery.store == store,
		"SLOQuery.sloRepo":          svc.SLOQuery.sloRepo == sloRepo,
		"AIOpsQuery.store":          svc.AIOpsQuery.store == store,
		"AIOpsQuery.aiopsEngine":    svc.AIOpsQuery.aiopsEngine == engine,
		"AIOpsQuery.aiReportRepo":   svc.AIOpsQuery.aiReportRepo == aiReportRepo,
		"OverviewQuery.store":       svc.OverviewQuery.store == store,
		"OverviewQuery.bus":         svc.OverviewQuery.bus == bus,
		"OverviewQuery.eventRepo":   svc.OverviewQuery.eventRepo == eventRepo,
		"AdminQuery.eventRepo":      svc.AdminQuery.eventRepo == eventRepo,
		"AdminQuery.auditRepo":      svc.AdminQuery.auditRepo == auditRepo,
		"AdminQuery.aiProviderRepo": svc.AdminQuery.aiProviderRepo == aiProviderRepo,
		"AdminQuery.aiModelRepo":    svc.AdminQuery.aiModelRepo == aiModelRepo,
		"AdminQuery.aiBudgetRepo":   svc.AdminQuery.aiBudgetRepo == aiBudgetRepo,
	}
	for name, ok := range checks {
		if !ok {
			t.Errorf("%s 没有注入", name)
		}
	}
	// 10 个小服务都已构造（方法经嵌入提升，任何一个为 nil 都会在调用时 panic）
	if svc.K8sQuery == nil || svc.OTelQuery == nil || svc.SLOQuery == nil || svc.AIOpsQuery == nil ||
		svc.OverviewQuery == nil || svc.AdminQuery == nil || svc.GitHubQuery == nil || svc.UserQuery == nil ||
		svc.ClusterRegistryQuery == nil || svc.NotifyQuery == nil {
		t.Error("有功能域小服务没有构造")
	}
}

func TestNewQueryService_OptionalNil(t *testing.T) {
	store := &mockStore{}
	bus := &mockBus{}
	eventRepo := &mockEventRepo{}
	sloRepo := &mockSLORepo{}

	// AIOpsEngine 和 AIOpsAI 为 nil — 可选依赖
	svc := NewQueryService(QueryServiceDeps{
		Store:     store,
		Bus:       bus,
		EventRepo: eventRepo,
		SLORepo:   sloRepo,
		// AIOpsEngine: nil（省略）
		// AIOpsAI:     nil（省略）
		AdminRepos: AdminRepos{
			Audit:      &mockAuditRepo{},
			Command:    &mockCommandRepo{},
			AIProvider: &mockAIProviderRepo{},
			AIModel:    &mockAIModelRepo{},
			AIBudget:   &mockAIBudgetRepo{},
			AIReport:   &mockAIReportRepo{},
		},
	})

	// 必需依赖正确注入
	if svc.K8sQuery.store != store || svc.OverviewQuery.bus != bus || svc.OverviewQuery.eventRepo != eventRepo ||
		svc.SLOQuery.sloRepo != sloRepo {
		t.Error("必需依赖没有注入")
	}

	// 可选依赖为 nil，不 panic
	if svc.AIOpsQuery.aiopsEngine != nil {
		t.Error("aiopsEngine should be nil when not provided")
	}
	if svc.AIOpsQuery.aiopsAI != nil {
		t.Error("aiopsAI should be nil when not provided")
	}
}

func (m *mockAuditRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	return 0, nil
}
