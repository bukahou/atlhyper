// Enricher 测试
package investigation

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// ==================== Mock 实现 ====================

func allowAll(string) bool { return true }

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
func (m *mockIncidentRepo) SetHappened(context.Context, string, string) error  { return nil }
func (m *mockIncidentRepo) SetBlamed(context.Context, string, string) error    { return nil }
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

// mockAIService 模拟 ai.AIService
type mockAIService struct {
	completeResponse string
	completeErr      error
	callCount        atomic.Int64 // 摘要可能在多个协程里同时调
}

func (m *mockAIService) CreateConversation(ctx context.Context, userID int64, clusterID, title string) (*ai.Conversation, error) {
	return nil, nil
}
func (m *mockAIService) Chat(ctx context.Context, req *ai.ChatRequest) (<-chan *ai.ChatChunk, error) {
	return nil, nil
}
func (m *mockAIService) GetConversations(ctx context.Context, userID int64, limit, offset int) ([]*ai.Conversation, error) {
	return nil, nil
}
func (m *mockAIService) GetMessages(ctx context.Context, userID, conversationID int64, _ ai.PermissionCheck) ([]*ai.Message, error) {
	return nil, nil
}
func (m *mockAIService) DeleteConversation(ctx context.Context, userID, conversationID int64) error {
	return nil
}
func (m *mockAIService) Tools() *toolkit.Registry              { return toolkit.NewRegistry() }
func (m *mockAIService) SetRefResolver(ai.RefResolver)         {}
func (m *mockAIService) SetErrorGroupNames(ai.ErrorGroupNamer) {}
func (m *mockAIService) SetToolBase(toolbase.Base)             {}
func (m *mockAIService) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	return nil, nil
}

// RouteRole 桩：一律能调（额度与备用提供商的判断用真的 AI 服务测，见 budget_fallback_test.go）
func (m *mockAIService) RouteRole(context.Context, string) (*ai.RoleRoute, error) {
	return &ai.RoleRoute{ProviderID: 1, ProviderName: "test"}, nil
}
func (m *mockAIService) Complete(ctx context.Context, req *ai.CompleteRequest) (*ai.CompleteResult, error) {
	m.callCount.Add(1)
	if m.completeErr != nil {
		return nil, m.completeErr
	}
	// 像真的服务一样：交上了才算做成，没交上的按没交报告
	if _, err := req.Finish.Call(ctx, "", allowAll, []byte(m.completeResponse)); err != nil {
		return nil, fmt.Errorf("%w：%w", ai.ErrNoReport, err)
	}
	return &ai.CompleteResult{
		InputTokens:  100,
		OutputTokens: 50,
		ProviderID:   1,
		ProviderName: "test",
		Model:        "test-model",
	}, nil
}

// ==================== 测试辅助 ====================

func makeTestIncident() *database.AIOpsIncident {
	return &database.AIOpsIncident{
		ID:        "inc-test-001",
		ClusterID: "cluster-1",
		State:     "incident",
		Severity:  "high",
		RootCause: "node/worker-3",
		PeakRisk:  0.85, // 核心层刻度 [0,1]
		StartedAt: time.Now().Add(-30 * time.Minute),
		DurationS: 1800,
		CreatedAt: time.Now().Add(-30 * time.Minute),
	}
}

func makeTestEntities() []*database.AIOpsIncidentEntity {
	return []*database.AIOpsIncidentEntity{
		{IncidentID: "inc-test-001", EntityKey: "node/worker-3", EntityType: "node", RLocal: 0.9, RFinal: 0.9, Role: "root_cause"},
		{IncidentID: "inc-test-001", EntityKey: "default/pod/api-abc", EntityType: "pod", RLocal: 0.6, RFinal: 0.78, Role: "affected"},
		{IncidentID: "inc-test-001", EntityKey: "default/service/api", EntityType: "service", RLocal: 0.5, RFinal: 0.85, Role: "symptom"},
	}
}

func makeTestTimeline() []*database.AIOpsIncidentTimeline {
	now := time.Now()
	return []*database.AIOpsIncidentTimeline{
		{ID: 1, IncidentID: "inc-test-001", Timestamp: now.Add(-30 * time.Minute), EventType: "anomaly_detected", EntityKey: "node/worker-3", Detail: "内存使用率超过基线 3.2σ"},
		{ID: 2, IncidentID: "inc-test-001", Timestamp: now.Add(-28 * time.Minute), EventType: "state_change", EntityKey: "node/worker-3", Detail: "Healthy → Warning"},
		{ID: 3, IncidentID: "inc-test-001", Timestamp: now.Add(-25 * time.Minute), EventType: "state_escalated", EntityKey: "node/worker-3", Detail: "Warning → Incident"},
	}
}

func newMockAIService(response string) *mockAIService {
	return &mockAIService{completeResponse: response}
}

func newMockAIServiceErr(err error) *mockAIService {
	return &mockAIService{completeErr: err}
}

// ==================== 测试 ====================

// TestSummarize_NormalIncident 正常事件的 AI 摘要
func TestSummarize_NormalIncident(t *testing.T) {
	repo := &mockIncidentRepo{
		incident: makeTestIncident(),
		entities: makeTestEntities(),
		timeline: makeTestTimeline(),
		byEntity: []*database.AIOpsIncident{
			{ID: "inc-old-001", RootCause: "node/worker-3", StartedAt: time.Now().Add(-7 * 24 * time.Hour), DurationS: 2700},
		},
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(repo, nil, svc)
	result, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("Summarize failed: %v", err)
	}

	if result.IncidentID != "inc-test-001" {
		t.Fatalf("expected incidentId 'inc-test-001', got '%s'", result.IncidentID)
	}
	if look := result.QuickLook; look == nil || look.Verdict != model.QuickLookLikely || look.Likely != "内存上限不够用" || len(look.Basis) != 1 || look.Missing != "没看堆" || result.Text != "" {
		t.Fatalf("初步看法：%+v", result)
	}
	if len(result.SimilarIncidents) != 1 {
		t.Fatalf("expected 1 similar incident, got %d", len(result.SimilarIncidents))
	}
	if result.GeneratedAt == 0 {
		t.Fatal("expected non-zero generatedAt")
	}
}

// TestSummarize_NotSubmitted 模型没按结构交：按没做成报错，⛔ 不把它写的文字当结果
func TestSummarize_NotSubmitted(t *testing.T) {
	repo := &mockIncidentRepo{incident: makeTestIncident(), entities: makeTestEntities(), timeline: makeTestTimeline()}
	e := NewEnricher(repo, nil, newMockAIService("这是一个关于内存压力的事件分析结果。"))
	if got, err := e.Summarize(context.Background(), "inc-test-001"); !errors.Is(err, ai.ErrNoReport) || got != nil {
		t.Fatalf("要 ErrNoReport：%+v %v", got, err)
	}
}

// TestSummarize_LLMUnavailable LLM 不可用时返回错误
func TestSummarize_LLMUnavailable(t *testing.T) {
	repo := &mockIncidentRepo{
		incident: makeTestIncident(),
		entities: makeTestEntities(),
		timeline: makeTestTimeline(),
	}

	svc := newMockAIServiceErr(fmt.Errorf("LLM 连接超时"))
	e := NewEnricher(repo, nil, svc)
	_, err := e.Summarize(context.Background(), "inc-test-001")
	if err == nil {
		t.Fatal("expected error when LLM unavailable")
	}
}

// TestSummarize_IncidentNotFound 事件不存在
func TestSummarize_IncidentNotFound(t *testing.T) {
	repo := &mockIncidentRepo{incident: nil}
	svc := newMockAIService("")
	e := NewEnricher(repo, nil, svc)
	_, err := e.Summarize(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent incident")
	}
}

// TestSummarize_NoHistoricalPatterns 无历史相似事件
func TestSummarize_NoHistoricalPatterns(t *testing.T) {
	repo := &mockIncidentRepo{
		incident: makeTestIncident(),
		entities: makeTestEntities(),
		timeline: makeTestTimeline(),
		byEntity: nil,
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(repo, nil, svc)
	result, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("Summarize failed: %v", err)
	}
	if len(result.SimilarIncidents) != 0 {
		t.Fatalf("expected 0 similar incidents, got %d", len(result.SimilarIncidents))
	}
}

// ==================== Rate Limit 测试 ====================

// TestRateLimit_Cooldown 同一事件在冷却期内被拒绝
func TestRateLimit_Cooldown(t *testing.T) {
	repo := &mockIncidentRepo{
		incident: makeTestIncident(),
		entities: makeTestEntities(),
		timeline: makeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(repo, nil, svc)
	e.cooldown = 2 * time.Second // 测试用短冷却

	// 第一次调用应成功
	_, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("first call should succeed: %v", err)
	}
	if svc.callCount.Load() != 1 {
		t.Fatalf("expected 1 LLM call, got %d", svc.callCount.Load())
	}

	// 立即再次调用同一事件应被 rate limit 拒绝
	_, err = e.Summarize(context.Background(), "inc-test-001")
	if err == nil {
		t.Fatal("second call should be rate limited")
	}
	if !errors.Is(err, ai.ErrCooldown) {
		t.Fatalf("expected rate limit error, got: %v", err)
	}
	if svc.callCount.Load() != 1 {
		t.Fatalf("LLM should not be called again, count=%d", svc.callCount.Load())
	}

	// 不同事件不受影响
	_, err = e.Summarize(context.Background(), "inc-test-002")
	if err == nil || !strings.Contains(err.Error(), "事件不存在") {
		// inc-test-002 不存在于 mock repo，但不应该被 rate limit 拒绝
		// 应该先通过 rate limit，然后在查数据阶段失败
		if errors.Is(err, ai.ErrCooldown) {
			t.Fatal("different incident should not be rate limited")
		}
	}
}

// TestRateLimit_CooldownExpired 冷却期过后可以再次调用
func TestRateLimit_CooldownExpired(t *testing.T) {
	repo := &mockIncidentRepo{
		incident: makeTestIncident(),
		entities: makeTestEntities(),
		timeline: makeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(repo, nil, svc)
	e.cooldown = 50 * time.Millisecond // 极短冷却

	// 第一次调用
	_, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}

	// 等待冷却期过
	time.Sleep(100 * time.Millisecond)

	// 第二次调用应成功
	_, err = e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("call after cooldown should succeed: %v", err)
	}
	if svc.callCount.Load() != 2 {
		t.Fatalf("expected 2 LLM calls, got %d", svc.callCount.Load())
	}
}

// ==================== 结果缓存测试 ====================

// TestCache_StableIncident 已稳定事件的结果被缓存
func TestCache_StableIncident(t *testing.T) {
	inc := makeTestIncident()
	inc.State = "stable" // 已完结

	repo := &mockIncidentRepo{
		incident: inc,
		entities: makeTestEntities(),
		timeline: makeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(repo, nil, svc)
	e.cooldown = 0 // 关闭 rate limit

	// 第一次调用 → LLM
	result1, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}
	if svc.callCount.Load() != 1 {
		t.Fatalf("expected 1 LLM call, got %d", svc.callCount.Load())
	}

	// 第二次调用 → 缓存命中，不调 LLM
	result2, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("second call failed: %v", err)
	}
	if svc.callCount.Load() != 1 {
		t.Fatalf("expected still 1 LLM call (cached), got %d", svc.callCount.Load())
	}

	// 缓存返回同一结果
	if result1 != result2 {
		t.Fatalf("cached result mismatch: %+v vs %+v", result1, result2)
	}
}

// TestCache_RecoveryIncident recovery 状态也被缓存
func TestCache_RecoveryIncident(t *testing.T) {
	inc := makeTestIncident()
	inc.State = "recovery"

	repo := &mockIncidentRepo{
		incident: inc,
		entities: makeTestEntities(),
		timeline: makeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(repo, nil, svc)
	e.cooldown = 0

	_, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}

	_, err = e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("second call failed: %v", err)
	}

	if svc.callCount.Load() != 1 {
		t.Fatalf("expected 1 LLM call for recovery state, got %d", svc.callCount.Load())
	}
}

// TestCache_ActiveIncident_NoCache 进行中的事件不缓存
func TestCache_ActiveIncident_NoCache(t *testing.T) {
	inc := makeTestIncident()
	inc.State = "incident" // 进行中

	repo := &mockIncidentRepo{
		incident: inc,
		entities: makeTestEntities(),
		timeline: makeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(repo, nil, svc)
	e.cooldown = 0 // 关闭 rate limit

	// 第一次调用
	_, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}

	// 第二次调用 → 不应命中缓存，应该再次调 LLM
	_, err = e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("second call failed: %v", err)
	}
	if svc.callCount.Load() != 2 {
		t.Fatalf("expected 2 LLM calls (no cache for active), got %d", svc.callCount.Load())
	}
}

// TestCache_WarningState_NoCache warning 状态不缓存
func TestCache_WarningState_NoCache(t *testing.T) {
	inc := makeTestIncident()
	inc.State = "warning"

	repo := &mockIncidentRepo{
		incident: inc,
		entities: makeTestEntities(),
		timeline: makeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(repo, nil, svc)
	e.cooldown = 0

	_, _ = e.Summarize(context.Background(), "inc-test-001")
	_, _ = e.Summarize(context.Background(), "inc-test-001")

	if svc.callCount.Load() != 2 {
		t.Fatalf("expected 2 LLM calls (no cache for warning), got %d", svc.callCount.Load())
	}
}

// TestCache_SkipsRateLimit 缓存命中时不受 rate limit 限制
func TestCache_SkipsRateLimit(t *testing.T) {
	inc := makeTestIncident()
	inc.State = "stable"

	repo := &mockIncidentRepo{
		incident: inc,
		entities: makeTestEntities(),
		timeline: makeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(repo, nil, svc)
	e.cooldown = 1 * time.Hour // 极长冷却期

	// 第一次调用
	_, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}

	// 立即第二次 → 缓存命中，不受 rate limit 限制
	_, err = e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatalf("cached call should not be rate limited: %v", err)
	}
	if svc.callCount.Load() != 1 {
		t.Fatalf("expected 1 LLM call, got %d", svc.callCount.Load())
	}
}

func (m *mockIncidentRepo) DeleteResolvedBefore(context.Context, time.Time) (int64, error) {
	return 0, nil
}
