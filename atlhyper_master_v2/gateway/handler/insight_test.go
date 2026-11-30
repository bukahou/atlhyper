package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakeBuilder struct {
	out *model.Insight
	err error
	got insight.Request
}

func (f *fakeBuilder) Build(_ context.Context, req insight.Request) (*model.Insight, error) {
	f.got = req
	return f.out, f.err
}

func TestInsight_Responses(t *testing.T) {
	ok := &model.Insight{Scope: "infra", Tone: model.ToneWarn, Headline: model.NewPhrase("infra.ok", map[string]any{"total": 6}),
		Detail:  []model.Phrase{model.NewPhrase("infra.hardware", map[string]any{"node": "node-03", "part": "disk_await"})},
		Actions: []model.InsightAction{{Code: "view_capacity", Target: model.InsightTarget{Kind: "capacity"}}}}
	for name, c := range map[string]struct {
		query string
		b     *fakeBuilder
		code  int
	}{
		"成功":           {"cluster_id=c1&key=x", &fakeBuilder{out: ok}, http.StatusOK},
		"缺 cluster_id": {"", &fakeBuilder{out: ok}, http.StatusBadRequest},
		"数据没就绪":        {"cluster_id=c1", &fakeBuilder{err: insight.ErrNotReady}, http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		NewInsightHandler(c.b).ForScope("infra")(rec, httptest.NewRequest(http.MethodGet, "/api/v2/insights/infra?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if c.code == http.StatusOK {
			if c.b.got.Scope != "infra" || c.b.got.Key != "x" || c.b.got.ClusterID != "c1" {
				t.Errorf("请求 %+v", c.b.got)
			}
			contract.AssertResponse(t, http.MethodGet, "/api/v2/insights/infra", http.StatusOK, rec.Body.Bytes())
		}
	}
}
