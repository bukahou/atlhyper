package admin

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// 加成员：逐个回结果；填的不对时说得出是哪一项
func TestUserHandler_Add(t *testing.T) {
	r := newMemberRig(t)
	rec := r.post(r.Add, `{"emails":["Zhao@example.com","dana@example.com","nope"],"role":1}`)
	contract.AssertResponse(t, http.MethodPost, "/api/v2/user/add", http.StatusOK, rec.Body.Bytes())
	if want := `"data":[{"email":"zhao@example.com","result":"added"},{"email":"dana@example.com","result":"listed"},{"email":"nope","result":"invalid"}]`; rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	many, _ := json.Marshal(slices.Repeat([]string{"x@example.com"}, model.MaxMembersPerAdd+1))
	for body, want := range map[string][2]string{
		`{"emails":[],"role":1}`: {"emails", "required"}, `{"role":1}`: {"emails", "required"}, `{"emails":` + string(many) + `,"role":1}`: {"emails", "too_many"},
		`{"emails":["a@example.com"]}`: {"role", "range"}, `{"emails":["a@example.com"],"role":9}`: {"role", "range"},
	} {
		rec := r.post(r.Add, body)
		var got handler.FieldError
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != http.StatusBadRequest || got.Field != want[0] || got.Problem != want[1] {
			t.Errorf("%.60s：%d %s", body, rec.Code, rec.Body)
		}
		contract.AssertValid(t, http.MethodPost, "/api/v2/user/add", http.StatusBadRequest, rec.Body.Bytes())
	}
}

// 改邮箱：各种回答都与规格一致
func TestUserHandler_ChangeEmail(t *testing.T) {
	r := newMemberRig(t)
	second := r.local(t, "second", middleware.RoleAdmin)
	const path = "/api/v2/user/change-email"
	change := func(id int64, email string) *httptest.ResponseRecorder {
		return r.post(r.ChangeEmail, fmt.Sprintf(`{"userId":%d,"email":%q}`, id, email))
	}
	for what, c := range map[string]struct {
		id     int64
		email  string
		status int
		code   handler.ViewErrorCode
	}{
		"不是邮箱": {r.dana, "nope", 400, handler.CodeInvalidParams}, "自己": {r.ops, "o@example.com", 409, handler.CodeMemberProtected},
		"管理员": {second, "s@example.com", 409, handler.CodeMemberProtected}, "别人在用": {r.viewer, "DANA@example.com", 409, handler.CodeEmailTaken}, "没有这个人": {999, "x@example.com", 404, handler.CodeNotFound},
	} {
		rec := change(c.id, c.email)
		wantCode(t, what, rec, c.status, c.code)
		contract.AssertValid(t, http.MethodPost, path, c.status, rec.Body.Bytes())
	}
	rec := change(r.dana, "Dana@new.example")
	contract.AssertResponse(t, http.MethodPost, path, http.StatusOK, rec.Body.Bytes())
	if u := r.user(t, r.dana); rec.Code != http.StatusOK || u.Email != "dana@new.example" || u.RegisteredAt != nil || u.Role != middleware.RoleViewer {
		t.Errorf("%d %s %+v", rec.Code, rec.Body, u)
	}
}

// 列表说能做的真的做得了，没说的真的被拒：照着每个人、每件事各做一次（每次都从新的库开始）
func TestUserList_ActionsMatchWhatIsAllowed(t *testing.T) {
	people := map[string]func(t *testing.T, r *memberRig) int64{
		"自己":       func(_ *testing.T, r *memberRig) int64 { return r.ops },
		"用密码登录的":   func(_ *testing.T, r *memberRig) int64 { return r.viewer },
		"用外部账号登录的": func(_ *testing.T, r *memberRig) int64 { return r.dana },
		"还没注册的":    func(t *testing.T, r *memberRig) int64 { return membershiptest.Listed(t, r.db, "new@example.com", 1) },
		"还没注册的管理员": func(t *testing.T, r *memberRig) int64 { return membershiptest.Listed(t, r.db, "new@example.com", 3) },
		"另一个管理员":   func(t *testing.T, r *memberRig) int64 { return r.usableAdmin(t) },
		"没有邮箱的":    func(t *testing.T, r *memberRig) int64 { return r.local(t, "old", 1) },
		"停用着、注册过的": func(t *testing.T, r *memberRig) int64 { return r.off(t, r.dana) },
		"停用着、还没注册的": func(t *testing.T, r *memberRig) int64 {
			return r.off(t, membershiptest.Listed(t, r.db, "new@example.com", 1))
		},
		"锁住了的": func(t *testing.T, r *memberRig) int64 {
			for range r.accounts.Rules().LockThreshold {
				_, _ = r.accounts.SignIn(t.Context(), "viewer", "wrong", localaccounts.Client{})
			}
			return r.viewer
		},
	}
	want := map[string]string{
		"自己": "", "用密码登录的": "change_role disable change_email end_logins delete", "用外部账号登录的": "change_role disable change_email reregister end_logins delete",
		"还没注册的": "change_role disable change_email delete setup_code", "还没注册的管理员": "change_role disable delete setup_code", "另一个管理员": "change_role disable end_logins delete",
		"没有邮箱的": "change_role disable change_email end_logins delete", "停用着、注册过的": "change_role enable change_email reregister delete", "停用着、还没注册的": "change_role enable change_email delete",
		"锁住了的": "change_role disable change_email end_logins unlock delete",
	}
	for who, make := range people {
		t.Run(who, func(t *testing.T) {
			r := newMemberRig(t)
			id := make(t, r)
			u := r.user(t, id)
			email := u.Email
			if email == "" {
				email = "first@example.com"
			}
			row := r.row(t, id)
			var listed []string
			for _, a := range row.Actions {
				listed = append(listed, string(a))
			}
			if got := strings.Join(listed, " "); got != want[who] {
				t.Errorf("列表写着 %q，应为 %q", got, want[who])
			}
			// 页面上点了会怎样；列表里没有而做起来也没有坏处的（再启用一次、再退出一次、没锁的解锁）不比
			for action, call := range map[model.MemberAction]func(r *memberRig, id int64) *httptest.ResponseRecorder{
				model.MemberChangeRole: func(r *memberRig, id int64) *httptest.ResponseRecorder {
					return r.post(r.UpdateRole, fmt.Sprintf(`{"userId":%d,"role":2}`, id))
				},
				model.MemberDisable: func(r *memberRig, id int64) *httptest.ResponseRecorder {
					return r.post(r.UpdateStatus, fmt.Sprintf(`{"userId":%d,"status":0}`, id))
				},
				model.MemberChangeEmail: func(r *memberRig, id int64) *httptest.ResponseRecorder {
					return r.post(r.ChangeEmail, fmt.Sprintf(`{"userId":%d,"email":"next@example.com"}`, id))
				},
				model.MemberDelete: func(r *memberRig, id int64) *httptest.ResponseRecorder {
					return r.post(r.Delete, fmt.Sprintf(`{"userId":%d}`, id))
				},
				model.MemberSetupCode: func(r *memberRig, id int64) *httptest.ResponseRecorder {
					return r.post(r.IssueSetupCode, fmt.Sprintf(`{"userId":%d}`, id))
				},
			} {
				if action == model.MemberDisable && row.Status == 0 {
					continue
				}
				can, on, target := slices.Contains(row.Actions, action), r, id
				if can { // 做得了的会把他改掉：各用一个新的库
					on = newMemberRig(t)
					target = make(t, on)
				}
				if rec := call(on, target); (rec.Code == http.StatusOK) != can {
					t.Errorf("%s：列表说 %v，真的做时 %d %s", action, can, rec.Code, rec.Body)
				}
			}
			for action, call := range map[model.MemberAction]func() *httptest.ResponseRecorder{
				model.MemberEnable: func() *httptest.ResponseRecorder {
					return r.post(r.UpdateStatus, fmt.Sprintf(`{"userId":%d,"status":1}`, id))
				},
				model.MemberEndLogins: func() *httptest.ResponseRecorder { return r.post(r.EndLogins, fmt.Sprintf(`{"userId":%d}`, id)) },
				model.MemberUnlock:    func() *httptest.ResponseRecorder { return r.post(r.Unlock, fmt.Sprintf(`{"userId":%d}`, id)) },
				model.MemberReregister: func() *httptest.ResponseRecorder {
					return r.post(r.ChangeEmail, fmt.Sprintf(`{"userId":%d,"email":%q}`, id, email))
				},
			} {
				if rec := call(); slices.Contains(row.Actions, action) && rec.Code != http.StatusOK {
					t.Errorf("%s：列表说能做，真的做时 %d %s", action, rec.Code, rec.Body)
				}
			}
		})
	}
}

func (r *memberRig) usableAdmin(t *testing.T) int64 {
	t.Helper()
	id := r.local(t, "second", middleware.RoleAdmin)
	localaccountstest.MarkPasswordSet(t, r.db, id)
	return id
}

func (r *memberRig) off(t *testing.T, id int64) int64 {
	t.Helper()
	if err := r.db.User.ChangeStatus(t.Context(), id, 0); err != nil {
		t.Fatal(err)
	}
	return id
}

func (r *memberRig) row(t *testing.T, id int64) UserDTO {
	t.Helper()
	rec := httptest.NewRecorder()
	r.List(rec, r.request(http.MethodGet, ""))
	contract.AssertValid(t, http.MethodGet, "/api/v2/user/list", http.StatusOK, rec.Body.Bytes())
	var listed userListResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &listed)
	if listed.MaxPerAdd != model.MaxMembersPerAdd || listed.DefaultRole != 1 || !slices.Equal(listed.AssignableRoles, []int{1, 2, 3}) {
		t.Errorf("加成员要的几个数：%+v", listed)
	}
	for _, row := range listed.Data {
		if row.ID == id {
			return row
		}
	}
	t.Fatalf("列表里没有编号 %d", id)
	return UserDTO{}
}

// 设定码：带着码的响应不许缓存；不能给的说得出为什么
func TestUserHandler_SetupCode(t *testing.T) {
	r := newMemberRig(t)
	const path = "/api/v2/user/setup-code"
	rec := r.post(r.IssueSetupCode, fmt.Sprintf(`{"userId":%d}`, membershiptest.Listed(t, r.db, "new@example.com", 1)))
	contract.AssertResponse(t, http.MethodPost, path, http.StatusOK, rec.Body.Bytes())
	if rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Body.String(), `"username":"new@example.com"`) {
		t.Errorf("%v %s", rec.Header(), rec.Body)
	}
	for id, reason := range map[int64]model.MemberProtection{r.ops: model.ProtectedSelf, r.viewer: model.ProtectedRegistered, r.dana: model.ProtectedSocial} {
		rec := r.post(r.IssueSetupCode, fmt.Sprintf(`{"userId":%d}`, id))
		contract.AssertResponse(t, http.MethodPost, path, http.StatusConflict, rec.Body.Bytes())
		var body account.ProtectedFailure
		if _ = json.Unmarshal(rec.Body.Bytes(), &body); body.Reason != reason {
			t.Errorf("编号 %d：%s，应为 %s", id, rec.Body, reason)
		}
	}
	off := r.off(t, membershiptest.Listed(t, r.db, "off@example.com", 1))
	wantCode(t, "停用的", r.post(r.IssueSetupCode, fmt.Sprintf(`{"userId":%d}`, off)), http.StatusForbidden, handler.CodeAccountDisabled)
}

// 审计的对象只写真的加上了的，照名单上的写法；一个都没加上的记成没做成，写明为什么，对象是想加的那几个
func TestUserHandler_AddAudited(t *testing.T) {
	r := newMemberRig(t)
	audits := middleware.NewAuditRecorder(r.db.Audit, "")
	add := audits.Record(middleware.AuditConfig{Action: "create", Resource: "user"})(r.Add)
	for _, c := range []struct {
		emails, target, reason string
		success                bool
	}{
		{`"Zhao@Example.com","not an address"`, "zhao@example.com", "", true},
		{`"nope","Qian@example.com","dana@example.com","Sun@example.com"`, "qian@example.com +1", "", true},
		{`"DANA@example.com"`, "dana@example.com", "member_listed", false},
		{`"nope","dana@example.com"`, "nope +1", "member_listed", false},
		{`"nope"`, "nope", "member_email_invalid", false},
	} {
		if rec := r.post(add, `{"emails":[`+c.emails+`],"role":1}`); rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", c.emails, rec.Code, rec.Body)
		}
		if err := audits.Drain(t.Context()); err != nil {
			t.Fatal(err)
		}
		rows, err := r.db.Audit.List(t.Context(), database.AuditQueryOpts{Limit: 100})
		if err != nil || len(rows) == 0 {
			t.Fatalf("%s：%+v %v", c.emails, rows, err)
		}
		last := slices.MaxFunc(rows, func(a, b *database.AuditLog) int { return cmp.Compare(a.ID, b.ID) })
		if got := last; got.Target.Name != c.target || got.Success != c.success || got.ErrorMessage != c.reason {
			t.Errorf("%s：对象 %q、成功 %v、原因 %q；应为 %q、%v、%q", c.emails, got.Target.Name, got.Success, got.ErrorMessage, c.target, c.success, c.reason)
		}
	}
}
