package admin

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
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

// 建号：不填等级为 Viewer；0（Member）是有效值，⛔ 不当作没填；越界拒绝。交回设定码与能直接打开的地址，不许缓存
func TestUserHandler_Register(t *testing.T) {
	r := newMemberRig(t)
	for _, c := range []struct {
		body     string
		wantRole int
	}{
		{`{"username":"user-a"}`, middleware.RoleViewer},
		{`{"username":"user-b","role":0,"displayName":"B","email":"b@example.com"}`, middleware.RoleMember},
		{`{"username":"user-c","role":3}`, middleware.RoleAdmin},
	} {
		rec := r.post(r.Register, c.body)
		contract.AssertResponse(t, http.MethodPost, "/api/v2/user/register", http.StatusOK, rec.Body.Bytes())
		var body struct{ Data CreatedUser }
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != http.StatusOK || body.Data.SetupCode == nil || body.Data.SetupCode.Code == "" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s：%d %s %v", c.body, rec.Code, rec.Body, rec.Header())
		}
		if u := r.user(t, body.Data.UserID); u == nil || u.Role != c.wantRole || u.Status != 1 {
			t.Errorf("%s：建出来的 %+v", c.body, u)
		}
	}
	for body, want := range map[string][2]string{
		`{"username":"user-d","role":9}`:                 {"role", ""},
		`{"username":"ab"}`:                              {"username", "too_short"},
		`{"username":"` + longName + `"}`:                {"username", "too_long"},
		`{"username":"_ops"}`:                            {"username", "format"},
		`{"username":"Alice"}`:                           {"username", "format"},
		`{"username":"user-e","email":"not an address"}`: {"email", "format"},
	} {
		rec := r.post(r.Register, body)
		var got handler.FieldError
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != http.StatusBadRequest || got.Field != want[0] || got.Problem != want[1] {
			t.Errorf("%s：%d %s", body, rec.Code, rec.Body)
		}
		contract.AssertValid(t, http.MethodPost, "/api/v2/user/register", http.StatusBadRequest, rec.Body.Bytes())
	}
	// 重名看三种账号
	for _, name := range []string{"ops", "chatbot"} {
		wantCode(t, name, r.post(r.Register, `{"username":"`+name+`"}`), http.StatusConflict, handler.CodeUsernameTaken)
	}
}

const longName = "abcdefghijabcdefghijabcdefghijabc" // 33 个字符

// 要先确认是本人的：回 403 reauth_required（⛔ 不是 401，页面会当成登录失效把人登出），写着怎么确认
func TestUserHandler_ReauthRequired(t *testing.T) {
	r := newMemberRig(t)
	r.operator.AuthenticatedAt = r.operator.AuthenticatedAt.Add(-11 * 60e9)
	rec := r.post(r.Register, `{"username":"user-a"}`)
	contract.AssertValid(t, http.MethodPost, "/api/v2/user/register", http.StatusForbidden, rec.Body.Bytes())
	var body account.ReauthFailure
	if _ = json.Unmarshal(rec.Body.Bytes(), &body); rec.Code != http.StatusForbidden || body.Code != handler.CodeReauthRequired || body.Method != model.ReauthPassword {
		t.Errorf("本地管理员：%d %s", rec.Code, rec.Body)
	}
	r.operator.Kind, r.operator.Upstream = "social", "google"
	if _ = json.Unmarshal(r.post(r.IssueSetupCode, fmt.Sprintf(`{"userId":%d,"revokeNow":false}`, r.viewer)).Body.Bytes(), &body); body.Method != model.ReauthExternal || body.Provider != "google" {
		t.Errorf("经外部账号登录的管理员：%+v", body)
	}
	// 不用先确认的照常
	if rec := r.post(r.UpdateRole, fmt.Sprintf(`{"userId":%d,"role":2}`, r.viewer)); rec.Code != http.StatusOK {
		t.Errorf("给不到管理员的等级不用确认：%d %s", rec.Code, rec.Body)
	}
}

// 不能给谁发设定码：说得出为什么；列表里同一条规则（按钮显不显示照它）
func TestUserHandler_SetupCodeRefusalMatchesList(t *testing.T) {
	r := newMemberRig(t)
	second, off := r.local(t, "second", middleware.RoleAdmin), r.local(t, "former", middleware.RoleViewer)
	if rec := r.post(r.UpdateStatus, fmt.Sprintf(`{"userId":%d,"status":0}`, off)); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	rec := httptest.NewRecorder()
	r.List(rec, r.request(http.MethodGet, ""))
	contract.AssertValid(t, http.MethodGet, "/api/v2/user/list", http.StatusOK, rec.Body.Bytes())
	var listed userListResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &listed)
	can := map[int64]bool{}
	for _, u := range listed.Data {
		can[u.ID] = u.CanIssueSetupCode
	}
	for id, reason := range map[int64]model.MemberProtection{r.ops: model.ProtectedSelf, second: model.ProtectedAdmin, r.dana: model.ProtectedSocial, off: "", r.viewer: "ok"} {
		rec := r.post(r.IssueSetupCode, fmt.Sprintf(`{"userId":%d,"revokeNow":false}`, id))
		if (rec.Code == http.StatusOK) != can[id] {
			t.Errorf("账号 %d：列表说 %v，真的发时 %d %s", id, can[id], rec.Code, rec.Body)
		}
		var body account.ProtectedFailure
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		switch reason {
		case "ok":
			contract.AssertResponse(t, http.MethodPost, "/api/v2/user/setup-code", http.StatusOK, rec.Body.Bytes())
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("带着码的响应不许缓存：%v", rec.Header())
			}
		case "": // 停用的：内核说账号不可用
			wantCode(t, "停用的", rec, http.StatusForbidden, handler.CodeAccountDisabled)
		default:
			contract.AssertResponse(t, http.MethodPost, "/api/v2/user/setup-code", http.StatusConflict, rec.Body.Bytes())
			if body.Reason != reason {
				t.Errorf("账号 %d：%s，应为 %s", id, rec.Body, reason)
			}
		}
	}
	wantCode(t, "服务账号", r.post(r.IssueSetupCode, fmt.Sprintf(`{"userId":%d,"revokeNow":false}`, r.chatbot)), http.StatusNotFound, handler.CodeNotFound)
	if rec := r.post(r.IssueSetupCode, fmt.Sprintf(`{"userId":%d}`, r.viewer)); rec.Code != http.StatusBadRequest {
		t.Errorf("「忘了」还是「被盗」必须说清：%d", rec.Code)
	}
}
