package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakeBriefer struct {
	out *model.OverviewBrief
	err error
}

func (f *fakeBriefer) Brief(context.Context, string, time.Time) (*model.OverviewBrief, error) {
	return f.out, f.err
}

func TestOverviewBrief_Responses(t *testing.T) {
	since, id, v := "2026-11-30T05:20:00Z", "inc-1", 1.24
	phrase := model.NewPhrase(insight.CodeKPISteady, nil)
	full := &model.OverviewBrief{State: model.BriefStateIncident, Pill: model.BriefPillIncident, Since: &since, GeneratedAt: "2026-11-30T05:32:00Z", Basis: []string{"metrics"},
		Tone: model.ToneCrit, Title: model.NewPhrase(insight.CodeBriefIncidentPlain, map[string]any{"subject": "checkout"}), Body: []model.Phrase{phrase},
		IncidentID: &id, Suggestions: []model.Phrase{model.NewPhrase(insight.CodeAskHowToFix, nil)}, Minutes: []string{"2026-11-30T05:31:00Z", "2026-11-30T05:32:00Z"},
		KPIs: []model.BriefKPI{{Key: "rps", Value: &v, Unit: "rps", Tone: model.ToneOK, Note: phrase, Series: []*float64{&v, nil}}}}
	for name, c := range map[string]struct {
		query string
		b     *fakeBriefer
		code  int
	}{
		"成功":           {"cluster_id=c1", &fakeBriefer{out: full}, http.StatusOK},
		"缺 cluster_id": {"", &fakeBriefer{out: full}, http.StatusBadRequest},
		"还没有数据":        {"cluster_id=c1", &fakeBriefer{err: insight.ErrNotReady}, http.StatusNotFound},
		"失败":           {"cluster_id=c1", &fakeBriefer{err: errors.New("db")}, http.StatusInternalServerError},
	} {
		rec := httptest.NewRecorder()
		NewOverviewBriefHandler(c.b).Brief(rec, httptest.NewRequest(http.MethodGet, "/api/v2/overview/brief?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if name == "成功" {
			contract.AssertResponse(t, http.MethodGet, "/api/v2/overview/brief", http.StatusOK, rec.Body.Bytes())
		}
	}
}
