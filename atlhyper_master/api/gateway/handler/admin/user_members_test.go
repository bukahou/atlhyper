package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/handler/account"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master/shared/model"
)

// 唯一进得来的管理员：不能删除、停用、降级；另外还有进得来的时可以
func TestUserHandler_LastActiveAdminProtected(t *testing.T) {
	r := newMemberRig(t)
	other := r.local(t, "second", middleware.RoleAdmin)
	r.operator.UserID = other // 由另一个管理员动手（对自己另有一条规则）
	wantCode(t, "另一个还没设密码", r.post(r.UpdateStatus, fmt.Sprintf(`{"userId":%d,"status":0}`, r.ops)), http.StatusConflict, handler.CodeLastAdmin)
	localaccountstest.MarkPasswordSet(t, r.db, other)
	if rec := r.post(r.UpdateStatus, fmt.Sprintf(`{"userId":%d,"status":0}`, r.ops)); rec.Code != http.StatusOK {
		t.Fatalf("还有别的管理员时能停用：%d %s", rec.Code, rec.Body)
	}
	r.operator.UserID = r.ops
	for name, call := range map[string]func() *httptest.ResponseRecorder{
		"删除": func() *httptest.ResponseRecorder { return r.post(r.Delete, fmt.Sprintf(`{"userId":%d}`, other)) },
		"停用": func() *httptest.ResponseRecorder {
			return r.post(r.UpdateStatus, fmt.Sprintf(`{"userId":%d,"status":0}`, other))
		},
		"降级": func() *httptest.ResponseRecorder {
			return r.post(r.UpdateRole, fmt.Sprintf(`{"userId":%d,"role":2}`, other))
		},
	} {
		rec := call()
		wantCode(t, name, rec, http.StatusConflict, handler.CodeLastAdmin)
		if u := r.user(t, other); u == nil || u.Role != middleware.RoleAdmin || u.Status != 1 {
			t.Errorf("%s：什么都不该改：%+v", name, u)
		}
	}
}

func wantCode(t *testing.T, name string, rec *httptest.ResponseRecorder, status int, code handler.ViewErrorCode) {
	t.Helper()
	var body handler.ViewError
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != status || body.Code != code {
		t.Errorf("%s：%d %s，应为 %d %s", name, rec.Code, rec.Body, status, code)
	}
}

// 不能停用、删除自己
func TestUserHandler_NotYourself(t *testing.T) {
	r := newMemberRig(t)
	r.local(t, "second", middleware.RoleAdmin)
	wantCode(t, "停用自己", r.post(r.UpdateStatus, fmt.Sprintf(`{"userId":%d,"status":0}`, r.ops)), http.StatusConflict, handler.CodeMemberProtected)
	wantCode(t, "删除自己", r.post(r.Delete, fmt.Sprintf(`{"userId":%d}`, r.ops)), http.StatusConflict, handler.CodeMemberProtected)
}

// 要先确认是本人的：回 403 reauth_required（⛔ 不是 401，页面会当成登录失效把人登出），写着怎么确认
func TestUserHandler_ReauthRequired(t *testing.T) {
	r := newMemberRig(t)
	r.operator.AuthenticatedAt = r.operator.AuthenticatedAt.Add(-11 * 60e9)
	rec := r.post(r.Add, `{"emails":["a@example.com"],"role":3}`)
	contract.AssertValid(t, http.MethodPost, "/api/v2/user/add", http.StatusForbidden, rec.Body.Bytes())
	var body account.ReauthFailure
	if _ = json.Unmarshal(rec.Body.Bytes(), &body); rec.Code != http.StatusForbidden || body.Code != handler.CodeReauthRequired || body.Method != model.ReauthPassword {
		t.Errorf("本地管理员：%d %s", rec.Code, rec.Body)
	}
	r.operator.Kind, r.operator.Upstream = "social", "google"
	if _ = json.Unmarshal(r.post(r.ChangeEmail, fmt.Sprintf(`{"userId":%d,"email":"v@example.com"}`, r.viewer)).Body.Bytes(), &body); body.Method != model.ReauthExternal || body.Provider != "google" {
		t.Errorf("经外部账号登录的管理员：%+v", body)
	}
	// 不用先确认的照常
	if rec := r.post(r.UpdateRole, fmt.Sprintf(`{"userId":%d,"role":2}`, r.viewer)); rec.Code != http.StatusOK {
		t.Errorf("给不到管理员的等级不用确认：%d %s", rec.Code, rec.Body)
	}
}
