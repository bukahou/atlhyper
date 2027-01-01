package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

type stubUserReader struct {
	users map[int64]*database.User
}

func (s *stubUserReader) GetUserByID(_ context.Context, id int64) (*database.User, error) {
	return s.users[id], nil
}

type stubOwnAccount struct{}

func (stubOwnAccount) OwnAccount(context.Context, *database.User) (localaccounts.OwnAccount, error) {
	return localaccounts.OwnAccount{CanRename: true, PasswordBy: localaccounts.ByMailCode}, nil
}

func callAuthMe(t *testing.T, p middleware.Principal, users map[int64]*database.User) AuthMeResponse {
	t.Helper()
	h := NewAuthMeHandler(&stubUserReader{users: users}, stubOwnAccount{})
	req := httptest.NewRequest(http.MethodGet, "/api/v2/auth/me", nil)
	rec := httptest.NewRecorder()
	h.Get(rec, req.WithContext(middleware.WithPrincipal(req.Context(), p)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d", rec.Code)
	}
	var body struct {
		Data AuthMeResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data
}

// 访客拿到 0 级权限列表，user 为 null —— 前端据此展示，与新成员完全一致。
func TestAuthMe_Guest(t *testing.T) {
	got := callAuthMe(t, middleware.Principal{Level: middleware.RoleMember}, nil)
	if got.User != nil || got.Level != middleware.RoleMember {
		t.Errorf("访客应为 user=null / level 0，得到 %+v", got)
	}
	if !slices.Contains(got.Permissions, string(middleware.PermClusterRead)) ||
		slices.Contains(got.Permissions, string(middleware.PermLogsRead)) {
		t.Errorf("访客权限不对：%v", got.Permissions)
	}
}

// 身份无效（如已禁用）时同样返回访客形态，前端据此清掉本地登录态。
func TestAuthMe_RejectedIdentityLooksLikeGuest(t *testing.T) {
	got := callAuthMe(t, middleware.Principal{Level: middleware.RoleMember, Rejected: "账号已被禁用"}, nil)
	if got.User != nil || got.Level != middleware.RoleMember {
		t.Errorf("得到 %+v", got)
	}
}

func TestAuthMe_LoggedIn(t *testing.T) {
	users := map[int64]*database.User{7: {ID: 7, Username: "alice", DisplayName: "Alice", Role: middleware.RoleViewer, Status: 1}}
	got := callAuthMe(t, middleware.Principal{UserID: 7, Name: "alice", Level: middleware.RoleViewer}, users)
	if got.User == nil || got.User.Name != "Alice" || got.User.Username != "alice" || got.User.DisplayName != "Alice" || got.User.Role != middleware.RoleViewer {
		t.Errorf("user 不对：%+v", got.User)
	}
	if got.Level != middleware.RoleViewer || !slices.Contains(got.Permissions, string(middleware.PermLogsRead)) {
		t.Errorf("Viewer 应含 logs.read，得到 %+v", got)
	}
}

type failingUserReader struct{}

func (failingUserReader) GetUserByID(context.Context, int64) (*database.User, error) {
	return nil, errors.New("db down")
}

// 登录用户与访客的响应与规格一致；读不到库时报错，不装成访客
func TestAuthMe_MatchesSpecAndFailsLoudly(t *testing.T) {
	users := map[int64]*database.User{7: {ID: 7, Username: "ops", DisplayName: "Ops", Email: "ops@example.com", Role: middleware.RoleOperator, Kind: database.UserKindSocial, Upstream: "google"}}
	for _, p := range []middleware.Principal{
		{UserID: 7, Name: "ops", Level: middleware.RoleOperator},
		{Level: middleware.RoleMember},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/auth/me", nil)
		rec := httptest.NewRecorder()
		NewAuthMeHandler(&stubUserReader{users: users}, stubOwnAccount{}).Get(rec, req.WithContext(middleware.WithPrincipal(req.Context(), p)))
		contract.AssertValid(t, http.MethodGet, "/api/v2/auth/me", rec.Code, rec.Body.Bytes())
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v2/auth/me", nil)
	rec := httptest.NewRecorder()
	NewAuthMeHandler(failingUserReader{}, stubOwnAccount{}).Get(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 7, Level: middleware.RoleOperator})))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("读库失败应 500，得到 %d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/auth/me", rec.Code, rec.Body.Bytes())
}
