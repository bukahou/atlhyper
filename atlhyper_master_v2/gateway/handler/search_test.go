package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeSearch struct {
	text  string
	limit int
}

func (f *fakeSearch) Search(_ context.Context, _ string, text string, limit int, _ bool) (*model.SearchResult, error) {
	f.text, f.limit = text, limit
	if text == "" {
		return nil, model.ErrSearchQuery
	}
	return &model.SearchResult{Hits: []model.SearchHit{
		{Kind: "pod", Entity: model.SearchEntity{ResourceKind: "pod", Namespace: "shop", Name: "api-7f"}, Label: "api-7f",
			Subtitle: model.SearchSubtitle{Code: "pod", Params: map[string]string{"namespace": "shop", "phase": "Running", "reason": "CrashLoopBackOff"}}, Tone: "crit"},
		{Kind: "incident", Entity: model.SearchEntity{ID: "inc-1", Namespace: "shop", Name: "api"}, Label: "api",
			Subtitle: model.SearchSubtitle{Code: "incident", Params: map[string]string{"id": "inc-1"}}},
	}, Truncated: true, Unavailable: []string{model.SearchSourceIncidents}}, nil
}

func TestSearch_Responses(t *testing.T) {
	f := &fakeSearch{}
	h := NewSearchHandler(f)
	rec := httptest.NewRecorder()
	h.Search(rec, httptest.NewRequest(http.MethodGet, "/api/v2/search?cluster_id=c1&q=api&limit=5", nil))
	if rec.Code != http.StatusOK || f.text != "api" || f.limit != 5 {
		t.Fatalf("搜索：%d %s %+v", rec.Code, rec.Body, f)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/search", http.StatusOK, rec.Body.Bytes())
	for name, target := range map[string]string{
		"缺 cluster_id": "/api/v2/search?q=api",
		"limit 太大":     "/api/v2/search?cluster_id=c1&q=api&limit=99",
		"没有搜索词":        "/api/v2/search?cluster_id=c1",
	} {
		rec := httptest.NewRecorder()
		h.Search(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s：期望 400，实际 %d", name, rec.Code)
		}
		contract.AssertResponse(t, http.MethodGet, "/api/v2/search", http.StatusBadRequest, rec.Body.Bytes())
	}
}
