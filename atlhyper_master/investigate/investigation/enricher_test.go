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
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// ==================== Mock 实现 ====================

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
	if _, err := req.Finish.Call(ctx, "", casefiletest.AllowAll, []byte(m.completeResponse)); err != nil {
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

func newMockAIService(response string) *mockAIService {
	return &mockAIService{completeResponse: response}
}

func newMockAIServiceErr(err error) *mockAIService {
	return &mockAIService{completeErr: err}
}

// ==================== 测试 ====================

// TestSummarize_NormalIncident 正常事件的 AI 摘要
func TestSummarize_NormalIncident(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{
		Incident: casefiletest.MakeTestIncident(),
		Entities: casefiletest.MakeTestEntities(),
		Timeline: casefiletest.MakeTestTimeline(),
		ByEntity: []*database.AIOpsIncident{
			{ID: "inc-old-001", RootCause: "node/worker-3", StartedAt: time.Now().Add(-7 * 24 * time.Hour), DurationS: 2700},
		},
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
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
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, newMockAIService("这是一个关于内存压力的事件分析结果。"))
	if got, err := e.Summarize(context.Background(), "inc-test-001"); !errors.Is(err, ai.ErrNoReport) || got != nil {
		t.Fatalf("要 ErrNoReport：%+v %v", got, err)
	}
}

// TestSummarize_LLMUnavailable LLM 不可用时返回错误
func TestSummarize_LLMUnavailable(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{
		Incident: casefiletest.MakeTestIncident(),
		Entities: casefiletest.MakeTestEntities(),
		Timeline: casefiletest.MakeTestTimeline(),
	}

	svc := newMockAIServiceErr(fmt.Errorf("LLM 连接超时"))
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
	_, err := e.Summarize(context.Background(), "inc-test-001")
	if err == nil {
		t.Fatal("expected error when LLM unavailable")
	}
}

// TestSummarize_IncidentNotFound 事件不存在
func TestSummarize_IncidentNotFound(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: nil}
	svc := newMockAIService("")
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
	_, err := e.Summarize(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent incident")
	}
}

// TestSummarize_NoHistoricalPatterns 无历史相似事件
func TestSummarize_NoHistoricalPatterns(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{
		Incident: casefiletest.MakeTestIncident(),
		Entities: casefiletest.MakeTestEntities(),
		Timeline: casefiletest.MakeTestTimeline(),
		ByEntity: nil,
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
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
	repo := &casefiletest.MockIncidentRepo{
		Incident: casefiletest.MakeTestIncident(),
		Entities: casefiletest.MakeTestEntities(),
		Timeline: casefiletest.MakeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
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
	repo := &casefiletest.MockIncidentRepo{
		Incident: casefiletest.MakeTestIncident(),
		Entities: casefiletest.MakeTestEntities(),
		Timeline: casefiletest.MakeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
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
	inc := casefiletest.MakeTestIncident()
	inc.State = "stable" // 已完结

	repo := &casefiletest.MockIncidentRepo{
		Incident: inc,
		Entities: casefiletest.MakeTestEntities(),
		Timeline: casefiletest.MakeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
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
	inc := casefiletest.MakeTestIncident()
	inc.State = "recovery"

	repo := &casefiletest.MockIncidentRepo{
		Incident: inc,
		Entities: casefiletest.MakeTestEntities(),
		Timeline: casefiletest.MakeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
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
	inc := casefiletest.MakeTestIncident()
	inc.State = "incident" // 进行中

	repo := &casefiletest.MockIncidentRepo{
		Incident: inc,
		Entities: casefiletest.MakeTestEntities(),
		Timeline: casefiletest.MakeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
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
	inc := casefiletest.MakeTestIncident()
	inc.State = "warning"

	repo := &casefiletest.MockIncidentRepo{
		Incident: inc,
		Entities: casefiletest.MakeTestEntities(),
		Timeline: casefiletest.MakeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
	e.cooldown = 0

	_, _ = e.Summarize(context.Background(), "inc-test-001")
	_, _ = e.Summarize(context.Background(), "inc-test-001")

	if svc.callCount.Load() != 2 {
		t.Fatalf("expected 2 LLM calls (no cache for warning), got %d", svc.callCount.Load())
	}
}

// TestCache_SkipsRateLimit 缓存命中时不受 rate limit 限制
func TestCache_SkipsRateLimit(t *testing.T) {
	inc := casefiletest.MakeTestIncident()
	inc.State = "stable"

	repo := &casefiletest.MockIncidentRepo{
		Incident: inc,
		Entities: casefiletest.MakeTestEntities(),
		Timeline: casefiletest.MakeTestTimeline(),
	}

	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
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
