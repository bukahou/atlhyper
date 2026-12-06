package aiops

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	aiPkg "AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

type convListAI struct {
	aiPkg.AIService
}

func sampleConversation(clusterID, title string) *aiPkg.Conversation {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return &aiPkg.Conversation{ID: 1, UserID: 1, ClusterID: clusterID, Title: title, MessageCount: 2,
		TotalInputTokens: 100, TotalOutputTokens: 50, TotalToolCalls: 1, CreatedAt: at, UpdatedAt: at}
}

func (convListAI) GetConversations(context.Context, int64, int, int) ([]*aiPkg.Conversation, error) {
	return []*aiPkg.Conversation{sampleConversation("c1", "排查")}, nil
}
func (convListAI) CreateConversation(_ context.Context, _ int64, clusterID, title string) (*aiPkg.Conversation, error) {
	return sampleConversation(clusterID, title), nil
}

// 对话列表、新建对话、发起深度分析的响应与规格一致
func TestAIConversationsAndAnalyze_MatchSpec(t *testing.T) {
	h := NewAIHandler(convListAI{}, 180*24*time.Hour)
	serve := func(handle http.HandlerFunc, method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v2/ai/conversations", strings.NewReader(body))
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleViewer}))
		rec := httptest.NewRecorder()
		handle(rec, req)
		return rec
	}
	rec := serve(h.Conversations, http.MethodGet, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/ai/conversations", rec.Code, rec.Body.Bytes())

	rec = serve(h.Conversations, http.MethodPost, `{"clusterId":"c1","title":"排查"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/ai/conversations", rec.Code, rec.Body.Bytes())

	rec = serve(h.Conversations, http.MethodPost, `{"title":"排查"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("缺 clusterId：%d", rec.Code)
	}
	contract.AssertValid(t, http.MethodPost, "/api/v2/ai/conversations", rec.Code, rec.Body.Bytes())

	trig := newTriggerHandler(&fakeTrigger{running: map[string]bool{}, jobs: map[string]enricher.AnalysisJob{}})
	for _, want := range []bool{false, true} {
		rec := httptest.NewRecorder()
		trig.AnalyzeHandler(rec, httptest.NewRequest(http.MethodPost, "/api/v2/aiops/ai/analyze", strings.NewReader(`{"incidentId":"inc-1"}`)))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), map[bool]string{false: `"alreadyRunning":false`, true: `"alreadyRunning":true`}[want]) {
			t.Fatalf("analyze：%d %s", rec.Code, rec.Body)
		}
		contract.AssertResponse(t, http.MethodPost, "/api/v2/aiops/ai/analyze", rec.Code, rec.Body.Bytes())
	}

	rec = httptest.NewRecorder()
	NewAIOpsAIHandler(nil).AnalyzeHandler(rec, httptest.NewRequest(http.MethodPost, "/api/v2/aiops/ai/analyze", strings.NewReader(`{"incidentId":"inc-1"}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("没启用：%d", rec.Code)
	}
	contract.AssertValid(t, http.MethodPost, "/api/v2/aiops/ai/analyze", rec.Code, rec.Body.Bytes())
}

// 对话列表随带「几天没再提问的对话会自动删除」（取保留期的实际值，不足一天按一天；设成不清理时为 0，页面不写那一行）
func TestConversationList_RetentionDays(t *testing.T) {
	for retention, want := range map[time.Duration]int{180 * 24 * time.Hour: 180, 36 * time.Hour: 2, 0: 0, -time.Hour: 0} {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/ai/conversations", nil)
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: middleware.RoleViewer}))
		rec := httptest.NewRecorder()
		NewAIHandler(convListAI{}, retention).Conversations(rec, req)
		var body struct {
			Conversations []map[string]any `json:"conversations"`
			RetentionDays int              `json:"retentionDays"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%v：%d %s", retention, rec.Code, rec.Body)
		}
		if body.RetentionDays != want || len(body.Conversations) != 1 {
			t.Errorf("%v：%+v", retention, body)
		}
		contract.AssertResponse(t, http.MethodGet, "/api/v2/ai/conversations", rec.Code, rec.Body.Bytes())
	}
}
