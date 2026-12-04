package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/incidentflow"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakeFlow struct {
	err      error
	to       int64
	note     string
	released bool
	except   int64
}

func (f *fakeFlow) owner(id int64) *aiops.IncidentOwner {
	return &aiops.IncidentOwner{UserID: id, Name: "alice", ClaimedAt: time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)}
}
func (f *fakeFlow) Claim(_ context.Context, _ string, user int64) (*aiops.IncidentOwner, error) {
	return f.owner(user), f.err
}
func (f *fakeFlow) Handoff(_ context.Context, _ string, _ int64, to int64, note string) (*aiops.IncidentOwner, error) {
	f.to, f.note = to, note
	return f.owner(to), f.err
}
func (f *fakeFlow) Release(context.Context, string, int64) error {
	f.released = true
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
			req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 3, Username: "alice", Level: 2}))
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	f := &fakeFlow{}
	rec := serve(f, http.MethodPost, "/api/v2/aiops/incidents/inc-1/claim", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("认领：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/aiops/incidents/{id}/claim", http.StatusOK, rec.Body.Bytes())
	if !strings.Contains(rec.Body.String(), `"mine":true`) {
		t.Errorf("认领后处理人是自己：%s", rec.Body)
	}
	if rec := serve(f, http.MethodPost, "/api/v2/aiops/incidents/inc-1/handoff", `{"toUserId": 4, "note": "我去开会"}`, true); rec.Code != http.StatusOK || f.to != 4 || f.note != "我去开会" {
		t.Errorf("转交：%d %s", rec.Code, rec.Body)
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
		"不是用户":     {&fakeFlow{}, "/api/v2/aiops/incidents/inc-1/claim", "", false, http.StatusBadRequest},
		"转交缺对象":    {&fakeFlow{}, "/api/v2/aiops/incidents/inc-1/handoff", `{"note":"x"}`, true, http.StatusBadRequest},
		"未知字段":     {&fakeFlow{}, "/api/v2/aiops/incidents/inc-1/handoff", `{"toUserId":4,"x":1}`, true, http.StatusBadRequest},
		"已不在进行中":   {&fakeFlow{err: incidentflow.ErrNotActive}, "/api/v2/aiops/incidents/inc-1/claim", "", true, http.StatusConflict},
		"转交对象不能接手": {&fakeFlow{err: incidentflow.ErrTargetNotAllowed}, "/api/v2/aiops/incidents/inc-1/handoff", `{"toUserId":4}`, true, http.StatusBadRequest},
		"没有这起事件":   {&fakeFlow{err: model.ErrIncidentNotFound}, "/api/v2/aiops/incidents/x/release", "", true, http.StatusNotFound},
	} {
		if rec := serve(c.f, http.MethodPost, c.path, c.body, c.asUser); rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
	}
}
