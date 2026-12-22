package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// 用户管理：列表与改角色 / 状态 / 删除的响应与规格一致
func TestUserEndpoints_MatchSpec(t *testing.T) {
	users := lastAdminFixture()
	at := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	users.users[2].LastLoginAt = &at
	h := NewUserHandler(users, users, nil)

	rec := httptest.NewRecorder()
	h.List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/user/list", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/user/list", http.StatusOK, rec.Body.Bytes())

	cases := []struct {
		path   string
		handle http.HandlerFunc
		body   string
		status int
	}{
		{"/api/v2/user/update-role", h.UpdateRole, `{"userId":2,"role":2}`, 200},
		{"/api/v2/user/update-status", h.UpdateStatus, `{"userId":2,"status":0}`, 200},
		{"/api/v2/user/delete", h.Delete, `{"userId":2}`, 200},
		{"/api/v2/user/update-role", h.UpdateRole, `{"userId":1,"role":1}`, 409},
		{"/api/v2/user/update-status", h.UpdateStatus, `{"userId":99,"status":0}`, 400},
		{"/api/v2/user/delete", h.Delete, `{"userId":99}`, 400},
	}
	for _, c := range cases {
		rec := post(c.handle, c.body)
		if rec.Code != c.status {
			t.Errorf("%s %s：%d %s", c.path, c.body, rec.Code, rec.Body)
			continue
		}
		contract.AssertValid(t, http.MethodPost, c.path, c.status, rec.Body.Bytes())
	}
}

// 角色与状态必填：缺了不能当成 0（降成 Member / 禁用）去执行
func TestUserUpdates_RequireRoleAndStatus(t *testing.T) {
	cases := []struct {
		name string
		call func(h *UserHandler) *httptest.ResponseRecorder
	}{
		{"缺 role", func(h *UserHandler) *httptest.ResponseRecorder { return post(h.UpdateRole, `{"userId":2}`) }},
		{"缺 status", func(h *UserHandler) *httptest.ResponseRecorder { return post(h.UpdateStatus, `{"userId":2}`) }},
		{"role 越界", func(h *UserHandler) *httptest.ResponseRecorder { return post(h.UpdateRole, `{"userId":2,"role":4}`) }},
		{"status 越界", func(h *UserHandler) *httptest.ResponseRecorder {
			return post(h.UpdateStatus, `{"userId":2,"status":2}`)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			users := lastAdminFixture()
			rec := c.call(NewUserHandler(users, users, nil))
			if rec.Code != http.StatusBadRequest || len(users.updated) != 0 {
				t.Errorf("status = %d updated=%d, want 400 且什么都没改", rec.Code, len(users.updated))
			}
		})
	}

	users := lastAdminFixture()
	if rec := post(NewUserHandler(users, users, nil).UpdateRole, `{"userId":2,"role":0}`); rec.Code != http.StatusOK ||
		len(users.updated) != 1 || users.updated[0].Role != 0 {
		t.Errorf("明确给 0（Member）要照改：%d updated=%v", rec.Code, users.updated)
	}
}

// 集群登记：列表、登记、改资料、签发令牌、删除登记的响应与规格一致
func TestClusterRegistryEndpoints_MatchSpec(t *testing.T) {
	nodes, pods, protocol := 4, 170, 1
	svc := &stubClusterRegistrySvc{items: []model.ClusterRegistryItem{
		{ClusterID: "c1", Name: "生产", Description: "主集群", Registered: true, TokenIssued: true, TokenPrefix: "atlk_pla",
			TokenIssuedAt: "2026-11-14T10:00:00Z", Status: "online", LastSeen: "2026-11-14T10:05:00Z",
			AgentVersion: "v1", Authenticated: true, NodeCount: &nodes, PodCount: &pods,
			AgentProtocolVersion: &protocol, AgentProtocolRejection: &model.AgentProtocolRejection{
				Code: "agent_protocol_too_old", AgentVersion: 1, MinVersion: 2, MasterVersion: 2, At: "2026-11-14T10:06:00Z"}},
	}}
	h := newClusterRegistryHandlerForTest(svc)
	cases := []struct {
		method, path string
		handle       http.HandlerFunc
		body, id     string
		status       int
	}{
		{http.MethodGet, "/api/v2/admin/clusters", h.List, "", "", 200},
		{http.MethodPost, "/api/v2/admin/clusters", h.Register, `{"clusterId":"c2","name":"测试","description":""}`, "", 201},
		{http.MethodPut, "/api/v2/admin/clusters/{clusterId}", h.UpdateProfile, `{"name":"生产","description":"改过"}`, "c1", 200},
		{http.MethodPost, "/api/v2/admin/clusters/{clusterId}/token", h.IssueToken, "", "c1", 200},
		{http.MethodDelete, "/api/v2/admin/clusters/{clusterId}", h.Unregister, "", "c1", 200},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		c.handle(rec, clusterRegistryRequest(c.method, c.body, c.id))
		if rec.Code != c.status {
			t.Errorf("%s %s：%d %s", c.method, c.path, rec.Code, rec.Body)
			continue
		}
		contract.AssertValid(t, c.method, c.path, c.status, rec.Body.Bytes())
	}
	rec := httptest.NewRecorder()
	h.List(rec, clusterRegistryRequest(http.MethodGet, "", ""))
	contract.AssertResponse(t, http.MethodGet, "/api/v2/admin/clusters", http.StatusOK, rec.Body.Bytes())

	svc.opsErr = database.ErrClusterNotFound
	rec = httptest.NewRecorder()
	h.IssueToken(rec, clusterRegistryRequest(http.MethodPost, "", "c9"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("未登记：%d", rec.Code)
	}
	contract.AssertValid(t, http.MethodPost, "/api/v2/admin/clusters/{clusterId}/token", http.StatusNotFound, rec.Body.Bytes())
}
