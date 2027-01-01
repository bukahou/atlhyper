package admin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 用户管理：改角色 / 状态 / 删除 / 解锁的响应与规格一致
func TestUserEndpoints_MatchSpec(t *testing.T) {
	r := newMemberRig(t)
	id := func(format string, id int64) string { return fmt.Sprintf(format, id) }
	cases := []struct {
		path   string
		handle http.HandlerFunc
		body   string
		status int
	}{
		{"/api/v2/user/update-role", r.UpdateRole, id(`{"userId":%d,"role":2}`, r.dana), 200},
		{"/api/v2/user/unlock", r.Unlock, id(`{"userId":%d}`, r.viewer), 200},
		{"/api/v2/user/unlock", r.Unlock, id(`{"userId":%d}`, r.dana), 409},
		{"/api/v2/user/end-logins", r.EndLogins, id(`{"userId":%d}`, r.dana), 200},
		{"/api/v2/user/end-logins", r.EndLogins, id(`{"userId":%d}`, r.ops), 409},
		{"/api/v2/user/end-logins", r.EndLogins, `{"userId":9999}`, 404},
		{"/api/v2/user/end-logins", r.EndLogins, `{}`, 400},
		{"/api/v2/user/update-status", r.UpdateStatus, id(`{"userId":%d,"status":0}`, r.dana), 200},
		{"/api/v2/user/delete", r.Delete, id(`{"userId":%d}`, r.dana), 200},
		{"/api/v2/user/delete", r.Delete, id(`{"userId":%d}`, r.viewer), 200},
		{"/api/v2/user/delete", r.Delete, id(`{"userId":%d}`, r.viewer), 404},
		{"/api/v2/user/update-role", r.UpdateRole, id(`{"userId":%d,"role":1}`, r.ops), 409},
		{"/api/v2/user/update-status", r.UpdateStatus, id(`{"userId":%d,"status":0}`, r.ops), 409},
		{"/api/v2/user/delete", r.Delete, id(`{"userId":%d}`, r.ops), 409},
		{"/api/v2/user/delete", r.Delete, `{}`, 400},
	}
	for _, c := range cases {
		rec := r.post(c.handle, c.body)
		if rec.Code != c.status {
			t.Errorf("%s %s：%d %s", c.path, c.body, rec.Code, rec.Body)
			continue
		}
		contract.AssertValid(t, http.MethodPost, c.path, c.status, rec.Body.Bytes())
	}
}

// 角色与状态必填：缺了不能当成 0（降成 Member / 禁用）去执行
func TestUserUpdates_RequireRoleAndStatus(t *testing.T) {
	r := newMemberRig(t)
	for name, call := range map[string]struct {
		handle http.HandlerFunc
		body   string
	}{
		"缺 role":    {r.UpdateRole, `{"userId":%d}`},
		"缺 status":  {r.UpdateStatus, `{"userId":%d}`},
		"role 越界":   {r.UpdateRole, `{"userId":%d,"role":4}`},
		"status 越界": {r.UpdateStatus, `{"userId":%d,"status":2}`},
	} {
		rec := r.post(call.handle, fmt.Sprintf(call.body, r.viewer))
		if u := r.user(t, r.viewer); rec.Code != http.StatusBadRequest || u.Role != middleware.RoleViewer || u.Status != 1 {
			t.Errorf("%s：%d，%+v", name, rec.Code, u)
		}
	}
	// 阳性对照：0 是有效值
	if rec := r.post(r.UpdateRole, fmt.Sprintf(`{"userId":%d,"role":0}`, r.viewer)); rec.Code != http.StatusOK || r.user(t, r.viewer).Role != 0 {
		t.Errorf("role = 0 应当生效：%d", rec.Code)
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
