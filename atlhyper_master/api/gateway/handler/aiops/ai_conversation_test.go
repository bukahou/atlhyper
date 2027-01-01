package aiops

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	aiPkg "AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/model"
)

// fakeConvAI 只实现会话读删；记录调用方传入的用户，模拟「会话属于用户 1」
type fakeConvAI struct {
	aiPkg.AIService
	gotUser int64
}

func (f *fakeConvAI) GetMessages(_ context.Context, userID, _ int64, _ aiPkg.PermissionCheck) ([]*aiPkg.Message, error) {
	f.gotUser = userID
	if userID != 1 {
		return nil, aiPkg.ErrConversationNotFound
	}
	return []*aiPkg.Message{}, nil
}

func (f *fakeConvAI) DeleteConversation(_ context.Context, userID, _ int64) error {
	f.gotUser = userID
	if userID != 1 {
		return aiPkg.ErrConversationNotFound
	}
	return nil
}

func serveConv(ai *fakeConvAI, method, path string, p middleware.Principal) int {
	req := httptest.NewRequest(method, path, nil)
	req = req.WithContext(middleware.WithPrincipal(req.Context(), p))
	rec := httptest.NewRecorder()
	h := NewAIHandler(ai, 0)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/ai/conversations/{id}/messages", h.ConversationMessages)
	mux.HandleFunc("DELETE /api/v2/ai/conversations/{id}", h.DeleteConversation)
	mux.ServeHTTP(rec, req)
	return rec.Code
}

// 别人的会话与不存在的会话同样 404；handler 把当前用户交给 service 判断归属
func TestConversationByID_ForeignConversationIs404(t *testing.T) {
	owner := middleware.Principal{UserID: 1, Level: middleware.RoleOperator}
	other := middleware.Principal{UserID: 2, Level: middleware.RoleOperator}
	cases := []struct {
		method, path string
		p            middleware.Principal
		want         int
	}{
		{http.MethodGet, "/api/v2/ai/conversations/10/messages", owner, http.StatusOK},
		{http.MethodGet, "/api/v2/ai/conversations/10/messages", other, http.StatusNotFound},
		{http.MethodDelete, "/api/v2/ai/conversations/10", owner, http.StatusOK},
		{http.MethodDelete, "/api/v2/ai/conversations/10", other, http.StatusNotFound},
	}
	for _, c := range cases {
		ai := &fakeConvAI{}
		if got := serveConv(ai, c.method, c.path, c.p); got != c.want {
			t.Errorf("user %d %s %s = %d, want %d", c.p.UserID, c.method, c.path, got, c.want)
		}
		if ai.gotUser != c.p.UserID {
			t.Errorf("service 收到的用户 = %d, want %d", ai.gotUser, c.p.UserID)
		}
	}
}

type messagesAI struct{ fakeConvAI }

func (m *messagesAI) GetMessages(context.Context, int64, int64, aiPkg.PermissionCheck) ([]*aiPkg.Message, error) {
	at := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)
	return []*aiPkg.Message{
		{ID: 1, ConversationID: 10, Role: "user", Content: "节点怎么样", CreatedAt: at},
		{ID: 2, ConversationID: 10, Role: "assistant", Content: "", ToolCalls: []aiPkg.MessageToolCall{{ToolCall: llm.ToolCall{ID: "c1", Name: "get_nodes", Params: "{}"}, Target: ""}}, CreatedAt: at},
		{ID: 3, ConversationID: 10, Role: "tool", ToolResult: &aiPkg.MessageToolResult{ToolResult: llm.ToolResult{CallID: "c1", Name: "get_nodes", Content: "4 个"}}, Figure: json.RawMessage(`{"kind":"series","series":{"metric":"node.memory","unit":"percent","entity":{"key":"_cluster/node/n1","kind":"node","namespace":"","name":"n1"},"points":[{"at":"2026-12-02T03:00:00Z","value":61.5}]}}`), CreatedAt: at},
		{ID: 5, ConversationID: 10, Role: "tool", ToolResult: &aiPkg.MessageToolResult{ToolResult: llm.ToolResult{CallID: "c2", Name: "query_cluster"},
			Withheld: &model.AIToolWithheld{Reason: model.AIToolWithheldSensitivity, Label: "container_logs"}}, CreatedAt: at},
		{ID: 4, ConversationID: 10, Role: "assistant", Content: "都正常", Refs: &model.ChatRefs{Refs: []model.ChatRef{{Kind: "node", Name: "n1", Metric: "node.memory", Points: []float64{}}},
			Actions: []model.ChatAction{{Code: model.ChatActionViewChain, Target: model.ChatActionTarget{Kind: "incident", Ref: "inc-1", Name: "shop/checkout", At: "2026-12-01T03:00:00Z"}}}}, CreatedAt: at},
	}, nil
}

// 对话的消息与删除：响应与规格一致
func TestConversationEndpoints_MatchSpec(t *testing.T) {
	owner := middleware.Principal{UserID: 1, Level: middleware.RoleOperator}
	h := NewAIHandler(&messagesAI{}, 0)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/ai/conversations/{id}/messages", h.ConversationMessages)
	mux.HandleFunc("DELETE /api/v2/ai/conversations/{id}", h.DeleteConversation)
	for _, c := range []struct{ method, target, pattern string }{
		{http.MethodGet, "/api/v2/ai/conversations/10/messages", "/api/v2/ai/conversations/{id}/messages"},
		{http.MethodDelete, "/api/v2/ai/conversations/10", "/api/v2/ai/conversations/{id}"},
	} {
		req := httptest.NewRequest(c.method, c.target, nil)
		req = req.WithContext(middleware.WithPrincipal(req.Context(), owner))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", c.target, rec.Code, rec.Body)
		}
		contract.AssertValid(t, c.method, c.pattern, rec.Code, rec.Body.Bytes())
	}
}
