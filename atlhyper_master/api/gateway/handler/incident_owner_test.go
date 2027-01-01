package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/resolve/incidentflow"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeFlow struct {
	err      error
	to       int64
	note     string
	released bool
	except   int64
	seen     int64 // 请求带来的处理人版本
}

func (f *fakeFlow) owner(id int64) *aiops.IncidentOwner {
	return &aiops.IncidentOwner{UserID: id, Name: "alice", ClaimedAt: time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)}
}
func (f *fakeFlow) Claim(_ context.Context, _ string, user, seen int64) (*aiops.IncidentOwner, error) {
	f.seen = seen
	return f.owner(user), f.err
}
func (f *fakeFlow) Handoff(_ context.Context, _ string, _ int64, to int64, note string, seen int64) (*aiops.IncidentOwner, error) {
	f.to, f.note, f.seen = to, note, seen
	return f.owner(to), f.err
}
func (f *fakeFlow) Release(_ context.Context, _ string, _, seen int64) error {
	f.released, f.seen = true, seen
	return f.err
}
func (f *fakeFlow) Assignable(_ context.Context, except int64) ([]incidentflow.Assignee, error) {
	f.except = except
	return []incidentflow.Assignee{{ID: 4, Name: "bob"}}, f.err
}

func TestIncidentOwner_Responses(t *testing.T) {
	serve := func(f *fakeFlow, method, path, body string, asUser bool) *httptest.ResponseRecorder {
		h := NewIncidentOwnerHandler(f)
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/v2/aiops/incidents/{id}/claim", h.Claim)
		mux.HandleFunc("POST /api/v2/aiops/incidents/{id}/handoff", h.Handoff)
		mux.HandleFunc("POST /api/v2/aiops/incidents/{id}/release", h.Release)
		mux.HandleFunc("GET /api/v2/users/assignable", h.Assignable)
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if asUser {
			req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 3, Name: "alice", Level: 2}))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	f := &fakeFlow{}
	rec := serve(f, http.MethodPost, "/api/v2/aiops/incidents/inc-1/claim", `{"ownerVersion": 0}`, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("认领：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/aiops/incidents/{id}/claim", http.StatusOK, rec.Body.Bytes())
	if !strings.Contains(rec.Body.String(), `"mine":true`) {
		t.Errorf("认领后处理人是自己：%s", rec.Body)
	}
	if rec := serve(f, http.MethodPost, "/api/v2/aiops/incidents/inc-1/handoff", `{"toUserId": 4, "note": "我去开会", "ownerVersion": 1}`, true); rec.Code != http.StatusOK || f.to != 4 || f.note != "我去开会" || f.seen != 1 {
		t.Errorf("转交：%d %s seen=%d", rec.Code, rec.Body, f.seen)
	}
	if rec := serve(f, http.MethodPost, "/api/v2/aiops/incidents/inc-1/release", `{"ownerVersion": 2}`, true); rec.Code != http.StatusOK || !f.released || f.seen != 2 {
		t.Errorf("放手：%d %s seen=%d", rec.Code, rec.Body, f.seen)
	}
	rec = serve(f, http.MethodGet, "/api/v2/users/assignable", "", true)
	contract.AssertResponse(t, http.MethodGet, "/api/v2/users/assignable", http.StatusOK, rec.Body.Bytes())
	if f.except != 3 {
		t.Errorf("能接手的人要去掉请求的人自己：except = %d", f.except)
	}
	for name, c := range map[string]struct {
		f      *fakeFlow
		path   string
		body   string
		asUser bool
		code   int
	}{
		"不是用户":     {&fakeFlow{}, "/api/v2/aiops/incidents/inc-1/claim", `{"ownerVersion":0}`, false, http.StatusBadRequest},
		"转交缺对象":    {&fakeFlow{}, "/api/v2/aiops/incidents/inc-1/handoff", `{"note":"x","ownerVersion":0}`, true, http.StatusBadRequest},
		"未知字段":     {&fakeFlow{}, "/api/v2/aiops/incidents/inc-1/handoff", `{"toUserId":4,"ownerVersion":0,"x":1}`, true, http.StatusBadRequest},
		"已不在进行中":   {&fakeFlow{err: incidentflow.ErrNotActive}, "/api/v2/aiops/incidents/inc-1/claim", `{"ownerVersion":0}`, true, http.StatusConflict},
		"转交对象不能接手": {&fakeFlow{err: incidentflow.ErrTargetNotAllowed}, "/api/v2/aiops/incidents/inc-1/handoff", `{"toUserId":4,"ownerVersion":0}`, true, http.StatusBadRequest},
		"没有这起事件":   {&fakeFlow{err: model.ErrIncidentNotFound}, "/api/v2/aiops/incidents/x/release", `{"ownerVersion":0}`, true, http.StatusNotFound},
	} {
		if rec := serve(c.f, http.MethodPost, c.path, c.body, c.asUser); rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
	}
}

// 处理人版本：缺了、是负数、类型不对都按参数不对拒绝（标在 ownerVersion 上），⛔ 不按 0 去改；版本已变回 409 owner_changed
func TestIncidentOwner_SeenVersion(t *testing.T) {
	serve := func(f *fakeFlow, path, body string) *httptest.ResponseRecorder {
		h := NewIncidentOwnerHandler(f)
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/v2/aiops/incidents/{id}/claim", h.Claim)
		mux.HandleFunc("POST /api/v2/aiops/incidents/{id}/handoff", h.Handoff)
		mux.HandleFunc("POST /api/v2/aiops/incidents/{id}/release", h.Release)
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 3, Name: "alice", Level: 2}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	for name, c := range map[string]struct{ path, body string }{
		"认领_没带":   {"/api/v2/aiops/incidents/inc-1/claim", `{}`},
		"认领_空体":   {"/api/v2/aiops/incidents/inc-1/claim", ``},
		"认领_负数":   {"/api/v2/aiops/incidents/inc-1/claim", `{"ownerVersion":-1}`},
		"认领_字符串":  {"/api/v2/aiops/incidents/inc-1/claim", `{"ownerVersion":"1"}`},
		"放手_没带":   {"/api/v2/aiops/incidents/inc-1/release", `{}`},
		"放手_未知字段": {"/api/v2/aiops/incidents/inc-1/release", `{"ownerVersion":1,"x":1}`},
		"转交_没带":   {"/api/v2/aiops/incidents/inc-1/handoff", `{"toUserId":4}`},
	} {
		f := &fakeFlow{seen: -99}
		rec := serve(f, c.path, c.body)
		if rec.Code != http.StatusBadRequest || f.seen != -99 || f.released {
			t.Errorf("%s：应 400 且不调用处理流程：%d %s seen=%d", name, rec.Code, rec.Body, f.seen)
		}
		if !strings.Contains(rec.Body.String(), `"code":"invalid_params"`) {
			t.Errorf("%s：错误码：%s", name, rec.Body)
		}
	}
	for _, path := range []string{"/api/v2/aiops/incidents/inc-1/claim", "/api/v2/aiops/incidents/inc-1/release", "/api/v2/aiops/incidents/inc-1/handoff"} {
		rec := serve(&fakeFlow{err: incidentflow.ErrOwnerChanged}, path, `{"toUserId":4,"ownerVersion":3}`)
		if strings.HasSuffix(path, "/claim") || strings.HasSuffix(path, "/release") {
			rec = serve(&fakeFlow{err: incidentflow.ErrOwnerChanged}, path, `{"ownerVersion":3}`)
		}
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"owner_changed"`) {
			t.Errorf("%s：版本已变应 409 owner_changed：%d %s", path, rec.Code, rec.Body)
		}
		contract.AssertValid(t, http.MethodPost, strings.Replace(path, "inc-1", "{id}", 1), http.StatusConflict, rec.Body.Bytes())
	}
	// 对照：版本 0（从没改过处理人、改版前的事件）照常交给处理流程
	f := &fakeFlow{seen: -99}
	if rec := serve(f, "/api/v2/aiops/incidents/inc-1/claim", `{"ownerVersion":0}`); rec.Code != http.StatusOK || f.seen != 0 {
		t.Errorf("版本 0 照常认领：%d %s seen=%d", rec.Code, rec.Body, f.seen)
	}
}
