package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func (m *memUsers) ListFederatedUserIDs(context.Context) (map[int64]bool, error) {
	return map[int64]bool{2: true}, nil
}

// 用户列表带最近登录时间（UTC，没登录过不返回）与「最后一个启用中的管理员」标记（删除、禁用、降级都会被拒绝）
func TestUserList_LastLoginAndLastActiveAdmin(t *testing.T) {
	users := lastAdminFixture()
	at := time.Date(2026, 11, 30, 9, 12, 0, 0, time.FixedZone("JST", 9*3600))
	users.users[2].LastLoginAt = &at
	rec := httptest.NewRecorder()
	NewUserHandler(users, users, nil).List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/user/list", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var resp struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	byName := map[string]map[string]any{}
	for _, u := range resp.Data {
		byName[u["username"].(string)] = u
	}
	if got := byName["viewer"]["lastLoginAt"]; got != "2026-11-30T00:12:00Z" {
		t.Errorf("lastLoginAt = %v, want UTC", got)
	}
	if _, ok := byName["ops-lead"]["lastLoginAt"]; ok {
		t.Errorf("没登录过不应返回 lastLoginAt")
	}
	if byName["ops-lead"]["lastActiveAdmin"] != true {
		t.Errorf("唯一启用中的管理员应标记 lastActiveAdmin")
	}
	if byName["admin"]["lastActiveAdmin"] != false || byName["viewer"]["lastActiveAdmin"] != false {
		t.Errorf("已禁用的管理员与非管理员不标记")
	}
}
