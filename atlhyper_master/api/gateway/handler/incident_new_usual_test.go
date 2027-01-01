package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeNewUsuals struct {
	err  error
	by   string
	seen []aiops.NewUsualKey
}

func (f *fakeNewUsuals) AcceptNewUsual(_ context.Context, _, by string, seen []aiops.NewUsualKey) error {
	f.by, f.seen = by, seen
	return f.err
}

func (f *fakeNewUsuals) UndoNewUsual(_ context.Context, _, by string) error {
	f.by = by
	return f.err
}

// 就当新的平时：要带上看到的几项；认不了、撤不了回 409；记下是谁
func TestIncidentNewUsual(t *testing.T) {
	const good = `{"items":[{"entityKey":"shop/service/checkout","metric":"sustained_latency","now":480}]}`
	for _, tc := range []struct {
		name, method, body string
		err                error
		status             int
		code               string
	}{
		{"认下", http.MethodPost, good, nil, http.StatusNoContent, ""},
		{"没带看到的几项", http.MethodPost, `{"items":[]}`, nil, http.StatusBadRequest, "invalid_params"},
		{"没写是多少", http.MethodPost, `{"items":[{"entityKey":"a","metric":"b"}]}`, nil, http.StatusBadRequest, "invalid_params"},
		{"多出来一项", http.MethodPost, good, aiops.ErrNewUsualChanged, http.StatusConflict, "new_usual_changed"},
		{"没有这一起", http.MethodPost, good, model.ErrIncidentNotFound, http.StatusNotFound, "not_found"},
		{"撤回", http.MethodDelete, "", nil, http.StatusNoContent, ""},
		{"已经不算数", http.MethodDelete, "", aiops.ErrNewUsualNotInForce, http.StatusConflict, "new_usual_changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usuals := &fakeNewUsuals{err: tc.err}
			h, mux := NewIncidentNewUsualHandler(usuals), http.NewServeMux()
			mux.HandleFunc("POST /i/{id}", h.Accept)
			mux.HandleFunc("DELETE /i/{id}", h.Undo)
			req := httptest.NewRequest(tc.method, "/i/inc-1", strings.NewReader(tc.body))
			req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 7, Name: "alice@example.com", OutsideName: "alice", Level: middleware.RoleOperator}))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) {
				t.Errorf("%d %s，应为 %d %s", rec.Code, rec.Body, tc.status, tc.code)
			}
			if tc.status == http.StatusNoContent && usuals.by != "alice" {
				t.Errorf("记下的是 %q", usuals.by)
			}
		})
	}
}
