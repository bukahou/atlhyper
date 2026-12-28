package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
)

// 每一种回答都与规格一致：列表、批准、拒绝、删除、加进名单、去掉，与没让做的几种
func TestApplicants_MatchSpec(t *testing.T) {
	r := newMemberRig(t)
	ctx := context.Background()
	h := NewApplicantHandler(r.svc, r.svc)
	apply := func(name string, verified bool) int64 {
		u := &database.SocialUser{InternalID: "k-" + name, Upstream: "google", SocialProfile: database.SocialProfile{DisplayName: name, Email: name + "@example.com", EmailVerified: verified}}
		if _, err := r.db.SocialAccount.CreateApplicant(ctx, u, &database.SocialIdentity{Issuer: "https://id.example.com", Subject: name}); err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	alice, bob := apply("Alice", true), apply("Bob", false)
	stale := r.operator
	stale.AuthenticatedAt = time.Now().Add(-time.Hour)
	call := func(what, method, path string, do http.HandlerFunc, by middleware.Principal, body map[string]any, status int, code string) []byte {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		rec := httptest.NewRecorder()
		do(rec, req.WithContext(middleware.WithPrincipal(req.Context(), by)))
		var got struct{ Code, Field, Reason string }
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != status || got.Code+got.Field+got.Reason != code {
			t.Fatalf("%s：%d %s，want %d %s", what, rec.Code, rec.Body, status, code)
		}
		contract.AssertValid(t, method, path, status, rec.Body.Bytes())
		return rec.Body.Bytes()
	}
	list := func() model.Admissions {
		t.Helper()
		var body struct{ Data model.Admissions }
		if err := json.Unmarshal(call("列表", http.MethodGet, "/api/v2/user/applicants", h.List, r.operator, nil, 200, ""), &body); err != nil {
			t.Fatal(err)
		}
		return body.Data
	}
	const approve, reject, remove = "/api/v2/user/applicants/approve", "/api/v2/user/applicants/reject", "/api/v2/user/applicants/delete"
	const add, drop = "/api/v2/user/preapproved/add", "/api/v2/user/preapproved/remove"
	post := http.MethodPost

	if v := list(); len(v.Waiting) != 2 || v.Waiting[0].ID != alice || v.Waiting[1].EmailVerified || v.MaxWaiting != 100 || v.ExpiresInDays != 30 || v.DefaultRole != 1 || len(v.AssignableRoles) != 3 {
		t.Errorf("%+v", v)
	}
	call("没写给几级", post, approve, h.Approve, r.operator, map[string]any{"userId": alice, "seen": "waiting"}, 400, "invalid_paramsrole")
	call("给 0 级", post, approve, h.Approve, r.operator, map[string]any{"userId": alice, "seen": "waiting", "role": 0}, 400, "invalid_paramsrole")
	call("没写看到的是哪一步", post, approve, h.Approve, r.operator, map[string]any{"userId": alice, "role": 1}, 400, "invalid_paramsseen")
	call("没写是谁", post, approve, h.Approve, r.operator, map[string]any{"seen": "waiting", "role": 1}, 400, "invalid_paramsuserId")
	call("登录很久了还给管理员", post, approve, h.Approve, stale, map[string]any{"userId": alice, "seen": "waiting", "role": 3}, 403, "reauth_required")
	call("批准", post, approve, h.Approve, stale, map[string]any{"userId": alice, "seen": "waiting", "role": 1}, 200, "")
	call("再批准一次", post, approve, h.Approve, r.operator, map[string]any{"userId": alice, "seen": "waiting", "role": 2}, 409, "applicant_changed")
	call("没有的编号", post, reject, h.Reject, r.operator, map[string]any{"userId": 999}, 409, "applicant_changed")
	call("没写是谁", post, reject, h.Reject, r.operator, map[string]any{}, 400, "invalid_paramsuserId")
	call("还在等的不能删", post, remove, h.Delete, r.operator, map[string]any{"userId": bob}, 409, "applicant_changed")
	call("拒绝", post, reject, h.Reject, r.operator, map[string]any{"userId": bob}, 200, "")
	if v := list(); len(v.Waiting) != 0 || len(v.Rejected) != 1 || v.Rejected[0].ID != bob {
		t.Errorf("%+v", v)
	}

	call("邮箱不像样", post, add, h.Preapprove, r.operator, map[string]any{"email": "nobody", "role": 1}, 400, "invalid_paramsemail")
	call("没写等级", post, add, h.Preapprove, r.operator, map[string]any{"email": "carol@example.com"}, 400, "invalid_paramsrole")
	call("登录很久了还预先给管理员", post, add, h.Preapprove, stale, map[string]any{"email": "carol@example.com", "role": 3}, 403, "reauth_required")
	call("加进名单", post, add, h.Preapprove, r.operator, map[string]any{"email": "Carol@Example.com", "role": 3}, 200, "")
	call("再加一次", post, add, h.Preapprove, r.operator, map[string]any{"email": "carol@example.com", "role": 1}, 409, "preapproval_refusedlisted")
	call("已经是成员", post, add, h.Preapprove, r.operator, map[string]any{"email": "dana@example.com", "role": 1}, 409, "preapproval_refusedmember")
	apply("Erin", true) // 三样都有的时候，每一格都出现过
	contract.AssertResponse(t, http.MethodGet, "/api/v2/user/applicants", 200, call("都有", http.MethodGet, "/api/v2/user/applicants", h.List, r.operator, nil, 200, ""))
	if v := list(); len(v.Preapproved) != 1 || v.Preapproved[0].Email != "carol@example.com" || v.Preapproved[0].Role != 3 || v.Preapproved[0].AddedBy != "ops" || v.Preapproved[0].AddedAt == "" {
		t.Errorf("%+v", v.Preapproved)
	}
	call("去掉", post, drop, h.RemovePreapproved, r.operator, map[string]any{"email": "carol@example.com"}, 200, "")
	call("再去一次", post, drop, h.RemovePreapproved, r.operator, map[string]any{"email": "carol@example.com"}, 404, "not_found")
	call("删掉没通过的", post, remove, h.Delete, r.operator, map[string]any{"userId": bob}, 200, "")
	if v := list(); len(v.Rejected) != 0 {
		t.Errorf("%+v", v)
	}
}
