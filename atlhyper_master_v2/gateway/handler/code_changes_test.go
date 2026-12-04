package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/codechanges"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakeCodeChanges struct{ q codechanges.Query }

func (f *fakeCodeChanges) Changes(_ context.Context, q codechanges.Query) (*model.CodeChanges, error) {
	f.q = q
	if q.Service == "" {
		return nil, codechanges.ErrInvalidQuery
	}
	commit := model.CodeCommit{SHA: "2222222", Title: "修 B", Author: "bob", At: "2026-12-03T02:00:00Z", URL: "https://github.example/c/2"}
	return &model.CodeChanges{Repo: "team/web", Method: model.CodeByRelease, From: "2026-12-03T00:00:00Z", To: "2026-12-03T06:00:00Z",
		Releases: []model.CodeRelease{{At: "2026-12-03T04:00:00Z", Workload: "shop/deployment/web", Container: "app", FromImage: "team/web:dev-aaaaaaa",
			ToImage: "team/web:dev-bbbbbbb", Commits: []model.CodeCommit{commit}, Truncated: false}},
		Commits: []model.CodeCommit{commit}}, nil
}

func TestCodeChanges_Responses(t *testing.T) {
	f := &fakeCodeChanges{}
	h := NewCodeChangesHandler(f)
	serve := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.Changes(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	rec := serve("/api/v2/code/changes?cluster_id=c1&namespace=shop&service=web&from=2026-12-03T00:00:00Z&to=2026-12-03T06:00:00Z")
	if rec.Code != http.StatusOK || f.q.Service != "web" || f.q.Namespace != "shop" || f.q.To.Hour() != 6 {
		t.Fatalf("%d %s %+v", rec.Code, rec.Body, f.q)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/code/changes", http.StatusOK, rec.Body.Bytes())
	if rec := serve("/api/v2/code/changes?cluster_id=c1&namespace=shop"); rec.Code != http.StatusBadRequest {
		t.Errorf("缺服务：%d", rec.Code)
	}
	if rec := serve("/api/v2/code/changes?cluster_id=c1&namespace=shop&service=web&from=bad"); rec.Code != http.StatusBadRequest {
		t.Errorf("时间不对：%d", rec.Code)
	}
	if rec := httptest.NewRecorder(); true {
		NewCodeChangesHandler(nil).Changes(rec, httptest.NewRequest(http.MethodGet, "/api/v2/code/changes", nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("没接上：%d", rec.Code)
		}
	}
}
