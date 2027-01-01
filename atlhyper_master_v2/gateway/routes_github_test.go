package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

// 没配 GitHub App 时连接状态接口照常在，明说「没配置」（不是 404，页面才分得清没配置和取失败）；其余 GitHub 接口不登记
func TestRoutes_GitHubNotConfigured(t *testing.T) {
	_, _, svc := testRouterWithStub(t) // 借用它设好的用户
	h := NewRouter(svc, &database.DB{Audit: stubAudit{}}, stubAI{}, nil, nil, stubSessions{svc: svc}).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/github/connection", nil)
	req.Header.Set("Authorization", testBearer(4))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data["configured"] != false || resp.Data["connected"] != false {
		t.Errorf("data = %v, want configured=false connected=false", resp.Data)
	}
	if got := call(t, h, "GET", "/api/github/connection", 0); got != http.StatusUnauthorized && got != http.StatusOK {
		t.Errorf("访客读连接状态 = %d（权限与配置了时相同）", got)
	}
	if got := call(t, h, "GET", "/api/github/repos", 4); got != http.StatusNotFound {
		t.Errorf("没配置时仓库接口 = %d, want 404", got)
	}
}

// 配置了时连接状态带 configured=true
func TestRoutes_GitHubConfiguredFlag(t *testing.T) {
	h := testRouter(t)
	req := httptest.NewRequest(http.MethodGet, "/api/github/connection", nil)
	req.Header.Set("Authorization", testBearer(4))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Data["configured"] != true {
		t.Errorf("data = %v, want configured=true", resp.Data)
	}
}

func (s *stubRouterSvc) GetGitHubInstallation(context.Context) (*database.GitHubInstallation, error) {
	return nil, nil
}
