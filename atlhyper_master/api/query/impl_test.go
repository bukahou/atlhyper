package query

import (
	"context"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/command"
)

// ==================== Minimal Mocks ====================

var _ datahub.Store = (*querytest.MockStore)(nil)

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

func (m *mockEventRepo) UpsertBatch(ctx context.Context, events []*database.ClusterEvent) error {
	return nil
}
func (m *mockEventRepo) ListByCluster(ctx context.Context, clusterID string, opts database.EventQueryOpts) ([]*database.ClusterEvent, error) {
	return nil, nil
}
func (m *mockEventRepo) ListByInvolvedResource(ctx context.Context, clusterID, kind, namespace, name string) ([]*database.ClusterEvent, error) {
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
func (m *mockEventRepo) CountByHourAndKind(ctx context.Context, clusterID string, hours int) ([]database.HourlyKindCount, error) {
	return nil, nil
}

var _ database.ClusterEventRepository = (*mockEventRepo)(nil)

var _ aiops.Engine = (*querytest.MockAIOpsEngine)(nil)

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
func (m *mockAIProviderRepo) IncrementUsage(ctx context.Context, id int64, requests, tokens int64, cost float64) error {
	return nil
}
func (m *mockAIProviderRepo) UpdateStatus(ctx context.Context, id int64, status, errorMsg string) error {
	return nil
}

type mockAIModelRepo struct{}

func (m *mockAIModelRepo) ListByProvider(ctx context.Context, provider string) ([]*database.AIProviderModel, error) {
	return nil, nil
}
func (m *mockAIModelRepo) ListAll(ctx context.Context) ([]*database.AIProviderModel, error) {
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
func (m *mockAIReportRepo) ListRecent(ctx context.Context, role string, limit, offset int) ([]*database.AIReport, int, error) {
	return nil, 0, nil
}
func (m *mockAIReportRepo) ClearStepContentBefore(context.Context, time.Time) (int64, error) {
	return 0, nil
}
func (m *mockAIReportRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	return 0, nil
}
func (m *mockAIReportRepo) ClearOutdated(context.Context, int64, string) (bool, error) {
	return false, nil
}
func (m *mockAIReportRepo) ReplaceTrigger(context.Context, int64, string, string) (int64, error) {
	return 0, nil
}

// ==================== 测试用例 ====================

// injected 小服务里叫 field 的那一项是不是 want：小服务在各自的包里，字段不公开，从反射里读
func injected(service any, field string, want any) bool {
	v := reflect.ValueOf(service).Elem().FieldByName(field)
	return v.IsValid() && !v.IsNil() && v.Elem().Type() == reflect.TypeOf(want) && v.Elem().Pointer() == reflect.ValueOf(want).Pointer()
}

func TestNewQueryService_AllDeps(t *testing.T) {
	store := &querytest.MockStore{}
	bus := &mockBus{}
	eventRepo := &mockEventRepo{}
	sloRepo := &mockSLORepo{} // from slo_test.go (same package)
	engine := &querytest.MockAIOpsEngine{}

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

	// 每个功能域小服务都拿到了自己的依赖
	checks := map[string]bool{
		"K8sQuery.store":            injected(svc.K8sQuery, "store", store),
		"OTelQuery.store":           injected(svc.OTelQuery, "store", store),
		"SLOQuery.sloRepo":          svc.SLOQuery.sloRepo == sloRepo,
		"AIOpsQuery.store":          injected(svc.AIOpsQuery, "store", store),
		"AIOpsQuery.aiopsEngine":    injected(svc.AIOpsQuery, "aiopsEngine", engine),
		"AIOpsQuery.aiReportRepo":   injected(svc.AIOpsQuery, "aiReportRepo", aiReportRepo),
		"OverviewQuery.store":       svc.OverviewQuery.store == store,
		"OverviewQuery.bus":         svc.OverviewQuery.bus == bus,
		"OverviewQuery.eventRepo":   svc.OverviewQuery.eventRepo == eventRepo,
		"AdminQuery.eventRepo":      injected(svc.AdminQuery, "eventRepo", eventRepo),
		"AdminQuery.auditRepo":      injected(svc.AdminQuery, "auditRepo", auditRepo),
		"AdminQuery.aiProviderRepo": injected(svc.AdminQuery, "aiProviderRepo", aiProviderRepo),
		"AdminQuery.aiModelRepo":    injected(svc.AdminQuery, "aiModelRepo", aiModelRepo),
		"AdminQuery.aiBudgetRepo":   injected(svc.AdminQuery, "aiBudgetRepo", aiBudgetRepo),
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
	store := &querytest.MockStore{}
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
	if !injected(svc.K8sQuery, "store", store) || svc.OverviewQuery.bus != bus || svc.OverviewQuery.eventRepo != eventRepo ||
		svc.SLOQuery.sloRepo != sloRepo {
		t.Error("必需依赖没有注入")
	}

	// 可选依赖为 nil，不 panic
	if !reflect.ValueOf(svc.AIOpsQuery).Elem().FieldByName("aiopsEngine").IsNil() {
		t.Error("aiopsEngine should be nil when not provided")
	}
	if !reflect.ValueOf(svc.AIOpsQuery).Elem().FieldByName("aiopsAI").IsNil() {
		t.Error("aiopsAI should be nil when not provided")
	}
}

func (m *mockAuditRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	return 0, nil
}
